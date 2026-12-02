package main

import (
	"encoding/json"
	"strings"

	"github.com/spf13/cobra"

	"github.com/withingscli/withings/internal/envelope"
	"github.com/withingscli/withings/internal/output"
	"github.com/withingscli/withings/internal/withingsapi"
)

// Flag annotation keys: registry facts the schema generator reads back off
// each generated flag.
const (
	flagParam    = "param"     // the Withings parameter name behind the flag
	flagFormat   = "format"    // datetime | csv | json
	flagRequired = "required"  // present when the flag must be given
	flagEnum     = "enum"      // valid values
	flagEnumDoc  = "enum_desc" // their descriptions, parallel to flagEnum
	flagEnumOpen = "enum_open" // present when other values are accepted too
)

// maxEnumInHelp is how many enum values a flag's help text spells out; longer
// lists are in `withings schema`.
const maxEnumInHelp = 16

// flagName is the CLI spelling of a parameter: data_fields -> data-fields.
func flagName(param string) string { return strings.ReplaceAll(param, "_", "-") }

// cliOpts are the BuildOpts for commands: parameters are named as flags.
func cliOpts() withingsapi.BuildOpts {
	return withingsapi.BuildOpts{Label: func(name string) string { return "--" + flagName(name) }}
}

// newServiceCmds builds `withings <service> <action>` for every registry
// endpoint. The registry is the single source of truth: this loop, the MCP
// tool list and the schema manifest all walk withingsapi.Endpoints.
func newServiceCmds() []*cobra.Command {
	var cmds []*cobra.Command
	for _, service := range withingsapi.Services() {
		group := &cobra.Command{
			Use:         service,
			GroupID:     groupServices,
			Args:        cobra.NoArgs,
			Annotations: map[string]string{annStdout: "json", annExitCodes: "0,3", annAudience: withingsapi.AudiencePartner},
		}
		var actions []map[string]any
		for i := range withingsapi.Endpoints {
			ep := &withingsapi.Endpoints[i]
			if ep.Service != service {
				continue
			}
			group.AddCommand(newEndpointCmd(ep))
			actions = append(actions, map[string]any{
				"command": "withings " + ep.Name(), "short": ep.Short,
				"audience": ep.Audience, "mutating": ep.Mutating,
			})
			if !ep.Partner() {
				group.Annotations[annAudience] = withingsapi.AudiencePublic
			}
		}
		names := make([]string, 0, len(actions))
		for _, c := range group.Commands() {
			names = append(names, c.Name())
		}
		group.Short = "Withings " + service + " service: " + strings.Join(names, ", ")
		if group.Annotations[annAudience] == withingsapi.AudiencePartner {
			group.Short += " [partner]"
		}
		// Bare `withings <service>` lists the actions as JSON rather than
		// printing help prose, keeping stdout machine-readable.
		group.RunE = func(cmd *cobra.Command, args []string) error {
			return printResult(map[string]any{"service": service, "actions": actions})
		}
		cmds = append(cmds, group)
	}
	return cmds
}

// newEndpointCmd builds the raw command for one endpoint: flags from the
// registry parameters, --dry-run, and --all where the endpoint pages.
func newEndpointCmd(ep *withingsapi.Endpoint) *cobra.Command {
	var dryRun, all bool
	ann := map[string]string{
		annStdout:    "json",
		annExitCodes: apiExitCodes,
		annAudience:  ep.Audience,
		annAuth:      ep.Auth,
		annEndpoint:  ep.Name(),
	}
	if ep.Mutating {
		ann[annMutating] = "true"
	}
	if ep.Deprecated {
		ann[annDeprecated] = "true"
	}
	if ep.Secret() {
		ann[annSecrets] = "true" // and no MCP tool: see mcpserver.Options.Exposed
	} else {
		ann[annTool] = ep.ToolName()
	}
	if len(ep.Scopes) > 0 {
		ann[annScopes] = strings.Join(ep.Scopes, ",")
		ann[annScopeMode] = ep.ScopesMode
	}
	if groups := ep.OneOf(); len(groups) > 0 && ep.DefaultWindowSeconds == 0 {
		flags := make([][]string, len(groups))
		for i, g := range groups {
			for _, name := range g {
				flags[i] = append(flags[i], flagName(name))
			}
		}
		b, _ := json.Marshal(flags)
		ann[annOneOf] = string(b)
	}
	if ep.Streamable() {
		ann[annStdout] = "json|ndjson(--all)"
	}
	if !ep.RPC() {
		ann[annExitCodes] = "0,1,2,3,4"
	}

	cmd := &cobra.Command{
		Use:         ep.Action,
		Short:       ep.Title(),
		Long:        ep.Doc(),
		Args:        cobra.NoArgs,
		Annotations: ann,
		RunE: func(cmd *cobra.Command, args []string) error {
			// Validate and normalize BEFORE resolving credentials, so a bad
			// invocation is a usage error whether or not the caller is logged in.
			opts := cliOpts()
			opts.AllowWideWindow = all
			opts.WideWindowHint = "or pass --all to fetch the whole window in chunks"
			params, err := ep.BuildParams(collectParams(cmd, ep.UserParams()), opts)
			if err != nil {
				return err
			}
			client := apiClient()
			if dryRun {
				return printResult(client.Preview(ep, params))
			}
			if all {
				return streamAll(ep.Name(), func(emit func(any) error) (int, error) {
					return client.Stream(cmd.Context(), ep, params, func(rec json.RawMessage) error { return emit(rec) })
				})
			}
			body, err := client.Call(cmd.Context(), ep, params)
			if err != nil {
				return err
			}
			return printResult(body)
		},
	}
	// A deprecated endpoint is tagged in its title; cobra's Deprecated field is
	// not used because it prints prose to stdout.

	addParamFlags(cmd, ep.UserParams())
	f := cmd.Flags()
	dryHelp := "print the exact request (URL, action, parameters; secrets redacted) as JSON and send nothing"
	if ep.Mutating {
		dryHelp += "; recommended before running this mutating command"
	}
	if ep.Secret() {
		dryHelp += "; without it this command prints " + ep.ReturnsSecrets + " on stdout"
	}
	f.BoolVar(&dryRun, "dry-run", false, dryHelp)
	if ep.Streamable() {
		help := "follow more/offset and stream every record"
		if ep.ListKey != "" {
			help += " of '" + ep.ListKey + "'"
		}
		help += " to stdout as NDJSON (one per line), terminated by a {\"type\":\"summary\"} line"
		if ep.MaxWindowSeconds > 0 {
			help = "fetch the whole window in chunks of the endpoint's maximum span and stream every record of '" +
				ep.ListKey + "' to stdout as NDJSON (one per line), terminated by a {\"type\":\"summary\"} line"
		}
		f.BoolVar(&all, "all", false, help)
	}
	return cmd
}

// addParamFlags registers one flag per parameter, typed by its kind, and
// records the registry facts as flag annotations for the schema.
func addParamFlags(cmd *cobra.Command, params []withingsapi.Param) {
	f := cmd.Flags()
	for _, p := range params {
		name := flagName(p.Name)
		help := p.Doc()
		kind := p.Kind()
		if n := len(p.Enum); n > 0 {
			switch {
			case n <= maxEnumInHelp:
				help += " Valid: " + strings.Join(p.EnumStrings(), ", ") + "."
			default:
				help += " See 'withings schema' for the " + itoa(n) + " documented values."
			}
		}
		if p.Default != nil && kind != withingsapi.KindBool {
			help += " Withings default: " + withingsapi.ArgString(p.Default) + "."
		}
		if p.Required && len(p.Enum) != 1 {
			help += " (required)"
		}
		// pflag reads a back-quoted word in a usage string as the value's
		// placeholder name; vendor descriptions are full of them.
		help = strings.ReplaceAll(strings.TrimSpace(help), "`", "'")

		switch kind {
		case withingsapi.KindInt:
			f.Int64(name, 0, help)
		case withingsapi.KindBool:
			f.Bool(name, false, help)
		default:
			f.String(name, "", help)
		}
		_ = f.SetAnnotation(name, flagParam, []string{p.Name})
		if kind == withingsapi.KindDatetime || kind == withingsapi.KindCSV || kind == withingsapi.KindJSON {
			_ = f.SetAnnotation(name, flagFormat, []string{kind})
		}
		if p.Required && len(p.Enum) != 1 {
			_ = f.SetAnnotation(name, flagRequired, []string{"true"})
		}
		if len(p.Enum) > 0 {
			descs := make([]string, len(p.Enum))
			for i, e := range p.Enum {
				descs[i] = e.Description
			}
			_ = f.SetAnnotation(name, flagEnum, p.EnumStrings())
			_ = f.SetAnnotation(name, flagEnumDoc, descs)
			if p.EnumOpen {
				_ = f.SetAnnotation(name, flagEnumOpen, []string{"true"})
			}
		}
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// collectParams returns the flags the caller actually set, keyed by parameter name.
func collectParams(cmd *cobra.Command, params []withingsapi.Param) map[string]string {
	in := map[string]string{}
	for _, p := range params {
		if fl := cmd.Flags().Lookup(flagName(p.Name)); fl != nil && fl.Changed {
			in[p.Name] = fl.Value.String()
		}
	}
	return in
}

// streamAll runs a paginated fetch, emitting one record per NDJSON line and
// always terminating with a {"type":"summary"} line. A failure partway
// through is folded into the summary (ok:false plus an "error" envelope)
// rather than written as a competing stdout artifact: once the NDJSON stream
// has started, stdout has committed to that shape. The failure is ALSO
// returned as a stderrOnlyError so the process still exits with the error's
// mapped code. A failure before the first page (a usage error, or the first
// request failing) is returned as a normal envelope instead. requests in the
// summary is the number of calls made, including the one that failed.
func streamAll(label string, run func(emit func(any) error) (requests int, err error)) error {
	nd := output.NewNDJSON(stdout)
	emitted := 0
	var (
		requests int
		runErr   error
	)
	func() {
		// A panic mid-stream must still end the stream with its summary line
		// rather than a stack trace after half an NDJSON document.
		defer func() {
			if r := recover(); r != nil {
				runErr = panicEnvelope(r)
			}
		}()
		requests, runErr = run(func(rec any) error {
			emitted++
			return nd.Emit(rec)
		})
	}()
	// requests counts the failed call too, so "nothing emitted and at most one
	// request" means the first page never arrived: stdout is still empty and
	// gets the ordinary envelope.
	if runErr != nil && emitted == 0 && requests <= 1 {
		return runErr
	}
	extra := map[string]any{"command": label, "requests": requests}
	if runErr != nil {
		extra["ok"] = false
		extra["error"] = envelope.From(runErr)
	}
	if err := nd.Summary(extra); err != nil {
		return envelope.New(envelope.KindInternal, "ndjson_summary_write", err.Error(), "")
	}
	if runErr != nil {
		return &stderrOnlyError{env: envelope.From(runErr)}
	}
	return nil
}

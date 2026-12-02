package main

import (
	"encoding/json"
	"strings"

	"github.com/spf13/cobra"

	"github.com/withingscli/withings/internal/envelope"
	"github.com/withingscli/withings/internal/output"
	"github.com/withingscli/withings/internal/withingsapi"
)

const (
	flagParam    = "param"
	flagFormat   = "format"
	flagRequired = "required"
	flagEnum     = "enum"
	flagEnumDoc  = "enum_desc"
	flagEnumOpen = "enum_open"
)

const maxEnumInHelp = 16

func flagName(param string) string { return strings.ReplaceAll(param, "_", "-") }

func cliOpts() withingsapi.BuildOpts {
	return withingsapi.BuildOpts{
		Label:  func(name string) string { return "--" + flagName(name) },
		Invoke: cliInvocation,
	}
}

func cliInvocation(ep *withingsapi.Endpoint, args [][2]string) string {
	line := "wcli " + ep.Name()
	for _, a := range args {
		separator := " "
		if p, known := ep.Param(a[0]); known && p.Kind() == withingsapi.KindBool {
			separator = "="
		}
		line += " --" + flagName(a[0]) + separator + a[1]
	}
	return line
}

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
				"command": "wcli " + ep.Name(), "short": ep.Short,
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
		group.RunE = func(cmd *cobra.Command, args []string) error {
			return printResult(map[string]any{"service": service, "actions": actions})
		}
		cmds = append(cmds, group)
	}
	return cmds
}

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
		ann[annSecrets] = "true"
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
				help += " See 'wcli schema' for the " + itoa(n) + " documented values."
			}
		}
		if p.Default != nil && kind != withingsapi.KindBool {
			help += " Withings default: " + withingsapi.ArgString(p.Default) + "."
		}
		if p.Required && len(p.Enum) != 1 {
			help += " (required)"
		}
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

func collectParams(cmd *cobra.Command, params []withingsapi.Param) map[string]string {
	in := map[string]string{}
	for _, p := range params {
		if fl := cmd.Flags().Lookup(flagName(p.Name)); fl != nil && fl.Changed {
			in[p.Name] = fl.Value.String()
		}
	}
	return in
}

func streamAll(label string, run func(emit func(any) error) (requests int, err error)) error {
	return streamAllWithWarnings(label, func(emit func(any) error) (int, []withingsapi.Warning, error) {
		requests, err := run(emit)
		return requests, nil, err
	})
}

func streamAllWithWarnings(label string, run func(emit func(any) error) (requests int, warnings []withingsapi.Warning, err error)) error {
	nd := output.NewNDJSON(stdout)
	emitted := 0
	var (
		requests int
		warnings []withingsapi.Warning
		runErr   error
	)
	func() {
		defer func() {
			if r := recover(); r != nil {
				runErr = panicEnvelope(r)
			}
		}()
		requests, warnings, runErr = run(func(rec any) error {
			emitted++
			return nd.Emit(rec)
		})
	}()
	if runErr != nil && emitted == 0 && requests <= 1 {
		return runErr
	}
	extra := map[string]any{"command": label, "requests": requests}
	if len(warnings) > 0 {
		extra["warnings"] = warnings
	}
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

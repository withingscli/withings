package main

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
	"github.com/withingscli/withings/internal/withingsapi"
)

// The schema manifest is derived reflectively from the cobra tree at runtime,
// so it can never drift from the actual commands. Agents load it once and
// drive the tool from it instead of parsing --help prose.

type schemaFlag struct {
	Name      string `json:"name"`
	Shorthand string `json:"shorthand,omitempty"`
	// Type is the flag's value type: string, int, int64 or bool.
	Type string `json:"type"`
	// Format refines a string: "datetime" (YYYY-MM-DD, RFC 3339 or unix
	// seconds), "csv" (comma-separated) or "json" (JSON text).
	Format      string `json:"format,omitempty"`
	Default     string `json:"default"`
	Required    bool   `json:"required"`
	Description string `json:"description"`
	// Enum lists the valid values; EnumOpen means other values are accepted too.
	Enum             []string          `json:"enum,omitempty"`
	EnumOpen         bool              `json:"enum_open,omitempty"`
	EnumDescriptions map[string]string `json:"enum_descriptions,omitempty"`
	// Param is the Withings request parameter (and MCP argument) behind the flag.
	Param string `json:"param,omitempty"`
}

type schemaArg struct {
	Name     string `json:"name"`
	Required bool   `json:"required"`
}

type schemaEndpoint struct {
	Service    string `json:"service"`
	Action     string `json:"action"`
	Method     string `json:"method"`
	URL        string `json:"url"`
	Pagination string `json:"pagination"`
	ListKey    string `json:"list_key,omitempty"`
}

type schemaCommand struct {
	Name string `json:"name"`
	// Path is the full invocation after the binary name, e.g. "measure getmeas".
	Path  string       `json:"path"`
	Short string       `json:"short"`
	Long  string       `json:"long,omitempty"`
	Flags []schemaFlag `json:"flags"`
	Args  []schemaArg  `json:"args"`
	// OneOf lists alternative flag groups; exactly one group must be given.
	OneOf [][]string `json:"one_of,omitempty"`
	// Stdout is "json", "json|ndjson(--all)", or "" when stdout is not JSON
	// (the MCP transport).
	Stdout    string `json:"stdout"`
	ExitCodes []int  `json:"exit_codes"`
	// Audience is "public", or "partner" for commands that need a Withings
	// partner/enterprise plan.
	Audience string `json:"audience"`
	// Mutating commands change state (at Withings or in the credential
	// store); everything else is read-only.
	Mutating bool `json:"mutating"`
	// Deprecated is true for an endpoint Withings has deprecated; its short
	// description names the replacement.
	Deprecated bool `json:"deprecated"`
	// ReturnsSecrets is true when the command prints tokens, a client secret
	// or an authorization code on stdout. Such a command has no MCP tool; do
	// not run it where the output reaches a model or a log.
	ReturnsSecrets bool `json:"returns_secrets"`
	// MCPTool is the `withings mcp serve` tool that does what this command
	// does; absent when there is none.
	MCPTool string `json:"mcp_tool,omitempty"`
	// Auth is how the command authenticates to Withings, when it calls it:
	// "bearer" (user token) or "client_signature" (client id/secret).
	Auth string `json:"auth,omitempty"`
	// Scopes are the OAuth scopes the user token needs; ScopesMode says
	// whether all or any one of them is required.
	Scopes     []string `json:"scopes"`
	ScopesMode string   `json:"scopes_mode,omitempty"`
	// Endpoint is the Withings endpoint the command calls. For a decoded
	// command (weight, devices, ...) that is the raw endpoint underneath it.
	Endpoint *schemaEndpoint `json:"endpoint,omitempty"`
	Commands []schemaCommand `json:"commands,omitempty"`
}

type schemaExitCodeDoc struct {
	Code        int    `json:"code"`
	Kind        string `json:"kind"`
	Description string `json:"description"`
	AgentAction string `json:"agent_action"`
}

type schemaEnv struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type schemaRoot struct {
	Tool         string              `json:"tool"`
	Version      string              `json:"version"`
	Commands     []schemaCommand     `json:"commands"`
	GlobalFlags  []schemaFlag        `json:"global_flags"`
	ExitCodeDocs []schemaExitCodeDoc `json:"exit_code_docs"`
	Env          []schemaEnv         `json:"env"`
}

var exitCodeDocs = []schemaExitCodeDoc{
	{envelope.ExitOK, string(envelope.KindOK), "success", "continue"},
	{envelope.ExitInternal, string(envelope.KindInternal), "internal error (bug)", "surface to caller"},
	{envelope.ExitAuth, string(envelope.KindAuth), "missing/invalid/expired credentials (Withings status 100-102, 200, 401)", "run 'withings auth login'; do not loop"},
	{envelope.ExitUsage, string(envelope.KindUsage), "bad flags, values or dates, caught client-side or reported by Withings as invalid params", "fix the invocation via 'withings schema'"},
	{envelope.ExitConfig, string(envelope.KindConfig), "config or keyring problem", "run 'withings doctor'"},
	{envelope.ExitAPI, string(envelope.KindAPI), "Withings failed or refused the request for another reason (not implemented, bad state, generic error)", "inspect .error.reason and .error.status"},
	{envelope.ExitNetwork, string(envelope.KindNetwork), "network failure or timeout reaching Withings (including status 522)", "retry with backoff"},
	{envelope.ExitRateLimit, string(envelope.KindRateLimit), "rate limited (Withings status 601; 120 requests/minute per app on the free plan)", "wait 60 seconds, then retry with backoff"},
	{envelope.ExitForbidden, string(envelope.KindForbidden), "not entitled: missing OAuth scope, API plan, or partner contract (Withings status 214, 277, 2553, 2555)", "do not retry; re-authorize with the needed scopes or tell the user"},
}

var envDocs = []schemaEnv{
	{cliauth.EnvToken, "access token used as-is instead of stored credentials (never refreshed; tokens last 3 hours)"},
	{cliauth.EnvClientID, "OAuth client id, for `auth login` and signed endpoints"},
	{cliauth.EnvClientSecret, "OAuth client secret, for `auth login` and signed endpoints"},
	{cliauth.EnvConfigDir, "config directory holding stored credentials (same as --config)"},
	{cliauth.EnvKeyringBackend, "set to \"file\" to force the encrypted-file credential store instead of the OS keyring"},
	{cliauth.EnvAPIBase, "API base URL override (default " + cliauth.DefaultAPIBase + ") for every call including login, refresh and revoke; " +
		"must be https (http only for localhost); for tests and US-cloud partners"},
	{cliauth.EnvAuthorizeURL, "browser consent URL override (default " + cliauth.DefaultAuthorizeURL + "); same https rule"},
}

// localMutating are the non-endpoint commands that change state.
var localMutating = map[string]bool{"auth login": true, "auth logout": true, "auth refresh": true}

// schemaIndexEntry is one line of `withings schema --summary`.
type schemaIndexEntry struct {
	Path     string `json:"path"`
	Short    string `json:"short"`
	Audience string `json:"audience"`
	Mutating bool   `json:"mutating"`
	Stdout   string `json:"stdout"`
	// Only present when true, to keep the index small.
	Deprecated     bool `json:"deprecated,omitempty"`
	ReturnsSecrets bool `json:"returns_secrets,omitempty"`
}

// schemaIndex flattens the runnable commands under cmds into index entries.
func schemaIndex(cmds []schemaCommand) []schemaIndexEntry {
	var out []schemaIndexEntry
	for _, c := range cmds {
		if len(c.Commands) == 0 {
			out = append(out, schemaIndexEntry{c.Path, c.Short, c.Audience, c.Mutating, c.Stdout, c.Deprecated, c.ReturnsSecrets})
		}
		out = append(out, schemaIndex(c.Commands)...)
	}
	return out
}

func newSchemaCmd() *cobra.Command {
	var summary bool
	cmd := &cobra.Command{
		Use:   "schema [command...]",
		Short: "Emit the JSON tool manifest (all commands, flags, exit codes)",
		Long: "Prints every command with its flags (name, type, default, enum, required,\n" +
			"description), stdout shape, audience, whether it mutates, required OAuth scopes\n" +
			"and exit codes, reflected off the live command tree. Pass a command path to\n" +
			"scope it: `withings schema measure getmeas`.\n\n" +
			"The full manifest is large (every Withings endpoint). --summary prints a compact\n" +
			"index instead (path, short, audience, mutating, stdout per command); follow it\n" +
			"with a scoped call for the commands you need.",
		Args: cobra.ArbitraryArgs,
		Annotations: map[string]string{
			annStdout:    "json",
			annExitCodes: "0,3",
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			root := cmd.Root()
			if len(args) > 0 {
				target := findCommand(root, args)
				if target == nil {
					return envelope.New(envelope.KindUsage, "unknown_command",
						"no such command: "+strings.Join(args, " "), "run 'withings schema' for the full manifest")
				}
				if summary {
					return printResult(map[string]any{"commands": schemaIndex([]schemaCommand{describeCommand(target)})})
				}
				return printResult(describeCommand(target))
			}
			if summary {
				return printResult(map[string]any{
					"tool": "withings", "version": version,
					"commands":       schemaIndex(describeChildren(root)),
					"global_flags":   describeFlagSet(root.PersistentFlags()),
					"exit_code_docs": exitCodeDocs,
					"env":            envDocs,
					"note":           "run 'withings schema <path>' for a command's flags, scopes and exit codes",
				})
			}
			return printResult(schemaRoot{
				Tool:         "withings",
				Version:      version,
				Commands:     describeChildren(root),
				GlobalFlags:  describeFlagSet(root.PersistentFlags()),
				ExitCodeDocs: exitCodeDocs,
				Env:          envDocs,
			})
		},
	}
	cmd.Flags().BoolVar(&summary, "summary", false,
		"print a compact index of commands (no flags) instead of the full manifest")
	return cmd
}

// findCommand walks a command path ("measure", "getmeas") down from root.
func findCommand(root *cobra.Command, path []string) *cobra.Command {
	cur := root
	for _, name := range path {
		var next *cobra.Command
		for _, c := range cur.Commands() {
			if c.Name() == name && !c.Hidden {
				next = c
				break
			}
		}
		if next == nil {
			return nil
		}
		cur = next
	}
	return cur
}

func describeChildren(c *cobra.Command) []schemaCommand {
	var out []schemaCommand
	for _, sub := range c.Commands() {
		if sub.Hidden || sub.Name() == "help" {
			continue
		}
		out = append(out, describeCommand(sub))
	}
	return out
}

func describeCommand(c *cobra.Command) schemaCommand {
	path := strings.TrimPrefix(c.CommandPath(), c.Root().Name()+" ")
	sc := schemaCommand{
		Name:           c.Name(),
		Path:           path,
		Short:          c.Short,
		Long:           c.Long,
		Flags:          describeFlagSet(c.LocalNonPersistentFlags()),
		Args:           parseUseArgs(c.Use),
		Stdout:         c.Annotations[annStdout],
		ExitCodes:      parseExitCodes(c.Annotations[annExitCodes]),
		Audience:       c.Annotations[annAudience],
		Mutating:       c.Annotations[annMutating] == "true" || localMutating[path],
		Deprecated:     c.Annotations[annDeprecated] == "true",
		MCPTool:        c.Annotations[annTool],
		ReturnsSecrets: c.Annotations[annSecrets] == "true",
		Auth:           c.Annotations[annAuth],
		Scopes:         []string{},
		ScopesMode:     c.Annotations[annScopeMode],
		Commands:       describeChildren(c),
	}
	if sc.Audience == "" {
		sc.Audience = withingsapi.AudiencePublic
	}
	if s := c.Annotations[annScopes]; s != "" {
		sc.Scopes = strings.Split(s, ",")
	}
	if s := c.Annotations[annOneOf]; s != "" {
		_ = json.Unmarshal([]byte(s), &sc.OneOf)
	}
	if name := c.Annotations[annEndpoint]; name != "" {
		if service, action, ok := strings.Cut(name, " "); ok {
			if ep, found := withingsapi.Find(service, action); found {
				sc.Endpoint = &schemaEndpoint{
					Service: ep.Service, Action: ep.Action, Method: ep.HTTPMethod, URL: ep.URL,
					Pagination: ep.Pagination.Style, ListKey: ep.ListKey,
				}
			}
		}
	}
	return sc
}

func describeFlagSet(fs *pflag.FlagSet) []schemaFlag {
	out := []schemaFlag{}
	fs.VisitAll(func(f *pflag.Flag) {
		if f.Hidden || f.Name == "help" || f.Name == "version" {
			return
		}
		sf := schemaFlag{
			Name:        f.Name,
			Shorthand:   f.Shorthand,
			Type:        f.Value.Type(),
			Default:     f.DefValue,
			Description: f.Usage,
		}
		ann := func(key string) []string { return f.Annotations[key] }
		if v := ann(flagParam); len(v) == 1 {
			sf.Param = v[0]
		}
		if v := ann(flagFormat); len(v) == 1 {
			sf.Format = v[0]
		}
		sf.Required = len(ann(flagRequired)) > 0
		sf.EnumOpen = len(ann(flagEnumOpen)) > 0
		if values := ann(flagEnum); len(values) > 0 {
			sf.Enum = values
			for i, d := range ann(flagEnumDoc) {
				if d != "" && i < len(values) {
					if sf.EnumDescriptions == nil {
						sf.EnumDescriptions = map[string]string{}
					}
					sf.EnumDescriptions[values[i]] = d
				}
			}
		}
		out = append(out, sf)
	})
	return out
}

// parseUseArgs derives positional args from the cobra Use string:
// <name> is required, [name] is optional.
func parseUseArgs(use string) []schemaArg {
	out := []schemaArg{}
	for _, tok := range strings.Fields(use)[1:] {
		switch {
		case strings.HasPrefix(tok, "<") && strings.HasSuffix(tok, ">"):
			out = append(out, schemaArg{Name: strings.Trim(tok, "<>"), Required: true})
		case strings.HasPrefix(tok, "[") && strings.HasSuffix(tok, "]"):
			out = append(out, schemaArg{Name: strings.Trim(tok, "[].") + "", Required: false})
		}
	}
	return out
}

func parseExitCodes(s string) []int {
	if s == "" {
		return []int{envelope.ExitOK, envelope.ExitInternal}
	}
	var out []int
	for part := range strings.SplitSeq(s, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(part)); err == nil {
			out = append(out, n)
		}
	}
	return out
}

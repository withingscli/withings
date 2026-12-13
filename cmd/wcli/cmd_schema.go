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

type schemaFlag struct {
	Name             string            `json:"name"`
	Shorthand        string            `json:"shorthand,omitempty"`
	Type             string            `json:"type"`
	Format           string            `json:"format,omitempty"`
	Default          string            `json:"default"`
	Required         bool              `json:"required"`
	Description      string            `json:"description"`
	Enum             []string          `json:"enum,omitempty"`
	EnumOpen         bool              `json:"enum_open,omitempty"`
	EnumDescriptions map[string]string `json:"enum_descriptions,omitempty"`
	Param            string            `json:"param,omitempty"`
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
	Name           string          `json:"name"`
	Path           string          `json:"path"`
	Short          string          `json:"short"`
	Long           string          `json:"long,omitempty"`
	Flags          []schemaFlag    `json:"flags"`
	Args           []schemaArg     `json:"args"`
	OneOf          [][]string      `json:"one_of,omitempty"`
	Stdout         string          `json:"stdout"`
	ExitCodes      []int           `json:"exit_codes"`
	Audience       string          `json:"audience"`
	Mutating       bool            `json:"mutating"`
	Deprecated     bool            `json:"deprecated"`
	ReturnsSecrets bool            `json:"returns_secrets"`
	MCPTool        string          `json:"mcp_tool,omitempty"`
	Auth           string          `json:"auth,omitempty"`
	Scopes         []string        `json:"scopes"`
	ScopesMode     string          `json:"scopes_mode,omitempty"`
	Endpoint       *schemaEndpoint `json:"endpoint,omitempty"`
	Commands       []schemaCommand `json:"commands,omitempty"`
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
	{envelope.ExitAuth, string(envelope.KindAuth), "missing/invalid/expired credentials (Withings status 100-102, 200, 401)", "run 'wcli auth login'; do not loop"},
	{envelope.ExitUsage, string(envelope.KindUsage), "bad flags, values or dates, caught client-side or reported by Withings as invalid params", "fix the invocation via 'wcli schema'"},
	{envelope.ExitConfig, string(envelope.KindConfig), "config or keyring problem", "run 'wcli doctor'"},
	{envelope.ExitAPI, string(envelope.KindAPI), "Withings failed or refused the request for another reason (not implemented, bad state, generic error)", "inspect .error.reason and .error.status"},
	{envelope.ExitNetwork, string(envelope.KindNetwork), "network failure or timeout reaching Withings (including status 522)", "retry with backoff"},
	{envelope.ExitRateLimit, string(envelope.KindRateLimit), "rate limited (Withings status 601; 120 requests/minute per app on the free plan)", "wait 60 seconds, then retry with backoff"},
	{envelope.ExitForbidden, string(envelope.KindForbidden), "not entitled: missing OAuth scope, API plan, or partner contract (Withings status 214, 277, 2553, 2555)", "do not retry; re-authorize with the needed scopes or tell the user"},
}

var envDocs = []schemaEnv{
	{cliauth.EnvToken, "access token used as-is instead of stored credentials (never refreshed; tokens last 3 hours)"},
	{cliauth.EnvClientID, "OAuth client id, for `auth login`, `auth begin`/`auth complete`, the MCP login tools and signed endpoints"},
	{cliauth.EnvClientSecret, "OAuth client secret, for `auth login`, `auth begin`/`auth complete`, the MCP login tools and signed endpoints"},
	{cliauth.EnvRedirectURI, "redirect URI for `auth begin`/`auth complete` and the MCP login tools (default " + cliauth.DefaultRedirectURI +
		"); must be the app's Callback URL exactly"},
	{cliauth.EnvConfigDir, "config directory holding stored credentials (same as --config)"},
	{cliauth.EnvKeyringBackend, "set to \"file\" to force the encrypted-file credential store instead of the OS keyring"},
	{cliauth.EnvAPIBase, "API base URL override (default " + cliauth.DefaultAPIBase + ") for every call including login, refresh and revoke; " +
		"must be https (http only for localhost); for tests and US-cloud partners"},
	{cliauth.EnvAuthorizeURL, "browser consent URL override (default " + cliauth.DefaultAuthorizeURL + "); same https rule"},
}

var localMutating = map[string]bool{"auth login": true, "auth complete": true, "auth logout": true, "auth refresh": true}

type schemaIndexEntry struct {
	Path           string `json:"path"`
	Short          string `json:"short"`
	Audience       string `json:"audience"`
	Mutating       bool   `json:"mutating"`
	Stdout         string `json:"stdout"`
	Deprecated     bool   `json:"deprecated,omitempty"`
	ReturnsSecrets bool   `json:"returns_secrets,omitempty"`
}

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
			"scope it: `wcli schema measure getmeas`.\n\n" +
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
						"no such command: "+strings.Join(args, " "), "run 'wcli schema' for the full manifest")
				}
				if summary {
					return printResult(map[string]any{"commands": schemaIndex([]schemaCommand{describeCommand(target)})})
				}
				return printResult(describeCommand(target))
			}
			if summary {
				return printResult(map[string]any{
					"tool": "wcli", "version": version,
					"commands":       schemaIndex(describeChildren(root)),
					"global_flags":   describeFlagSet(root.PersistentFlags()),
					"exit_code_docs": exitCodeDocs,
					"env":            envDocs,
					"note":           "run 'wcli schema <path>' for a command's flags, scopes and exit codes",
				})
			}
			return printResult(schemaRoot{
				Tool:         "wcli",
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

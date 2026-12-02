package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
	"github.com/withingscli/withings/internal/output"
)

// Annotation keys consumed by the schema generator.
const (
	annStdout     = "stdout_format"   // "json" | "json|ndjson(--all)" | ""
	annExitCodes  = "exit_codes"      // comma-separated ints
	annAudience   = "audience"        // "public" | "partner"
	annMutating   = "mutating"        // "true" when the command changes state
	annAuth       = "auth"            // "bearer" | "client_signature" | "none"
	annScopes     = "scopes"          // comma-separated OAuth scopes
	annScopeMode  = "scopes_mode"     // "all" | "any_of"
	annEndpoint   = "endpoint"        // "<service> <action>" of the registry endpoint behind the command
	annOneOf      = "one_of"          // JSON: alternative flag groups, one of which is required
	annTool       = "mcp_tool"        // the MCP tool that is this command's twin, when it has one
	annDeprecated = "deprecated"      // "true" when Withings has deprecated the endpoint
	annSecrets    = "returns_secrets" // "true" when stdout carries tokens, a client secret or an authorization code
)

// Every exit code a command that calls Withings can produce.
const apiExitCodes = "0,1,2,3,4,5,6,7,8"

// globalOpts are persistent flags shared by every command.
type globalOpts struct {
	pretty  bool
	timeout int    // seconds
	token   string // explicit access-token override (not recommended; prefer WITHINGS_TOKEN)
	config  string // config directory override; empty uses the platform default
}

var globals globalOpts

// stdout is where results go. Tests swap it.
var stdout io.Writer = os.Stdout

// stdoutWriter routes what cobra itself prints (--version) to the same stdout
// as every command result.
type stdoutWriter struct{}

func (stdoutWriter) Write(p []byte) (int, error) { return stdout.Write(p) }

func newRootCmd() *cobra.Command {
	cliauth.UserAgent = "withings-cli/" + version
	root := &cobra.Command{
		Use:   "withings",
		Short: "Agent-first CLI and MCP server for the Withings API",
		Long: "withings is a CLI for the Withings API designed to be driven by a language model:\n" +
			"JSON on stdout, typed error envelopes, a stable exit-code enum, and a schema\n" +
			"manifest (`withings schema`).\n\n" +
			"Decoded commands for everyday data: measures, weight, body, bp, devices, goals, whoami.\n" +
			"Every Withings service action is also available raw as `withings <service> <action>`.",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
		// --config is applied before any command runs by exporting it as
		// WITHINGS_CONFIG_DIR, so every cliauth.ConfigDir() caller (including the
		// MCP server and auth commands) honors it without extra plumbing.
		PersistentPreRunE: applyGlobalConfig,
		RunE:              runWelcome,
		Annotations:       map[string]string{annStdout: "json", annExitCodes: "0"},
	}
	root.PersistentFlags().BoolVar(&globals.pretty, "pretty", false,
		"pretty-print JSON output for humans")
	root.PersistentFlags().IntVar(&globals.timeout, "timeout", 30,
		"HTTP timeout in seconds")
	root.PersistentFlags().StringVar(&globals.token, "token", "",
		"explicit access token override (not recommended; prefer the "+cliauth.EnvToken+" env var)")
	root.PersistentFlags().StringVar(&globals.config, "config", "",
		"config directory holding stored credentials (default: platform config dir)")

	// --version, --help and `help` follow the stdout contract too: one JSON
	// document on stdout, the human text on stderr.
	root.SetOut(stdoutWriter{})
	root.SetVersionTemplate(versionJSON() + "\n")
	root.SetHelpFunc(helpAsJSON)
	root.SetHelpCommand(newHelpCmd())
	root.SetHelpCommandGroupID(groupTool)
	// `withings completion <shell>` prints a shell script, the one stdout that
	// is not JSON. It stays for humans who want tab completion but is hidden:
	// absent from help, from the help JSON and from the schema, so an agent
	// never meets it.
	root.CompletionOptions.HiddenDefaultCmd = true

	root.AddGroup(
		&cobra.Group{ID: groupCurated, Title: "Decoded data:"},
		&cobra.Group{ID: groupServices, Title: "Withings services (raw `<service> <action>`):"},
		&cobra.Group{ID: groupTool, Title: "Tool:"},
	)
	tool := []*cobra.Command{newAuthCmd(), newDoctorCmd(), newSchemaCmd(), newMCPCmd(), newVersionCmd()}
	for _, c := range tool {
		c.GroupID = groupTool
	}
	root.AddCommand(tool...)
	root.AddCommand(newCuratedCmds()...)
	root.AddCommand(newServiceCmds()...)
	return root
}

const (
	groupCurated  = "curated"
	groupServices = "services"
	groupTool     = "tool"
)

// applyGlobalConfig honors the --config global flag by exporting it as
// WITHINGS_CONFIG_DIR before the selected command runs, so credential
// resolution throughout the process (cliauth.ConfigDir) points at the chosen
// directory.
func applyGlobalConfig(cmd *cobra.Command, args []string) error {
	if globals.timeout < 0 {
		return envelope.New(envelope.KindUsage, "bad_timeout", "--timeout must not be negative",
			"pass a number of seconds, e.g. --timeout 30 (0 disables the timeout)")
	}
	// The endpoint overrides receive credentials; refuse unusable or
	// cleartext ones before any command can send anything.
	if err := cliauth.CheckEndpoints(); err != nil {
		return err
	}
	if globals.config != "" {
		if err := os.Setenv(cliauth.EnvConfigDir, globals.config); err != nil {
			return envelope.New(envelope.KindConfig, "config_dir_override", err.Error(),
				"pass a writable --config directory or set "+cliauth.EnvConfigDir)
		}
	}
	return nil
}

func versionInfo() map[string]any {
	return map[string]any{"version": version, "commit": commit, "date": date}
}

// versionJSON is what --version prints: the same document as `withings version`.
func versionJSON() string {
	b, err := json.Marshal(versionInfo())
	if err != nil {
		return "{}"
	}
	// The string becomes a text/template; keep it inert.
	return strings.NewReplacer("{{", "{ {", "}}", "} }").Replace(string(b))
}

// helpAsJSON serves --help and `withings help`: the usual help text goes to
// stderr for the human, and stdout gets one JSON document pointing an agent
// at the schema manifest, which is the machine-readable form of the same
// information.
func helpAsJSON(cmd *cobra.Command, _ []string) {
	text := cmd.Long
	if text == "" {
		text = cmd.Short
	}
	fmt.Fprintln(os.Stderr, output.Sanitize(strings.TrimSpace(text)+"\n\n"+cmd.UsageString()))

	schema := "withings schema"
	if path := strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()); path != "" {
		schema += path
	}
	doc := map[string]any{
		"command": cmd.CommandPath(),
		"short":   cmd.Short,
		"usage":   cmd.UseLine(),
		"help":    "the help text was printed to stderr; the machine-readable description of this command is the schema",
		"schema":  schema,
	}
	var subs []string
	for _, c := range cmd.Commands() {
		if c.IsAvailableCommand() {
			subs = append(subs, c.Name())
		}
	}
	if len(subs) > 0 {
		doc["subcommands"] = subs
	}
	_ = printResult(doc)
}

// newHelpCmd replaces cobra's help command, which prints prose to stdout and
// exits 0 even for a topic that does not exist.
func newHelpCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "help [command...]",
		Short:       "Help for a command (text on stderr; agents should read 'withings schema' instead)",
		Annotations: map[string]string{annStdout: "json", annExitCodes: "0,3"},
		RunE: func(cmd *cobra.Command, args []string) error {
			target := findCommand(cmd.Root(), args)
			if target == nil {
				return envelope.New(envelope.KindUsage, "unknown_command",
					"no such command: "+strings.Join(args, " "), "run 'withings schema --summary' to list every command")
			}
			target.HelpFunc()(target, nil)
			return nil
		},
	}
}

// newVersionCmd emits build metadata as JSON, the agent-readable counterpart to
// the --version flag's human string.
func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "version",
		Short:       "Print version, commit, and build date as JSON",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{annStdout: "json", annExitCodes: "0", annTool: "withings_version"},
		RunE: func(cmd *cobra.Command, args []string) error {
			return printResult(versionInfo())
		},
	}
}

// fprintStderrSummary prints the one-line human error summary to stderr.
func fprintStderrSummary(e *envelope.Error) {
	output.Progressf(os.Stderr, "error[%s/%s]: %s", e.Kind, e.Reason, e.Message)
	if e.Hint != "" {
		output.Progressf(os.Stderr, "hint: %s", e.Hint)
	}
}

// printResult writes a single JSON document to stdout, honoring --pretty.
func printResult(v any) error {
	if globals.pretty {
		return output.PrettyJSON(stdout, v)
	}
	return output.JSON(stdout, v)
}

// runWelcome handles bare `withings`: a machine-readable orientation object on
// stdout and a short human guide on stderr. This is the onboarding front door.
func runWelcome(cmd *cobra.Command, args []string) error {
	authed, method := storedAuthSummary()
	welcome := map[string]any{
		"tool":          "withings",
		"version":       version,
		"authenticated": authed,
		"next_steps":    welcomeNextSteps(authed),
	}
	if method != "" {
		welcome["auth_method"] = method
	}
	if err := printResult(welcome); err != nil {
		return err
	}
	if !authed {
		output.Progressf(os.Stderr, "Welcome to withings. Connect your Withings account:")
		output.Progressf(os.Stderr, "  withings auth login          # OAuth2 browser flow with your own developer app")
		output.Progressf(os.Stderr, "  withings auth login --demo   # the same flow as Withings' demo user (dummy data)")
		output.Progressf(os.Stderr, "Then: withings weight --latest --pretty")
		output.Progressf(os.Stderr, "Agents: load `withings schema` once and drive every command from it.")
	}
	return nil
}

func welcomeNextSteps(authed bool) []string {
	if authed {
		return []string{
			"withings weight --latest",
			"withings body --start 2026-11-01",
			"withings doctor",
			"withings schema",
		}
	}
	return []string{
		"withings auth login",
		"withings auth login --demo",
		"withings doctor",
		"withings schema",
	}
}

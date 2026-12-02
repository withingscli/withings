package main

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/withingscli/withings/internal/envelope"
	"github.com/withingscli/withings/internal/mcpserver"
	"github.com/withingscli/withings/internal/output"
)

// newMCPCmd builds the `withings mcp` command group. Its serve subcommand
// turns the CLI into an MCP server so an agent runtime can call the Withings
// API as tools over stdio.
func newMCPCmd() *cobra.Command {
	mcpCmd := &cobra.Command{
		Use:         "mcp",
		Short:       "Model Context Protocol server exposing the Withings API as tools",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{annStdout: "json", annExitCodes: "0,3"},
		RunE: func(cmd *cobra.Command, args []string) error {
			return printResult(map[string]any{"commands": []string{"withings mcp serve"}})
		},
	}
	mcpCmd.AddCommand(newMCPServeCmd())
	return mcpCmd
}

func newMCPServeCmd() *cobra.Command {
	var opts mcpserver.Options
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Serve the Withings API as MCP tools over stdio",
		Long: "Runs an MCP server on stdio using the official Go SDK. Tools are generated from\n" +
			"the same registry as the CLI: the decoded commands (withings_measures,\n" +
			"withings_weight, withings_body, withings_bp, withings_devices, withings_goals,\n" +
			"withings_whoami), one tool per endpoint (withings_<service>_<action>), plus\n" +
			"withings_auth_status and withings_version.\n\n" +
			"By default only public, read-only tools are exposed, so a session stays small\n" +
			"and safe. --allow-write adds the mutating tools and --partner adds the\n" +
			"partner-only endpoints; every endpoint tool takes dry_run. Endpoints whose\n" +
			"response contains tokens, a client secret or an authorization code (oauth2\n" +
			"requesttoken, getdemoaccess, createclient, recoverauthorizationcode; user\n" +
			"activate; dropshipment createuserorder) are never tools, whatever the flags:\n" +
			"a tool result goes into the model's context. Tool results carry Withings' body\n" +
			"as JSON; failures carry the same error envelope the CLI emits, with isError\n" +
			"set. stdout is owned by the MCP protocol; human progress goes to stderr.",
		Args: cobra.NoArgs,
		// stdout is owned by the MCP transport, so it has no JSON/NDJSON shape.
		Annotations: map[string]string{annStdout: "", annExitCodes: "0,1"},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runMCPServe(cmd, opts)
		},
	}
	cmd.Flags().BoolVar(&opts.AllowWrite, "allow-write", false,
		"also expose mutating tools (notify subscribe/update/revoke, oauth2 revoke, ...)")
	cmd.Flags().BoolVar(&opts.Partner, "partner", false,
		"also expose partner-only endpoints (they need a Withings partner/enterprise plan)")
	return cmd
}

func runMCPServe(cmd *cobra.Command, opts mcpserver.Options) error {
	output.Progressf(os.Stderr, "withings MCP server on stdio (allow-write=%t, partner=%t)", opts.AllowWrite, opts.Partner)
	stdoutOwned.Store(true)
	server := mcpserver.New(mcpserver.BuildInfo{Version: version, Commit: commit, Date: date}, opts, apiClient)
	err := server.Run(cmd.Context(), &mcp.StdioTransport{})
	if err == nil || isCleanShutdown(err) {
		// The host closing stdin (EOF) or cancelling the context is the normal
		// end of an MCP session: exit 0 without printing anything, since stdout
		// belongs to the transport.
		return nil
	}
	// stdout belongs to the MCP transport for the whole session; surfacing the
	// envelope as an stderrOnlyError keeps the failure off the protocol channel
	// (where a client could mis-parse it as a JSON-RPC message) while still
	// exiting non-zero. The error goes to stderr instead.
	return &stderrOnlyError{env: envelope.New(envelope.KindInternal, "mcp_serve", err.Error(),
		"restart 'withings mcp serve'; run 'withings doctor' if it persists")}
}

// isCleanShutdown reports whether err is the ordinary end of an MCP session.
// The SDK signals a closed stdio stream with an unexported "server is closing"
// error that carries the underlying EOF only in its message, so match on that
// text in addition to the context/EOF sentinels.
func isCleanShutdown(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.EOF) {
		return true
	}
	return strings.Contains(err.Error(), "server is closing")
}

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
	"github.com/withingscli/withings/internal/withingsapi"
)

func newMCPCmd() *cobra.Command {
	mcpCmd := &cobra.Command{
		Use:         "mcp",
		Short:       "Model Context Protocol server exposing the Withings API as tools",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{annStdout: "json", annExitCodes: "0,3"},
		RunE: func(cmd *cobra.Command, args []string) error {
			return printResult(map[string]any{"commands": []string{"wcli mcp serve"}})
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
			"the same registry as the CLI: the decoded commands\n(" + decodedToolNames() + "),\n" +
			"one tool per endpoint (withings_<service>_<action>), plus\n" +
			"withings_auth_status, withings_auth_begin and withings_auth_complete (log in\n" +
			"from the chat on a host with no browser; the app's client ID and secret come\n" +
			"from WITHINGS_CLIENT_ID/WITHINGS_CLIENT_SECRET, never from tool arguments)\n" +
			"and withings_version.\n\n" +
			"By default only public, read-only tools are exposed, so a session stays small\n" +
			"and safe. --allow-write adds the mutating tools and --partner adds the\n" +
			"partner-only endpoints; every endpoint tool takes dry_run. Endpoints whose\n" +
			"response contains tokens, a client secret or an authorization code (oauth2\n" +
			"requesttoken, getdemoaccess, createclient, recoverauthorizationcode; user\n" +
			"activate; dropshipment createuserorder) are never tools, whatever the flags:\n" +
			"a tool result goes into the model's context. Tool results carry Withings' body\n" +
			"as JSON; failures carry the same error envelope the CLI emits, with isError\n" +
			"set. stdout is owned by the MCP protocol; human progress goes to stderr.",
		Args:        cobra.NoArgs,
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
	output.Progressf(os.Stderr, "wcli MCP server on stdio (allow-write=%t, partner=%t)", opts.AllowWrite, opts.Partner)
	stdoutOwned.Store(true)
	server := mcpserver.New(mcpserver.BuildInfo{Version: version, Commit: commit, Date: date}, opts, apiClient)
	err := server.Run(cmd.Context(), &mcp.StdioTransport{})
	if err == nil || isCleanShutdown(err) {
		return nil
	}
	return &stderrOnlyError{env: envelope.New(envelope.KindInternal, "mcp_serve", err.Error(),
		"restart 'wcli mcp serve'; run 'wcli doctor' if it persists")}
}

func isCleanShutdown(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.EOF) {
		return true
	}
	return strings.Contains(err.Error(), "server is closing")
}

func decodedToolNames() string {
	names := make([]string, 0, len(withingsapi.CuratedCommands))
	for i := range withingsapi.CuratedCommands {
		names = append(names, withingsapi.CuratedCommands[i].ToolName())
	}
	return strings.Join(names, ",\n")
}

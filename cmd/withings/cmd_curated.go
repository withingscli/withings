package main

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/withingscli/withings/internal/withingsapi"
)

// newCuratedCmds builds the decoded high-level commands (measures, weight,
// body, bp, devices, goals, whoami) from withingsapi.CuratedCommands, the same
// definitions the MCP server registers as tools.
func newCuratedCmds() []*cobra.Command {
	cmds := make([]*cobra.Command, 0, len(withingsapi.CuratedCommands))
	for i := range withingsapi.CuratedCommands {
		cmds = append(cmds, newCuratedCmd(&withingsapi.CuratedCommands[i]))
	}
	return cmds
}

func newCuratedCmd(cu *withingsapi.Curated) *cobra.Command {
	var all bool
	ann := map[string]string{
		annStdout:    "json",
		annExitCodes: apiExitCodes,
		annAudience:  withingsapi.AudiencePublic,
		annTool:      cu.ToolName(),
	}
	if cu.Endpoint != "" {
		ann[annEndpoint] = cu.Endpoint
		ann[annAuth] = withingsapi.AuthBearer
	} else {
		ann[annExitCodes] = "0,1,2,4"
	}
	if len(cu.Scopes) > 0 {
		ann[annScopes] = strings.Join(cu.Scopes, ",")
		ann[annScopeMode] = "all"
		if len(cu.Scopes) > 1 {
			ann[annScopeMode] = "any_of"
		}
	}
	if cu.Streamable {
		ann[annStdout] = "json|ndjson(--all)"
	}
	cmd := &cobra.Command{
		Use:         cu.Name,
		Short:       cu.Short,
		Long:        cu.Short + "\n\n" + cu.Long,
		GroupID:     groupCurated,
		Args:        cobra.NoArgs,
		Annotations: ann,
		RunE: func(cmd *cobra.Command, args []string) error {
			in := collectParams(cmd, cu.Params)
			client := apiClient()
			if all {
				return streamAll(cu.Name, func(emit func(any) error) (int, error) {
					return cu.Stream(cmd.Context(), client, in, cliOpts(), emit)
				})
			}
			doc, err := cu.Run(cmd.Context(), client, in, cliOpts())
			if err != nil {
				return err
			}
			return printResult(doc)
		},
	}
	addParamFlags(cmd, cu.Params)
	if cu.Streamable {
		cmd.Flags().BoolVar(&all, "all", false,
			"follow every page and stream each decoded record to stdout as NDJSON (one per line), "+
				"terminated by a {\"type\":\"summary\"} line")
	}
	return cmd
}

// Package mcpserver exposes the Withings API as MCP tools over stdio.
//
// It is the third surface generated from the withingsapi registry (alongside
// the cobra commands and the `withings schema` manifest), so the tool list
// cannot drift from the CLI: one tool per registry endpoint, one per curated
// command, plus withings_auth_status and withings_version. Input schemas come
// from the registry's parameters, and inputs go through the same
// Endpoint.BuildParams as CLI flags. A tool returns Withings' `body` as one
// JSON text block; any failure returns the standard error envelope with
// CallToolResult.IsError set, so an agent branches on .error.kind/.hint
// exactly as it would from the CLI.
package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
	"github.com/withingscli/withings/internal/withingsapi"
)

// BuildInfo identifies the build serving an MCP session, surfaced by the
// withings_version tool.
type BuildInfo struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

// Options selects which tools a session exposes. The zero value is the safe
// default: public, read-only tools only.
type Options struct {
	AllowWrite bool // also expose mutating tools
	Partner    bool // also expose partner-only endpoints
}

// Exposed reports whether an endpoint's tool is part of a session. An
// endpoint whose response carries credentials (Endpoint.ReturnsSecrets) never
// is, under any options: a tool result is handed to the model, and tokens
// must not reach a model's context.
func (o Options) Exposed(ep *withingsapi.Endpoint) bool {
	return !ep.Secret() && (o.AllowWrite || !ep.Mutating) && (o.Partner || !ep.Partner())
}

const dryRunArg = "dry_run"

// New builds the MCP server. newClient is called on every tool invocation so
// credentials are resolved fresh and a credential problem surfaces as that
// tool's error rather than at startup.
func New(build BuildInfo, opts Options, newClient func() *withingsapi.Client) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "withings", Version: build.Version}, nil)

	for i := range withingsapi.CuratedCommands {
		cu := &withingsapi.CuratedCommands[i]
		addTool(server, cu.ToolName(), cu.Short+"\n"+cu.Long, inputSchema(cu.Params, false), true,
			func(ctx context.Context, in map[string]string) *mcp.CallToolResult {
				doc, err := cu.Run(ctx, newClient(), in, withingsapi.BuildOpts{})
				if err != nil {
					return errorResult(err)
				}
				return jsonResult(doc)
			})
	}

	for i := range withingsapi.Endpoints {
		ep := &withingsapi.Endpoints[i]
		if !opts.Exposed(ep) {
			continue
		}
		addTool(server, ep.ToolName(), ep.Doc(), inputSchema(ep.UserParams(), true), !ep.Mutating,
			func(ctx context.Context, in map[string]string) *mcp.CallToolResult {
				dryRun := in[dryRunArg] == "true"
				delete(in, dryRunArg)
				params, err := ep.BuildParams(in, withingsapi.BuildOpts{
					WideWindowHint: "and call the tool once per window",
				})
				if err != nil {
					return errorResult(err)
				}
				client := newClient()
				if dryRun {
					return jsonResult(client.Preview(ep, params))
				}
				body, err := client.Call(ctx, ep, params)
				if err != nil {
					return errorResult(err)
				}
				return textResult(string(body))
			})
	}

	addTool(server, "withings_auth_status",
		"Report whether Withings credentials are stored and how (method, backend, user id, granted scopes, token expiry, demo flag). "+
			"No secrets are returned and nothing is fetched. Call this first to diagnose auth before invoking data tools.",
		inputSchema(nil, false), true,
		func(context.Context, map[string]string) *mcp.CallToolResult {
			return jsonResult(cliauth.CurrentStatus())
		})

	addTool(server, "withings_version",
		"Report the withings build serving this MCP session (version, commit, build date) and which tool classes it exposes.",
		inputSchema(nil, false), true,
		func(context.Context, map[string]string) *mcp.CallToolResult {
			return jsonResult(struct {
				BuildInfo
				AllowWrite bool `json:"allow_write"`
				Partner    bool `json:"partner"`
			}{build, opts.AllowWrite, opts.Partner})
		})

	return server
}

// addTool registers a tool whose handler receives its arguments as raw
// strings (see withingsapi.ArgString) and returns a CallToolResult directly.
// Tool-level failures ride inside the result (IsError), never as an MCP
// protocol error, so the model always sees them and can self-correct.
func addTool(s *mcp.Server, name, desc string, schema map[string]any, readOnly bool,
	run func(ctx context.Context, in map[string]string) *mcp.CallToolResult) {
	destructive := !readOnly
	tool := &mcp.Tool{
		Name:        name,
		Description: desc,
		InputSchema: schema,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: readOnly, DestructiveHint: &destructive},
	}
	s.AddTool(tool, func(ctx context.Context, req *mcp.CallToolRequest) (res *mcp.CallToolResult, err error) {
		// A panic in one tool call must not take the whole session down; it
		// becomes that call's internal-error envelope.
		defer func() {
			if r := recover(); r != nil {
				res, err = errorResult(envelope.New(envelope.KindInternal, "panic",
					fmt.Sprintf("internal error in %s: %v", name, r), "this is a bug in withings; report it")), nil
			}
		}()
		in := map[string]string{}
		props, _ := schema["properties"].(map[string]any)
		if raw := bytes.TrimSpace(req.Params.Arguments); len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
			var args map[string]any
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.UseNumber() // ids can exceed 2^53
			if err := dec.Decode(&args); err != nil {
				return errorResult(envelope.New(envelope.KindUsage, "bad_arguments",
					"tool arguments must be a JSON object: "+err.Error(), "send an object keyed by parameter name")), nil
			}
			// additionalProperties is false: hold every tool to its declared
			// arguments rather than silently ignoring (or acting on) extras.
			for _, k := range slices.Sorted(maps.Keys(args)) {
				if _, declared := props[k]; !declared {
					valid := strings.Join(slices.Sorted(maps.Keys(props)), ", ")
					hint := "valid arguments: " + valid
					if valid == "" {
						hint = "this tool takes no arguments"
					}
					return errorResult(envelope.New(envelope.KindUsage, "unknown_param",
						"unknown argument "+k+" for "+name, hint)), nil
				}
			}
			for k, v := range args {
				if v != nil {
					in[k] = withingsapi.ArgString(v)
				}
			}
		}
		return run(ctx, in), nil
	})
}

// inputSchema renders parameters as a JSON Schema object. Every date
// parameter is a string accepting YYYY-MM-DD, RFC 3339 or unix seconds;
// list and JSON parameters are strings, as on the CLI. dryRun adds the
// dry_run argument, which every endpoint tool takes (read-only ones too: it
// shows the request a call would send).
func inputSchema(params []withingsapi.Param, dryRun bool) map[string]any {
	props := map[string]any{}
	required := []string{}
	for _, p := range params {
		prop := map[string]any{}
		desc := p.Doc()
		kind := p.Kind()
		switch kind {
		case withingsapi.KindInt:
			prop["type"] = "integer"
		case withingsapi.KindBool:
			prop["type"] = "boolean"
		default:
			prop["type"] = "string"
		}
		if len(p.Enum) > 0 {
			switch {
			case kind == withingsapi.KindCSV || kind == withingsapi.KindJSON:
				desc += " Comma-separated; valid values: " + strings.Join(p.EnumStrings(), ", ") + "."
			case p.EnumOpen:
				desc += " Documented values: " + enumDoc(p) + "."
			default:
				values := make([]any, len(p.Enum))
				for i, e := range p.Enum {
					values[i] = e.Value
				}
				prop["enum"] = values
				if doc := enumDoc(p); strings.Contains(doc, "=") {
					desc += " Values: " + doc + "."
				}
			}
		}
		if p.Default != nil {
			prop["default"] = p.Default
		}
		prop["description"] = strings.TrimSpace(desc)
		props[p.Name] = prop
		if p.Required && len(p.Enum) != 1 {
			required = append(required, p.Name)
		}
	}
	if dryRun {
		props[dryRunArg] = map[string]any{
			"type":        "boolean",
			"description": "Return the exact request (URL, action, parameters; secrets redacted) without sending anything.",
		}
	}
	return map[string]any{
		"type":                 "object",
		"properties":           props,
		"required":             required,
		"additionalProperties": false,
	}
}

// enumDoc renders "value = meaning" pairs for documented enum values.
func enumDoc(p withingsapi.Param) string {
	parts := make([]string, len(p.Enum))
	for i, e := range p.Enum {
		parts[i] = e.String()
		if e.Description != "" {
			parts[i] += " = " + e.Description
		}
	}
	return strings.Join(parts, "; ")
}

func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

func jsonResult(v any) *mcp.CallToolResult {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return errorResult(err)
	}
	return textResult(strings.TrimRight(buf.String(), "\n"))
}

// errorResult renders any error as the standard {"error":{...}} envelope and
// marks the result as an error.
func errorResult(err error) *mcp.CallToolResult {
	var buf bytes.Buffer
	envelope.From(err).Write(&buf)
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: strings.TrimRight(buf.String(), "\n")}},
		IsError: true,
	}
}

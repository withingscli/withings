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

type BuildInfo struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

type Options struct {
	AllowWrite bool
	Partner    bool
}

func (o Options) Exposed(ep *withingsapi.Endpoint) bool {
	return !ep.Secret() && (o.AllowWrite || !ep.Mutating) && (o.Partner || !ep.Partner())
}

const dryRunArg = "dry_run"

const wideWindowHint = "and call the tool once per window"

func New(build BuildInfo, opts Options, newClient func() *withingsapi.Client) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "withings", Version: build.Version}, nil)

	for i := range withingsapi.CuratedCommands {
		cu := &withingsapi.CuratedCommands[i]
		addTool(server, cu.ToolName(), cu.Short+"\n"+cu.Long, inputSchema(cu.Params, false), true,
			func(ctx context.Context, in map[string]string) *mcp.CallToolResult {
				doc, err := cu.Run(ctx, newClient(), in, withingsapi.BuildOpts{WideWindowHint: wideWindowHint})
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
				params, err := ep.BuildParams(in, withingsapi.BuildOpts{WideWindowHint: wideWindowHint})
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
		"Report the wcli build serving this MCP session (version, commit, build date) and which tool classes it exposes.",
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
		defer func() {
			if r := recover(); r != nil {
				res, err = errorResult(envelope.New(envelope.KindInternal, "panic",
					fmt.Sprintf("internal error in %s: %v", name, r), "this is a bug in wcli; report it")), nil
			}
		}()
		in := map[string]string{}
		props, _ := schema["properties"].(map[string]any)
		if raw := bytes.TrimSpace(req.Params.Arguments); len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
			var args map[string]any
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.UseNumber()
			if err := dec.Decode(&args); err != nil {
				return errorResult(envelope.New(envelope.KindUsage, "bad_arguments",
					"tool arguments must be a JSON object: "+err.Error(), "send an object keyed by parameter name")), nil
			}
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

func errorResult(err error) *mcp.CallToolResult {
	var buf bytes.Buffer
	envelope.From(err).Write(&buf)
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: strings.TrimRight(buf.String(), "\n")}},
		IsError: true,
	}
}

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

	"github.com/withingscli/withings/internal/authflow"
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
		addTool(server, cu.ToolName(), cu.Short+"\n"+cu.Long, inputSchema(cu.Params, false), readOnly,
			func(ctx context.Context, in map[string]string) *mcp.CallToolResult {
				doc, err := cu.Run(ctx, newClient(), in, withingsapi.BuildOpts{WideWindowHint: wideWindowHint})
				if err != nil {
					return dataErrorResult(ctx, err)
				}
				return jsonResult(doc)
			})
	}

	for i := range withingsapi.Endpoints {
		ep := &withingsapi.Endpoints[i]
		if !opts.Exposed(ep) {
			continue
		}
		addTool(server, ep.ToolName(), ep.Doc(), inputSchema(ep.UserParams(), true), endpointAnnotations(ep),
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
					return dataErrorResult(ctx, err)
				}
				return textResult(string(body))
			})
	}

	addTool(server, "withings_auth_status",
		"Report whether Withings credentials are stored and how (method, backend, user id, granted scopes, token expiry, demo flag), "+
			"and where withings_auth_begin would take the Withings app credentials from (app_credentials: env, stored or null). "+
			"No secrets are returned and nothing is fetched. Call this first to diagnose auth before invoking data tools.",
		inputSchema(nil, false), readOnly,
		func(context.Context, map[string]string) *mcp.CallToolResult {
			return jsonResult(authStatus())
		})

	addTool(server, "withings_auth_begin",
		"Start logging in to Withings from this chat, for a server with no browser of its own (e.g. hosted on a NAS or in a container). "+
			"Returns authorize_url, redirect_uri, expires_at and instructions: have the user open authorize_url on any device and approve; "+
			"the browser then lands on a page that fails to load (expected). The user copies that page's full address and it must be "+
			"passed to withings_auth_complete within 30 seconds, because Withings authorization codes expire 30 seconds after the redirect. "+
			"Takes optional scopes and demo only; the Withings app's client ID and secret come from the server's "+
			cliauth.EnvClientID+"/"+cliauth.EnvClientSecret+" settings, never from tool arguments.",
		inputSchema(authBeginParams, false), localState,
		func(ctx context.Context, in map[string]string) *mcp.CallToolResult {
			res, err := authflow.Begin(ctx, authflow.MCP, authflow.ParseScopes(in["scopes"]), in["demo"] == "true")
			if err != nil {
				return errorResult(err)
			}
			return jsonResult(res)
		})

	addTool(server, "withings_auth_complete",
		"Finish the login started by withings_auth_begin: pass the full address the user's browser landed on as redirect_url, "+
			"within 30 seconds of approving. Checks it, exchanges the one-time code, and stores the credentials on the server. "+
			"Returns stored, backend, method, userid, scopes, expires_at, refreshable and demo; no secrets.",
		inputSchema(authCompleteParams, false), localState,
		func(ctx context.Context, in map[string]string) *mcp.CallToolResult {
			res, err := authflow.Complete(ctx, authflow.MCP, in["redirect_url"])
			if err != nil {
				return errorResult(err)
			}
			return jsonResult(res)
		})

	addTool(server, "withings_version",
		"Report the wcli build serving this MCP session (version, commit, build date) and which tool classes it exposes.",
		inputSchema(nil, false), readOnly,
		func(context.Context, map[string]string) *mcp.CallToolResult {
			return jsonResult(struct {
				BuildInfo
				AllowWrite bool `json:"allow_write"`
				Partner    bool `json:"partner"`
			}{build, opts.AllowWrite, opts.Partner})
		})

	return server
}

type toolEffect struct {
	readOnly    bool
	destructive bool
}

var (
	readOnly   = toolEffect{readOnly: true}
	localState = toolEffect{}
	mutating   = toolEffect{destructive: true}
)

func endpointAnnotations(ep *withingsapi.Endpoint) toolEffect {
	if ep.Mutating {
		return mutating
	}
	return readOnly
}

var authBeginParams = []withingsapi.Param{
	{Name: "scopes", Type: "string", Description: "Scopes to request, comma or space separated (user.info, user.metrics, user.activity, user.sleepevents); omit for " +
		strings.Join(cliauth.DefaultScopes, ",")},
	{Name: "demo", Type: "boolean", Description: "Log in as the Withings demo user instead of a real account"},
}

var authCompleteParams = []withingsapi.Param{
	{Name: "redirect_url", Type: "string", Required: true, Description: "The full address the user's browser landed on after approving, " +
		"e.g. " + cliauth.DefaultRedirectURI + "?code=...&state=... (copied from the address bar; the page itself fails to load)"},
}

func addTool(s *mcp.Server, name, desc string, schema map[string]any, effect toolEffect,
	run func(ctx context.Context, in map[string]string) *mcp.CallToolResult) {
	destructive := effect.destructive
	tool := &mcp.Tool{
		Name:        name,
		Description: desc,
		InputSchema: schema,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: effect.readOnly, DestructiveHint: &destructive},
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

type authStatusResult struct {
	cliauth.Status
	AppCredentials *string `json:"app_credentials"`
	Hint           string  `json:"hint,omitempty"`
}

func authStatus() authStatusResult {
	out := authStatusResult{Status: cliauth.CurrentStatus()}
	if app, err := cliauth.ResolveAppCredentials(cliauth.Open(cliauth.ConfigDir())); err == nil {
		out.AppCredentials = &app.Source
	}
	switch {
	case out.Authenticated:
	case out.AppCredentials == nil:
		out.Hint = "set " + cliauth.EnvClientID + " and " + cliauth.EnvClientSecret + " in the MCP host's settings for this server " +
			"(from an app at https://developer.withings.com whose Callback URL is " + cliauth.DefaultRedirectURI +
			", or " + cliauth.EnvRedirectURI + "), then call withings_auth_begin; or run 'wcli auth login' in a terminal"
	default:
		out.Hint = "call withings_auth_begin to log in from this chat"
	}
	return out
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

var loginFixes = map[string]bool{"no_credentials": true, "refresh_token_rejected": true, "token_expired": true}

func dataErrorResult(ctx context.Context, err error) *mcp.CallToolResult {
	env := envelope.From(err)
	if !loginFixes[env.Reason] {
		return errorResult(env)
	}
	login, berr := authflow.BeginOrResume(ctx, authflow.MCP)
	if berr != nil {
		return errorResult(env)
	}
	return loginRequired(env, login)
}

func loginRequired(env *envelope.Error, login authflow.BeginResult) *mcp.CallToolResult {
	offered := *env
	offered.Hint = "the user is not logged in to Withings: show them login.authorize_url and follow login.instructions " +
		"(they open it, approve, and paste back the address their browser lands on within 30 seconds; then call " +
		"withings_auth_complete with it as redirect_url), then retry this tool"
	result := jsonResult(struct {
		Error *envelope.Error      `json:"error"`
		Login authflow.BeginResult `json:"login"`
	}{&offered, login})
	result.IsError = true
	return result
}

func errorResult(err error) *mcp.CallToolResult {
	var buf bytes.Buffer
	envelope.From(err).Write(&buf)
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: strings.TrimRight(buf.String(), "\n")}},
		IsError: true,
	}
}

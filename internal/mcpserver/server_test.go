package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
	"github.com/withingscli/withings/internal/withingsapi"
)

func session(t *testing.T, opts Options) *mcp.ClientSession {
	t.Helper()
	t.Setenv(cliauth.EnvConfigDir, t.TempDir())
	t.Setenv(cliauth.EnvKeyringBackend, "file")
	newClient := func() *withingsapi.Client {
		c := withingsapi.New("test", 5*time.Second)
		c.Backoff = time.Millisecond
		c.Token = func(ctx context.Context) (string, error) {
			tok, err := cliauth.AccessToken(ctx)
			return tok.AccessToken, err
		}
		c.ClientCreds = func(context.Context) (string, string, error) { return cliauth.ClientCredentials() }
		c.ClientID = func(context.Context) (string, error) { return cliauth.ClientID() }
		return c
	}
	server := New(BuildInfo{Version: "1.2.3", Commit: "abc", Date: "today"}, opts, newClient)
	st, ct := mcp.NewInMemoryTransports()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = server.Run(ctx, st) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func listTools(t *testing.T, cs *mcp.ClientSession) map[string]*mcp.Tool {
	t.Helper()
	out := map[string]*mcp.Tool{}
	for tool, err := range cs.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		out[tool.Name] = tool
	}
	return out
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (text string, isError bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(%s): protocol error %v (tool failures must ride in the result)", name, err)
	}
	if len(res.Content) != 1 {
		t.Fatalf("%s: %d content blocks, want 1", name, len(res.Content))
	}
	return res.Content[0].(*mcp.TextContent).Text, res.IsError
}

func envelopeOf(t *testing.T, text string) *envelope.Error {
	t.Helper()
	var w struct {
		Error *envelope.Error `json:"error"`
	}
	if err := json.Unmarshal([]byte(text), &w); err != nil || w.Error == nil {
		t.Fatalf("not an error envelope: %s", text)
	}
	return w.Error
}

var fixedTools = []string{
	"withings_measures", "withings_weight", "withings_body", "withings_bp", "withings_weighins", "withings_devices",
	"withings_goals", "withings_whoami", "withings_auth_status", "withings_auth_begin", "withings_auth_complete", "withings_version",
	"withings_activity", "withings_intraday", "withings_workouts", "withings_nights", "withings_sleep_stages",
	"withings_ecg", "withings_ecg_signal", "withings_stethoscope", "withings_stethoscope_signal",
}

func TestToolListPerFlagCombination(t *testing.T) {
	cases := []struct {
		opts Options
		want int
	}{
		{Options{}, 37},
		{Options{AllowWrite: true}, 41},
		{Options{Partner: true}, 52},
		{Options{AllowWrite: true, Partner: true}, 78},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("write=%t,partner=%t", tc.opts.AllowWrite, tc.opts.Partner), func(t *testing.T) {
			tools := listTools(t, session(t, tc.opts))
			if len(tools) != tc.want {
				t.Errorf("%d tools, want %d", len(tools), tc.want)
			}
			for _, name := range fixedTools {
				if tools[name] == nil {
					t.Errorf("fixed tool %s is missing", name)
				}
			}
			for i := range withingsapi.Endpoints {
				ep := &withingsapi.Endpoints[i]
				tool := tools[ep.ToolName()]
				want := !ep.Secret() && (tc.opts.AllowWrite || !ep.Mutating) && (tc.opts.Partner || !ep.Partner())
				if (tool != nil) != want {
					t.Errorf("%s (mutating=%t, audience=%s): exposed=%t, want %t", ep.ToolName(), ep.Mutating, ep.Audience, tool != nil, want)
					continue
				}
				if tool == nil {
					continue
				}
				if tool.Annotations == nil || tool.Annotations.ReadOnlyHint == ep.Mutating {
					t.Errorf("%s: readOnlyHint must be %t", ep.ToolName(), !ep.Mutating)
				}
				props := tool.InputSchema.(map[string]any)["properties"].(map[string]any)
				if _, has := props[dryRunArg]; !has {
					t.Errorf("%s: every endpoint tool declares dry_run", ep.ToolName())
				}
				for _, p := range ep.UserParams() {
					if props[p.Name] == nil {
						t.Errorf("%s: parameter %s is missing from the input schema", ep.ToolName(), p.Name)
					}
				}
				for _, secret := range []string{"client_secret", "signature", "nonce"} {
					if props[secret] != nil {
						t.Errorf("%s: credential parameter %s is exposed", ep.ToolName(), secret)
					}
				}
			}
		})
	}
}

func TestDefaultSessionIsReadOnlyAndPublic(t *testing.T) {
	tools := listTools(t, session(t, Options{}))
	for name, tool := range tools {
		if name == "withings_auth_begin" || name == "withings_auth_complete" {
			continue
		}
		if !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s is not read-only but is in the default session", name)
		}
	}
	for _, name := range []string{"withings_notify_subscribe", "withings_oauth2_revoke", "withings_user_get", "withings_nudge_list"} {
		if tools[name] != nil {
			t.Errorf("%s must not be in the default session", name)
		}
	}
	for _, name := range []string{"withings_measure_getmeas", "withings_sleep_getsummary", "withings_user_getdevice", "withings_notify_list"} {
		if tools[name] == nil {
			t.Errorf("%s must be in the default session", name)
		}
	}
}

func TestInputSchemaComesFromTheRegistry(t *testing.T) {
	tools := listTools(t, session(t, Options{AllowWrite: true}))
	schema := func(tool string) (props map[string]any, required []any) {
		s := tools[tool].InputSchema.(map[string]any)
		if s["type"] != "object" || s["additionalProperties"] != false {
			t.Errorf("%s: schema = %v", tool, s)
		}
		req, _ := s["required"].([]any)
		return s["properties"].(map[string]any), req
	}
	prop := func(props map[string]any, name string) map[string]any { return props[name].(map[string]any) }

	props, required := schema("withings_measure_getmeas")
	if got := prop(props, "category")["enum"]; fmt.Sprint(got) != "[1 2]" || prop(props, "category")["type"] != "integer" {
		t.Errorf("category = %v", prop(props, "category"))
	}
	if prop(props, "meastype")["enum"] != nil || !strings.Contains(prop(props, "meastype")["description"].(string), "1 = Weight (kg)") {
		t.Errorf("meastype is an open enum: documented in the description, not enforced: %v", prop(props, "meastype"))
	}
	if d := prop(props, "startdate"); d["type"] != "string" || !strings.Contains(d["description"].(string), "YYYY-MM-DD, RFC 3339 or unix seconds") {
		t.Errorf("startdate = %v", d)
	}
	if len(required) != 0 {
		t.Errorf("getmeas required = %v, want none", required)
	}

	props, required = schema("withings_notify_subscribe")
	if !slices.Contains(required, any("callbackurl")) || !slices.Contains(required, any("appli")) {
		t.Errorf("notify subscribe required = %v", required)
	}
	if prop(props, "dry_run")["type"] != "boolean" {
		t.Errorf("dry_run = %v", props["dry_run"])
	}

	props, _ = schema("withings_sleep_getsummary")
	if d := prop(props, "data_fields")["description"].(string); !strings.Contains(d, "every documented field is requested") || !strings.Contains(d, "sleep_score") {
		t.Errorf("data_fields description = %q", d)
	}

	props, _ = schema("withings_measures")
	if fmt.Sprint(prop(props, "category")["enum"]) != "[real goals]" || prop(props, "latest")["type"] != "boolean" || props["types"] == nil {
		t.Errorf("withings_measures properties = %v", props)
	}
	if props, _ = schema("withings_weight"); props["types"] != nil {
		t.Error("withings_weight must not take types")
	}
}

func TestErrorsAreEnvelopesWithIsError(t *testing.T) {
	t.Setenv(cliauth.EnvToken, "")
	t.Setenv(cliauth.EnvClientID, "")
	t.Setenv(cliauth.EnvClientSecret, "")
	cs := session(t, Options{AllowWrite: true, Partner: true})

	cases := []struct {
		tool   string
		args   map[string]any
		kind   envelope.Kind
		reason string
	}{
		{"withings_measures", nil, envelope.KindAuth, "no_credentials"},
		{"withings_measure_getmeas", nil, envelope.KindAuth, "no_credentials"},
		{"withings_whoami", nil, envelope.KindAuth, "no_credentials"},
		{"withings_nudge_list", nil, envelope.KindAuth, "no_client_credentials"},
		{"withings_measure_getmeas", map[string]any{"category": 9}, envelope.KindUsage, "invalid_value"},
		{"withings_measure_getmeas", map[string]any{"nope": 1}, envelope.KindUsage, "unknown_param"},
		{"withings_measure_getmeas", map[string]any{"startdate": "soon"}, envelope.KindUsage, "bad_date"},
		{"withings_notify_subscribe", map[string]any{"appli": 1}, envelope.KindUsage, "missing_required"},
		{"withings_sleep_get", map[string]any{"startdate": "2026-11-01", "enddate": "2026-11-05"}, envelope.KindUsage, "window_too_large"},
		{"withings_measures", map[string]any{"types": "wieght"}, envelope.KindUsage, "unknown_measure_type"},
	}
	for _, tc := range cases {
		text, isError := call(t, cs, tc.tool, tc.args)
		if !isError {
			t.Errorf("%s %v: isError not set; result = %s", tc.tool, tc.args, text)
			continue
		}
		env := envelopeOf(t, text)
		if env.Kind != tc.kind || env.Reason != tc.reason || env.Code != envelope.ExitCode(tc.kind) || env.Hint == "" {
			t.Errorf("%s %v: envelope = %+v, want %s/%s with a hint", tc.tool, tc.args, env, tc.kind, tc.reason)
		}
	}
	text, _ := call(t, cs, "withings_notify_subscribe", map[string]any{"appli": 1})
	if env := envelopeOf(t, text); strings.Contains(env.Message, "--") || !strings.Contains(env.Message, "callbackurl") {
		t.Errorf("message = %q", env.Message)
	}
}

func TestToolsCallWithings(t *testing.T) {
	var hits atomic.Int32
	var lastForm atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_ = r.ParseForm()
		lastForm.Store(r.PostForm.Encode() + " auth=" + r.Header.Get("Authorization"))
		switch r.PostForm.Get("action") {
		case "getmeas":
			fmt.Fprint(w, `{"status":0,"body":{"measuregrps":[{"grpid":1,"date":1764576000,"category":1,"measures":[{"value":72345,"type":1,"unit":-3}]}],"more":0,"offset":0}}`)
		case "getdevice":
			fmt.Fprint(w, `{"status":214,"body":{},"error":"Unauthorized"}`)
		default:
			fmt.Fprint(w, `{"status":0,"body":{"ok":true}}`)
		}
	}))
	defer srv.Close()
	t.Setenv(withingsapi.EnvAPIBase, srv.URL)
	t.Setenv(cliauth.EnvToken, "env-token")
	cs := session(t, Options{AllowWrite: true})

	text, isError := call(t, cs, "withings_weight", map[string]any{"start": "2025-11-01", "end": "2025-12-02"})
	if isError || !strings.Contains(text, `"key":"weight","value":72.345,"unit":"kg"`) {
		t.Errorf("withings_weight = %s (isError=%t)", text, isError)
	}
	if got := lastForm.Load().(string); !strings.Contains(got, "meastypes=1") || !strings.HasSuffix(got, "auth=Bearer env-token") {
		t.Errorf("request = %s", got)
	}

	text, isError = call(t, cs, "withings_heart_get", map[string]any{"signalid": json.Number("9007199254740993"), "with_filtered": true})
	if isError || text != `{"ok":true}` {
		t.Errorf("withings_heart_get = %s (isError=%t)", text, isError)
	}
	if got := lastForm.Load().(string); !strings.Contains(got, "signalid=9007199254740993") || !strings.Contains(got, "with_filtered=true") {
		t.Errorf("request = %s", got)
	}

	text, isError = call(t, cs, "withings_devices", nil)
	if env := envelopeOf(t, text); !isError || env.Kind != envelope.KindForbidden || env.Status != 214 || env.Code != 8 {
		t.Errorf("withings_devices = %s", text)
	}

	before := hits.Load()
	text, isError = call(t, cs, "withings_notify_subscribe", map[string]any{"callbackurl": "https://example.com/h", "appli": 1, "dry_run": true})
	var preview withingsapi.Preview
	if err := json.Unmarshal([]byte(text), &preview); err != nil || isError {
		t.Fatalf("dry run = %s", text)
	}
	if !preview.DryRun || preview.Sent || preview.Params["action"] != "subscribe" || preview.URL != srv.URL+"/notify" ||
		strings.Contains(text, "env-token") || hits.Load() != before {
		t.Errorf("dry run = %s (requests sent: %d)", text, hits.Load()-before)
	}
}

func TestDiagnosticTools(t *testing.T) {
	t.Setenv(cliauth.EnvToken, "")
	cs := session(t, Options{Partner: true})
	text, isError := call(t, cs, "withings_version", nil)
	if isError || text != `{"version":"1.2.3","commit":"abc","date":"today","allow_write":false,"partner":true}` {
		t.Errorf("withings_version = %s", text)
	}
	text, isError = call(t, cs, "withings_auth_status", nil)
	var st cliauth.Status
	if err := json.Unmarshal([]byte(text), &st); err != nil || isError || st.Authenticated || st.Backend != "encrypted-file" {
		t.Errorf("withings_auth_status = %s", text)
	}
}

func TestToolPanicIsAnErrorResult(t *testing.T) {
	server := New(BuildInfo{Version: "t"}, Options{}, func() *withingsapi.Client { panic("boom") })
	st, ct := mcp.NewInMemoryTransports()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = server.Run(ctx, st) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })

	text, isError := call(t, cs, "withings_devices", nil)
	if env := envelopeOf(t, text); !isError || env.Kind != envelope.KindInternal || env.Reason != "panic" || !strings.Contains(env.Hint, "bug in wcli") {
		t.Errorf("result = %s (isError=%t)", text, isError)
	}
	if text, isError = call(t, cs, "withings_version", nil); isError || !strings.Contains(text, `"version":"t"`) {
		t.Errorf("after the panic: %s (isError=%t)", text, isError)
	}
}

func TestSecretReturningEndpointsAreNeverTools(t *testing.T) {
	want := []string{
		"dropshipment createuserorder", "oauth2 createclient", "oauth2 getdemoaccess",
		"oauth2 recoverauthorizationcode", "oauth2 requesttoken", "user activate",
	}
	var marked []string
	for i := range withingsapi.Endpoints {
		ep := &withingsapi.Endpoints[i]
		if ep.Secret() {
			marked = append(marked, ep.Name())
		}
		shape := strings.ToLower(ep.ResponseShape)
		for _, word := range []string{"access_token", "refresh_token", "client_secret", "{code", "password"} {
			if strings.Contains(shape, word) && !ep.Secret() {
				t.Errorf("%s returns %q but is not marked returns_secrets", ep.Name(), word)
			}
		}
	}
	slices.Sort(marked)
	if !slices.Equal(marked, want) {
		t.Errorf("returns_secrets endpoints = %v, want %v", marked, want)
	}
	for _, opts := range []Options{{}, {AllowWrite: true}, {Partner: true}, {AllowWrite: true, Partner: true}} {
		cs := session(t, opts)
		tools := listTools(t, cs)
		for i := range withingsapi.Endpoints {
			ep := &withingsapi.Endpoints[i]
			if !ep.Secret() {
				continue
			}
			if opts.Exposed(ep) || tools[ep.ToolName()] != nil {
				t.Errorf("%+v: %s is exposed", opts, ep.ToolName())
			}
			if _, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: ep.ToolName()}); err == nil {
				t.Errorf("%+v: %s is callable", opts, ep.ToolName())
			}
		}
	}
}

func TestDeclaredArgumentsAreTheOnlyOnesAccepted(t *testing.T) {
	cs := session(t, Options{})
	text, isErr := call(t, cs, "withings_measure_getmeas", map[string]any{"dry_run": true})
	if isErr || !strings.Contains(text, `"dry_run":true`) || !strings.Contains(text, `"sent":false`) {
		t.Errorf("dry_run on a read-only tool: isError=%t %s", isErr, text)
	}
	for _, name := range []string{"withings_weight", "withings_whoami", "withings_auth_status", "withings_version", "withings_measure_getmeas"} {
		arg := "dry_run"
		if name == "withings_measure_getmeas" {
			arg = "nope"
		}
		text, isErr := call(t, cs, name, map[string]any{arg: true})
		if !isErr {
			t.Errorf("%s accepted the undeclared argument %s: %s", name, arg, text)
			continue
		}
		if env := envelopeOf(t, text); env.Kind != envelope.KindUsage || env.Reason != "unknown_param" {
			t.Errorf("%s: env = %+v", name, env)
		}
	}
	for name, tool := range listTools(t, cs) {
		if tool.InputSchema.(map[string]any)["additionalProperties"] != false {
			t.Errorf("%s: additionalProperties must be false", name)
		}
	}
}

func TestToolDescriptionsNameTheBinaryAsWcli(t *testing.T) {
	tools := listTools(t, session(t, Options{AllowWrite: true, Partner: true}))
	oldInvocation := regexp.MustCompile(`'withings [a-z]|withings build|bug in withings`)
	for name, tool := range tools {
		if m := oldInvocation.FindString(tool.Description); m != "" {
			t.Errorf("%s: description still names the old binary (%q): %s", name, m, tool.Description)
		}
	}
	if d := tools["withings_version"].Description; !strings.Contains(d, "wcli build") {
		t.Errorf("withings_version description does not name the wcli build: %s", d)
	}
}

func TestDescriptionsAndResultsAreMCPNative(t *testing.T) {
	cs := session(t, Options{AllowWrite: true, Partner: true})
	flag := regexp.MustCompile(`(^|[\s'"(])--[a-z]`)
	for name, tool := range listTools(t, cs) {
		if m := flag.FindString(tool.Description); m != "" {
			t.Errorf("%s: description refers to a CLI flag (%q): %s", name, m, tool.Description)
		}
		for arg, prop := range tool.InputSchema.(map[string]any)["properties"].(map[string]any) {
			if d, _ := prop.(map[string]any)["description"].(string); flag.MatchString(d) {
				t.Errorf("%s.%s: description refers to a CLI flag: %s", name, arg, d)
			}
		}
	}
	t.Setenv(cliauth.EnvClientID, "cid")
	t.Setenv(cliauth.EnvClientSecret, "secret")
	text, isErr := call(t, cs, "withings_oauth2_authorize2", map[string]any{
		"redirect_uri": "http://localhost:8989/callback", "scope": "user.info", "state": "s"})
	if isErr || !strings.Contains(text, "client_id=cid&redirect_uri=") || strings.Contains(text, "\x5cu0026") {
		t.Errorf("authorize URL is HTML-escaped or wrong: %s", text)
	}
	text, _ = call(t, cs, "withings_weight", map[string]any{"start": "<&>"})
	if strings.Contains(text, "\x5cu003c") || strings.Contains(text, "\x5cu0026") || !strings.Contains(text, "<&>") {
		t.Errorf("error envelope is HTML-escaped: %s", text)
	}
}

func TestWeighinsToolWarnsAboutAmbiguityInToolTerms(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"status":0,"body":{"more":0,"offset":0,"measuregrps":[`+
			`{"grpid":7,"attrib":1,"date":500,"category":1,"deviceid":"a","measures":[{"value":72345,"type":1,"unit":-3}]}]}}`)
	}))
	t.Cleanup(srv.Close)
	t.Setenv(withingsapi.EnvAPIBase, srv.URL)
	t.Setenv(cliauth.EnvToken, "tok")
	cs := session(t, Options{})
	tool := listTools(t, cs)["withings_weighins"]
	if tool == nil || !tool.Annotations.ReadOnlyHint {
		t.Fatalf("withings_weighins must be a read-only tool in the default set: %+v", tool)
	}
	props := tool.InputSchema.(map[string]any)["properties"].(map[string]any)
	if units, _ := props["units"].(map[string]any); units == nil || fmt.Sprint(units["enum"]) != "[metric imperial]" {
		t.Errorf("units argument = %v", props["units"])
	}
	text, isErr := call(t, cs, "withings_weighins", map[string]any{"units": "imperial"})
	if isErr || !strings.Contains(text, `"ambiguous":true`) || !strings.Contains(text, `"value":159.49,"unit":"lb"`) ||
		!strings.Contains(text, "withings_measure_confirmuser") || strings.Contains(text, "--") || strings.Contains(text, "wcli ") {
		t.Errorf("isError=%t %s", isErr, text)
	}
	for _, name := range []string{"withings_measures", "withings_weight", "withings_body", "withings_bp", "withings_goals"} {
		if p := listTools(t, cs)[name].InputSchema.(map[string]any)["properties"].(map[string]any); p["units"] == nil {
			t.Errorf("%s has no units argument", name)
		}
	}
}

func TestDecodedToolsAreReadOnlyDefaultsThatAnswerInToolTerms(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.PostForm.Get("action") {
		case "getintradayactivity":
			fmt.Fprint(w, `{"status":0,"body":{"series":{"1764576060":{"heart_rate":64},"1764576000":{"heart_rate":61,"model_id":94}}}}`)
		case "getworkouts":
			fmt.Fprint(w, `{"status":0,"body":{"series":[{"id":1,"category":7,"model":93,"startdate":1764576000,"enddate":1764579600,"data":{"distance":1609.344}}],"more":false,"offset":0}}`)
		default:
			fmt.Fprint(w, `{"status":0,"body":{"signal":[1,2],"sampling_frequency":2,"wearposition":1,"model":93}}`)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv(withingsapi.EnvAPIBase, srv.URL)
	t.Setenv(cliauth.EnvToken, "tok")
	cs := session(t, Options{})
	tools := listTools(t, cs)
	for _, name := range fixedTools[12:] {
		tool := tools[name]
		if tool == nil || !tool.Annotations.ReadOnlyHint || strings.Contains(name, "-") {
			t.Fatalf("%s must be a read-only tool of the default set: %+v", name, tool)
		}
		if _, declaresDryRun := tool.InputSchema.(map[string]any)["properties"].(map[string]any)[dryRunArg]; declaresDryRun {
			t.Errorf("%s: a decoded tool takes no dry_run", name)
		}
	}
	if required := fmt.Sprint(tools["withings_ecg_signal"].InputSchema.(map[string]any)["required"]); required != "[signalid]" {
		t.Errorf("withings_ecg_signal required = %s", required)
	}
	if props := tools["withings_workouts"].InputSchema.(map[string]any)["properties"].(map[string]any); props["units"] == nil || props["start"] == nil ||
		props["last_update"] == nil || props["offset"] == nil {
		t.Errorf("withings_workouts arguments = %v", props)
	}

	text, isErr := call(t, cs, "withings_intraday", nil)
	if isErr || !strings.Contains(text, `"samples":[{"time":"2025-12-01T08:00:00Z","timestamp":1764576000,"model_id":94,"model_name":"ScanWatch 2","heart_rate_bpm":61},`) {
		t.Errorf("withings_intraday: isError=%t %s", isErr, text)
	}
	text, isErr = call(t, cs, "withings_workouts", map[string]any{"units": "imperial"})
	if isErr || !strings.Contains(text, `"category_name":"Swimming"`) || !strings.Contains(text, `"model_name":"ScanWatch"`) ||
		!strings.Contains(text, `"distance_m":1609.344,"distance_mi":1`) || !strings.Contains(text, `"duration_seconds":3600`) {
		t.Errorf("withings_workouts: isError=%t %s", isErr, text)
	}
	text, isErr = call(t, cs, "withings_ecg_signal", map[string]any{"signalid": 9007199254740993})
	if isErr || !strings.Contains(text, `"signalid":9007199254740993`) || !strings.Contains(text, `"wearposition_name":"left_wrist"`) ||
		!strings.Contains(text, `"duration_seconds":1`) {
		t.Errorf("withings_ecg_signal: isError=%t %s", isErr, text)
	}
	text, isErr = call(t, cs, "withings_ecg_signal", nil)
	if env := envelopeOf(t, text); !isErr || env.Reason != "missing_required" || strings.Contains(text, "--") {
		t.Errorf("withings_ecg_signal without a signal id: isError=%t %s", isErr, text)
	}
	for _, name := range []string{"withings_intraday", "withings_sleep_stages"} {
		text, isErr = call(t, cs, name, map[string]any{"start": "2025-12-01T00:00:00Z", "end": "2025-12-03T00:00:00Z"})
		env := envelopeOf(t, text)
		if !isErr || env.Reason != "window_too_large" || !strings.Contains(env.Hint, "call the tool once per window") ||
			strings.Contains(text, "--") || strings.Contains(text, "startdate") {
			t.Errorf("%s over two days: isError=%t %s", name, isErr, text)
		}
	}
}

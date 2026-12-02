package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
	"github.com/withingscli/withings/internal/withingsapi"
)

func isolate(t *testing.T) {
	t.Helper()
	t.Setenv(cliauth.EnvConfigDir, t.TempDir())
	t.Setenv(cliauth.EnvKeyringBackend, "file")
	t.Setenv(cliauth.EnvToken, "")
	t.Setenv(cliauth.EnvClientID, "")
	t.Setenv(cliauth.EnvClientSecret, "")
	t.Setenv(withingsapi.EnvAPIBase, "http://127.0.0.1:1")
}

func run(t *testing.T, args ...string) (out string, env *envelope.Error, onStdout bool) {
	t.Helper()
	var buf bytes.Buffer
	stdout = &buf
	t.Cleanup(func() { stdout = io.Discard })
	root := newRootCmd()
	root.SetArgs(args)
	root.SetErr(io.Discard)
	err := root.Execute()
	if err == nil {
		return buf.String(), nil, false
	}
	if se, ok := err.(*stderrOnlyError); ok {
		return buf.String(), se.env, false
	}
	return buf.String(), envelope.From(classifyCobraError(err)), true
}

type fakeAPI struct {
	mu    sync.Mutex
	forms []url.Values
	auths []string
}

func (f *fakeAPI) hits() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.forms)
}

func (f *fakeAPI) last() url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.forms[len(f.forms)-1]
}

func startFake(t *testing.T, handle func(path string, form url.Values) string) *fakeAPI {
	t.Helper()
	f := &fakeAPI{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.mu.Lock()
		f.forms = append(f.forms, r.PostForm)
		f.auths = append(f.auths, r.Header.Get("Authorization"))
		f.mu.Unlock()
		fmt.Fprint(w, handle(r.URL.Path, r.PostForm))
	}))
	t.Cleanup(srv.Close)
	t.Setenv(withingsapi.EnvAPIBase, srv.URL)
	return f
}

func TestEveryEndpointHasACommand(t *testing.T) {
	root := newRootCmd()
	for i := range withingsapi.Endpoints {
		ep := &withingsapi.Endpoints[i]
		cmd := findCommand(root, []string{ep.Service, ep.Action})
		if cmd == nil {
			t.Errorf("no command `wcli %s`", ep.Name())
			continue
		}
		for _, p := range ep.UserParams() {
			if cmd.Flags().Lookup(flagName(p.Name)) == nil {
				t.Errorf("wcli %s: no flag --%s for parameter %s", ep.Name(), flagName(p.Name), p.Name)
			}
		}
		for _, secret := range []string{"signature", "nonce", "client-secret", "client-id"} {
			if cmd.Flags().Lookup(secret) != nil {
				t.Errorf("wcli %s: credential flag --%s must not exist", ep.Name(), secret)
			}
		}
		if cmd.Flags().Lookup("dry-run") == nil {
			t.Errorf("wcli %s: no --dry-run", ep.Name())
		}
		if (cmd.Flags().Lookup("all") != nil) != ep.Streamable() {
			t.Errorf("wcli %s: --all present=%t, want %t", ep.Name(), cmd.Flags().Lookup("all") != nil, ep.Streamable())
		}
		if ep.Partner() && !strings.Contains(cmd.Short, "[partner]") {
			t.Errorf("wcli %s: partner endpoint not marked in help: %q", ep.Name(), cmd.Short)
		}
		if ep.Mutating && !strings.Contains(cmd.Short, "[mutating]") {
			t.Errorf("wcli %s: mutating endpoint not marked in help: %q", ep.Name(), cmd.Short)
		}
	}
	for _, cu := range withingsapi.CuratedCommands {
		if findCommand(root, []string{cu.Name}) == nil {
			t.Errorf("no curated command `wcli %s`", cu.Name)
		}
	}
}

func decodeSchema(t *testing.T, out string) schemaRoot {
	t.Helper()
	var s schemaRoot
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		t.Fatalf("schema is not JSON: %v\n%s", err, out)
	}
	return s
}

func schemaFind(cmds []schemaCommand, path ...string) *schemaCommand {
	for i := range cmds {
		if cmds[i].Name == path[0] {
			if len(path) == 1 {
				return &cmds[i]
			}
			return schemaFind(cmds[i].Commands, path[1:]...)
		}
	}
	return nil
}

func schemaFlagOf(c *schemaCommand, name string) *schemaFlag {
	for i := range c.Flags {
		if c.Flags[i].Name == name {
			return &c.Flags[i]
		}
	}
	return nil
}

func TestSchemaManifest(t *testing.T) {
	isolate(t)
	out, env, _ := run(t, "schema")
	if env != nil {
		t.Fatal(env)
	}
	if strings.Count(out, "\n") != 1 {
		t.Error("schema must be one compact JSON line")
	}
	s := decodeSchema(t, out)
	if s.Tool != "wcli" || len(s.ExitCodeDocs) != 9 {
		t.Errorf("tool = %q, %d exit code docs", s.Tool, len(s.ExitCodeDocs))
	}
	for i, d := range s.ExitCodeDocs {
		if d.Code != i || envelope.ExitCode(envelope.Kind(d.Kind)) != d.Code {
			t.Errorf("exit code doc %d = %+v: kind and code must map 1:1", i, d)
		}
	}
	if s.ExitCodeDocs[8].Kind != "forbidden" {
		t.Errorf("exit 8 = %q", s.ExitCodeDocs[8].Kind)
	}
	var globalNames, envNames []string
	for _, f := range s.GlobalFlags {
		globalNames = append(globalNames, f.Name)
	}
	for _, e := range s.Env {
		envNames = append(envNames, e.Name)
	}
	if strings.Join(globalNames, ",") != "config,pretty,timeout,token" {
		t.Errorf("global flags = %v", globalNames)
	}
	for _, want := range []string{"WITHINGS_TOKEN", "WITHINGS_CONFIG_DIR", "WITHINGS_API_BASE", "WITHINGS_CLIENT_ID", "WITHINGS_CLIENT_SECRET", "WITHINGS_KEYRING_BACKEND"} {
		if !slices.Contains(envNames, want) {
			t.Errorf("env docs lack %s", want)
		}
	}

	for i := range withingsapi.Endpoints {
		ep := &withingsapi.Endpoints[i]
		c := schemaFind(s.Commands, ep.Service, ep.Action)
		if c == nil {
			t.Errorf("schema lacks %s", ep.Name())
			continue
		}
		if c.Path != ep.Name() || c.Audience != ep.Audience || c.Mutating != ep.Mutating || c.Auth != ep.Auth {
			t.Errorf("%s: path=%q audience=%q mutating=%t auth=%q", ep.Name(), c.Path, c.Audience, c.Mutating, c.Auth)
		}
		if strings.Join(c.Scopes, ",") != strings.Join(ep.Scopes, ",") {
			t.Errorf("%s: scopes = %v, want %v", ep.Name(), c.Scopes, ep.Scopes)
		}
		if c.Endpoint == nil || c.Endpoint.URL != ep.URL {
			t.Errorf("%s: endpoint = %+v", ep.Name(), c.Endpoint)
		}
		wantTool := ep.ToolName()
		if ep.Secret() {
			wantTool = ""
		}
		if c.MCPTool != wantTool || c.ReturnsSecrets != ep.Secret() || c.Deprecated != ep.Deprecated {
			t.Errorf("%s: mcp_tool=%q returns_secrets=%t deprecated=%t", ep.Name(), c.MCPTool, c.ReturnsSecrets, c.Deprecated)
		}
		wantStdout := "json"
		if ep.Streamable() {
			wantStdout = "json|ndjson(--all)"
		}
		if c.Stdout != wantStdout || len(c.ExitCodes) == 0 {
			t.Errorf("%s: stdout=%q exit_codes=%v", ep.Name(), c.Stdout, c.ExitCodes)
		}
		for _, p := range ep.UserParams() {
			f := schemaFlagOf(c, flagName(p.Name))
			if f == nil || f.Param != p.Name || f.Description == "" {
				t.Errorf("%s: flag for %s = %+v", ep.Name(), p.Name, f)
			}
		}
		for _, f := range c.Flags {
			if slices.Contains(globalNames, f.Name) {
				t.Errorf("%s: global flag %s repeated in the command's flags", ep.Name(), f.Name)
			}
		}
	}

	getmeas := schemaFind(s.Commands, "measure", "getmeas")
	if f := schemaFlagOf(getmeas, "category"); f.Type != "int64" || strings.Join(f.Enum, ",") != "1,2" || f.EnumOpen || f.EnumDescriptions["1"] != "real measures" {
		t.Errorf("category flag = %+v", f)
	}
	if f := schemaFlagOf(getmeas, "meastype"); !f.EnumOpen || len(f.Enum) != 46 || f.EnumDescriptions["1"] != "Weight (kg)" {
		t.Errorf("meastype flag = %+v", f)
	}
	if f := schemaFlagOf(getmeas, "startdate"); f.Type != "string" || f.Format != "datetime" || f.Required {
		t.Errorf("startdate flag = %+v", f)
	}
	sub := schemaFind(s.Commands, "notify", "subscribe")
	if !schemaFlagOf(sub, "callbackurl").Required || !schemaFlagOf(sub, "appli").Required || schemaFlagOf(sub, "comment").Required {
		t.Errorf("notify subscribe required flags wrong: %+v", sub.Flags)
	}
	if f := schemaFlagOf(schemaFind(s.Commands, "sleep", "getsummary"), "data-fields"); f.Format != "csv" || len(f.Enum) != 46 || !strings.Contains(f.Description, "every documented field is requested") {
		t.Errorf("data-fields flag = %+v", f)
	}
	if c := schemaFind(s.Commands, "user", "get"); fmt.Sprint(c.OneOf) != "[[email] [userid]]" || c.Audience != "partner" {
		t.Errorf("user get: one_of=%v audience=%s", c.OneOf, c.Audience)
	}

	for _, name := range []string{"measures", "weight", "body", "bp", "weighins", "devices", "goals", "whoami"} {
		c := schemaFind(s.Commands, name)
		if c == nil || c.Mutating || c.Audience != "public" {
			t.Errorf("curated %s = %+v", name, c)
		}
	}
	if c := schemaFind(s.Commands, "measures"); c.Stdout != "json|ndjson(--all)" || schemaFlagOf(c, "types") == nil ||
		strings.Join(schemaFlagOf(c, "category").Enum, ",") != "real,goals" || strings.Join(c.Scopes, ",") != "user.metrics" {
		t.Errorf("measures = %+v", c)
	}
	if !schemaFind(s.Commands, "auth", "login").Mutating || schemaFind(s.Commands, "auth", "status").Mutating {
		t.Error("auth login mutates the credential store; auth status does not")
	}
	serve := schemaFind(s.Commands, "mcp", "serve")
	if schemaFlagOf(serve, "allow-write") == nil || schemaFlagOf(serve, "partner") == nil || serve.Stdout != "" {
		t.Errorf("mcp serve = %+v", serve)
	}
	if strings.Contains(strings.ToLower(out), "sandbox") {
		t.Error("the schema still mentions a sandbox")
	}
}

func TestSchemaScoped(t *testing.T) {
	isolate(t)
	out, env, _ := run(t, "schema", "measure", "getmeas")
	if env != nil {
		t.Fatal(env)
	}
	var c schemaCommand
	if err := json.Unmarshal([]byte(out), &c); err != nil || c.Path != "measure getmeas" || len(c.Flags) < 8 {
		t.Errorf("scoped schema = %s", out)
	}
	out, env, _ = run(t, "schema", "measure")
	if env != nil || json.Unmarshal([]byte(out), &c) != nil || len(c.Commands) != 5 {
		t.Errorf("schema measure = %s (%v)", out, env)
	}
	_, env, onStdout := run(t, "schema", "measure", "nope")
	if env == nil || env.Kind != envelope.KindUsage || env.Reason != "unknown_command" || !onStdout {
		t.Errorf("env = %+v", env)
	}
}

func TestSchemaSummary(t *testing.T) {
	isolate(t)
	out, env, _ := run(t, "schema", "--summary")
	if env != nil {
		t.Fatal(env)
	}
	var idx struct {
		Commands []schemaIndexEntry `json:"commands"`
	}
	if err := json.Unmarshal([]byte(out), &idx); err != nil {
		t.Fatal(err)
	}
	paths := map[string]schemaIndexEntry{}
	for _, c := range idx.Commands {
		paths[c.Path] = c
	}
	for i := range withingsapi.Endpoints {
		ep := &withingsapi.Endpoints[i]
		if e, ok := paths[ep.Name()]; !ok || e.Mutating != ep.Mutating || e.Audience != ep.Audience {
			t.Errorf("index entry for %s = %+v", ep.Name(), e)
		}
	}
	if _, ok := paths["measures"]; !ok || len(out) > 20000 {
		t.Errorf("the index must list curated commands and stay small (%d bytes)", len(out))
	}
}

func TestNoCredentialsIsACleanAuthError(t *testing.T) {
	isolate(t)
	for _, args := range [][]string{{"measures"}, {"weight", "--latest"}, {"devices"}, {"measure", "getmeas"}, {"whoami"}, {"sleep", "getsummary", "--all"}} {
		out, env, onStdout := run(t, args...)
		if env == nil || env.Kind != envelope.KindAuth || env.Code != 2 || env.Reason != "no_credentials" || !onStdout {
			t.Errorf("%v: env = %+v (onStdout=%t)", args, env, onStdout)
		}
		if out != "" {
			t.Errorf("%v: stdout must hold only the envelope main() prints; got %q", args, out)
		}
		if env != nil && !strings.Contains(env.Hint, "wcli auth login") {
			t.Errorf("%v: hint = %q", args, env.Hint)
		}
	}
	_, env, _ := run(t, "nudge", "list")
	if env == nil || env.Kind != envelope.KindAuth || env.Reason != "no_client_credentials" {
		t.Errorf("nudge list: env = %+v", env)
	}
}

func TestUsageErrorsExit3(t *testing.T) {
	isolate(t)
	cases := []struct {
		args   []string
		reason string
	}{
		{[]string{"measures", "--bogus"}, "bad_invocation"},
		{[]string{"frobnicate"}, "bad_invocation"},
		{[]string{"measure", "frobnicate"}, "bad_invocation"},
		{[]string{"measure", "getmeas", "--offset", "ten"}, "bad_invocation"},
		{[]string{"measure", "getmeas", "extra"}, "bad_invocation"},
		{[]string{"measure", "getmeas", "--category", "7"}, "invalid_value"},
		{[]string{"measure", "getmeas", "--startdate", "nope"}, "bad_date"},
		{[]string{"measures", "--types", "wieght"}, "unknown_measure_type"},
		{[]string{"measures", "--start", "2026-13-40"}, "bad_date"},
		{[]string{"notify", "subscribe", "--appli", "1"}, "missing_required"},
		{[]string{"sleep", "get", "--startdate", "2026-11-01", "--enddate", "2026-11-04"}, "window_too_large"},
		{[]string{"sleep", "getsummary", "--data-fields", "sleep_scor"}, "invalid_value"},
		{[]string{"measures", "--latest", "--all"}, "conflicting_params"},
	}
	for _, tc := range cases {
		out, env, onStdout := run(t, tc.args...)
		if env == nil || env.Kind != envelope.KindUsage || env.Code != 3 || env.Reason != tc.reason || env.Hint == "" || !onStdout {
			t.Errorf("%v: env = %+v", tc.args, env)
		}
		if out != "" {
			t.Errorf("%v: unexpected stdout %q", tc.args, out)
		}
	}
	_, env, _ := run(t, "sleep", "get", "--startdate", "2026-11-01", "--enddate", "2026-11-04")
	if !strings.Contains(env.Hint, "--all") || !strings.Contains(env.Message, "sleep get") {
		t.Errorf("window hint should point at --all: %+v", env)
	}
	_, env, _ = run(t, "notify", "subscribe", "--appli", "1")
	if !strings.Contains(env.Message, "--callbackurl") {
		t.Errorf("flags should be named as flags: %q", env.Message)
	}
}

func TestDryRunPrintsTheRequestAndSendsNothing(t *testing.T) {
	isolate(t)
	f := startFake(t, func(string, url.Values) string { return `{"status":0,"body":{}}` })
	out, env, _ := run(t, "notify", "subscribe", "--dry-run", "--callbackurl", "https://example.com/hook", "--appli", "1", "--comment", "scale")
	if env != nil {
		t.Fatal(env)
	}
	var p withingsapi.Preview
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatalf("not JSON: %s", out)
	}
	if !p.DryRun || p.Sent || p.Endpoint != "notify subscribe" || !p.Mutating || p.Method != "POST" || !strings.HasSuffix(p.URL, "/notify") {
		t.Errorf("preview = %+v", p)
	}
	want := map[string]string{"action": "subscribe", "callbackurl": "https://example.com/hook", "appli": "1", "comment": "scale"}
	if fmt.Sprint(p.Params) != fmt.Sprint(want) || p.Headers["Authorization"] != "Bearer <redacted>" {
		t.Errorf("params = %v, headers = %v", p.Params, p.Headers)
	}

	t.Setenv(cliauth.EnvClientSecret, "s3cret")
	t.Setenv(cliauth.EnvClientID, "cid")
	out, env, _ = run(t, "--token", "tok-live", "oauth2", "revoke", "--userid", "42", "--dry-run")
	if env != nil || strings.Contains(out, "s3cret") || strings.Contains(out, "tok-live") || !strings.Contains(out, `"signature":"<redacted>"`) {
		t.Errorf("signed dry run = %s (%v)", out, env)
	}
	if f.hits() != 0 {
		t.Errorf("dry-run sent %d requests", f.hits())
	}
	if _, env, _ = run(t, "notify", "subscribe", "--dry-run", "--appli", "1"); env == nil || env.Reason != "missing_required" {
		t.Errorf("dry run skipped validation: %+v", env)
	}
}

func TestRawCommandPrintsBodyAsIs(t *testing.T) {
	isolate(t)
	t.Setenv(cliauth.EnvToken, "env-tok")
	const body = `{"updatetime":1,"measuregrps":[{"grpid":9007199254740993,"measures":[{"value":72345,"type":1,"unit":-3}]}],"more":0,"offset":0}`
	f := startFake(t, func(path string, form url.Values) string {
		if path != "/measure" {
			return `{"status":2554,"error":"Not implemented"}`
		}
		return `{"status":0,"body":` + body + `}`
	})
	out, env, _ := run(t, "measure", "getmeas", "--meastype", "1", "--startdate", "2026-11-01T00:00:00Z", "--enddate", "1793577600")
	if env != nil {
		t.Fatal(env)
	}
	if out != body+"\n" {
		t.Errorf("stdout = %q\nwant Withings' body unchanged (no status wrapper)", out)
	}
	form := f.last()
	if form.Get("action") != "getmeas" || form.Get("meastype") != "1" || form.Get("startdate") != "1793491200" || form.Get("enddate") != "1793577600" {
		t.Errorf("form = %v", form)
	}
	if f.auths[0] != "Bearer env-tok" {
		t.Errorf("Authorization = %q", f.auths[0])
	}

	out, env, _ = run(t, "--token", "flag-tok", "--pretty", "measure", "getmeas")
	if env != nil || !strings.Contains(out, "\n  \"measuregrps\": [") || f.auths[1] != "Bearer flag-tok" {
		t.Errorf("pretty = %q, auth = %q", out, f.auths[1])
	}
}

func TestWithingsStatusBecomesAnEnvelope(t *testing.T) {
	isolate(t)
	t.Setenv(cliauth.EnvToken, "expired")
	t.Setenv(cliauth.EnvClientID, "cid")
	t.Setenv(cliauth.EnvClientSecret, "sec")
	status := 401
	startFake(t, func(_ string, form url.Values) string {
		if form.Get("action") == "getnonce" {
			return `{"status":0,"body":{"nonce":"n"}}`
		}
		return fmt.Sprintf(`{"status":%d,"body":{},"error":"XRequestID: Not provided invalid_token: The access token provided is invalid"}`, status)
	})
	out, env, onStdout := run(t, "user", "getdevice")
	if env == nil || env.Kind != envelope.KindAuth || env.Code != 2 || env.Reason != "invalid_token" || env.Status != 401 || !onStdout || out != "" {
		t.Errorf("env = %+v, stdout = %q", env, out)
	}
	status = 601
	if _, env, _ = run(t, "weight"); env == nil || env.Kind != envelope.KindRateLimit || env.Code != 7 {
		t.Errorf("601: env = %+v", env)
	}
	status = 2554
	if _, env, _ = run(t, "nudge", "list"); env == nil || env.Kind != envelope.KindAPI || !strings.Contains(env.Hint, "partner/enterprise plan") {
		t.Errorf("partner rejection: env = %+v", env)
	}
}

func TestAllStreamsNDJSONWithSummary(t *testing.T) {
	isolate(t)
	t.Setenv(cliauth.EnvToken, "tok")
	f := startFake(t, func(_ string, form url.Values) string {
		switch form.Get("offset") {
		case "":
			return `{"status":0,"body":{"series":[{"id":1},{"id":2}],"more":true,"offset":2}}`
		case "2":
			return `{"status":0,"body":{"series":[{"id":3}],"more":false,"offset":0}}`
		}
		return `{"status":503,"error":"bad offset"}`
	})
	out, env, _ := run(t, "sleep", "getsummary", "--all", "--startdateymd", "2026-11-01", "--enddateymd", "2026-11-30")
	if env != nil {
		t.Fatal(env)
	}
	want := `{"id":1}` + "\n" + `{"id":2}` + "\n" + `{"id":3}` + "\n" +
		`{"command":"sleep getsummary","count":3,"ok":true,"requests":2,"type":"summary"}` + "\n"
	if out != want {
		t.Errorf("stdout =\n%s\nwant\n%s", out, want)
	}
	if got := f.last().Get("startdateymd"); got != "2026-11-01" {
		t.Errorf("the second page lost the original parameters: %v", f.last())
	}
}

func TestAllFailureMidStreamKeepsNDJSONShape(t *testing.T) {
	isolate(t)
	t.Setenv(cliauth.EnvToken, "tok")
	startFake(t, func(_ string, form url.Values) string {
		if form.Get("offset") == "" {
			return `{"status":0,"body":{"measuregrps":[{"grpid":1,"date":1764576000,"category":1,"measures":[{"value":70000,"type":1,"unit":-3}]}],"more":1,"offset":1}}`
		}
		return `{"status":601,"error":"Too many request"}`
	})
	out, env, onStdout := run(t, "weight", "--all")
	if env == nil || env.Kind != envelope.KindRateLimit || env.Code != 7 {
		t.Fatalf("env = %+v", env)
	}
	if onStdout {
		t.Error("the envelope must not be printed again: the summary line already carries it")
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"key":"weight","value":70,"unit":"kg"`) {
		t.Fatalf("stdout = %q", out)
	}
	var summary struct {
		Type  string
		Count int
		OK    bool
		Error *envelope.Error
	}
	if err := json.Unmarshal([]byte(lines[1]), &summary); err != nil || summary.Type != "summary" || summary.Count != 1 || summary.OK ||
		summary.Error == nil || summary.Error.Kind != envelope.KindRateLimit {
		t.Errorf("summary = %s", lines[1])
	}
}

func TestCuratedCommandsAgainstFake(t *testing.T) {
	isolate(t)
	t.Setenv(cliauth.EnvToken, "tok")
	f := startFake(t, func(_ string, form url.Values) string {
		switch form.Get("action") {
		case "getmeas":
			return `{"status":0,"body":{"timezone":"UTC","measuregrps":[{"grpid":5,"attrib":0,"date":1764576000,"category":1,"deviceid":"d1","measures":[{"value":72345,"type":1,"unit":-3},{"value":2150,"type":6,"unit":-2}]}],"more":0,"offset":0}}`
		case "getdevice":
			return `{"status":0,"body":{"devices":[{"type":"Scale","model":"Body+","battery":"high","last_session_date":1764576000}]}}`
		}
		return `{"status":0,"body":{"goals":{"steps":8000}}}`
	})
	out, env, _ := run(t, "body", "--start", "2025-11-01", "--end", "2025-12-01")
	if env != nil {
		t.Fatal(env)
	}
	if !strings.Contains(out, `{"time":"2025-12-01T08:00:00Z","type":1,"key":"weight","value":72.345,"unit":"kg","grpid":5,"deviceid":"d1","category":1,"attrib":0,"attrib_name":"device","ambiguous":false,"raw":{"value":72345,"exponent":-3}}`) ||
		!strings.Contains(out, `"key":"fat_ratio","value":21.5,"unit":"%"`) || !strings.Contains(out, `"count":2,"more":false`) {
		t.Errorf("body = %s", out)
	}
	if got := f.last().Get("meastypes"); got != "1,5,6,8,76,77,88,11,173,174,175,169,168,170,226,227,155,91" {
		t.Errorf("meastypes = %q", got)
	}
	if out, env, _ = run(t, "devices"); env != nil || !strings.Contains(out, `"last_session_time":"2025-12-01T08:00:00Z"`) {
		t.Errorf("devices = %s (%v)", out, env)
	}
	if out, env, _ = run(t, "goals"); env != nil || out != `{"goals":{"sleep_seconds":null,"steps":8000,"weight":null}}`+"\n" {
		t.Errorf("goals = %s (%v)", out, env)
	}
}

func TestSignedCommandUsesClientCredentials(t *testing.T) {
	isolate(t)
	t.Setenv(cliauth.EnvClientID, "cid")
	t.Setenv(cliauth.EnvClientSecret, "sec")
	f := startFake(t, func(path string, form url.Values) string {
		if form.Get("action") == "getnonce" {
			return `{"status":0,"body":{"nonce":"n-1"}}`
		}
		return `{"status":0,"body":{"users":[{"userid":1}],"more":false,"offset":0}}`
	})
	out, env, _ := run(t, "oauth2", "listusers")
	if env != nil || !strings.Contains(out, `"users"`) {
		t.Fatalf("out = %s, env = %v", out, env)
	}
	form := f.last()
	if form.Get("client_id") != "cid" || form.Get("nonce") != "n-1" ||
		form.Get("signature") != cliauth.Signature("sec", "listusers", "cid", "n-1") || f.auths[1] != "" {
		t.Errorf("signed form = %v (auth %q)", form, f.auths[1])
	}
}

func TestServiceGroupAndWelcomeAreJSON(t *testing.T) {
	isolate(t)
	out, env, _ := run(t, "measure")
	var group struct {
		Service string
		Actions []struct {
			Command  string
			Audience string
			Mutating bool
		}
	}
	if err := json.Unmarshal([]byte(out), &group); err != nil || env != nil || group.Service != "measure" || len(group.Actions) != 5 {
		t.Errorf("wcli measure = %s (%v)", out, env)
	}
	out, env, _ = run(t)
	var welcome struct {
		Tool          string
		Authenticated bool
		NextSteps     []string `json:"next_steps"`
	}
	if err := json.Unmarshal([]byte(out), &welcome); err != nil || env != nil || welcome.Tool != "wcli" || welcome.Authenticated || len(welcome.NextSteps) == 0 {
		t.Errorf("welcome = %s (%v)", out, env)
	}
}

func TestConfigFlagExportsConfigDir(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	if _, env, _ := run(t, "--config", dir, "version"); env != nil {
		t.Fatal(env)
	}
	if got := cliauth.ConfigDir(); got != dir {
		t.Errorf("ConfigDir() = %q, want %q", got, dir)
	}
}

const ambiguousWeighInBody = `{"status":0,"body":{"more":0,"offset":0,"measuregrps":[` +
	`{"grpid":7,"attrib":1,"date":1764576000,"category":1,"deviceid":"a","measures":[{"value":72345,"type":1,"unit":-3}]},` +
	`{"grpid":8,"attrib":0,"date":1764489600,"category":1,"deviceid":"a","measures":[{"value":72000,"type":1,"unit":-3}]}]}}`

func TestWeighinsCommandWarnsWithTheExactConfirmCommand(t *testing.T) {
	isolate(t)
	t.Setenv(cliauth.EnvToken, "tok")
	startFake(t, func(string, url.Values) string { return ambiguousWeighInBody })
	out, env, _ := run(t, "weighins", "--units", "imperial")
	if env != nil {
		t.Fatal(env)
	}
	var page struct {
		Weighins []struct {
			Ambiguous bool
			Readings  map[string]struct {
				Value float64
				Unit  string
			}
		}
		Units    string
		Warnings []struct {
			Code, Resolve string
			GrpIDs        []int `json:"grpids"`
		}
	}
	if err := json.Unmarshal([]byte(out), &page); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if len(page.Weighins) != 2 || !page.Weighins[0].Ambiguous || page.Weighins[0].Readings["weight"].Value != 159.49 ||
		page.Weighins[0].Readings["weight"].Unit != "lb" || page.Units != "imperial" {
		t.Errorf("page = %s", out)
	}
	if len(page.Warnings) != 1 || page.Warnings[0].Code != "ambiguous_attribution" || fmt.Sprint(page.Warnings[0].GrpIDs) != "[7]" ||
		!strings.Contains(page.Warnings[0].Resolve, "wcli measure confirmuser --grpid 7 --is-confirmed=true") ||
		!strings.Contains(page.Warnings[0].Resolve, "--is-confirmed=false") {
		t.Errorf("warnings = %+v", page.Warnings)
	}
	root := newRootCmd()
	confirm := findCommand(root, []string{"measure", "confirmuser"})
	if confirm == nil || confirm.Flags().Lookup("grpid") == nil || confirm.Flags().Lookup("is-confirmed") == nil {
		t.Error("the command the warning names must exist with those flags")
	}
}

func TestWeighinsAllStreamsWeighInsAndRepeatsTheWarningInTheSummary(t *testing.T) {
	isolate(t)
	t.Setenv(cliauth.EnvToken, "tok")
	startFake(t, func(string, url.Values) string { return ambiguousWeighInBody })
	out, env, _ := run(t, "weighins", "--all")
	if env != nil {
		t.Fatal(env)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 || !strings.Contains(lines[0], `"grpids":[7]`) || !strings.Contains(lines[1], `"grpids":[8]`) {
		t.Fatalf("stdout = %s", out)
	}
	if !strings.Contains(lines[2], `"type":"summary"`) || !strings.Contains(lines[2], `"count":2`) ||
		!strings.Contains(lines[2], `"ambiguous_attribution"`) || !strings.Contains(lines[2], "wcli measure confirmuser --grpid 7") {
		t.Errorf("summary = %s", lines[2])
	}
	out, _, _ = run(t, "weight", "--all")
	if lines := strings.Split(strings.TrimSpace(out), "\n"); !strings.Contains(lines[len(lines)-1], "wcli measure confirmuser --grpid 7") {
		t.Errorf("weight --all summary = %s", lines[len(lines)-1])
	}
}

func TestGoalsCommandTakesUnits(t *testing.T) {
	isolate(t)
	t.Setenv(cliauth.EnvToken, "tok")
	startFake(t, func(string, url.Values) string {
		return `{"status":0,"body":{"goals":{"steps":10000,"sleep":28800,"weight":{"value":70500,"unit":-3}}}}`
	})
	out, env, _ := run(t, "goals", "--units", "imperial")
	if env != nil || !strings.Contains(out, `"unit":"lb","value":155.43`) || !strings.Contains(out, `"metric":{"value":70.5,"unit":"kg"}`) {
		t.Errorf("goals = %s (%v)", out, env)
	}
}

func decodedFake(t *testing.T) *fakeAPI {
	t.Helper()
	isolate(t)
	t.Setenv(cliauth.EnvToken, "tok")
	return startFake(t, func(path string, form url.Values) string {
		switch path + " " + form.Get("action") {
		case "/v2/measure getactivity":
			return `{"status":0,"body":{"activities":[{"date":"2025-12-01","timezone":"Europe/Paris","modelid":94,"steps":8123,"distance":6100.5,"soft":3600}],"more":false,"offset":0}}`
		case "/v2/measure getintradayactivity":
			return `{"status":0,"body":{"series":{"` + form.Get("startdate") + `":{"heart_rate":61,"model_id":94}}}}`
		case "/v2/measure getworkouts":
			if form.Get("offset") == "" {
				return `{"status":0,"body":{"series":[{"id":1,"category":7,"model":93,"timezone":"Europe/Paris","startdate":1764576000,"enddate":1764579600,"data":{"distance":1500}}],"more":true,"offset":1}}`
			}
			return `{"status":0,"body":{"series":[{"id":2,"category":99999,"model":4242,"startdate":1764583200,"enddate":1764583800,"data":{}}],"more":false,"offset":0}}`
		case "/v2/sleep getsummary":
			return `{"status":0,"body":{"series":[{"id":7,"timezone":"Europe/Paris","model":32,"model_id":63,"startdate":1764543600,"enddate":1764572400,"data":{"total_sleep_time":25200,"night_events":{"1":[0]}}}],"more":false,"offset":0}}`
		case "/v2/sleep get":
			return `{"status":0,"body":{"model":32,"series":[{"startdate":1764547200,"enddate":1764549000,"state":2,"hr":{"1764547800":51,"1764547200":52}}]}}`
		case "/v2/heart list":
			return `{"status":0,"body":{"series":[{"model":44,"ecg":{"signalid":555,"afib":1,"afib_details":11},"bloodpressure":{"diastole":80,"systole":121},"heart_rate":78,"timestamp":1764576000}],"more":false,"offset":0}}`
		case "/v2/heart get":
			return `{"status":0,"body":{"signal":[10,-20,30],"sampling_frequency":300,"wearposition":1,"model":93}}`
		case "/v2/stetho list":
			return `{"status":0,"body":{"series":[{"signalid":801,"vhd":0,"timestamp":1764576000,"timezone":"Europe/Paris"}],"more":false,"offset":0}}`
		case "/v2/stetho get":
			return `{"status":0,"body":{"signal":[213,85],"frequency":4000,"model":71,"position":18}}`
		}
		return `{"status":2554,"error":"unexpected ` + path + ` ` + form.Get("action") + `"}`
	})
}

func TestEveryDecodedCommandRunsFromTheCommandLineAndIsInTheSchema(t *testing.T) {
	decodedFake(t)
	cases := []struct {
		args []string
		want []string
	}{
		{[]string{"activity", "--units", "imperial"}, []string{`"activities":[{"date":"2025-12-01"`, `"model_id":94,"model_name":"ScanWatch 2"`, `"distance_m":6100.5,"distance_mi":3.79`, `"soft_seconds":3600`}},
		{[]string{"intraday", "--start", "2025-12-01T08:00:00Z"}, []string{`"samples":[{"time":"2025-12-01T08:00:00Z","timestamp":1764576000,"model_id":94,"model_name":"ScanWatch 2","heart_rate_bpm":61}]`}},
		{[]string{"workouts"}, []string{`"category":7,"category_name":"Swimming"`, `"start":"2025-12-01T09:00:00+01:00"`, `"duration_seconds":3600`, `"model":93,"model_name":"ScanWatch"`, `"distance_m":1500`, `"more":true,"offset":1`}},
		{[]string{"nights"}, []string{`"model":32,"model_type":"sleep_monitor","model_id":63,"model_name":"Aura Sensor V2"`, `"total_sleep_time_seconds":25200`, `"night_events":[{"time":"2025-12-01T00:00:00+01:00","event":1,"event_name":"got_in_bed","offset_seconds":0}]`}},
		{[]string{"sleep-stages"}, []string{`"state":2,"state_name":"deep"`, `"hr_bpm":[{"time":"2025-12-01T00:00:00Z","timestamp":1764547200,"value":52},{"time":"2025-12-01T00:10:00Z","timestamp":1764547800,"value":51}]`}},
		{[]string{"ecg"}, []string{`"model":44,"model_name":"BPM Core"`, `"afib":1,"afib_name":"positive","afib_details":11,"afib_details_name":"positive_normal_hr"`, `"systole_mmhg":121`, `"heart_rate_bpm":78`}},
		{[]string{"ecg-signal", "--signalid", "555", "--with-filtered"}, []string{`"signalid":555,"signal":[10,-20,30],"signal_unit":"µV","sample_count":3,"sampling_frequency_hz":300,"duration_seconds":0.01,"wearposition":1,"wearposition_name":"left_wrist"`}},
		{[]string{"stethoscope"}, []string{`"time":"2025-12-01T09:00:00+01:00","timestamp":1764576000,"timezone":"Europe/Paris","signalid":801`}},
		{[]string{"stethoscope-signal", "--signalid", "801"}, []string{`"signal_encoding":"G.711 A-law"`, `"frequency_hz":4000`, `"model":71,"model_name":"BeamO","position":18,"position_name":"cardiovascular_mitral_area"`}},
	}
	schemaOut, env, _ := run(t, "schema")
	if env != nil {
		t.Fatal(env)
	}
	schema := decodeSchema(t, schemaOut)
	for _, tc := range cases {
		name := tc.args[0]
		out, env, _ := run(t, tc.args...)
		if env != nil {
			t.Errorf("%s: %+v", name, env)
			continue
		}
		if strings.Count(out, "\n") != 1 || !json.Valid([]byte(out)) {
			t.Errorf("%s: stdout must be one JSON document: %s", name, out)
		}
		for _, want := range tc.want {
			if !strings.Contains(out, want) {
				t.Errorf("%s: output lacks %s\n%s", name, want, out)
			}
		}
		c := schemaFind(schema.Commands, name)
		if c == nil || c.Mutating || c.Audience != "public" || c.Auth != "bearer" || c.Endpoint == nil ||
			c.MCPTool != "withings_"+strings.ReplaceAll(name, "-", "_") || len(c.Scopes) != 1 {
			t.Errorf("schema entry of %s = %+v", name, c)
			continue
		}
		wantStdout := "json|ndjson(--all)"
		if strings.HasSuffix(name, "-signal") {
			wantStdout = "json"
			if f := schemaFlagOf(c, "signalid"); f == nil || !f.Required {
				t.Errorf("%s: --signalid must be a required flag: %+v", name, f)
			}
		} else if f := schemaFlagOf(c, "start"); f == nil || f.Format != "datetime" {
			t.Errorf("%s: --start must be a date flag: %+v", name, f)
		}
		if c.Stdout != wantStdout {
			t.Errorf("%s: stdout = %q, want %q", name, c.Stdout, wantStdout)
		}
	}
}

func TestDecodedAllStreamsDecodedRecordsAndTheSummary(t *testing.T) {
	decodedFake(t)
	out, env, _ := run(t, "workouts", "--all")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if env != nil || len(lines) != 3 || !strings.Contains(lines[0], `"category_name":"Swimming"`) ||
		!strings.Contains(lines[1], `"id":2,"category":99999,"start":"2025-12-01T10:00:00Z"`) ||
		!strings.Contains(lines[2], `"type":"summary"`) || !strings.Contains(lines[2], `"requests":2`) {
		t.Errorf("workouts --all = %s (%v)", out, env)
	}
	out, env, _ = run(t, "intraday", "--start", "2025-12-01T00:00:00Z", "--end", "2025-12-03T00:00:00Z", "--all")
	lines = strings.Split(strings.TrimSpace(out), "\n")
	if env != nil || len(lines) != 3 || !strings.Contains(lines[0], `"time":"2025-12-01T00:00:00Z"`) ||
		!strings.Contains(lines[1], `"time":"2025-12-02T00:00:01Z"`) || !strings.Contains(lines[2], `"count":2`) {
		t.Errorf("intraday --all over two days = %s (%v)", out, env)
	}
}

func TestDecodedCommandOverADayPointsAtAllAndNamesItsOwnFlags(t *testing.T) {
	f := decodedFake(t)
	for _, name := range []string{"intraday", "sleep-stages"} {
		_, env, _ := run(t, name, "--start", "2025-12-01T00:00:00Z", "--end", "2025-12-03T00:00:00Z")
		if env == nil || env.Reason != "window_too_large" || !strings.Contains(env.Hint, "--all") || !strings.Contains(env.Hint, "--start") ||
			strings.Contains(env.Hint+env.Message, "startdate") {
			t.Errorf("%s over two days = %+v", name, env)
		}
	}
	if f.hits() != 0 {
		t.Errorf("a refused window must send nothing; %d requests were sent", f.hits())
	}
	if _, env, _ := run(t, "ecg-signal"); env == nil || env.Reason != "missing_required" || !strings.Contains(env.Message, "--signalid") {
		t.Errorf("ecg-signal without --signalid = %+v", env)
	}
}

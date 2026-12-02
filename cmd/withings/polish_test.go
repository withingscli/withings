package main

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
	"github.com/withingscli/withings/internal/withingsapi"
)

// Regression tests for the pre-release defect list.

// A command whose stdout carries tokens, a client secret or an authorization
// code says so in its schema entry and in its help, and has no MCP tool.
func TestSecretReturningCommandsAreFlagged(t *testing.T) {
	isolate(t)
	root := newRootCmd()
	n := 0
	for i := range withingsapi.Endpoints {
		ep := &withingsapi.Endpoints[i]
		cmd := findCommand(root, []string{ep.Service, ep.Action})
		sc := describeCommand(cmd)
		warned := strings.Contains(cmd.Long, "WARNING: the response contains") && strings.Contains(cmd.Short, "[prints secrets]")
		if sc.ReturnsSecrets != ep.Secret() || warned != ep.Secret() || (sc.MCPTool == "") != ep.Secret() {
			t.Errorf("%s: returns_secrets=%t warned=%t mcp_tool=%q, registry says secret=%t",
				ep.Name(), sc.ReturnsSecrets, warned, sc.MCPTool, ep.Secret())
		}
		if ep.Secret() {
			n++
		}
	}
	if n != 6 {
		t.Errorf("%d secret-returning endpoints, want 6", n)
	}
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
	flagged := map[string]bool{}
	for _, c := range idx.Commands {
		if c.ReturnsSecrets {
			flagged[c.Path] = true
		}
	}
	if len(flagged) != 6 || !flagged["oauth2 requesttoken"] || !flagged["oauth2 getdemoaccess"] {
		t.Errorf("summary flags %v", flagged)
	}
}

// `withings schema weight` used to report withings_measure_getmeas, the tool
// of the raw endpoint underneath it.
func TestSchemaNamesEachCommandsOwnMCPTool(t *testing.T) {
	isolate(t)
	for path, want := range map[string]string{
		"weight": "withings_weight", "body": "withings_body", "bp": "withings_bp", "measures": "withings_measures",
		"devices": "withings_devices", "goals": "withings_goals", "whoami": "withings_whoami",
		"measure getmeas": "withings_measure_getmeas", "auth status": "withings_auth_status", "version": "withings_version",
		"auth login": "", "doctor": "", "oauth2 requesttoken": "",
	} {
		out, env, _ := run(t, append([]string{"schema"}, strings.Fields(path)...)...)
		if env != nil {
			t.Fatal(env)
		}
		var sc struct {
			MCPTool  string         `json:"mcp_tool"`
			Endpoint map[string]any `json:"endpoint"`
		}
		if err := json.Unmarshal([]byte(out), &sc); err != nil {
			t.Fatal(err)
		}
		if sc.MCPTool != want {
			t.Errorf("schema %s: mcp_tool = %q, want %q", path, sc.MCPTool, want)
		}
		if _, has := sc.Endpoint["mcp_tool"]; has {
			t.Errorf("schema %s: the endpoint object must not carry a second mcp_tool", path)
		}
	}
}

func TestSchemaDeprecatedField(t *testing.T) {
	isolate(t)
	out, _, _ := run(t, "schema", "dropshipment", "getorderstatus")
	if doc := oneJSONLine(t, "schema", out); doc["deprecated"] != true {
		t.Errorf("deprecated = %v", doc["deprecated"])
	}
	out, _, _ = run(t, "schema", "order", "getdetail")
	if doc := oneJSONLine(t, "schema", out); doc["deprecated"] != false {
		t.Errorf("order getdetail: deprecated = %v, want an explicit false", doc["deprecated"])
	}
	s := decodeSchema(t, first(run(t, "schema")))
	for i := range withingsapi.Endpoints {
		ep := &withingsapi.Endpoints[i]
		if c := schemaFind(s.Commands, ep.Service, ep.Action); c.Deprecated != ep.Deprecated {
			t.Errorf("%s: deprecated = %t, registry says %t", ep.Name(), c.Deprecated, ep.Deprecated)
		}
	}
}

func TestSchemaEnvListsEveryVariable(t *testing.T) {
	isolate(t)
	s := decodeSchema(t, first(run(t, "schema")))
	var names []string
	for _, e := range s.Env {
		names = append(names, e.Name)
	}
	for _, want := range []string{
		cliauth.EnvToken, cliauth.EnvClientID, cliauth.EnvClientSecret, cliauth.EnvConfigDir,
		cliauth.EnvKeyringBackend, cliauth.EnvAPIBase, cliauth.EnvAuthorizeURL,
	} {
		if !slices.Contains(names, want) {
			t.Errorf("schema env lacks %s (has %v)", want, names)
		}
	}
}

// The summary's "requests" counts the call that failed, and a failure of the
// very first call is the ordinary envelope, not a stream.
func TestAllSummaryCountsTheFailedRequest(t *testing.T) {
	isolate(t)
	t.Setenv(cliauth.EnvToken, "tok")
	failFrom := "2"
	startFake(t, func(_ string, form url.Values) string {
		if form.Get("offset") == failFrom {
			return `{"status":601,"error":"Too many request"}`
		}
		switch form.Get("action") {
		case "getmeas":
			return `{"status":0,"body":{"measuregrps":[{"grpid":1,"date":1764576000,"category":1,"measures":[{"value":70000,"type":1,"unit":-3}]}],"more":1,"offset":2}}`
		}
		return `{"status":0,"body":{"series":[{"id":1}],"more":true,"offset":2}}`
	})
	for _, args := range [][]string{{"weight", "--all"}, {"sleep", "getsummary", "--all"}} {
		out, env, onStdout := run(t, args...)
		if env == nil || env.Kind != envelope.KindRateLimit || onStdout {
			t.Fatalf("%v: env = %+v, onStdout = %t", args, env, onStdout)
		}
		lines := strings.Split(strings.TrimSpace(out), "\n")
		var summary struct {
			Type     string
			Count    int
			Requests int
			OK       bool
		}
		if err := json.Unmarshal([]byte(lines[len(lines)-1]), &summary); err != nil {
			t.Fatal(err)
		}
		if len(lines) != 2 || summary.Type != "summary" || summary.OK || summary.Count != 1 || summary.Requests != 2 {
			t.Errorf("%v: stdout = %q; want one record and a summary with count 1, requests 2", args, out)
		}
	}
	failFrom = ""
	for _, args := range [][]string{{"weight", "--all"}, {"sleep", "getsummary", "--all"}} {
		out, env, onStdout := run(t, args...)
		if env == nil || env.Kind != envelope.KindRateLimit || !onStdout || out != "" {
			t.Errorf("%v failing on the first page: env = %+v, onStdout = %t, stdout = %q", args, env, onStdout, out)
		}
	}
}

func TestLastupdateWithWindowFlagNamesBothFlags(t *testing.T) {
	isolate(t)
	_, env, _ := run(t, "measure", "getactivity", "--lastupdate", "2026-11-01", "--startdateymd", "2026-11-02", "--dry-run")
	if env == nil || env.Kind != envelope.KindUsage || env.Reason != "conflicting_params" ||
		!strings.Contains(env.Message, "--startdateymd and --lastupdate are mutually exclusive") {
		t.Errorf("env = %+v", env)
	}
}

// data_fields help states the behaviour once (it used to say both "all
// available fields are returned" and "Withings otherwise returns almost
// nothing") and does not point at a registry key.
func TestDataFieldsHelpIsNotContradictory(t *testing.T) {
	isolate(t)
	root := newRootCmd()
	n := 0
	for i := range withingsapi.Endpoints {
		ep := &withingsapi.Endpoints[i]
		fl := findCommand(root, []string{ep.Service, ep.Action}).Flags().Lookup("data-fields")
		if fl == nil {
			continue
		}
		n++
		if strings.Count(fl.Usage, "When omitted") != 1 || strings.Contains(fl.Usage, "enum_values") ||
			strings.Contains(fl.Usage, "all available fields are returned") {
			t.Errorf("%s --data-fields: %s", ep.Name(), fl.Usage)
		}
	}
	if n != 5 {
		t.Errorf("%d commands with --data-fields, want 5", n)
	}
}

// "&", "<" and ">" must come out as themselves everywhere on stdout.
func TestStdoutIsNotHTMLEscaped(t *testing.T) {
	isolate(t)
	t.Setenv(cliauth.EnvClientID, "cid")
	t.Setenv(cliauth.EnvClientSecret, "secret")
	escaped := []string{"\x5cu0026", "\x5cu003c", "\x5cu003e"}
	check := func(label, out, want string) {
		t.Helper()
		for _, e := range escaped {
			if strings.Contains(out, e) {
				t.Errorf("%s: stdout is HTML-escaped (%s): %s", label, e, out)
			}
		}
		if !strings.Contains(out, want) {
			t.Errorf("%s: stdout lacks %q: %s", label, want, out)
		}
	}
	out, env, _ := run(t, "oauth2", "authorize2", "--redirect-uri", "http://localhost:8989/callback", "--scope", "user.info", "--state", "s")
	if env != nil {
		t.Fatal(env)
	}
	check("authorize2", out, "client_id=cid&redirect_uri=")
	out, _, _ = run(t, "oauth2", "authorize2", "--redirect-uri", "http://localhost:8989/callback?a=1&b=2", "--scope", "user.info", "--state", "s", "--dry-run")
	check("dry-run", out, `"redirect_uri":"http://localhost:8989/callback?a=1&b=2"`)
	out, _, _ = run(t, "auth", "login", "--print-url")
	check("print-url", out, "'<that full redirected URL>'")

	// The envelope main() prints, and the one embedded in an --all summary.
	_, env, _ = run(t, "weight", "--start", "<&>")
	var buf strings.Builder
	env.Write(&buf)
	check("envelope", buf.String(), `<&>`)

	t.Setenv(cliauth.EnvToken, "tok")
	startFake(t, func(_ string, form url.Values) string {
		if form.Get("offset") == "" {
			return `{"status":0,"body":{"series":{"1764576000":{"note":"a&b<c>"}}}}`
		}
		return `{"status":293,"error":"bad <callback> & co"}`
	})
	out, env, _ = run(t, "measure", "getintradayactivity", "--all")
	if env != nil {
		t.Fatal(env)
	}
	check("--all record", out, `"note":"a&b<c>"`)
}

// logout with the file backend used to leave credentials.key behind.
func TestLogoutLeavesNoCredentialFiles(t *testing.T) {
	isolate(t)
	dir := os.Getenv(cliauth.EnvConfigDir)
	if err := cliauth.Open(dir).Save(cliauth.Credentials{Method: cliauth.MethodToken, AccessToken: "tok"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"credentials.enc", "credentials.key"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	out, env, _ := run(t, "auth", "logout", "--no-revoke")
	if env != nil || oneJSONLine(t, "logout", out)["removed"] != true {
		t.Fatalf("logout: %s (%v)", out, env)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "credentials*"))
	if len(left) != 0 {
		t.Errorf("logout left %v behind", left)
	}
	// A second logout has nothing to remove and still succeeds.
	out, env, _ = run(t, "auth", "logout", "--no-revoke")
	if env != nil || oneJSONLine(t, "logout", out)["removed"] != false {
		t.Errorf("second logout: %s (%v)", out, env)
	}
	// And a new login after logout works with a fresh key.
	if err := cliauth.Open(dir).Save(cliauth.Credentials{Method: cliauth.MethodToken, AccessToken: "tok2"}); err != nil {
		t.Fatal(err)
	}
	if c, err := cliauth.Open(dir).Load(); err != nil || c.AccessToken != "tok2" {
		t.Errorf("login after logout: %+v, %v", c, err)
	}
}

// `completion` prints a shell script, so it is hidden: not in help's JSON,
// not in the schema.
func TestCompletionIsHidden(t *testing.T) {
	isolate(t)
	origStderr := os.Stderr
	if devnull, err := os.Open(os.DevNull); err == nil {
		os.Stderr = devnull
		t.Cleanup(func() { os.Stderr = origStderr; devnull.Close() })
	}
	out, env, _ := run(t, "--help")
	if env != nil {
		t.Fatal(env)
	}
	subs, _ := oneJSONLine(t, "--help", out)["subcommands"].([]any)
	if len(subs) == 0 || slices.Contains(subs, any("completion")) {
		t.Errorf("help subcommands = %v", subs)
	}
	if _, env, _ := run(t, "schema", "completion"); env == nil || env.Reason != "unknown_command" {
		t.Errorf("schema completion: env = %+v", env)
	}
	out, _, _ = run(t, "schema", "--summary")
	if strings.Contains(out, `"path":"completion`) {
		t.Error("completion is in the schema summary")
	}
}

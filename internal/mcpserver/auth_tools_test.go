package mcpserver

import (
	"context"
	"encoding/json"
	"maps"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/oauthtest"
)

func headlessSession(t *testing.T, clientID, clientSecret string) *mcp.ClientSession {
	t.Helper()
	cs := session(t, Options{})
	t.Setenv(cliauth.EnvToken, "")
	t.Setenv(cliauth.EnvRedirectURI, "")
	t.Setenv(cliauth.EnvAuthorizeURL, "")
	t.Setenv(cliauth.EnvClientID, clientID)
	t.Setenv(cliauth.EnvClientSecret, clientSecret)
	return cs
}

func decodeObject(t *testing.T, text string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("not a JSON object: %s", text)
	}
	return out
}

func beginLogin(t *testing.T, cs *mcp.ClientSession, args map[string]any) (map[string]any, url.Values) {
	t.Helper()
	text, isError := call(t, cs, "withings_auth_begin", args)
	if isError {
		t.Fatalf("withings_auth_begin failed: %s", text)
	}
	res := decodeObject(t, text)
	u, err := url.Parse(res["authorize_url"].(string))
	if err != nil {
		t.Fatalf("authorize_url: %v", err)
	}
	return res, u.Query()
}

func callbackAddress(q url.Values) string { return cliauth.DefaultRedirectURI + "?" + q.Encode() }

func TestAuthToolsTakeNoAppCredentialsAndAreNotReadOnly(t *testing.T) {
	tools := listTools(t, session(t, Options{}))
	for name, want := range map[string]struct {
		props    []string
		required []any
	}{
		"withings_auth_begin":    {[]string{"demo", "scopes"}, nil},
		"withings_auth_complete": {[]string{"redirect_url"}, []any{"redirect_url"}},
	} {
		tool := tools[name]
		if tool == nil {
			t.Fatalf("missing tool %s", name)
		}
		schema := tool.InputSchema.(map[string]any)
		props := schema["properties"].(map[string]any)
		if got := slices.Sorted(maps.Keys(props)); !slices.Equal(got, want.props) {
			t.Errorf("%s properties = %v, want %v", name, got, want.props)
		}
		required, _ := schema["required"].([]any)
		if !slices.Equal(required, want.required) {
			t.Errorf("%s required = %v, want %v", name, required, want.required)
		}
		if schema["additionalProperties"] != false {
			t.Errorf("%s accepts undeclared arguments", name)
		}
		if a := tool.Annotations; a == nil || a.ReadOnlyHint || a.DestructiveHint == nil || *a.DestructiveHint {
			t.Errorf("%s annotations = %+v, want neither read-only nor destructive", name, a)
		}
	}
	if !strings.Contains(tools["withings_auth_begin"].Description, "30 seconds") {
		t.Errorf("withings_auth_begin description does not warn about the 30-second code: %q", tools["withings_auth_begin"].Description)
	}
}

func TestAuthBeginRefusesAClientSecretArgument(t *testing.T) {
	oauthtest.Start(t)
	cs := headlessSession(t, "client-abc", "secret-xyz")
	for _, arg := range []string{"client_secret", "client_id"} {
		text, isError := call(t, cs, "withings_auth_begin", map[string]any{arg: "x"})
		if env := envelopeOf(t, text); !isError || env.Reason != "unknown_param" {
			t.Errorf("%s: %s", arg, text)
		}
	}
}

func TestAuthBeginThenCompleteLogsInWithoutReturningSecrets(t *testing.T) {
	fake := oauthtest.Start(t)
	cs := headlessSession(t, "client-abc", "secret-xyz")

	begun, q := beginLogin(t, cs, map[string]any{"scopes": "user.info user.metrics", "demo": true})
	if got := slices.Sorted(maps.Keys(begun)); !slices.Equal(got, []string{"authorize_url", "expires_at", "instructions", "redirect_uri"}) {
		t.Errorf("begin keys = %v", got)
	}
	if q.Get("client_id") != "client-abc" || q.Get("scope") != "user.info,user.metrics" || q.Get("mode") != "demo" {
		t.Errorf("authorize_url query = %v", q)
	}
	if begun["redirect_uri"] != cliauth.DefaultRedirectURI {
		t.Errorf("redirect_uri = %v", begun["redirect_uri"])
	}

	text, isError := call(t, cs, "withings_auth_complete", map[string]any{
		"redirect_url": callbackAddress(url.Values{"code": {"the-code"}, "state": {q.Get("state")}}),
	})
	if isError {
		t.Fatalf("withings_auth_complete failed: %s", text)
	}
	done := decodeObject(t, text)
	if done["stored"] != true || done["method"] != "oauth" || done["demo"] != true || done["backend"] != "encrypted-file" {
		t.Errorf("complete = %s", text)
	}

	status, _ := call(t, cs, "withings_auth_status", nil)
	if st := decodeObject(t, status); st["authenticated"] != true || st["app_credentials"] != "env" {
		t.Errorf("status after login = %s", status)
	}
	for _, out := range []string{text, status, begun["instructions"].(string), begun["authorize_url"].(string)} {
		for _, secret := range append(fake.Issued(), "secret-xyz") {
			if strings.Contains(out, secret) {
				t.Errorf("a tool result leaks %q: %s", secret, out)
			}
		}
	}
}

func TestAuthCompleteWithAnExpiredCodeSaysToStartOver(t *testing.T) {
	fake := oauthtest.Start(t)
	cs := headlessSession(t, "client-abc", "secret-xyz")
	_, q := beginLogin(t, cs, nil)
	fake.RefuseTokens(503, "Invalid Params: invalid code")
	text, isError := call(t, cs, "withings_auth_complete", map[string]any{
		"redirect_url": callbackAddress(url.Values{"code": {"stale"}, "state": {q.Get("state")}}),
	})
	env := envelopeOf(t, text)
	if !isError || env.Reason != "code_exchange_failed" || !strings.Contains(env.Hint, "withings_auth_begin") || !strings.Contains(env.Hint, "30 seconds") {
		t.Errorf("complete with a refused code = %s", text)
	}
}

func TestAuthBeginWithoutAppCredentialsSaysWhereToSetThem(t *testing.T) {
	oauthtest.Start(t)
	cs := headlessSession(t, "", "")
	text, isError := call(t, cs, "withings_auth_begin", nil)
	if env := envelopeOf(t, text); !isError || env.Reason != "missing_app_credentials" || !strings.Contains(env.Hint, "MCP host") {
		t.Errorf("begin without app credentials = %s", text)
	}
}

func TestAuthStatusSaysWhereBeginWouldFindTheAppCredentials(t *testing.T) {
	oauthtest.Start(t)
	cs := headlessSession(t, "", "")
	text, _ := call(t, cs, "withings_auth_status", nil)
	st := decodeObject(t, text)
	if st["authenticated"] != false || st["app_credentials"] != nil || !strings.Contains(st["hint"].(string), "WITHINGS_CLIENT_SECRET") {
		t.Errorf("status without app credentials = %s", text)
	}
	if _, has := st["app_credentials"]; !has {
		t.Errorf("app_credentials must be present (null) when unconfigured: %s", text)
	}

	t.Setenv(cliauth.EnvClientID, "client-abc")
	t.Setenv(cliauth.EnvClientSecret, "secret-xyz")
	text, _ = call(t, cs, "withings_auth_status", nil)
	st = decodeObject(t, text)
	if st["app_credentials"] != "env" || !strings.Contains(st["hint"].(string), "withings_auth_begin") {
		t.Errorf("status with app credentials = %s", text)
	}
	if strings.Contains(text, "secret-xyz") || strings.Contains(text, "client-abc") {
		t.Errorf("status leaks the app credentials: %s", text)
	}
}

func TestAuthStatusWhenAuthenticatedHasNoHint(t *testing.T) {
	cs := headlessSession(t, "", "")
	t.Setenv(cliauth.EnvToken, "env-token")
	text, _ := call(t, cs, "withings_auth_status", nil)
	if st := decodeObject(t, text); st["authenticated"] != true || st["hint"] != nil || strings.Contains(text, "env-token") {
		t.Errorf("status = %s", text)
	}
}

func loginOffer(t *testing.T, cs *mcp.ClientSession, tool string) (reason, hint string, login map[string]any) {
	t.Helper()
	text, isError := call(t, cs, tool, nil)
	if !isError {
		t.Fatalf("%s succeeded without a login: %s", tool, text)
	}
	var res struct {
		Error struct {
			Reason string `json:"reason"`
			Hint   string `json:"hint"`
		} `json:"error"`
		Login map[string]any `json:"login"`
	}
	if err := json.Unmarshal([]byte(text), &res); err != nil {
		t.Fatalf("%s: not JSON: %s", tool, text)
	}
	return res.Error.Reason, res.Error.Hint, res.Login
}

func TestDataToolsWithoutALoginOfferTheLoginLink(t *testing.T) {
	oauthtest.Start(t)
	cs := headlessSession(t, "client-abc", "secret-xyz")
	var links []any
	for _, tool := range []string{"withings_weight", "withings_measure_getmeas", "withings_whoami"} {
		reason, hint, login := loginOffer(t, cs, tool)
		if reason != "no_credentials" || !strings.Contains(hint, "login.authorize_url") || !strings.Contains(hint, "withings_auth_complete") {
			t.Errorf("%s: reason %q, hint %q", tool, reason, hint)
		}
		if got := slices.Sorted(maps.Keys(login)); !slices.Equal(got, []string{"authorize_url", "expires_at", "instructions", "redirect_uri"}) {
			t.Fatalf("%s: login keys = %v", tool, got)
		}
		links = append(links, login["authorize_url"])
	}
	if links[0] != links[1] || links[1] != links[2] {
		t.Errorf("each data tool offered a different link, so only the last would work: %v", links)
	}
	if !strings.Contains(links[0].(string), "client_id=client-abc") {
		t.Errorf("link = %v", links[0])
	}
}

func TestDataToolsOfferTheLoginTheAgentBeganInsteadOfReplacingIt(t *testing.T) {
	fake := oauthtest.Start(t)
	cs := headlessSession(t, "client-abc", "secret-xyz")
	begun, q := beginLogin(t, cs, map[string]any{"scopes": "user.sleepevents"})
	_, _, login := loginOffer(t, cs, "withings_nights")
	if login["authorize_url"] != begun["authorize_url"] {
		t.Fatalf("offered %v, want the begun login %v", login["authorize_url"], begun["authorize_url"])
	}
	text, isError := call(t, cs, "withings_auth_complete", map[string]any{
		"redirect_url": callbackAddress(url.Values{"code": {"c"}, "state": {q.Get("state")}}),
	})
	if isError {
		t.Fatalf("completing the begun login after a data tool offered it: %s", text)
	}
	if n := len(fake.TokenForms()); n != 1 {
		t.Errorf("%d token requests, want 1", n)
	}
}

func TestConcurrentDataToolsShareOneLoginLink(t *testing.T) {
	oauthtest.Start(t)
	cs := headlessSession(t, "client-abc", "secret-xyz")
	const calls = 6
	links := make([]any, calls)
	var wg sync.WaitGroup
	for i := range calls {
		wg.Go(func() {
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "withings_weight"})
			if err != nil {
				t.Errorf("CallTool: %v", err)
				return
			}
			var out struct {
				Login map[string]any `json:"login"`
			}
			_ = json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &out)
			links[i] = out.Login["authorize_url"]
		})
	}
	wg.Wait()
	for _, l := range links {
		if l == nil || l != links[0] {
			t.Fatalf("concurrent calls got different links: %v", links)
		}
	}
}

func TestDataToolsOfferTheLoginWhenTheRefreshTokenIsRejected(t *testing.T) {
	fake := oauthtest.Start(t)
	cs := headlessSession(t, "client-abc", "secret-xyz")
	if err := cliauth.Open(cliauth.ConfigDir()).Save(cliauth.Credentials{
		Method: cliauth.MethodOAuth, AccessToken: "old-access", RefreshToken: "old-refresh",
		Expiry: time.Now().Add(-time.Minute), ClientID: "client-abc", ClientSecret: "secret-xyz",
	}); err != nil {
		t.Fatal(err)
	}
	fake.RefuseTokens(401, "invalid refresh token")
	reason, _, login := loginOffer(t, cs, "withings_weight")
	if reason != "refresh_token_rejected" || login["authorize_url"] == nil {
		t.Errorf("reason %q, login %v", reason, login)
	}
}

func TestDataToolsWithoutAppCredentialsKeepTheTerminalHint(t *testing.T) {
	oauthtest.Start(t)
	cs := headlessSession(t, "", "")
	reason, hint, login := loginOffer(t, cs, "withings_weight")
	if reason != "no_credentials" || login != nil || hint != "run 'wcli auth login', or set WITHINGS_TOKEN to an access token" {
		t.Errorf("reason %q, hint %q, login %v", reason, hint, login)
	}
}

func TestDataToolErrorsThatALoginCannotFixCarryNoLink(t *testing.T) {
	oauthtest.Start(t)
	cs := headlessSession(t, "client-abc", "secret-xyz")
	text, isError := call(t, cs, "withings_measures", map[string]any{"types": "wieght"})
	if !isError || strings.Contains(text, "authorize_url") || envelopeOf(t, text).Reason != "unknown_measure_type" {
		t.Errorf("result = %s", text)
	}
}

package main

import (
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/withingscli/withings/internal/authflow"
	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
)

func pipeToStdin(t *testing.T, content string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(w, content); err != nil {
		t.Fatal(err)
	}
	w.Close()
	original := os.Stdin
	os.Stdin = r
	t.Cleanup(func() {
		os.Stdin = original
		r.Close()
	})
}

func storedCredentials(t *testing.T) cliauth.Credentials {
	t.Helper()
	c, err := cliauth.Open(cliauth.ConfigDir()).Load()
	if err != nil {
		t.Fatalf("loading stored credentials: %v", err)
	}
	return c
}

func wantUsage(t *testing.T, env *envelope.Error, reason string) {
	t.Helper()
	if env == nil || env.Kind != envelope.KindUsage || env.Reason != reason || env.Hint == "" {
		t.Fatalf("env = %+v, want usage/%s with a hint", env, reason)
	}
}

func freeLoopbackRedirect(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	_, port, _ := net.SplitHostPort(addr)
	return "http://localhost:" + port + "/callback"
}

func TestBrowserCommandUsesThePlatformOpenerAndPassesTheURLAsOneArgument(t *testing.T) {
	const authorizeURL = "https://account.withings.com/oauth2_user/authorize2?a=1&b=$(rm -rf ~)"
	cases := map[string]string{"darwin": "open", "windows": "rundll32", "linux": "xdg-open", "freebsd": "xdg-open"}
	for goos, opener := range cases {
		name, args := browserCommand(goos, authorizeURL)
		if name != opener {
			t.Errorf("%s: opener = %q, want %q", goos, name, opener)
		}
		if len(args) == 0 || args[len(args)-1] != authorizeURL {
			t.Errorf("%s: args = %q, want the URL untouched as the last argument", goos, args)
		}
		for _, shell := range []string{"sh", "bash", "cmd", "cmd.exe", "powershell"} {
			if name == shell {
				t.Errorf("%s: the URL would be interpreted by %s", goos, shell)
			}
		}
	}
}

func TestTokenStdinLoginStoresARawTokenAndNeverPrintsIt(t *testing.T) {
	isolate(t)
	pipeToStdin(t, "  raw-access-token  \nignored second line\n")
	out, env, _ := run(t, "auth", "login", "--token-stdin")
	if env != nil {
		t.Fatalf("login: %v", env)
	}
	res := oneJSONLine(t, "token-stdin login", out)
	if res["stored"] != true || res["method"] != "token" || res["refreshable"] != false || res["expires_at"] != nil || res["userid"] != nil {
		t.Errorf("result = %v", res)
	}
	if strings.Contains(out, "raw-access-token") {
		t.Errorf("the token was printed: %s", out)
	}
	if c := storedCredentials(t); c.AccessToken != "raw-access-token" || c.Method != cliauth.MethodToken || c.RefreshToken != "" {
		t.Errorf("stored = %+v", c)
	}
}

func TestTokenStdinLoginWithNothingOnStdinIsAUsageErrorAndStoresNothing(t *testing.T) {
	isolate(t)
	pipeToStdin(t, "\n")
	_, env, _ := run(t, "auth", "login", "--token-stdin")
	wantUsage(t, env, "empty_token")
	if _, err := cliauth.Open(cliauth.ConfigDir()).Load(); !errors.Is(err, cliauth.ErrNotFound) {
		t.Errorf("something was stored: %v", err)
	}
}

func TestLoginRefusesFlagCombinationsThatContradictEachOther(t *testing.T) {
	isolate(t)
	pipeToStdin(t, "tok\n")
	for _, args := range [][]string{
		{"auth", "login", "--token-stdin", "--code", "abc"},
		{"auth", "login", "--token-stdin", "--print-url"},
		{"auth", "login", "--token-stdin", "--demo"},
		{"auth", "login", "--code", "abc", "--print-url"},
	} {
		_, env, _ := run(t, args...)
		wantUsage(t, env, "conflicting_flags")
	}
}

func TestLoginWithoutATerminalNamesTheVariableThatIsMissing(t *testing.T) {
	isolate(t)
	pipeToStdin(t, "")
	_, env, _ := run(t, "auth", "login", "--no-browser")
	wantUsage(t, env, "missing_client_id")
	if !strings.Contains(env.Hint, cliauth.EnvClientID) {
		t.Errorf("hint = %q", env.Hint)
	}

	t.Setenv(cliauth.EnvClientID, "cid")
	_, env, _ = run(t, "auth", "login", "--no-browser")
	wantUsage(t, env, "missing_client_secret")
	if !strings.Contains(env.Hint, cliauth.EnvClientSecret) {
		t.Errorf("hint = %q", env.Hint)
	}
}

func TestBareAuthCommandIsAUsageErrorListingTheSubcommands(t *testing.T) {
	isolate(t)
	_, env, _ := run(t, "auth")
	wantUsage(t, env, "missing_subcommand")
	for _, sub := range []string{"login", "status", "refresh", "logout"} {
		if !strings.Contains(env.Hint, "wcli auth "+sub) {
			t.Errorf("hint does not name %q: %s", sub, env.Hint)
		}
	}
}

func TestLoginWithABareCodeExchangesItAndStoresARefreshableGrant(t *testing.T) {
	isolate(t)
	pipeToStdin(t, "")
	t.Setenv(cliauth.EnvClientID, "cid")
	t.Setenv(cliauth.EnvClientSecret, "csecret")
	fake := startFake(t, func(path string, form url.Values) string { return tokenGrant("access-1", "refresh-1") })
	out, env, _ := run(t, "auth", "login", "--code", "the-code", "--demo", "--scopes", "user.info, user.metrics")
	if env != nil {
		t.Fatalf("login: %v", env)
	}
	sent := fake.last()
	if sent.Get("action") != "requesttoken" || sent.Get("grant_type") != "authorization_code" || sent.Get("code") != "the-code" ||
		sent.Get("redirect_uri") != cliauth.DefaultRedirectURI || sent.Get("client_id") != "cid" {
		t.Errorf("exchange form = %v", sent)
	}
	res := oneJSONLine(t, "login", out)
	if res["method"] != "oauth" || res["refreshable"] != true || res["userid"] != "42" || res["demo"] != true || res["expires_at"] == nil {
		t.Errorf("result = %v", res)
	}
	for _, secret := range []string{"access-1", "refresh-1", "csecret"} {
		if strings.Contains(out, secret) {
			t.Errorf("stdout carries %q: %s", secret, out)
		}
	}
	if c := storedCredentials(t); c.RefreshToken != "refresh-1" || c.ClientSecret != "csecret" || !c.Demo {
		t.Errorf("stored = %+v", c)
	}
}

func TestLoginReusesTheStoredClientSecretOnlyForTheSameClientID(t *testing.T) {
	isolate(t)
	pipeToStdin(t, "")
	saveCredentials(t, dueOAuthCredentials())
	fake := startFake(t, func(path string, form url.Values) string { return tokenGrant("access-1", "refresh-1") })
	if _, env, _ := run(t, "auth", "login", "--code", "the-code"); env != nil {
		t.Fatalf("re-login with stored client credentials: %v", env)
	}
	if sent := fake.last(); sent.Get("client_id") != "cid" || sent.Get("client_secret") != "csecret" {
		t.Errorf("exchange form = %v, want the stored client id and secret", sent)
	}

	before := fake.hits()
	_, env, _ := run(t, "auth", "login", "--code", "the-code", "--client-id", "another-app")
	wantUsage(t, env, "missing_client_secret")
	if fake.hits() != before {
		t.Error("the stored secret of one app was sent for another client id")
	}
}

func TestLoginWithACodeWithingsRefusesIsAnAuthErrorAndStoresNothing(t *testing.T) {
	isolate(t)
	pipeToStdin(t, "")
	t.Setenv(cliauth.EnvClientID, "cid")
	t.Setenv(cliauth.EnvClientSecret, "csecret")
	startFake(t, func(path string, form url.Values) string {
		return `{"status":503,"error":"Invalid Params: invalid code"}`
	})
	_, env, _ := run(t, "auth", "login", "--code", "stale-code")
	if env == nil || env.Kind != envelope.KindAuth || env.Reason != "code_exchange_failed" {
		t.Fatalf("env = %+v, want auth/code_exchange_failed", env)
	}
	if _, err := cliauth.Open(cliauth.ConfigDir()).Load(); !errors.Is(err, cliauth.ErrNotFound) {
		t.Errorf("something was stored after a failed exchange: %v", err)
	}
}

func TestLoginOnAPublicRedirectFinishesWithTheCodePastedOnStdin(t *testing.T) {
	isolate(t)
	pipeToStdin(t, "pasted-code\n")
	t.Setenv(cliauth.EnvClientID, "cid")
	t.Setenv(cliauth.EnvClientSecret, "csecret")
	fake := startFake(t, func(path string, form url.Values) string { return tokenGrant("access-1", "refresh-1") })
	out, env, _ := run(t, "auth", "login", "--no-browser", "--redirect-uri", "https://example.com/callback")
	if env != nil {
		t.Fatalf("login: %v", env)
	}
	if sent := fake.last(); sent.Get("code") != "pasted-code" || sent.Get("redirect_uri") != "https://example.com/callback" {
		t.Errorf("exchange form = %v", sent)
	}
	if res := oneJSONLine(t, "login", out); res["stored"] != true || res["scopes"] == nil {
		t.Errorf("result = %v", res)
	}
}

func TestLoopbackLoginThatNobodyApprovesTimesOutAsAnAuthError(t *testing.T) {
	isolate(t)
	pipeToStdin(t, "")
	t.Setenv(cliauth.EnvClientID, "cid")
	t.Setenv(cliauth.EnvClientSecret, "csecret")
	_, env, _ := run(t, "auth", "login", "--no-browser", "--login-timeout", "1", "--redirect-uri", freeLoopbackRedirect(t))
	if env == nil || env.Kind != envelope.KindAuth || env.Reason != "authorization_timeout" || !strings.Contains(env.Message, "1 seconds") {
		t.Fatalf("env = %+v, want auth/authorization_timeout", env)
	}
}

func TestPrintURLRemembersTheLoginSoThatCodeCanFinishIt(t *testing.T) {
	isolate(t)
	pipeToStdin(t, "")
	t.Setenv(cliauth.EnvClientID, "cid")
	out, env, _ := run(t, "auth", "login", "--print-url", "--demo", "--scopes", "user.info", "--redirect-uri", "https://example.com/cb")
	if env != nil {
		t.Fatalf("print-url without a client secret: %v", env)
	}
	res := oneJSONLine(t, "print-url", out)
	authorizeURL, _ := url.Parse(res["authorize_url"].(string))
	q := authorizeURL.Query()
	if q.Get("client_id") != "cid" || q.Get("mode") != "demo" || q.Get("scope") != "user.info" || q.Get("redirect_uri") != "https://example.com/cb" || q.Get("state") == "" {
		t.Errorf("authorize_url = %s", authorizeURL)
	}
	pending, ok := cliauth.LoadPending(cliauth.ConfigDir())
	if !ok || pending.State != q.Get("state") || pending.RedirectURI != "https://example.com/cb" || !pending.Demo || pending.ClientID != "cid" {
		t.Fatalf("pending = %+v, %v", pending, ok)
	}

	t.Setenv(cliauth.EnvClientID, "")
	t.Setenv(cliauth.EnvClientSecret, "csecret")
	fake := startFake(t, func(path string, form url.Values) string { return tokenGrant("access-1", "refresh-1") })
	redirected := "https://example.com/cb?code=the-code&state=" + url.QueryEscape(pending.State)
	out, env, _ = run(t, "auth", "login", "--code", redirected)
	if env != nil {
		t.Fatalf("finishing with --code: %v", env)
	}
	if sent := fake.last(); sent.Get("client_id") != "cid" || sent.Get("redirect_uri") != "https://example.com/cb" || sent.Get("code") != "the-code" {
		t.Errorf("exchange form = %v, want the client id and redirect URI remembered by --print-url", sent)
	}
	if res := oneJSONLine(t, "login", out); res["demo"] != true {
		t.Errorf("the demo flag of the pending login was lost: %v", res)
	}
	if _, ok := cliauth.LoadPending(cliauth.ConfigDir()); ok {
		t.Error("the pending login survived a successful login")
	}
}

func TestAuthRefreshRotatesTheStoredTokensAndPrintsNoSecret(t *testing.T) {
	isolate(t)
	fresh := dueOAuthCredentials()
	saveCredentials(t, fresh)
	fake := startFake(t, func(path string, form url.Values) string { return tokenGrant("access-new", "refresh-new") })
	out, env, _ := run(t, "auth", "refresh")
	if env != nil {
		t.Fatalf("refresh: %v", env)
	}
	if sent := fake.last(); sent.Get("grant_type") != "refresh_token" || sent.Get("refresh_token") != "refresh-old" {
		t.Errorf("refresh form = %v", sent)
	}
	res := oneJSONLine(t, "refresh", out)
	if res["refreshed"] != true || res["refreshable"] != true || res["method"] != "oauth" {
		t.Errorf("result = %v", res)
	}
	for _, secret := range []string{"access-new", "refresh-new", "refresh-old", "csecret"} {
		if strings.Contains(out, secret) {
			t.Errorf("stdout carries %q: %s", secret, out)
		}
	}
	if c := storedCredentials(t); c.AccessToken != "access-new" || c.RefreshToken != "refresh-new" {
		t.Errorf("stored = %+v", c)
	}
}

func TestAuthRefreshExplainsWhyThereIsNothingToRefresh(t *testing.T) {
	isolate(t)
	_, env, _ := run(t, "auth", "refresh")
	if env == nil || env.Kind != envelope.KindAuth || env.Reason != "no_credentials" {
		t.Fatalf("logged out: env = %+v", env)
	}
	saveCredentials(t, cliauth.Credentials{Method: cliauth.MethodToken, AccessToken: "raw"})
	_, env, _ = run(t, "auth", "refresh")
	if env == nil || env.Kind != envelope.KindAuth || env.Reason != "not_refreshable" {
		t.Fatalf("raw token: env = %+v", env)
	}
}

func TestLogoutRevokesAtWithingsWithASignedRequestThenDeletesLocally(t *testing.T) {
	isolate(t)
	saveCredentials(t, dueOAuthCredentials())
	var actions []string
	startFake(t, func(path string, form url.Values) string {
		actions = append(actions, form.Get("action"))
		if form.Get("action") == "getnonce" {
			return `{"status":0,"body":{"nonce":"nonce-1"}}`
		}
		if form.Get("nonce") != "nonce-1" || form.Get("userid") != "42" || form.Get("signature") != cliauth.Signature("csecret", "revoke", "cid", "nonce-1") {
			t.Errorf("revoke form = %v", form)
		}
		return `{"status":0,"body":{}}`
	})
	out, env, _ := run(t, "auth", "logout")
	if env != nil {
		t.Fatalf("logout: %v", env)
	}
	if res := oneJSONLine(t, "logout", out); res["revoked"] != true || res["removed"] != true || res["revoke_error"] != nil {
		t.Errorf("result = %v", res)
	}
	if got := strings.Join(actions, ","); got != "getnonce,revoke" {
		t.Errorf("requests = %s, want getnonce then revoke", got)
	}
	if _, err := cliauth.Open(cliauth.ConfigDir()).Load(); !errors.Is(err, cliauth.ErrNotFound) {
		t.Errorf("credentials survived logout: %v", err)
	}
}

func TestLogoutDeletesLocalCredentialsEvenWhenTheRevokeFails(t *testing.T) {
	isolate(t)
	saveCredentials(t, dueOAuthCredentials())
	startFake(t, func(path string, form url.Values) string { return `{"status":2555,"error":"nope"}` })
	out, env, _ := run(t, "auth", "logout")
	if env != nil {
		t.Fatalf("logout must succeed locally: %v", env)
	}
	res := oneJSONLine(t, "logout", out)
	if res["revoked"] != false || res["removed"] != true || res["revoke_error"] == nil || !strings.Contains(res["revoke_hint"].(string), "may still be valid") {
		t.Errorf("result = %v", res)
	}
	if _, err := cliauth.Open(cliauth.ConfigDir()).Load(); !errors.Is(err, cliauth.ErrNotFound) {
		t.Errorf("credentials survived logout: %v", err)
	}
}

func TestLogoutOfARawTokenSaysItCannotBeRevokedAndSendsNothing(t *testing.T) {
	isolate(t)
	saveCredentials(t, cliauth.Credentials{Method: cliauth.MethodToken, AccessToken: "raw"})
	fake := startFake(t, func(path string, form url.Values) string { return `{"status":0,"body":{}}` })
	out, env, _ := run(t, "auth", "logout")
	if env != nil {
		t.Fatalf("logout: %v", env)
	}
	res := oneJSONLine(t, "logout", out)
	if res["revoked"] != false || res["removed"] != true || !strings.Contains(res["revoke_hint"].(string), "raw token cannot be revoked") {
		t.Errorf("result = %v", res)
	}
	if fake.hits() != 0 {
		t.Errorf("%d request(s) sent for a token that cannot be revoked", fake.hits())
	}
}

func TestParseScopesSplitsOnCommasAndAnyWhitespace(t *testing.T) {
	if got := strings.Join(authflow.ParseScopes("user.info, user.metrics\tuser.activity\nuser.sleepevents"), "|"); got != "user.info|user.metrics|user.activity|user.sleepevents" {
		t.Errorf("parseScopes = %q", got)
	}
	if got := authflow.ParseScopes(" , "); len(got) != 0 {
		t.Errorf("parseScopes of separators only = %q", got)
	}
}

type oneByteAtATime struct {
	data []byte
	read int
}

func (r *oneByteAtATime) Read(p []byte) (int, error) {
	if len(p) > 1 {
		panic("readLine asked for more than one byte and would swallow later input")
	}
	if r.read >= len(r.data) {
		return 0, io.EOF
	}
	p[0] = r.data[r.read]
	r.read++
	return 1, nil
}

type failingReader struct{ err error }

func (r failingReader) Read([]byte) (int, error) { return 0, r.err }

func TestReadLineStopsAtTheNewlineAndLeavesTheRestForTheNextReader(t *testing.T) {
	input := &oneByteAtATime{data: []byte("client-id\nredirect-url")}
	if line, err := readLine(input); err != nil || line != "client-id" {
		t.Fatalf("first line = %q, %v", line, err)
	}
	if line, err := readLine(input); err != nil || line != "redirect-url" {
		t.Fatalf("last line without a newline = %q, %v", line, err)
	}
	failure := errors.New("stdin closed")
	if _, err := readLine(failingReader{err: failure}); !errors.Is(err, failure) {
		t.Errorf("err = %v, want the read failure", err)
	}
}

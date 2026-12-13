package authflow

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
	"github.com/withingscli/withings/internal/oauthtest"
)

func headless(t *testing.T, clientID, clientSecret string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv(cliauth.EnvConfigDir, dir)
	t.Setenv(cliauth.EnvKeyringBackend, "file")
	t.Setenv(cliauth.EnvRedirectURI, "")
	t.Setenv(cliauth.EnvAuthorizeURL, "")
	t.Setenv(cliauth.EnvToken, "")
	t.Setenv(cliauth.EnvClientID, clientID)
	t.Setenv(cliauth.EnvClientSecret, clientSecret)
	return dir
}

func wantEnvelope(t *testing.T, err error, kind envelope.Kind, reason string) *envelope.Error {
	t.Helper()
	e, ok := errors.AsType[*envelope.Error](err)
	if !ok {
		t.Fatalf("err = %v (%T), want an *envelope.Error", err, err)
	}
	if e.Kind != kind || e.Reason != reason {
		t.Fatalf("envelope = %s/%s (%s; hint %q), want %s/%s", e.Kind, e.Reason, e.Message, e.Hint, kind, reason)
	}
	return e
}

func wantMentions(t *testing.T, what, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%s %q does not mention %q", what, text, want)
		}
	}
}

func begin(t *testing.T) string {
	t.Helper()
	res, err := Begin(context.Background(), MCP, nil, false)
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	u, _ := url.Parse(res.AuthorizeURL)
	return u.Query().Get("state")
}

func landed(q url.Values) string { return cliauth.DefaultRedirectURI + "?" + q.Encode() }

func TestBeginWithoutAppCredentialsExplainsWhereToSetThem(t *testing.T) {
	oauthtest.Start(t)
	headless(t, "", "")
	_, err := Begin(context.Background(), MCP, nil, false)
	e := wantEnvelope(t, err, envelope.KindConfig, "missing_app_credentials")
	wantMentions(t, "hint", e.Hint, "WITHINGS_CLIENT_ID", "WITHINGS_CLIENT_SECRET", "MCP host", "wcli auth login",
		"https://developer.withings.com", "http://localhost:8989/callback")
}

func TestBeginReturnsTheAuthorizeURLAndInstructionsWithoutSecrets(t *testing.T) {
	oauthtest.Start(t)
	headless(t, "client-abc", "secret-xyz")
	res, err := Begin(context.Background(), MCP, []string{"user.info", "user.sleepevents"}, true)
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	u, err := url.Parse(res.AuthorizeURL)
	q := u.Query()
	if err != nil || u.Host != "account.withings.com" || q.Get("client_id") != "client-abc" || q.Get("mode") != "demo" ||
		q.Get("scope") != "user.info,user.sleepevents" || q.Get("redirect_uri") != cliauth.DefaultRedirectURI || q.Get("state") == "" {
		t.Errorf("authorize_url = %q", res.AuthorizeURL)
	}
	if res.RedirectURI != cliauth.DefaultRedirectURI {
		t.Errorf("redirect_uri = %q", res.RedirectURI)
	}
	exp, err := time.Parse(time.RFC3339, res.ExpiresAt)
	if err != nil || exp.Before(time.Now().Add(59*time.Minute)) || exp.After(time.Now().Add(61*time.Minute)) {
		t.Errorf("expires_at = %q, want RFC 3339 about an hour out", res.ExpiresAt)
	}
	wantMentions(t, "instructions", res.Instructions, "any device", "fail to load", "expected", "full address",
		"within 30 seconds", "withings_auth_complete", "redirect_url", res.ExpiresAt, "withings_auth_begin")
	raw, _ := json.Marshal(res)
	var keys map[string]any
	_ = json.Unmarshal(raw, &keys)
	if got := slices.Sorted(maps.Keys(keys)); !slices.Equal(got, []string{"authorize_url", "expires_at", "instructions", "redirect_uri"}) {
		t.Errorf("begin result keys = %v", got)
	}
	if strings.Contains(string(raw), "secret-xyz") {
		t.Errorf("begin result leaks the client secret: %s", raw)
	}
}

func TestBeginCLIInstructionsPointAtTheCompleteCommand(t *testing.T) {
	oauthtest.Start(t)
	headless(t, "client-abc", "secret-xyz")
	res, err := Begin(context.Background(), CLI, nil, false)
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	wantMentions(t, "CLI instructions", res.Instructions, "wcli auth complete", "within 30 seconds", "wcli auth begin")
}

func TestBeginHonorsTheRedirectURIOverride(t *testing.T) {
	oauthtest.Start(t)
	headless(t, "client-abc", "secret-xyz")
	t.Setenv(cliauth.EnvRedirectURI, "https://wcli.example.test/callback")
	res, err := Begin(context.Background(), MCP, nil, false)
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	if res.RedirectURI != "https://wcli.example.test/callback" || !strings.Contains(res.Instructions, "https://wcli.example.test/callback?code=") {
		t.Errorf("result = %+v", res)
	}
	t.Setenv(cliauth.EnvRedirectURI, "not a url")
	_, err = Begin(context.Background(), MCP, nil, false)
	e := wantEnvelope(t, err, envelope.KindConfig, "invalid_redirect_uri")
	wantMentions(t, "hint", e.Hint, "WITHINGS_REDIRECT_URI", cliauth.DefaultRedirectURI)
	_, err = Complete(context.Background(), MCP, landed(url.Values{"code": {"c"}, "state": {"s"}}))
	wantEnvelope(t, err, envelope.KindConfig, "invalid_redirect_uri")
	_, err = BeginOrResume(context.Background(), MCP)
	wantEnvelope(t, err, envelope.KindConfig, "invalid_redirect_uri")
}

func TestBeginWithAnUnwritableConfigDirIsAConfigError(t *testing.T) {
	oauthtest.Start(t)
	headless(t, "client-abc", "secret-xyz")
	blocker := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(cliauth.EnvConfigDir, filepath.Join(blocker, "config"))
	_, err := Begin(context.Background(), MCP, nil, false)
	e := wantEnvelope(t, err, envelope.KindConfig, "pending_save")
	wantMentions(t, "hint", e.Hint, "WITHINGS_CONFIG_DIR", "writable")
}

func TestCompleteReturnsTheLoginResultWithoutSecrets(t *testing.T) {
	fake := oauthtest.Start(t)
	headless(t, "client-abc", "secret-xyz")
	state := begin(t)
	res, err := Complete(context.Background(), MCP, landed(url.Values{"code": {"the-code"}, "state": {state}}))
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	raw, _ := json.Marshal(res)
	var got map[string]any
	_ = json.Unmarshal(raw, &got)
	if got["stored"] != true || got["backend"] != "encrypted-file" || got["method"] != "oauth" || got["userid"] != "363" ||
		got["refreshable"] != true || got["demo"] != false {
		t.Errorf("result = %s", raw)
	}
	if scopes, _ := got["scopes"].([]any); len(scopes) != 3 {
		t.Errorf("scopes = %v", got["scopes"])
	}
	if _, err := time.Parse(time.RFC3339, got["expires_at"].(string)); err != nil {
		t.Errorf("expires_at = %v: %v", got["expires_at"], err)
	}
	for _, secret := range append(fake.Issued(), "secret-xyz", "the-code") {
		if strings.Contains(string(raw), secret) {
			t.Errorf("complete result leaks %q: %s", secret, raw)
		}
	}
	forms := fake.TokenForms()
	if len(forms) != 1 || forms[0].Get("code") != "the-code" || forms[0].Get("client_secret") != "secret-xyz" ||
		forms[0].Get("redirect_uri") != cliauth.DefaultRedirectURI {
		t.Errorf("token forms = %v", forms)
	}
}

func TestStoredAppCredentialsKeepRefreshWorkingWithoutTheEnvironment(t *testing.T) {
	fake := oauthtest.Start(t)
	dir := headless(t, "client-abc", "secret-xyz")
	state := begin(t)
	if _, err := Complete(context.Background(), MCP, landed(url.Values{"code": {"c"}, "state": {state}})); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	t.Setenv(cliauth.EnvClientID, "")
	t.Setenv(cliauth.EnvClientSecret, "")
	if _, err := cliauth.ForceRefresh(context.Background(), cliauth.Open(dir)); err != nil {
		t.Fatalf("ForceRefresh without env app credentials: %v", err)
	}
	forms := fake.TokenForms()
	last := forms[len(forms)-1]
	if last.Get("grant_type") != "refresh_token" || last.Get("client_id") != "client-abc" || last.Get("client_secret") != "secret-xyz" {
		t.Errorf("refresh form = %v, want the stored app credentials", last)
	}
	if _, err := Begin(context.Background(), MCP, nil, false); err != nil {
		t.Errorf("Begin with only stored app credentials: %v", err)
	}
}

func TestCompleteErrorEnvelopes(t *testing.T) {
	cases := []struct {
		name   string
		setup  func(t *testing.T, fake *oauthtest.Server) string
		kind   envelope.Kind
		reason string
		hint   []string
	}{
		{"no begin", func(t *testing.T, _ *oauthtest.Server) string {
			return landed(url.Values{"code": {"c"}, "state": {"s"}})
		}, envelope.KindAuth, "no_pending_authorization", []string{"withings_auth_begin"}},
		{"state mismatch", func(t *testing.T, _ *oauthtest.Server) string {
			begin(t)
			return landed(url.Values{"code": {"c"}, "state": {"old"}})
		}, envelope.KindAuth, "state_mismatch", []string{"withings_auth_begin"}},
		{"denied", func(t *testing.T, _ *oauthtest.Server) string {
			return landed(url.Values{"error": {"access_denied"}, "state": {begin(t)}})
		}, envelope.KindAuth, "authorization_denied", []string{"withings_auth_begin"}},
		{"not a redirect address", func(t *testing.T, _ *oauthtest.Server) string {
			begin(t)
			return "done!"
		}, envelope.KindUsage, "invalid_redirect_url", []string{"address bar", "http://localhost:8989/callback?code="}},
		{"expired or reused code", func(t *testing.T, fake *oauthtest.Server) string {
			fake.RefuseTokens(503, "Invalid Params: invalid code")
			return landed(url.Values{"code": {"c"}, "state": {begin(t)}})
		}, envelope.KindAuth, "code_exchange_failed", []string{"30 seconds", "only once", "withings_auth_begin", "start over"}},
		{"Withings unavailable", func(t *testing.T, fake *oauthtest.Server) string {
			fake.RefuseTokens(522, "timeout")
			return landed(url.Values{"code": {"c"}, "state": {begin(t)}})
		}, envelope.KindAPI, "oauth_unavailable", []string{"retry"}},
		{"app changed since begin", func(t *testing.T, _ *oauthtest.Server) string {
			state := begin(t)
			t.Setenv(cliauth.EnvClientID, "other-app")
			return landed(url.Values{"code": {"c"}, "state": {state}})
		}, envelope.KindConfig, "app_credentials_changed", []string{"withings_auth_begin"}},
		{"app credentials removed since begin", func(t *testing.T, _ *oauthtest.Server) string {
			state := begin(t)
			t.Setenv(cliauth.EnvClientID, "")
			t.Setenv(cliauth.EnvClientSecret, "")
			return landed(url.Values{"code": {"c"}, "state": {state}})
		}, envelope.KindConfig, "missing_app_credentials", []string{"WITHINGS_CLIENT_SECRET"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := oauthtest.Start(t)
			headless(t, "client-abc", "secret-xyz")
			pasted := tc.setup(t, fake)
			_, err := Complete(context.Background(), MCP, pasted)
			e := wantEnvelope(t, err, tc.kind, tc.reason)
			wantMentions(t, "hint", e.Hint, tc.hint...)
		})
	}
}

func TestCompleteAfterThePendingLoginExpiredSaysToStartOver(t *testing.T) {
	oauthtest.Start(t)
	dir := headless(t, "client-abc", "secret-xyz")
	state := begin(t)
	p, ok := cliauth.LoadPending(dir)
	if !ok {
		t.Fatal("no pending login after Begin")
	}
	p.CreatedAt = time.Now().Add(-61 * time.Minute)
	if err := cliauth.SavePending(dir, p); err != nil {
		t.Fatal(err)
	}
	_, err := Complete(context.Background(), MCP, landed(url.Values{"code": {"c"}, "state": {state}}))
	e := wantEnvelope(t, err, envelope.KindAuth, "authorization_expired")
	wantMentions(t, "hint", e.Hint, "withings_auth_begin", "1 hour", "30 seconds")
}

func TestCompleteThatCannotSaveIsACredentialSaveError(t *testing.T) {
	oauthtest.Start(t)
	dir := headless(t, "client-abc", "secret-xyz")
	state := begin(t)
	if err := os.Mkdir(filepath.Join(dir, "credentials.enc"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "credentials.enc", "occupied"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Complete(context.Background(), MCP, landed(url.Values{"code": {"c"}, "state": {state}}))
	wantEnvelope(t, err, envelope.KindConfig, "credential_save")
}

func TestBeginOrResumeHandsOutTheLiveLoginWhateverItsScopes(t *testing.T) {
	oauthtest.Start(t)
	headless(t, "client-abc", "secret-xyz")
	chosen, err := Begin(context.Background(), MCP, []string{"user.sleepevents"}, false)
	if err != nil {
		t.Fatal(err)
	}
	offered, err := BeginOrResume(context.Background(), MCP)
	if err != nil {
		t.Fatal(err)
	}
	if offered != chosen {
		t.Errorf("offered %+v, want the live login %+v", offered, chosen)
	}
}

func TestBeginOrResumeBeginsWhenNoLoginIsLiveAndConcurrentCallersShareIt(t *testing.T) {
	oauthtest.Start(t)
	headless(t, "client-abc", "secret-xyz")
	const callers = 8
	results := make([]BeginResult, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Go(func() {
			res, err := BeginOrResume(context.Background(), MCP)
			if err != nil {
				t.Errorf("BeginOrResume: %v", err)
			}
			results[i] = res
		})
	}
	wg.Wait()
	for _, r := range results[1:] {
		if r.AuthorizeURL != results[0].AuthorizeURL {
			t.Fatalf("concurrent callers got different links: %q and %q", results[0].AuthorizeURL, r.AuthorizeURL)
		}
	}
	if results[0].AuthorizeURL == "" {
		t.Fatal("no link was begun")
	}
}

func TestBeginOrResumeWithoutAppCredentialsFails(t *testing.T) {
	oauthtest.Start(t)
	headless(t, "", "")
	_, err := BeginOrResume(context.Background(), MCP)
	wantEnvelope(t, err, envelope.KindConfig, "missing_app_credentials")
}

func TestHeadlessLoginWorksFromAHomeDirectoryWithAReadOnlyWorkingDirectory(t *testing.T) {
	oauthtest.Start(t)
	headless(t, "client-abc", "secret-xyz")
	home := t.TempDir()
	t.Setenv(cliauth.EnvConfigDir, "")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("AppData", filepath.Join(home, "AppData"))
	readOnly := t.TempDir()
	if err := os.Chmod(readOnly, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(readOnly, 0o700) })
	t.Chdir(readOnly)

	state := begin(t)
	if _, err := Complete(context.Background(), MCP, landed(url.Values{"code": {"c"}, "state": {state}})); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	dir := cliauth.ConfigDir()
	if rel, err := filepath.Rel(home, dir); err != nil || strings.HasPrefix(rel, "..") {
		t.Fatalf("config dir %q is not under HOME %q", dir, home)
	}
	if _, err := os.Stat(filepath.Join(dir, "credentials.enc")); err != nil {
		t.Errorf("credentials were not stored under HOME: %v", err)
	}
	entries, _ := os.ReadDir(readOnly)
	if len(entries) != 0 && runtime.GOOS != "windows" {
		t.Errorf("files were written to the working directory: %v", entries)
	}
}

func TestParseScopesAcceptsCommasAndWhitespace(t *testing.T) {
	if got := ParseScopes(" user.info, user.metrics\tuser.activity\n"); !slices.Equal(got, []string{"user.info", "user.metrics", "user.activity"}) {
		t.Errorf("ParseScopes = %v", got)
	}
	if got := ParseScopes("  "); len(got) != 0 {
		t.Errorf("ParseScopes of blanks = %v", got)
	}
}

func TestLoginResultHasNoSecretsAndNullsWhatIsUnknown(t *testing.T) {
	res := LoginResult(cliauth.Credentials{Method: cliauth.MethodToken, AccessToken: "raw"}, "keyring")
	raw, _ := json.Marshal(res)
	if string(raw) != `{"backend":"keyring","demo":false,"expires_at":null,"method":"token","refreshable":false,"scopes":[],"stored":true,"userid":null}` {
		t.Errorf("LoginResult = %s", raw)
	}
}

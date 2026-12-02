package cliauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/withingscli/withings/internal/envelope"
)

// fakeWithings is an httptest stand-in for wbsapi.withings.net. Each handler
// receives the parsed form and returns the wrapper status, body and error
// string Withings would send (always over HTTP 200, as the real API does).
type fakeWithings struct {
	t      *testing.T
	mu     sync.Mutex
	token  func(form url.Values) (status int, body any, errMsg string)
	nonce  func(form url.Values) (status int, body any, errMsg string)
	tokens atomic.Int32 // requests to /v2/oauth2
}

// newFakeWithings starts the fake, points the package endpoints at it, and
// isolates credentials in a temp dir on the encrypted-file backend so no test
// can reach the network or a real keyring.
func newFakeWithings(t *testing.T) *fakeWithings {
	t.Helper()
	f := &fakeWithings{t: t}
	mux := http.NewServeMux()
	serve := func(pick func() func(url.Values) (int, any, string)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				t.Errorf("%s: method = %s, want POST", r.URL.Path, r.Method)
			}
			if ct := r.Header.Get("Content-Type"); ct != "application/x-www-form-urlencoded" {
				t.Errorf("%s: Content-Type = %q", r.URL.Path, ct)
			}
			if r.URL.RawQuery != "" {
				t.Errorf("%s: parameters leaked into the query string: %q", r.URL.Path, r.URL.RawQuery)
			}
			if err := r.ParseForm(); err != nil {
				t.Errorf("ParseForm: %v", err)
			}
			h := pick()
			if h == nil {
				t.Errorf("unexpected request to %s", r.URL.Path)
				http.Error(w, "unexpected", http.StatusInternalServerError)
				return
			}
			status, body, errMsg := h(r.PostForm)
			out := map[string]any{"status": status, "body": body}
			if body == nil {
				out["body"] = map[string]any{}
			}
			if errMsg != "" {
				out["error"] = errMsg
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(out) // HTTP 200 even for errors
		}
	}
	mux.HandleFunc("/v2/oauth2", serve(func() func(url.Values) (int, any, string) {
		f.tokens.Add(1)
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.token
	}))
	mux.HandleFunc("/v2/signature", serve(func() func(url.Values) (int, any, string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.nonce
	}))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	origToken, origSig, origAuth := tokenURL, signatureURL, authorizeURL
	tokenURL, signatureURL = srv.URL+"/v2/oauth2", srv.URL+"/v2/signature"
	authorizeURL = srv.URL + "/oauth2_user/authorize2"
	t.Cleanup(func() { tokenURL, signatureURL, authorizeURL = origToken, origSig, origAuth })

	t.Setenv(EnvConfigDir, t.TempDir())
	t.Setenv(EnvKeyringBackend, "file")
	t.Setenv(EnvToken, "")
	return f
}

func tokenOK(access, refresh string) (int, any, string) {
	return 0, map[string]any{
		"userid": 363, "access_token": access, "refresh_token": refresh,
		"expires_in": 10800, "scope": "user.info,user.metrics", "token_type": "Bearer",
	}, ""
}

func expiredCreds() Credentials {
	return Credentials{
		Method: MethodOAuth, UserID: "363",
		AccessToken: "old-access", RefreshToken: "old-refresh",
		Expiry:   time.Now().Add(-time.Minute),
		ClientID: "cid", ClientSecret: "csecret",
		SavedAt: time.Now().Add(-3 * time.Hour),
	}
}

func testStore(t *testing.T) Store {
	t.Helper()
	s := Open(ConfigDir())
	if s.Backend() != "encrypted-file" {
		t.Fatalf("test store backend = %q; tests must never use a real keyring", s.Backend())
	}
	return s
}

func mustSave(t *testing.T, s Store, c Credentials) {
	t.Helper()
	if err := s.Save(c); err != nil {
		t.Fatalf("Save: %v", err)
	}
}

func wantEnvelope(t *testing.T, err error, kind envelope.Kind, reason string) *envelope.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("expected a %s/%s error, got nil", kind, reason)
	}
	env := Envelope(err)
	if env.Kind != kind || env.Reason != reason {
		t.Fatalf("envelope = %s/%s (%s), want %s/%s", env.Kind, env.Reason, env.Message, kind, reason)
	}
	if env.Hint == "" {
		t.Errorf("%s/%s has no hint", kind, reason)
	}
	return env
}

func TestExchangeCode(t *testing.T) {
	f := newFakeWithings(t)
	var got url.Values
	f.token = func(form url.Values) (int, any, string) {
		got = form
		return tokenOK("new-access", "new-refresh")
	}

	before := time.Now()
	creds, err := ExchangeCode(context.Background(), "cid", "csecret", "the-code", "http://localhost:8989/callback")
	if err != nil {
		t.Fatalf("ExchangeCode: %v", err)
	}
	want := url.Values{
		"action": {"requesttoken"}, "grant_type": {"authorization_code"},
		"client_id": {"cid"}, "client_secret": {"csecret"},
		"code": {"the-code"}, "redirect_uri": {"http://localhost:8989/callback"},
	}
	if got.Encode() != want.Encode() {
		t.Errorf("token request form = %v, want %v", got, want)
	}
	if creds.Method != MethodOAuth || creds.AccessToken != "new-access" || creds.RefreshToken != "new-refresh" {
		t.Errorf("unexpected tokens in %+v", creds)
	}
	if creds.UserID != "363" {
		t.Errorf("UserID = %q, want 363 (numeric userid must be accepted)", creds.UserID)
	}
	if strings.Join(creds.Scopes, " ") != "user.info user.metrics" {
		t.Errorf("Scopes = %v, want the comma-separated grant split", creds.Scopes)
	}
	if d := creds.Expiry.Sub(before); d < 10799*time.Second || d > 10801*time.Second+time.Minute {
		t.Errorf("Expiry is %s from now, want ~3h", d)
	}
	if creds.ClientID != "cid" || creds.ClientSecret != "csecret" {
		t.Error("client credentials must be kept with the tokens: every refresh needs them")
	}
}

func TestExchangeAcceptsStringUserID(t *testing.T) {
	f := newFakeWithings(t)
	f.token = func(url.Values) (int, any, string) {
		return 0, map[string]any{"userid": "12345", "access_token": "a", "refresh_token": "r", "expires_in": "10800"}, ""
	}
	creds, err := ExchangeCode(context.Background(), "cid", "cs", "code", DefaultRedirectURI)
	if err != nil {
		t.Fatalf("ExchangeCode: %v", err)
	}
	if creds.UserID != "12345" {
		t.Errorf("UserID = %q, want 12345", creds.UserID)
	}
}

// Withings reports failures as HTTP 200 with a non-zero wrapper status.
func TestWrappedNonZeroStatusIsAnError(t *testing.T) {
	f := newFakeWithings(t)
	f.token = func(url.Values) (int, any, string) { return 503, nil, "Invalid Params: invalid code" }

	_, err := ExchangeCode(context.Background(), "cid", "cs", "stale-code", DefaultRedirectURI)
	apiErr, ok := errors.AsType[*APIError](err)
	if !ok {
		t.Fatalf("err = %v (%T), want *APIError", err, err)
	}
	if apiErr.Status != 503 || apiErr.HTTPStatus != http.StatusOK || !strings.Contains(apiErr.Error(), "invalid code") {
		t.Errorf("APIError = %+v", apiErr)
	}
	env := wantEnvelope(t, err, envelope.KindAuth, "code_exchange_failed")
	if !strings.Contains(env.Hint, "'withings auth login'") {
		t.Errorf("hint %q does not name the next command", env.Hint)
	}
}

func TestStatusZeroWithoutAccessTokenIsAnError(t *testing.T) {
	f := newFakeWithings(t)
	f.token = func(url.Values) (int, any, string) { return 0, map[string]any{}, "" }
	if _, err := ExchangeCode(context.Background(), "cid", "cs", "code", DefaultRedirectURI); err == nil {
		t.Fatal("a response with no access_token must not be treated as success")
	}
}

func TestTransientStatusesAreNotAuthErrors(t *testing.T) {
	for status, kind := range map[int]envelope.Kind{522: envelope.KindAPI, 601: envelope.KindRateLimit} {
		f := newFakeWithings(t)
		store := testStore(t)
		mustSave(t, store, expiredCreds())
		f.token = func(url.Values) (int, any, string) { return status, nil, "" }

		_, err := StoredAccessToken(context.Background(), store)
		env := Envelope(err)
		if err == nil || env.Kind != kind {
			t.Errorf("status %d: envelope kind = %v, want %s (a transient failure must not demand a new login)", status, env, kind)
		}
		if got, _ := store.Load(); got.RefreshToken != "old-refresh" {
			t.Errorf("status %d: stored refresh token changed to %q", status, got.RefreshToken)
		}
	}
}

// The rotated refresh token must be on disk by the time the new access token
// is handed out.
func TestRefreshRotationIsPersisted(t *testing.T) {
	f := newFakeWithings(t)
	store := testStore(t)
	mustSave(t, store, expiredCreds())
	var got url.Values
	f.token = func(form url.Values) (int, any, string) {
		got = form
		return tokenOK("access-2", "refresh-2")
	}

	tok, err := StoredAccessToken(context.Background(), store)
	if err != nil {
		t.Fatalf("StoredAccessToken: %v", err)
	}
	want := url.Values{
		"action": {"requesttoken"}, "grant_type": {"refresh_token"},
		"client_id": {"cid"}, "client_secret": {"csecret"}, "refresh_token": {"old-refresh"},
	}
	if got.Encode() != want.Encode() {
		t.Errorf("refresh form = %v, want %v", got, want)
	}
	if tok.AccessToken != "access-2" || tok.Source != "encrypted-file" || tok.UserID != "363" {
		t.Errorf("Token = %+v", tok)
	}
	// Re-open from disk: a fresh process must see the rotated pair.
	onDisk, err := Open(ConfigDir()).Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if onDisk.RefreshToken != "refresh-2" || onDisk.AccessToken != "access-2" {
		t.Errorf("persisted tokens = %q/%q, want access-2/refresh-2", onDisk.AccessToken, onDisk.RefreshToken)
	}
	if !onDisk.Expiry.After(time.Now().Add(2 * time.Hour)) {
		t.Errorf("persisted expiry %s was not advanced", onDisk.Expiry)
	}

	// The fresh token is now reused without another network call.
	f.token = nil
	if tok2, err := StoredAccessToken(context.Background(), store); err != nil || tok2.AccessToken != "access-2" {
		t.Errorf("second resolve = %+v, %v; want cached access-2", tok2, err)
	}
}

func TestRefreshHappensInsideTheWindowOnly(t *testing.T) {
	now := time.Now()
	c := expiredCreds()
	for _, tc := range []struct {
		left time.Duration
		want bool
	}{{-time.Hour, true}, {30 * time.Second, true}, {59 * time.Second, true}, {2 * time.Minute, false}, {3 * time.Hour, false}} {
		c.Expiry = now.Add(tc.left)
		if got := NeedsRefresh(c, now); got != tc.want {
			t.Errorf("NeedsRefresh with %s left = %v, want %v", tc.left, got, tc.want)
		}
	}
	c.RefreshToken = ""
	c.Expiry = now.Add(-time.Hour)
	if NeedsRefresh(c, now) {
		t.Error("credentials without a refresh token cannot need a refresh")
	}
}

func TestExpiredRefreshTokenIsAnAuthErrorWithLoginHint(t *testing.T) {
	f := newFakeWithings(t)
	store := testStore(t)
	mustSave(t, store, expiredCreds())
	f.token = func(url.Values) (int, any, string) {
		return 401, nil, "XRequestID: Not provided invalid_token: The refresh token has expired"
	}

	_, err := AccessToken(context.Background())
	env, ok := errors.AsType[*envelope.Error](err)
	if !ok {
		t.Fatalf("AccessToken err = %v (%T), want *envelope.Error", err, err)
	}
	if env.Kind != envelope.KindAuth || env.Code != envelope.ExitAuth || env.Reason != "refresh_token_rejected" {
		t.Errorf("envelope = %+v, want auth/refresh_token_rejected", env)
	}
	if !strings.Contains(env.Hint, "'withings auth login'") {
		t.Errorf("hint %q must name 'withings auth login'", env.Hint)
	}
	if got, _ := store.Load(); got.RefreshToken != "old-refresh" || got.AccessToken != "old-access" {
		t.Error("a rejected refresh must leave the stored credentials untouched")
	}
}

func TestConcurrentResolversRefreshOnce(t *testing.T) {
	f := newFakeWithings(t)
	store := testStore(t)
	mustSave(t, store, expiredCreds())
	f.token = func(form url.Values) (int, any, string) {
		if rt := form.Get("refresh_token"); rt != "old-refresh" {
			return 401, nil, "refresh token already used: " + rt
		}
		time.Sleep(20 * time.Millisecond) // widen the race window
		return tokenOK("access-2", "refresh-2")
	}

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Go(func() {
			tok, err := StoredAccessToken(context.Background(), Open(ConfigDir()))
			if err == nil && tok.AccessToken != "access-2" {
				err = fmt.Errorf("got access token %q", tok.AccessToken)
			}
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent resolver failed: %v", err)
		}
	}
	if n := f.tokens.Load(); n != 1 {
		t.Errorf("token endpoint hit %d times, want exactly 1 (rotation makes extra refreshes fatal)", n)
	}
}

// If the lock fails to exclude another process and Withings rejects our
// (already rotated) refresh token, the winner's saved credentials are adopted.
func TestLostRefreshRaceAdoptsTheWinnersCredentials(t *testing.T) {
	f := newFakeWithings(t)
	store := testStore(t)
	mustSave(t, store, expiredCreds())
	f.token = func(url.Values) (int, any, string) {
		winner := expiredCreds()
		winner.AccessToken, winner.RefreshToken = "winner-access", "winner-refresh"
		winner.Expiry = time.Now().Add(3 * time.Hour)
		mustSave(t, store, winner) // "another process" rotates mid-flight
		return 401, nil, "invalid refresh_token"
	}

	tok, err := StoredAccessToken(context.Background(), store)
	if err != nil {
		t.Fatalf("StoredAccessToken: %v", err)
	}
	if tok.AccessToken != "winner-access" {
		t.Errorf("AccessToken = %q, want the winner's", tok.AccessToken)
	}
}

func TestForceRefresh(t *testing.T) {
	f := newFakeWithings(t)
	store := testStore(t)
	fresh := expiredCreds()
	fresh.Expiry = time.Now().Add(2 * time.Hour) // not due
	mustSave(t, store, fresh)
	f.token = func(url.Values) (int, any, string) { return tokenOK("access-2", "refresh-2") }

	creds, err := ForceRefresh(context.Background(), store)
	if err != nil || creds.RefreshToken != "refresh-2" {
		t.Fatalf("ForceRefresh = %+v, %v", creds, err)
	}

	mustSave(t, store, Credentials{Method: MethodToken, AccessToken: "raw"})
	_, err = ForceRefresh(context.Background(), store)
	wantEnvelope(t, err, envelope.KindAuth, "not_refreshable")
}

func TestAccessTokenSources(t *testing.T) {
	newFakeWithings(t) // any network call fails the test
	_, err := AccessToken(context.Background())
	env := wantEnvelope(t, err, envelope.KindAuth, "no_credentials")
	if !strings.Contains(env.Hint, "'withings auth login'") {
		t.Errorf("hint = %q", env.Hint)
	}

	store := testStore(t)
	mustSave(t, store, Credentials{Method: MethodToken, AccessToken: "raw-token"})
	if tok, err := AccessToken(context.Background()); err != nil || tok.AccessToken != "raw-token" || tok.Source != "encrypted-file" {
		t.Errorf("stored raw token: %+v, %v", tok, err)
	}

	t.Setenv(EnvToken, "env-token")
	if tok, err := AccessToken(context.Background()); err != nil || tok.AccessToken != "env-token" || tok.Source != "env" {
		t.Errorf("env override: %+v, %v", tok, err)
	}
}

func TestStatusNeverContainsSecrets(t *testing.T) {
	newFakeWithings(t)
	c := expiredCreds()
	c.Scopes = []string{"user.info"}
	mustSave(t, testStore(t), c)

	st := CurrentStatus()
	b, _ := json.Marshal(st)
	for _, secret := range []string{c.AccessToken, c.RefreshToken, c.ClientSecret} {
		if strings.Contains(string(b), secret) {
			t.Errorf("status leaks %q: %s", secret, b)
		}
	}
	if !st.Authenticated || st.UserID == nil || *st.UserID != "363" || !st.Expired || !st.Refreshable || st.Backend != "encrypted-file" {
		t.Errorf("status = %s", b)
	}
}

func TestAuthorizeURL(t *testing.T) {
	newFakeWithings(t)
	u, err := url.Parse(AuthorizeURL("cid", "http://localhost:8989/callback", "st", []string{"user.info", "user.metrics"}, true))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	for k, want := range map[string]string{
		"response_type": "code", "client_id": "cid", "state": "st",
		"scope": "user.info,user.metrics", "redirect_uri": "http://localhost:8989/callback", "mode": "demo",
	} {
		if q.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, q.Get(k), want)
		}
	}
	if q.Has("client_secret") {
		t.Error("the client secret must never appear in the authorize URL")
	}
	plain, _ := url.Parse(AuthorizeURL("cid", DefaultRedirectURI, "st", nil, false))
	if plain.Query().Has("mode") || plain.Query().Get("scope") != strings.Join(DefaultScopes, ",") {
		t.Errorf("default authorize URL query = %v", plain.Query())
	}
}

func freePort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	return port
}

func TestLoopbackLoginRejectsStateMismatch(t *testing.T) {
	f := newFakeWithings(t)
	f.token = func(form url.Values) (int, any, string) {
		if form.Get("code") != "good-code" {
			t.Errorf("exchanged code %q; a forged callback's code must never be exchanged", form.Get("code"))
		}
		return tokenOK("access-1", "refresh-1")
	}
	redirect := "http://127.0.0.1:" + freePort(t) + "/callback"

	get := func(query string) int {
		resp, err := http.Get(redirect + "?" + query)
		if err != nil {
			t.Errorf("callback GET: %v", err)
			return 0
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	creds, err := Login(ctx, LoginOptions{
		ClientID: "cid", ClientSecret: "cs", RedirectURI: redirect, Demo: true,
		// Stands in for the browser: by the time this runs the listener is up.
		OpenBrowser: func(authURL string) error {
			u, _ := url.Parse(authURL)
			state := u.Query().Get("state")
			if state == "" || u.Query().Get("redirect_uri") != redirect {
				t.Errorf("authorize URL query = %v", u.Query())
			}
			go func() {
				if code := get("code=evil-code&state=forged"); code != http.StatusBadRequest {
					t.Errorf("forged-state callback got HTTP %d, want 400", code)
				}
				if code := get("error=access_denied&state=forged"); code != http.StatusBadRequest {
					t.Errorf("forged-state error callback got HTTP %d, want 400", code)
				}
				if code := get("code=good-code&state=" + url.QueryEscape(state)); code != http.StatusOK {
					t.Errorf("genuine callback got HTTP %d, want 200", code)
				}
			}()
			return nil
		},
	})
	if err != nil {
		t.Fatalf("Login: %v (forged callbacks must be ignored, not abort the login)", err)
	}
	if creds.AccessToken != "access-1" || !creds.Demo || creds.RedirectURI != redirect {
		t.Errorf("creds = %+v", creds)
	}
	if n := f.tokens.Load(); n != 1 {
		t.Errorf("token endpoint hit %d times, want 1", n)
	}
}

func TestLoopbackLoginTimesOutWithOnlyForgedCallbacks(t *testing.T) {
	newFakeWithings(t) // an exchange attempt fails the test
	redirect := "http://127.0.0.1:" + freePort(t) + "/callback"
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err := Login(ctx, LoginOptions{
		ClientID: "cid", ClientSecret: "cs", RedirectURI: redirect,
		OpenBrowser: func(string) error {
			go func() {
				if resp, err := http.Get(redirect + "?code=evil&state=forged"); err == nil {
					resp.Body.Close()
				}
			}()
			return nil
		},
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Login err = %v, want context deadline exceeded", err)
	}
}

func TestLoopbackLoginDenied(t *testing.T) {
	newFakeWithings(t)
	redirect := "http://127.0.0.1:" + freePort(t) + "/callback"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := Login(ctx, LoginOptions{
		ClientID: "cid", ClientSecret: "cs", RedirectURI: redirect,
		OpenBrowser: func(authURL string) error {
			u, _ := url.Parse(authURL)
			go func() {
				if resp, err := http.Get(redirect + "?error=access_denied&state=" + url.QueryEscape(u.Query().Get("state"))); err == nil {
					resp.Body.Close()
				}
			}()
			return nil
		},
	})
	wantEnvelope(t, err, envelope.KindAuth, "authorization_denied")
}

func TestLoopbackListenFailure(t *testing.T) {
	newFakeWithings(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	_, err = Login(context.Background(), LoginOptions{ClientID: "cid", ClientSecret: "cs", RedirectURI: "http://localhost:" + port + "/callback"})
	wantEnvelope(t, err, envelope.KindConfig, "callback_listen_failed")
}

// A public https redirect cannot be served locally: the user pastes the URL
// their browser landed on.
func TestPastedRedirectLogin(t *testing.T) {
	const redirect = "https://example.com/withings/callback"
	for _, tc := range []struct {
		name   string
		paste  func(state string) string
		reason string // "" = success
		kind   envelope.Kind
	}{
		{"full url", func(s string) string { return redirect + "?code=pasted-code&state=" + s + "\n" }, "", ""},
		{"bare code", func(string) string { return "pasted-code\r\n" }, "", ""},
		{"wrong state", func(string) string { return redirect + "?code=pasted-code&state=forged\n" }, "state_mismatch", envelope.KindAuth},
		{"nothing pasted", func(string) string { return "" }, "no_authorization_code", envelope.KindUsage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeWithings(t)
			f.token = func(form url.Values) (int, any, string) {
				if form.Get("code") != "pasted-code" || form.Get("redirect_uri") != redirect {
					t.Errorf("exchange form = %v", form)
				}
				return tokenOK("access-1", "refresh-1")
			}
			pr, pw := io.Pipe()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			creds, err := Login(ctx, LoginOptions{
				ClientID: "cid", ClientSecret: "cs", RedirectURI: redirect, Paste: pr,
				OpenBrowser: func(authURL string) error {
					u, _ := url.Parse(authURL)
					go func() {
						_, _ = io.WriteString(pw, tc.paste(u.Query().Get("state")))
						pw.Close()
					}()
					return nil
				},
			})
			if tc.reason != "" {
				wantEnvelope(t, err, tc.kind, tc.reason)
				if f.tokens.Load() != 0 {
					t.Error("no code may be exchanged after a rejected paste")
				}
				return
			}
			if err != nil || creds.AccessToken != "access-1" {
				t.Fatalf("Login = %+v, %v", creds, err)
			}
		})
	}
}

func TestParseRedirect(t *testing.T) {
	if _, err := ParseRedirect("http://localhost:8989/callback?code=c&state=other", "expected"); !errors.Is(err, ErrStateMismatch) {
		t.Errorf("mismatched state: err = %v, want ErrStateMismatch", err)
	}
	// State is checked before the error parameter, so a forged denial is a
	// state mismatch rather than a believable "denied".
	if _, err := ParseRedirect("http://localhost:8989/callback?error=access_denied&state=other", "expected"); !errors.Is(err, ErrStateMismatch) {
		t.Errorf("forged denial: err = %v, want ErrStateMismatch", err)
	}
	if code, err := ParseRedirect(" http://localhost:8989/callback?code=c1&state=expected ", "expected"); err != nil || code != "c1" {
		t.Errorf("valid redirect = %q, %v", code, err)
	}
	if _, err := ParseRedirect("http://localhost:8989/callback?state=expected", "expected"); !errors.Is(err, ErrNoCode) {
		t.Errorf("missing code: err = %v, want ErrNoCode", err)
	}
}

func TestLoopbackDetection(t *testing.T) {
	for uri, want := range map[string]bool{
		"http://localhost:8989/callback": true,
		"http://127.0.0.1:3000/":         true,
		"http://[::1]:3000/cb":           true,
		"https://localhost:8989/cb":      false, // we cannot terminate TLS
		"https://example.com/cb":         false,
		"http://example.com/cb":          false,
	} {
		if _, _, ok := Loopback(uri); ok != want {
			t.Errorf("Loopback(%q) = %v, want %v", uri, ok, want)
		}
	}
	if port, path, _ := Loopback("http://localhost:8989/callback"); port != "8989" || path != "/callback" {
		t.Errorf("port, path = %q, %q", port, path)
	}
}

func TestRevokeSignsWithNonce(t *testing.T) {
	f := newFakeWithings(t)
	c := expiredCreds()
	var nonceForm, revokeForm url.Values
	f.nonce = func(form url.Values) (int, any, string) {
		nonceForm = form
		return 0, map[string]any{"nonce": "nonce-123"}, ""
	}
	f.token = func(form url.Values) (int, any, string) {
		revokeForm = form
		return 0, nil, ""
	}
	if err := Revoke(context.Background(), c); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	ts := nonceForm.Get("timestamp")
	if nonceForm.Get("action") != "getnonce" || nonceForm.Get("client_id") != "cid" || ts == "" ||
		nonceForm.Get("signature") != sign("csecret", "getnonce", "cid", ts) {
		t.Errorf("getnonce form = %v", nonceForm)
	}
	want := url.Values{
		"action": {"revoke"}, "client_id": {"cid"}, "userid": {"363"},
		"nonce": {"nonce-123"}, "signature": {sign("csecret", "revoke", "cid", "nonce-123")},
	}
	if revokeForm.Encode() != want.Encode() {
		t.Errorf("revoke form = %v, want %v", revokeForm, want)
	}
	for _, form := range []url.Values{nonceForm, revokeForm} {
		if strings.Contains(form.Encode(), "csecret") {
			t.Error("signed requests must not carry the client secret itself")
		}
	}
	// Known-answer check of the HMAC-SHA256 hex signature over "a,b,c".
	// (value from: printf 'a,b,c' | openssl dgst -sha256 -hmac key)
	if got, want := sign("key", "a", "b", "c"), "3572e56e8924f5dcd67b9bfb6fcb70bd566303ae34595867aa8bfdcaadc74f6a"; got != want {
		t.Errorf("sign = %q, want %q", got, want)
	}

	f.token = func(url.Values) (int, any, string) { return 401, nil, "nope" }
	wantEnvelope(t, Revoke(context.Background(), c), envelope.KindAPI, "revoke_failed")
	wantEnvelope(t, Revoke(context.Background(), Credentials{Method: MethodToken, AccessToken: "raw"}), envelope.KindAuth, "not_revocable")
}

func TestPendingRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if _, ok := LoadPending(dir); ok {
		t.Fatal("empty dir must have no pending login")
	}
	p := Pending{State: "st", ClientID: "cid", RedirectURI: DefaultRedirectURI, Scopes: DefaultScopes, Demo: true, CreatedAt: time.Now()}
	if err := SavePending(dir, p); err != nil {
		t.Fatal(err)
	}
	got, ok := LoadPending(dir)
	if !ok || got.State != "st" || !got.Demo || got.RedirectURI != DefaultRedirectURI {
		t.Errorf("LoadPending = %+v, %v", got, ok)
	}
	p.CreatedAt = time.Now().Add(-2 * pendingTTL)
	_ = SavePending(dir, p)
	if _, ok := LoadPending(dir); ok {
		t.Error("a stale pending login must be ignored")
	}
	ClearPending(dir)
	if _, ok := LoadPending(dir); ok {
		t.Error("ClearPending did not remove the pending login")
	}
}

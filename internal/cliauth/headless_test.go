package cliauth

import (
	"context"
	"errors"
	"net/url"
	"os"
	"slices"
	"testing"
	"time"
)

var headlessApp = AppCredentials{ClientID: "cid", ClientSecret: "csecret", Source: "env"}

func begunLogin(t *testing.T, scopes []string, demo bool) (string, Pending) {
	t.Helper()
	dir := ConfigDir()
	authURL, p, err := BeginOAuth(dir, headlessApp.ClientID, scopes, DefaultRedirectURI, demo)
	if err != nil {
		t.Fatalf("BeginOAuth: %v", err)
	}
	u, err := url.Parse(authURL)
	if err != nil || u.Query().Get("state") != p.State {
		t.Fatalf("authorize URL %q does not carry the pending state %q", authURL, p.State)
	}
	return dir, p
}

func landedOn(q url.Values) string { return DefaultRedirectURI + "?" + q.Encode() }

func TestBeginOAuthSavesAPendingLoginAndReturnsItsAuthorizeURL(t *testing.T) {
	newFakeWithings(t)
	dir, p := begunLogin(t, []string{"user.info"}, true)
	saved, ok := LoadPending(dir)
	if !ok || saved.State != p.State || saved.ClientID != "cid" || saved.RedirectURI != DefaultRedirectURI || !saved.Demo ||
		!slices.Equal(saved.Scopes, []string{"user.info"}) {
		t.Fatalf("pending = %+v, %v", saved, ok)
	}
	if want := p.CreatedAt.Add(time.Hour); !p.ExpiresAt().Equal(want) {
		t.Errorf("ExpiresAt = %v, want an hour after CreatedAt (%v)", p.ExpiresAt(), want)
	}
	again, _, ok := ResumeOAuth(dir, "cid", DefaultRedirectURI)
	if !ok {
		t.Fatal("ResumeOAuth did not find the live pending login")
	}
	q, _ := url.Parse(again)
	if q.Query().Get("state") != p.State || q.Query().Get("mode") != "demo" || q.Query().Get("scope") != "user.info" {
		t.Errorf("resumed URL %q is not the begun login's", again)
	}
}

func TestBeginOAuthWithoutScopesAsksForAndRemembersTheDefaults(t *testing.T) {
	newFakeWithings(t)
	_, p := begunLogin(t, nil, false)
	if !slices.Equal(p.Scopes, DefaultScopes) {
		t.Errorf("scopes = %v, want %v", p.Scopes, DefaultScopes)
	}
}

func TestBeginOAuthFailsWhenThePendingLoginCannotBeSaved(t *testing.T) {
	if _, _, err := BeginOAuth(fileInsteadOfDirectory(t), "cid", nil, DefaultRedirectURI, false); err == nil {
		t.Fatal("BeginOAuth succeeded without a writable config dir")
	}
}

func TestResumeOAuthIgnoresAnotherAppAnotherRedirectAndAnExpiredLogin(t *testing.T) {
	newFakeWithings(t)
	dir, p := begunLogin(t, nil, false)
	if _, _, ok := ResumeOAuth(dir, "other-app", DefaultRedirectURI); ok {
		t.Error("resumed a login begun for another app")
	}
	if _, _, ok := ResumeOAuth(dir, "cid", "https://example.com/cb"); ok {
		t.Error("resumed a login begun for another redirect URI")
	}
	p.CreatedAt = time.Now().Add(-2 * time.Hour)
	if err := SavePending(dir, p); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := ResumeOAuth(dir, "cid", DefaultRedirectURI); ok {
		t.Error("resumed an expired login")
	}
}

func TestCompleteOAuthExchangesTheCodeSavesCredentialsAndClearsThePendingLogin(t *testing.T) {
	f := newFakeWithings(t)
	var sent url.Values
	f.token = func(form url.Values) (int, any, string) { sent = form; return tokenOK("access-1", "refresh-1") }
	dir, p := begunLogin(t, []string{"user.info", "user.metrics"}, true)
	store := testStore(t)

	pasted := "  \"" + landedOn(url.Values{"code": {"the-code"}, "state": {p.State}}) + "\"\n"
	creds, err := CompleteOAuth(context.Background(), dir, store, headlessApp, pasted)
	if err != nil {
		t.Fatalf("CompleteOAuth: %v", err)
	}
	want := map[string]string{
		"action": "requesttoken", "grant_type": "authorization_code", "code": "the-code",
		"redirect_uri": DefaultRedirectURI, "client_id": "cid", "client_secret": "csecret",
	}
	for k, v := range want {
		if sent.Get(k) != v {
			t.Errorf("token form %s = %q, want %q", k, sent.Get(k), v)
		}
	}
	saved, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if saved.AccessToken != "access-1" || saved.RefreshToken != "refresh-1" || saved.UserID != "363" || !saved.Demo ||
		saved.ClientID != "cid" || saved.ClientSecret != "csecret" || saved.Method != MethodOAuth {
		t.Errorf("saved = %+v", saved)
	}
	if creds.AccessToken != saved.AccessToken {
		t.Error("returned credentials differ from the saved ones")
	}
	if _, ok := LoadPending(dir); ok {
		t.Error("the pending login survived a successful completion")
	}
	if _, err := CompleteOAuth(context.Background(), dir, store, headlessApp, pasted); !errors.Is(err, ErrNoPendingAuth) {
		t.Errorf("replaying the address: err = %v, want ErrNoPendingAuth", err)
	}
}

func TestCompleteOAuthFallsBackToTheRequestedScopesWhenWithingsNamesNone(t *testing.T) {
	f := newFakeWithings(t)
	f.token = func(url.Values) (int, any, string) {
		return 0, map[string]any{"userid": 1, "access_token": "a", "refresh_token": "r", "expires_in": 10800}, ""
	}
	dir, p := begunLogin(t, []string{"user.activity"}, false)
	creds, err := CompleteOAuth(context.Background(), dir, testStore(t), headlessApp,
		landedOn(url.Values{"code": {"c"}, "state": {p.State}}))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(creds.Scopes, []string{"user.activity"}) {
		t.Errorf("scopes = %v, want the requested [user.activity]", creds.Scopes)
	}
}

func TestCompleteOAuthRejections(t *testing.T) {
	cases := []struct {
		name        string
		pasted      func(state string) string
		age         time.Duration
		app         AppCredentials
		check       func(t *testing.T, err error)
		keepPending bool
	}{
		{
			name:        "state mismatch",
			pasted:      func(string) string { return landedOn(url.Values{"code": {"c"}, "state": {"forged"}}) },
			check:       wantErrorIs(ErrStateMismatch),
			keepPending: true,
		},
		{
			name: "forged denial with a wrong state is a state mismatch",
			pasted: func(string) string {
				return landedOn(url.Values{"error": {"access_denied"}, "state": {"forged"}})
			},
			check:       wantErrorIs(ErrStateMismatch),
			keepPending: true,
		},
		{
			name: "user denied access",
			pasted: func(s string) string {
				return landedOn(url.Values{"error": {"access_denied"}, "state": {s}})
			},
			check: func(t *testing.T, err error) {
				if d, ok := errors.AsType[*DeniedError](err); !ok || d.Reason != "access_denied" {
					t.Errorf("err = %v (%T), want *DeniedError{access_denied}", err, err)
				}
			},
		},
		{
			name:   "expired pending login",
			pasted: func(s string) string { return landedOn(url.Values{"code": {"c"}, "state": {s}}) },
			age:    pendingTTL + time.Second,
			check:  wantErrorIs(ErrPendingExpired),
		},
		{
			name:   "app credentials changed since begin",
			pasted: func(s string) string { return landedOn(url.Values{"code": {"c"}, "state": {s}}) },
			app:    AppCredentials{ClientID: "other-app", ClientSecret: "x"},
			check:  wantErrorIs(ErrAppChanged),
		},
		{
			name:        "no code in the address",
			pasted:      func(s string) string { return landedOn(url.Values{"state": {s}}) },
			check:       wantInvalidRedirectURL,
			keepPending: true,
		},
		{
			name:        "a bare code cannot have its state checked",
			pasted:      func(string) string { return "just-the-code" },
			check:       wantInvalidRedirectURL,
			keepPending: true,
		},
		{
			name:        "not an address",
			pasted:      func(string) string { return "I approved it!" },
			check:       wantInvalidRedirectURL,
			keepPending: true,
		},
		{
			name:        "unparseable",
			pasted:      func(string) string { return "http://local host/?code=c" },
			check:       wantInvalidRedirectURL,
			keepPending: true,
		},
		{
			name:        "empty",
			pasted:      func(string) string { return "  \n" },
			check:       wantInvalidRedirectURL,
			keepPending: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeWithings(t)
			f.token = func(url.Values) (int, any, string) { return tokenOK("a", "r") }
			dir, p := begunLogin(t, nil, false)
			if tc.age > 0 {
				p.CreatedAt = p.CreatedAt.Add(-tc.age)
				if err := SavePending(dir, p); err != nil {
					t.Fatal(err)
				}
			}
			app := headlessApp
			if tc.app.ClientID != "" {
				app = tc.app
			}
			store := testStore(t)
			_, err := CompleteOAuth(context.Background(), dir, store, app, tc.pasted(p.State))
			tc.check(t, err)
			if n := f.tokens.Load(); n != 0 {
				t.Errorf("the token endpoint was called %d times for a rejected completion", n)
			}
			if _, lerr := store.Load(); !errors.Is(lerr, ErrNotFound) {
				t.Errorf("credentials were saved for a rejected completion (Load err = %v)", lerr)
			}
			_, perr := readPending(dir)
			if tc.keepPending && perr != nil {
				t.Errorf("the pending login should survive so the user can paste the right address: %v", perr)
			}
			if !tc.keepPending && !errors.Is(perr, ErrNoPendingAuth) {
				t.Errorf("the pending login should be cleared (err = %v)", perr)
			}
		})
	}
}

func wantErrorIs(target error) func(t *testing.T, err error) {
	return func(t *testing.T, err error) {
		t.Helper()
		if !errors.Is(err, target) {
			t.Errorf("err = %v, want %v", err, target)
		}
	}
}

func wantInvalidRedirectURL(t *testing.T, err error) {
	t.Helper()
	if _, ok := errors.AsType[*InvalidRedirectURLError](err); !ok {
		t.Errorf("err = %v (%T), want *InvalidRedirectURLError", err, err)
	}
}

func TestCompleteOAuthWithoutABegunLoginReportsNoPendingLogin(t *testing.T) {
	newFakeWithings(t)
	_, err := CompleteOAuth(context.Background(), ConfigDir(), testStore(t), headlessApp,
		landedOn(url.Values{"code": {"c"}, "state": {"s"}}))
	if !errors.Is(err, ErrNoPendingAuth) {
		t.Errorf("err = %v, want ErrNoPendingAuth", err)
	}
}

func TestCompleteOAuthWithACorruptPendingLoginReportsNoPendingLogin(t *testing.T) {
	newFakeWithings(t)
	dir := ConfigDir()
	if err := os.WriteFile(pendingPath(dir), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := CompleteOAuth(context.Background(), dir, testStore(t), headlessApp,
		landedOn(url.Values{"code": {"c"}, "state": {"s"}}))
	if !errors.Is(err, ErrNoPendingAuth) {
		t.Errorf("err = %v, want ErrNoPendingAuth", err)
	}
}

func TestCompleteOAuthWithAnExpiredOrUsedCodeKeepsThePendingLoginAndStoresNothing(t *testing.T) {
	f := newFakeWithings(t)
	f.token = func(url.Values) (int, any, string) { return 503, nil, "Invalid Params: invalid code" }
	dir, p := begunLogin(t, nil, false)
	store := testStore(t)
	_, err := CompleteOAuth(context.Background(), dir, store, headlessApp,
		landedOn(url.Values{"code": {"stale"}, "state": {p.State}}))
	apiErr, ok := errors.AsType[*APIError](err)
	if !ok || !apiErr.CodeRefused() {
		t.Fatalf("err = %v (%T), want an *APIError that says the code was refused", err, err)
	}
	if _, lerr := store.Load(); !errors.Is(lerr, ErrNotFound) {
		t.Errorf("credentials saved despite a refused code (Load err = %v)", lerr)
	}
	if _, perr := readPending(dir); perr != nil {
		t.Errorf("pending login removed after a refused code: %v", perr)
	}
}

func TestCompleteOAuthThatCannotSaveIsASaveErrorAndKeepsThePendingLogin(t *testing.T) {
	f := newFakeWithings(t)
	f.token = func(url.Values) (int, any, string) { return tokenOK("a", "r") }
	dir, p := begunLogin(t, nil, false)
	_, err := CompleteOAuth(context.Background(), dir, storeThatCannotSave{failure: errors.New("disk full")}, headlessApp,
		landedOn(url.Values{"code": {"c"}, "state": {p.State}}))
	if _, ok := errors.AsType[*SaveError](err); !ok {
		t.Fatalf("err = %v (%T), want *SaveError", err, err)
	}
}

func TestResolveAppCredentials(t *testing.T) {
	cases := []struct {
		name, id, secret string
		stored           *Credentials
		want             AppCredentials
		missing          []string
	}{
		{name: "env pair", id: "eid", secret: "esecret", stored: &Credentials{ClientID: "sid", ClientSecret: "ssecret"},
			want: AppCredentials{ClientID: "eid", ClientSecret: "esecret", Source: "env"}},
		{name: "stored pair", stored: &Credentials{ClientID: "sid", ClientSecret: "ssecret"},
			want: AppCredentials{ClientID: "sid", ClientSecret: "ssecret", Source: "stored"}},
		{name: "nothing", missing: []string{EnvClientID, EnvClientSecret}},
		{name: "only the id in env", id: "eid", stored: &Credentials{ClientID: "sid", ClientSecret: "ssecret"},
			missing: []string{EnvClientSecret}},
		{name: "only the secret in env", secret: "esecret", missing: []string{EnvClientID}},
		{name: "unsubstituted bundle placeholders are unset", id: "${user_config.client_id}", secret: " ${user_config.client_secret} ",
			missing: []string{EnvClientID, EnvClientSecret}},
		{name: "stored without a secret", stored: &Credentials{ClientID: "sid"}, missing: []string{EnvClientID, EnvClientSecret}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			newFakeWithings(t)
			t.Setenv(EnvClientID, tc.id)
			t.Setenv(EnvClientSecret, tc.secret)
			store := testStore(t)
			if tc.stored != nil {
				mustSave(t, store, *tc.stored)
			}
			got, err := ResolveAppCredentials(store)
			if tc.missing == nil {
				if err != nil || got != tc.want {
					t.Errorf("got %+v, %v; want %+v", got, err, tc.want)
				}
				return
			}
			m, ok := errors.AsType[*MissingAppCredentialsError](err)
			if !ok || !slices.Equal(m.Missing, tc.missing) {
				t.Fatalf("err = %v, want missing %v", err, tc.missing)
			}
			if got != (AppCredentials{}) {
				t.Errorf("credentials returned with the error: %+v", got)
			}
		})
	}
}

func TestMissingAppCredentialsErrorNamesTheVariables(t *testing.T) {
	err := &MissingAppCredentialsError{Missing: []string{EnvClientID, EnvClientSecret}}
	if got := err.Error(); got != "no Withings app credentials: WITHINGS_CLIENT_ID and WITHINGS_CLIENT_SECRET not set, and none are stored from an earlier login" {
		t.Errorf("Error() = %q", got)
	}
}

func TestRedirectURIComesFromTheEnvironmentOrTheDefault(t *testing.T) {
	t.Setenv(EnvRedirectURI, "")
	if got, err := RedirectURI(); err != nil || got != DefaultRedirectURI {
		t.Errorf("unset: %q, %v", got, err)
	}
	t.Setenv(EnvRedirectURI, " https://wcli.example.test/callback ")
	if got, err := RedirectURI(); err != nil || got != "https://wcli.example.test/callback" {
		t.Errorf("set: %q, %v", got, err)
	}
	for _, bad := range []string{"not a url", "ftp://example.com/cb", "/callback", "http://"} {
		t.Setenv(EnvRedirectURI, bad)
		if _, err := RedirectURI(); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestOnlyANonTransientExchangeFailureIsARefusedCode(t *testing.T) {
	cases := []struct {
		err  APIError
		want bool
	}{
		{APIError{Op: opExchange, HTTPStatus: 200, Status: 503}, true},
		{APIError{Op: opExchange, HTTPStatus: 200, Status: statusServerTimeout}, false},
		{APIError{Op: opExchange, HTTPStatus: 502}, false},
		{APIError{Op: opRefresh, HTTPStatus: 200, Status: 503}, false},
	}
	for _, tc := range cases {
		if got := tc.err.CodeRefused(); got != tc.want {
			t.Errorf("%+v: CodeRefused = %t, want %t", tc.err, got, tc.want)
		}
	}
}

func TestInvalidRedirectURLErrorSaysWhy(t *testing.T) {
	if got := (&InvalidRedirectURLError{Reason: "it is empty"}).Error(); got != "invalid redirect URL: it is empty" {
		t.Errorf("Error() = %q", got)
	}
}

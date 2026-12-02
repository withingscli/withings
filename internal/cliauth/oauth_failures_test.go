package cliauth

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/withingscli/withings/internal/envelope"
)

func rawTokenEndpoint(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	t.Setenv(EnvAPIBase, srv.URL)
	t.Setenv(EnvConfigDir, t.TempDir())
	t.Setenv(EnvKeyringBackend, "file")
	t.Setenv(EnvToken, "")
	return srv
}

func exchange(ctx context.Context) error {
	_, err := ExchangeCode(ctx, "cid", "csecret", "code-1", DefaultRedirectURI)
	return err
}

func wantAPIError(t *testing.T, err error) *APIError {
	t.Helper()
	apiErr, ok := errors.AsType[*APIError](err)
	if !ok {
		t.Fatalf("err = %v (%T), want *APIError", err, err)
	}
	return apiErr
}

func TestOAuthAnswerThatIsNotTheStatusWrapperIsAnAPIError(t *testing.T) {
	for name, body := range map[string]string{
		"html error page":        "<html>gateway</html>",
		"json without status":    `{"body":{"access_token":"x"}}`,
		"empty":                  "",
		"status is not a number": `{"status":"ok"}`,
	} {
		t.Run(name, func(t *testing.T) {
			rawTokenEndpoint(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) })
			apiErr := wantAPIError(t, exchange(context.Background()))
			if !strings.Contains(apiErr.Detail, "unparseable response") || apiErr.Status != 0 {
				t.Errorf("APIError = %+v, want an unparseable-response detail", apiErr)
			}
		})
	}
}

func TestOAuthBodyOfTheWrongShapeIsAnAPIError(t *testing.T) {
	rawTokenEndpoint(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"status":0,"body":"a string, not an object"}`)
	})
	apiErr := wantAPIError(t, exchange(context.Background()))
	if apiErr.Detail != "unparseable response body" {
		t.Errorf("Detail = %q", apiErr.Detail)
	}
}

func TestOAuthHTTPErrorIsTransientAndNeverAskedToLogInAgain(t *testing.T) {
	rawTokenEndpoint(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadGateway) })
	err := exchange(context.Background())
	apiErr := wantAPIError(t, err)
	if apiErr.HTTPStatus != http.StatusBadGateway || !apiErr.Transient() || apiErr.RateLimited() {
		t.Errorf("APIError = %+v, want a transient HTTP 502", apiErr)
	}
	wantEnvelope(t, err, envelope.KindAPI, "oauth_unavailable")
}

func TestOAuthClientRefusesRedirectsSoSecretsNeverReachAnotherHost(t *testing.T) {
	var redirectedHits atomic.Int32
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirectedHits.Add(1)
	}))
	defer elsewhere.Close()
	rawTokenEndpoint(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+"/v2/oauth2", http.StatusTemporaryRedirect)
	})
	apiErr := wantAPIError(t, exchange(context.Background()))
	if apiErr.HTTPStatus != http.StatusTemporaryRedirect {
		t.Errorf("HTTPStatus = %d, want the 307 itself", apiErr.HTTPStatus)
	}
	if n := redirectedHits.Load(); n != 0 {
		t.Errorf("the form with the client secret was re-sent to the redirect target %d time(s)", n)
	}
}

func TestOAuthTransportFailureIsANetworkErrorNamingTheOperation(t *testing.T) {
	srv := rawTokenEndpoint(t, func(http.ResponseWriter, *http.Request) {})
	srv.Close()
	err := exchange(context.Background())
	netErr, ok := errors.AsType[*NetError](err)
	if !ok || netErr.Op != opExchange || errors.Unwrap(netErr) == nil {
		t.Fatalf("err = %v (%T), want *NetError for the exchange", err, err)
	}
	if !strings.Contains(netErr.Error(), "reaching Withings (exchange)") {
		t.Errorf("message = %q", netErr.Error())
	}
	if strings.Contains(netErr.Error(), "csecret") {
		t.Errorf("transport error echoes the client secret: %q", netErr.Error())
	}
	wantEnvelope(t, err, envelope.KindNetwork, "oauth_unreachable")
}

func TestOAuthCallCancelledMidFlightReportsTheCancellationNotANetworkFailure(t *testing.T) {
	arrived := make(chan struct{})
	release := make(chan struct{})
	rawTokenEndpoint(t, func(w http.ResponseWriter, r *http.Request) {
		close(arrived)
		<-release
	})
	defer close(release)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-arrived
		cancel()
	}()
	err := exchange(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	wantEnvelope(t, err, envelope.KindNetwork, "canceled")
}

func TestAccessTokenLifetimeFallsBackToTheDocumentedThreeHours(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	cases := map[flexString]time.Duration{
		"":      3 * time.Hour,
		"soon":  3 * time.Hour,
		"0":     3 * time.Hour,
		"-5":    3 * time.Hour,
		"60":    time.Minute,
		"10800": 3 * time.Hour,
	}
	for expiresIn, want := range cases {
		if got := (tokenBody{ExpiresIn: expiresIn}).expiry(now).Sub(now); got != want {
			t.Errorf("expires_in %q: lifetime = %s, want %s", expiresIn, got, want)
		}
	}
}

func TestFlexStringAcceptsStringsNumbersAndNull(t *testing.T) {
	cases := map[string]flexString{`"363"`: "363", `363`: "363", ` 10800 `: "10800", `null`: ""}
	for input, want := range cases {
		got := flexString("unset")
		if err := got.UnmarshalJSON([]byte(input)); err != nil || got != want {
			t.Errorf("UnmarshalJSON(%s) = %q, %v; want %q", input, got, err, want)
		}
	}
	var broken flexString
	if err := broken.UnmarshalJSON([]byte(`"unterminated`)); err == nil {
		t.Error("an unterminated JSON string was accepted")
	}
}

func TestSplitScopesAcceptsCommasAndSpaces(t *testing.T) {
	if got := strings.Join(splitScopes("user.info, user.metrics user.activity"), "|"); got != "user.info|user.metrics|user.activity" {
		t.Errorf("splitScopes = %q", got)
	}
	if got := splitScopes(""); len(got) != 0 {
		t.Errorf("splitScopes of nothing = %v", got)
	}
}

func TestParseRedirectRejectsWhatCarriesNoCode(t *testing.T) {
	for name, input := range map[string]string{
		"nothing":               "   ",
		"unparseable url":       "http://[::1?code=x",
		"redirect with no code": "http://localhost:8989/callback?state=st",
	} {
		if _, err := ParseRedirect(input, "st"); !errors.Is(err, ErrNoCode) {
			t.Errorf("%s: err = %v, want ErrNoCode", name, err)
		}
	}
}

func TestParseRedirectPrefersWithingsErrorDescriptionAsTheDenialReason(t *testing.T) {
	_, err := ParseRedirect("http://localhost:8989/callback?state=st&error=access_denied&error_description=The+user+said+no", "st")
	denied, ok := errors.AsType[*DeniedError](err)
	if !ok || denied.Reason != "The user said no" {
		t.Fatalf("err = %v, want a DeniedError carrying the description", err)
	}
	if got := denied.Error(); got != "authorization denied by Withings: The user said no" {
		t.Errorf("Error() = %q", got)
	}
}

func TestLoginWithAPublicRedirectAndNothingToPasteIntoFailsBeforeAnyRequest(t *testing.T) {
	newFakeWithings(t)
	_, err := Login(context.Background(), LoginOptions{ClientID: "cid", ClientSecret: "csecret", RedirectURI: "https://example.com/callback"})
	if !errors.Is(err, ErrNoCode) || !strings.Contains(err.Error(), "not a loopback URL") {
		t.Fatalf("err = %v, want ErrNoCode explaining the redirect is not loopback", err)
	}
}

func TestLoginWithAnEmptyPasteOnAPublicRedirectIsNoCode(t *testing.T) {
	newFakeWithings(t)
	_, err := Login(context.Background(), LoginOptions{
		ClientID: "cid", ClientSecret: "csecret", RedirectURI: "https://example.com/callback",
		Paste: strings.NewReader("\n"),
	})
	if !errors.Is(err, ErrNoCode) {
		t.Fatalf("err = %v, want ErrNoCode", err)
	}
}

type brokenReader struct{ err error }

func (r brokenReader) Read([]byte) (int, error) { return 0, r.err }

func TestLoginReportsAFailingPasteStream(t *testing.T) {
	newFakeWithings(t)
	failure := errors.New("stdin went away")
	_, err := Login(context.Background(), LoginOptions{
		ClientID: "cid", ClientSecret: "csecret", RedirectURI: "https://example.com/callback",
		Paste: brokenReader{err: failure},
	})
	if !errors.Is(err, failure) {
		t.Fatalf("err = %v, want the read failure", err)
	}
}

func TestRevokeFailsWhenTheNonceAnswerCarriesNoNonce(t *testing.T) {
	f := newFakeWithings(t)
	f.nonce = func(url.Values) (int, any, string) { return 0, map[string]any{}, "" }
	err := Revoke(context.Background(), expiredCreds())
	apiErr := wantAPIError(t, err)
	if apiErr.Op != opNonce || apiErr.Detail != "response contained no nonce" {
		t.Errorf("APIError = %+v", apiErr)
	}
	if n := f.tokens.Load(); n != 0 {
		t.Errorf("revoke was sent %d time(s) without a nonce", n)
	}
}

func TestRevokeDoesNotSendTheRevokeWhenTheNonceIsRefused(t *testing.T) {
	f := newFakeWithings(t)
	f.nonce = func(url.Values) (int, any, string) { return 601, nil, "Too many request" }
	err := Revoke(context.Background(), expiredCreds())
	wantEnvelope(t, err, envelope.KindRateLimit, "oauth_rate_limited")
	if n := f.tokens.Load(); n != 0 {
		t.Errorf("revoke was sent %d time(s) after the nonce was refused", n)
	}
}

type storeThatCannotSave struct {
	Store
	failure error
}

func (s storeThatCannotSave) Save(Credentials) error { return s.failure }

func TestRefreshThatCannotPersistTheRotatedTokenIsASaveError(t *testing.T) {
	f := newFakeWithings(t)
	store := testStore(t)
	mustSave(t, store, expiredCreds())
	f.token = func(url.Values) (int, any, string) { return tokenOK("access-2", "refresh-2") }
	failure := errors.New("disk full")
	_, err := Refresh(context.Background(), storeThatCannotSave{Store: store, failure: failure}, expiredCreds())
	if saveErr, ok := errors.AsType[*SaveError](err); !ok || !errors.Is(saveErr, failure) {
		t.Fatalf("err = %v, want a SaveError wrapping the store failure", err)
	}
	wantEnvelope(t, err, envelope.KindConfig, "credential_save")
}

func TestRefreshKeepsTheOldRefreshTokenUserAndScopesWhenWithingsOmitsThem(t *testing.T) {
	f := newFakeWithings(t)
	store := testStore(t)
	before := expiredCreds()
	before.Scopes = []string{"user.info"}
	mustSave(t, store, before)
	f.token = func(url.Values) (int, any, string) {
		return 0, map[string]any{"access_token": "access-2"}, ""
	}
	after, err := Refresh(context.Background(), store, before)
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if after.AccessToken != "access-2" || after.RefreshToken != "old-refresh" || after.UserID != "363" || strings.Join(after.Scopes, ",") != "user.info" {
		t.Errorf("credentials after refresh = %+v", after)
	}
	if left := time.Until(after.Expiry); left < 2*time.Hour || left > 3*time.Hour+time.Minute {
		t.Errorf("expiry is %s away, want the documented 3 hours", left)
	}
}

func TestRefreshWithoutARefreshTokenSendsNothing(t *testing.T) {
	f := newFakeWithings(t)
	_, err := Refresh(context.Background(), testStore(t), Credentials{Method: MethodToken, AccessToken: "raw"})
	if !errors.Is(err, ErrNoRefreshToken) || f.tokens.Load() != 0 {
		t.Fatalf("err = %v after %d request(s), want ErrNoRefreshToken and no request", err, f.tokens.Load())
	}
}

func TestLoginPromptAndCallbackPageNameTheBinaryAsWcli(t *testing.T) {
	var prompt strings.Builder
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _ = Login(ctx, LoginOptions{
		ClientID: "cid", ClientSecret: "cs", RedirectURI: "https://example.com/callback",
		Paste: strings.NewReader(""), Stderr: &prompt,
	})
	if !strings.Contains(prompt.String(), "to authorize wcli:") {
		t.Errorf("login prompt does not name wcli: %q", prompt.String())
	}
	page := httptest.NewRecorder()
	writeCallbackPage(page, http.StatusOK, "Authorization complete.")
	if !strings.Contains(page.Body.String(), "<title>wcli</title>") {
		t.Errorf("callback page title does not name wcli: %s", page.Body.String())
	}
}

package cliauth

// OAuth2 authorization-code flow for the Withings Public Health Data API.
//
// Facts verified against developer.withings.com (integration guide + API
// reference), which shape everything below:
//
//   - Authorize: GET https://account.withings.com/oauth2_user/authorize2 (see
//     endpoints.go for the overrides) with
//     response_type=code, client_id, state, a COMMA-separated scope and
//     redirect_uri; the optional mode=demo logs in as Withings' demo user.
//   - Token: POST https://wbsapi.withings.net/v2/oauth2, form-encoded, with
//     action=requesttoken. Withings documents two variants ("using client
//     secret" and "using signature"); we use the client-secret one, which needs
//     no nonce round-trip. There is no PKCE / public-client variant, so the
//     client secret is required for every exchange and refresh and is stored
//     with the tokens.
//   - Every response is wrapped as {"status":N,"body":{...}} and errors arrive
//     as HTTP 200 with a non-zero status, so HTTP status alone proves nothing.
//   - The authorization code is valid for 30 seconds: exchange it immediately.
//   - Access tokens last 3 hours (expires_in 10800), refresh tokens 1 year.
//     Each refresh returns a NEW refresh token; the old one dies 8 hours later
//     or as soon as the new access token is used. Rotated credentials are
//     therefore persisted before the new access token is handed to anyone.
//   - Revoke (action=revoke) takes client_id, userid, and a nonce + HMAC-SHA256
//     signature rather than a token.

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultRedirectURI is the loopback callback `withings auth login` listens on
// unless --redirect-uri says otherwise. It must be registered verbatim as the
// app's Callback URL at developer.withings.com. Withings' callback rules
// (HTTPS, a real domain, port 80/443) exclude it, so registering it puts the
// app in "restricted mode" — limited to 10 linked users, which is the intended
// setting for a personal/development app like this one.
const DefaultRedirectURI = "http://localhost:8989/callback"

// DefaultScopes are requested when --scopes is not given: everything the data
// endpoints need. user.sleepevents only gates sleep-event webhooks, so it is
// opt-in.
var DefaultScopes = []string{"user.info", "user.metrics", "user.activity"}

// oauthHTTP is a dedicated client for the token/signature endpoints so they
// are not affected by a caller's API timeout choices. The timeout is kept
// below the refresh lock's staleness threshold (see lock.go).
var oauthHTTP = &http.Client{Timeout: 20 * time.Second, CheckRedirect: NoRedirect}

// UserAgent identifies this tool on the token, signature and revoke requests.
// main sets it to "withings-cli/<version>", the same value data calls send.
var UserAgent = "withings-cli"

// NoRedirect is the redirect policy for every Withings API client: do not
// follow. The API never redirects, and Go re-sends a POST body on a 307/308 —
// here the client secret, refresh token or signature — to whatever host the
// redirect names.
func NoRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// Operations, used to label APIError/NetError so Envelope can pick the hint.
const (
	opExchange = "exchange"
	opRefresh  = "refresh"
	opRevoke   = "revoke"
	opNonce    = "nonce"
)

// APIError is a failure reported by a Withings OAuth endpoint: either a
// non-200 HTTP status, or (far more commonly) HTTP 200 carrying a non-zero
// "status" in the response wrapper.
type APIError struct {
	Op         string // exchange | refresh | revoke | nonce
	HTTPStatus int
	Status     int    // Withings wrapper status; 0 when the failure was at the HTTP layer
	Detail     string // Withings' "error" string, when it sent one
}

func (e *APIError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Withings %s request failed", e.Op)
	if e.Status != 0 {
		fmt.Fprintf(&b, " with status %d", e.Status)
	} else {
		fmt.Fprintf(&b, " with HTTP %d", e.HTTPStatus)
	}
	if e.Detail != "" {
		b.WriteString(": " + e.Detail)
	}
	return b.String()
}

// RateLimited reports Withings status 601 ("Too many request") or HTTP 429.
func (e *APIError) RateLimited() bool {
	return e.Status == 601 || e.HTTPStatus == http.StatusTooManyRequests
}

// Transient reports failures that say nothing about the credentials — a
// server-side error or timeout (Withings status 522) — so the caller should
// retry rather than send the user back through login.
func (e *APIError) Transient() bool {
	return e.HTTPStatus >= 500 || e.Status == 522 || e.RateLimited()
}

// NetError is a transport-level failure (DNS, connect, timeout) reaching a
// Withings OAuth endpoint.
type NetError struct {
	Op  string
	Err error
}

func (e *NetError) Error() string { return fmt.Sprintf("reaching Withings (%s): %v", e.Op, e.Err) }
func (e *NetError) Unwrap() error { return e.Err }

// Flow errors, matched by Envelope.
var (
	ErrStateMismatch   = errors.New("state parameter mismatch (possible CSRF); the redirect was rejected")
	ErrNoCode          = errors.New("no authorization code was provided")
	ErrNoRefreshToken  = errors.New("no refresh token is stored")
	ErrNotRevocable    = errors.New("stored credentials lack the client credentials or user id needed to revoke")
	errAuthorizeDenied = errors.New("authorization was not granted")
)

// DeniedError reports that the redirect came back carrying an OAuth error
// instead of a code (typically the user declining the consent screen).
type DeniedError struct{ Reason string }

func (e *DeniedError) Error() string { return "authorization denied by Withings: " + e.Reason }
func (e *DeniedError) Unwrap() error { return errAuthorizeDenied }

// ListenError reports that the loopback callback listener could not bind.
type ListenError struct {
	Addr string
	Err  error
}

func (e *ListenError) Error() string {
	return fmt.Sprintf("cannot listen on %s for the OAuth callback: %v", e.Addr, e.Err)
}
func (e *ListenError) Unwrap() error { return e.Err }

// flexString accepts a JSON string or number. Withings documents userid and
// expires_in as integers but has been seen returning them as strings.
type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" {
		*f = ""
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*f = flexString(v)
		return nil
	}
	*f = flexString(s)
	return nil
}

// tokenBody is the "body" of a successful requesttoken response.
type tokenBody struct {
	UserID       flexString `json:"userid"`
	AccessToken  string     `json:"access_token"`
	RefreshToken string     `json:"refresh_token"`
	ExpiresIn    flexString `json:"expires_in"`
	Scope        string     `json:"scope"`
	TokenType    string     `json:"token_type"`
}

// postForm POSTs a form to a Withings endpoint and unwraps the
// {"status","body","error"} envelope into out. Secrets travel only in the
// request body, never the URL, so transport errors cannot echo them.
func postForm(ctx context.Context, op, endpoint string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", UserAgent)

	resp, err := oauthHTTP.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return &NetError{Op: op, Err: err}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return &NetError{Op: op, Err: err}
	}
	if resp.StatusCode != http.StatusOK {
		return &APIError{Op: op, HTTPStatus: resp.StatusCode}
	}
	var wrapper struct {
		Status *int            `json:"status"`
		Body   json.RawMessage `json:"body"`
		Error  string          `json:"error"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil || wrapper.Status == nil {
		return &APIError{Op: op, HTTPStatus: resp.StatusCode, Detail: "unparseable response (no status field)"}
	}
	if *wrapper.Status != 0 {
		return &APIError{Op: op, HTTPStatus: resp.StatusCode, Status: *wrapper.Status, Detail: wrapper.Error}
	}
	if out == nil || len(wrapper.Body) == 0 {
		return nil
	}
	if err := json.Unmarshal(wrapper.Body, out); err != nil {
		return &APIError{Op: op, HTTPStatus: resp.StatusCode, Detail: "unparseable response body"}
	}
	return nil
}

// requestToken runs action=requesttoken for either grant and validates that a
// usable access token came back.
func requestToken(ctx context.Context, op string, form url.Values) (tokenBody, error) {
	var tb tokenBody
	form.Set("action", "requesttoken")
	if err := postForm(ctx, op, tokenEndpoint(), form, &tb); err != nil {
		return tb, err
	}
	if tb.AccessToken == "" {
		return tb, &APIError{Op: op, HTTPStatus: http.StatusOK, Detail: "response contained no access_token"}
	}
	return tb, nil
}

func (tb tokenBody) expiry(now time.Time) time.Time {
	secs, err := strconv.Atoi(string(tb.ExpiresIn))
	if err != nil || secs <= 0 {
		secs = 10800 // documented access-token lifetime: 3 hours
	}
	return now.Add(time.Duration(secs) * time.Second)
}

// splitScopes parses Withings' comma-separated scope string (tolerating
// spaces, which the OAuth spec would use).
func splitScopes(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })
}

// AuthorizeURL builds the consent-screen URL. demo adds mode=demo, which logs
// the browser in as Withings' demo user instead of a real account.
func AuthorizeURL(clientID, redirectURI, state string, scopes []string, demo bool) string {
	if len(scopes) == 0 {
		scopes = DefaultScopes
	}
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("state", state)
	q.Set("scope", strings.Join(scopes, ","))
	q.Set("redirect_uri", redirectURI)
	if demo {
		q.Set("mode", "demo")
	}
	return AuthorizeEndpoint() + "?" + q.Encode()
}

// NewState returns an unguessable state value for one authorization attempt.
func NewState() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generating OAuth state: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Loopback reports whether redirectURI is a plain-http localhost URL this
// process can serve itself, and if so the port and path to listen on.
func Loopback(redirectURI string) (port, path string, ok bool) {
	u, err := url.Parse(redirectURI)
	if err != nil || u.Scheme != "http" {
		return "", "", false
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
	default:
		return "", "", false
	}
	port = u.Port()
	if port == "" {
		port = "80"
	}
	path = u.Path
	if path == "" {
		path = "/"
	}
	return port, path, true
}

// ParseRedirect extracts the authorization code from what a user pasted:
// either the full URL their browser was redirected to, or the bare code.
// For a URL the state is checked against wantState (when wantState is known)
// before anything else, including error responses, so a forged redirect can
// neither inject a code nor abort a genuine login. A bare code carries no
// state to check; the person pasting it is the one who just authorized.
func ParseRedirect(input, wantState string) (string, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "", ErrNoCode
	}
	if !strings.Contains(input, "://") && !strings.ContainsAny(input, "?&=") {
		return input, nil
	}
	u, err := url.Parse(input)
	if err != nil {
		return "", fmt.Errorf("%w: the pasted redirect URL could not be parsed", ErrNoCode)
	}
	return codeFromQuery(u.Query(), wantState)
}

func codeFromQuery(q url.Values, wantState string) (string, error) {
	// Validate state FIRST, even on an error response (RFC 6749 §10.12): a
	// local process that cannot forge the state must not be able to steer the
	// flow — e.g. by racing in a /callback?error=access_denied.
	if wantState != "" && !hmac.Equal([]byte(q.Get("state")), []byte(wantState)) {
		return "", ErrStateMismatch
	}
	if e := q.Get("error"); e != "" {
		if d := q.Get("error_description"); d != "" {
			e = d
		}
		return "", &DeniedError{Reason: e}
	}
	code := q.Get("code")
	if code == "" {
		return "", ErrNoCode
	}
	return code, nil
}

// LoginOptions configures one interactive authorization.
type LoginOptions struct {
	ClientID     string
	ClientSecret string
	Scopes       []string // empty requests DefaultScopes
	RedirectURI  string   // empty uses DefaultRedirectURI
	Demo         bool     // authorize as the Withings demo user (mode=demo)

	// OpenBrowser, when non-nil, is called with the authorize URL. The URL is
	// always written to Stderr as well so a headless user can open it elsewhere.
	OpenBrowser func(url string) error
	// Paste, when non-nil, is read for one line holding the redirected URL (or
	// bare code). It is the only way to finish when RedirectURI is not a
	// loopback URL, and a fallback when it is but the browser runs on another
	// machine and so cannot reach this process's listener.
	Paste io.Reader
	// Stderr receives human guidance. Nil discards it.
	Stderr io.Writer
}

// Login runs the authorization-code flow and returns credentials ready to
// save. With a loopback RedirectURI it serves the callback itself; otherwise
// (Withings' production rules demand a public https callback) it waits for the
// redirected URL to be pasted. Either way the code is exchanged the moment it
// arrives, because Withings expires it after 30 seconds.
func Login(ctx context.Context, opts LoginOptions) (Credentials, error) {
	var none Credentials
	if opts.RedirectURI == "" {
		opts.RedirectURI = DefaultRedirectURI
	}
	stderr := opts.Stderr
	if stderr == nil {
		stderr = io.Discard
	}
	state, err := NewState()
	if err != nil {
		return none, err
	}

	type result struct {
		code string
		err  error
	}
	results := make(chan result, 2)
	waiting := 0

	if port, path, ok := Loopback(opts.RedirectURI); ok {
		mux := http.NewServeMux()
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != path { // "/" would otherwise match every path
				http.NotFound(w, r)
				return
			}
			code, err := codeFromQuery(r.URL.Query(), state)
			switch {
			case errors.Is(err, ErrStateMismatch):
				// Reject the request but keep waiting: an unauthenticated local
				// request must not be able to abort a genuine login.
				writeCallbackPage(w, http.StatusBadRequest, "State mismatch — this request was rejected.")
				return
			case err != nil:
				writeCallbackPage(w, http.StatusBadRequest, "Authorization failed.")
			default:
				writeCallbackPage(w, http.StatusOK, "Authorization complete.")
			}
			select {
			case results <- result{code, err}:
			default: // a duplicate hit (e.g. a reload) must not block the handler
			}
		})
		// Browsers resolve "localhost" to either family, so serve both; IPv4 is
		// mandatory, IPv6 best-effort.
		addr := net.JoinHostPort("127.0.0.1", port)
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			return none, &ListenError{Addr: addr, Err: err}
		}
		srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
		go srv.Serve(ln)
		if ln6, err := net.Listen("tcp", net.JoinHostPort("::1", port)); err == nil {
			go srv.Serve(ln6)
		}
		defer srv.Close()
		waiting++
	} else if opts.Paste == nil {
		return none, fmt.Errorf("%w: redirect URI %s is not a loopback URL and there is no input to paste the redirect into",
			ErrNoCode, opts.RedirectURI)
	}

	authURL := AuthorizeURL(opts.ClientID, opts.RedirectURI, state, opts.Scopes, opts.Demo)
	fmt.Fprintln(stderr, "Open this URL in your browser to authorize withings:")
	fmt.Fprintln(stderr, "  "+authURL)
	if opts.OpenBrowser != nil {
		if err := opts.OpenBrowser(authURL); err != nil {
			fmt.Fprintf(stderr, "Could not open a browser automatically (%v); open the URL above yourself.\n", err)
		}
	}

	if opts.Paste != nil {
		loopback := waiting > 0
		if loopback {
			fmt.Fprintln(stderr, "Waiting for the redirect. If the browser is on another machine, paste the URL it was redirected to here and press Enter:")
		} else {
			fmt.Fprintln(stderr, "After approving, paste the full URL you were redirected to (within 30 seconds — the code expires fast) and press Enter:")
		}
		go func() {
			line, rerr := readLine(opts.Paste)
			if strings.TrimSpace(line) == "" {
				if loopback {
					return // closed or empty stdin: keep waiting on the listener
				}
				if rerr == nil {
					rerr = ErrNoCode
				}
				results <- result{err: rerr}
				return
			}
			code, perr := ParseRedirect(line, state)
			results <- result{code, perr}
		}()
	} else {
		fmt.Fprintln(stderr, "Waiting for the authorization redirect...")
	}

	select {
	case <-ctx.Done():
		return none, ctx.Err()
	case res := <-results:
		if res.err != nil {
			return none, res.err
		}
		creds, err := ExchangeCode(ctx, opts.ClientID, opts.ClientSecret, res.code, opts.RedirectURI)
		if err != nil {
			return none, err
		}
		if len(creds.Scopes) == 0 {
			creds.Scopes = opts.Scopes
		}
		creds.Demo = opts.Demo
		return creds, nil
	}
}

// readLine reads one line byte-by-byte, so it never consumes input past the
// newline that a later reader of the same stream may need.
func readLine(r io.Reader) (string, error) {
	var b strings.Builder
	buf := make([]byte, 1)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if buf[0] == '\n' {
				return b.String(), nil
			}
			b.WriteByte(buf[0])
		}
		if err != nil {
			if err == io.EOF {
				return b.String(), nil
			}
			return b.String(), err
		}
	}
}

func writeCallbackPage(w http.ResponseWriter, status int, heading string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprintf(w, "<!doctype html><meta charset=utf-8><title>withings</title>"+
		"<body style=\"font-family:system-ui,sans-serif;text-align:center;padding-top:4rem\">"+
		"<h2>%s</h2><p>You can close this tab and return to your terminal.</p></body>", heading)
}

// ExchangeCode trades an authorization code for tokens. redirectURI must be
// byte-identical to the one used on the authorize call. Saving is left to the
// caller.
func ExchangeCode(ctx context.Context, clientID, clientSecret, code, redirectURI string) (Credentials, error) {
	tb, err := requestToken(ctx, opExchange, url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {clientID},
		"client_secret": {clientSecret},
		"code":          {code},
		"redirect_uri":  {redirectURI},
	})
	if err != nil {
		return Credentials{}, err
	}
	now := time.Now()
	return Credentials{
		Method:       MethodOAuth,
		UserID:       string(tb.UserID),
		AccessToken:  tb.AccessToken,
		RefreshToken: tb.RefreshToken,
		Expiry:       tb.expiry(now),
		Scopes:       splitScopes(tb.Scope),
		RedirectURI:  redirectURI,
		ClientID:     clientID,
		ClientSecret: clientSecret,
		SavedAt:      now,
	}, nil
}

// Refresh exchanges the stored refresh token for a new access token and saves
// the result to store BEFORE returning. Withings rotates the refresh token on
// every refresh, so a caller that used the new access token without the new
// refresh token having been persisted would strand the account.
//
// Refresh itself takes no lock; callers outside this package should use
// AccessToken or ForceRefresh, which serialize concurrent refreshers.
func Refresh(ctx context.Context, store Store, c Credentials) (Credentials, error) {
	if c.RefreshToken == "" {
		return c, ErrNoRefreshToken
	}
	tb, err := requestToken(ctx, opRefresh, url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {c.ClientID},
		"client_secret": {c.ClientSecret},
		"refresh_token": {c.RefreshToken},
	})
	if err != nil {
		return c, err
	}
	now := time.Now()
	c.AccessToken = tb.AccessToken
	if tb.RefreshToken != "" {
		c.RefreshToken = tb.RefreshToken // rotate
	}
	if tb.UserID != "" {
		c.UserID = string(tb.UserID)
	}
	if scopes := splitScopes(tb.Scope); len(scopes) > 0 {
		c.Scopes = scopes
	}
	c.Expiry = tb.expiry(now)
	c.SavedAt = now
	if err := store.Save(c); err != nil {
		return c, &SaveError{Err: err}
	}
	return c, nil
}

// SaveError reports that tokens were obtained but could not be persisted.
type SaveError struct{ Err error }

func (e *SaveError) Error() string {
	return "obtained new tokens but could not persist them: " + e.Err.Error()
}
func (e *SaveError) Unwrap() error { return e.Err }

// sign computes Withings' request signature: HMAC-SHA256 (hex) keyed by the
// client secret over the comma-joined VALUES of action, client_id and then
// either timestamp (for getnonce) or nonce (for the signed call itself).
func sign(clientSecret string, values ...string) string {
	mac := hmac.New(sha256.New, []byte(clientSecret))
	mac.Write([]byte(strings.Join(values, ",")))
	return hex.EncodeToString(mac.Sum(nil))
}

// getNonce fetches the single-use nonce a signed request must carry.
func getNonce(ctx context.Context, clientID, clientSecret string) (string, error) {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	var body struct {
		Nonce string `json:"nonce"`
	}
	err := postForm(ctx, opNonce, signatureEndpoint(), url.Values{
		"action":    {"getnonce"},
		"client_id": {clientID},
		"timestamp": {ts},
		"signature": {sign(clientSecret, "getnonce", clientID, ts)},
	}, &body)
	if err != nil {
		return "", err
	}
	if body.Nonce == "" {
		return "", &APIError{Op: opNonce, HTTPStatus: http.StatusOK, Detail: "response contained no nonce"}
	}
	return body.Nonce, nil
}

// Revoke withdraws this app's access to the user's data at Withings: every
// access and refresh token the app holds for that user becomes invalid, and
// its notification subscriptions for the user are removed. It needs the client
// credentials and user id, so a raw token stored via --token-stdin cannot be
// revoked (ErrNotRevocable).
func Revoke(ctx context.Context, c Credentials) error {
	if c.ClientID == "" || c.ClientSecret == "" || c.UserID == "" {
		return ErrNotRevocable
	}
	nonce, err := getNonce(ctx, c.ClientID, c.ClientSecret)
	if err != nil {
		return err
	}
	return postForm(ctx, opRevoke, tokenEndpoint(), url.Values{
		"action":    {"revoke"},
		"client_id": {c.ClientID},
		"userid":    {c.UserID},
		"nonce":     {nonce},
		"signature": {sign(c.ClientSecret, "revoke", c.ClientID, nonce)},
	}, nil)
}

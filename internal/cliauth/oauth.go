package cliauth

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

const DefaultRedirectURI = "http://localhost:8989/callback"

var DefaultScopes = []string{"user.info", "user.metrics", "user.activity"}

const (
	oauthHTTPTimeout              = 20 * time.Second
	maxOAuthResponseBytes         = 1 << 20
	documentedAccessTokenLifetime = 3 * time.Hour
	callbackReadHeaderTimeout     = 10 * time.Second
	stateEntropyBytes             = 32

	statusRateLimited   = 601
	statusServerTimeout = 522
)

var oauthHTTP = &http.Client{Timeout: oauthHTTPTimeout, CheckRedirect: NoRedirect}

var UserAgent = "withings-cli"

func NoRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

const (
	opExchange = "exchange"
	opRefresh  = "refresh"
	opRevoke   = "revoke"
	opNonce    = "nonce"
)

type APIError struct {
	Op         string
	HTTPStatus int
	Status     int
	Detail     string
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

func (e *APIError) RateLimited() bool {
	return e.Status == statusRateLimited || e.HTTPStatus == http.StatusTooManyRequests
}

func (e *APIError) Transient() bool {
	return e.HTTPStatus >= http.StatusInternalServerError || e.Status == statusServerTimeout || e.RateLimited()
}

func (e *APIError) CodeRefused() bool {
	return e.Op == opExchange && !e.Transient()
}

type NetError struct {
	Op  string
	Err error
}

func (e *NetError) Error() string { return fmt.Sprintf("reaching Withings (%s): %v", e.Op, e.Err) }
func (e *NetError) Unwrap() error { return e.Err }

var (
	ErrStateMismatch   = errors.New("state parameter mismatch (possible CSRF); the redirect was rejected")
	ErrNoCode          = errors.New("no authorization code was provided")
	ErrNoRefreshToken  = errors.New("no refresh token is stored")
	ErrNotRevocable    = errors.New("stored credentials lack the client credentials or user id needed to revoke")
	errAuthorizeDenied = errors.New("authorization was not granted")
)

type DeniedError struct{ Reason string }

func (e *DeniedError) Error() string { return "authorization denied by Withings: " + e.Reason }
func (e *DeniedError) Unwrap() error { return errAuthorizeDenied }

type ListenError struct {
	Addr string
	Err  error
}

func (e *ListenError) Error() string {
	return fmt.Sprintf("cannot listen on %s for the OAuth callback: %v", e.Addr, e.Err)
}
func (e *ListenError) Unwrap() error { return e.Err }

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

type tokenBody struct {
	UserID       flexString `json:"userid"`
	AccessToken  string     `json:"access_token"`
	RefreshToken string     `json:"refresh_token"`
	ExpiresIn    flexString `json:"expires_in"`
	Scope        string     `json:"scope"`
	TokenType    string     `json:"token_type"`
}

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
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxOAuthResponseBytes))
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
	seconds, err := strconv.Atoi(string(tb.ExpiresIn))
	if err != nil || seconds <= 0 {
		return now.Add(documentedAccessTokenLifetime)
	}
	return now.Add(time.Duration(seconds) * time.Second)
}

func splitScopes(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })
}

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

func NewState() (string, error) {
	b := make([]byte, stateEntropyBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generating OAuth state: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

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

type LoginOptions struct {
	ClientID     string
	ClientSecret string
	Scopes       []string
	RedirectURI  string
	Demo         bool

	OpenBrowser func(url string) error
	Paste       io.Reader
	Stderr      io.Writer
}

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
			if r.URL.Path != path {
				http.NotFound(w, r)
				return
			}
			code, err := codeFromQuery(r.URL.Query(), state)
			switch {
			case errors.Is(err, ErrStateMismatch):
				writeCallbackPage(w, http.StatusBadRequest, "State mismatch — this request was rejected.")
				return
			case err != nil:
				writeCallbackPage(w, http.StatusBadRequest, "Authorization failed.")
			default:
				writeCallbackPage(w, http.StatusOK, "Authorization complete.")
			}
			select {
			case results <- result{code, err}:
			default:
			}
		})
		addr := net.JoinHostPort("127.0.0.1", port)
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			return none, &ListenError{Addr: addr, Err: err}
		}
		srv := &http.Server{Handler: mux, ReadHeaderTimeout: callbackReadHeaderTimeout}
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
	fmt.Fprintln(stderr, "Open this URL in your browser to authorize wcli:")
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
					return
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
	fmt.Fprintf(w, "<!doctype html><meta charset=utf-8><title>wcli</title>"+
		"<body style=\"font-family:system-ui,sans-serif;text-align:center;padding-top:4rem\">"+
		"<h2>%s</h2><p>You can close this tab and return to your terminal.</p></body>", heading)
}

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
		c.RefreshToken = tb.RefreshToken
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

type SaveError struct{ Err error }

func (e *SaveError) Error() string {
	return "obtained new tokens but could not persist them: " + e.Err.Error()
}
func (e *SaveError) Unwrap() error { return e.Err }

func sign(clientSecret string, values ...string) string {
	mac := hmac.New(sha256.New, []byte(clientSecret))
	mac.Write([]byte(strings.Join(values, ",")))
	return hex.EncodeToString(mac.Sum(nil))
}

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

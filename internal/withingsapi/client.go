package withingsapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
)

// DefaultBaseURL is the EU-cloud API host. Tests (and contracted US-cloud
// partners) override it with the WITHINGS_API_BASE environment variable, which
// the OAuth requests in cliauth honor too.
const DefaultBaseURL = cliauth.DefaultAPIBase

// EnvAPIBase overrides the API base URL.
const EnvAPIBase = cliauth.EnvAPIBase

const (
	maxBodyBytes  = 64 << 20
	maxPages      = 10000
	readAttempts  = 3 // total tries for a read-only call; mutating calls are never retried
	redacted      = "<redacted>"
	previewNonce  = "<fetched with 'signature getnonce' when the request is sent>"
	previewClient = "<the stored client_id>"
)

// Client calls Withings. Credentials are resolved lazily through the provider
// functions, so a command only fails for credentials it actually needs.
type Client struct {
	BaseURL   string
	HTTP      *http.Client
	UserAgent string
	// Token returns the bearer access token.
	Token func(ctx context.Context) (string, error)
	// Refresh, when set, forces a token refresh after Withings rejects the
	// token; the call is retried once with the result.
	Refresh func(ctx context.Context) (string, error)
	// ClientCreds returns the application's client id and secret for signed calls.
	ClientCreds func(ctx context.Context) (clientID, clientSecret string, err error)
	// Backoff is the first retry delay for read-only calls (doubled each try).
	Backoff time.Duration
	// Now is the clock for the getnonce timestamp; nil means time.Now.
	Now func() time.Time
}

// New builds a client with the given HTTP timeout, honoring WITHINGS_API_BASE.
func New(version string, timeout time.Duration) *Client {
	return &Client{
		BaseURL:   cliauth.APIBase(),
		HTTP:      &http.Client{Timeout: timeout, CheckRedirect: cliauth.NoRedirect},
		UserAgent: "withings-cli/" + version,
		Backoff:   500 * time.Millisecond,
	}
}

// AuthMode returns how a call with these parameters authenticates: the
// endpoint's primary mode, or a signature for the two endpoints that switch to
// one for certain inputs (heart get with signal_token, notify subscribe with
// appli 53).
func (ep *Endpoint) AuthMode(params url.Values) string {
	if w := ep.SignatureWhen; w != nil && ep.Auth == AuthBearer {
		if v := params.Get(w.Param); v != "" && (w.Equals == "" || w.Equals == v) {
			return AuthSignature
		}
	}
	return ep.Auth
}

func (ep *Endpoint) requestURL(base string) string {
	if !ep.RPC() {
		return cliauth.AuthorizeEndpoint() // the browser consent URL lives on another host
	}
	return base + "/" + ep.Path
}

// Preview is what --dry-run prints: the exact request, with secrets redacted,
// and nothing sent.
type Preview struct {
	DryRun   bool              `json:"dry_run"`
	Sent     bool              `json:"sent"`
	Endpoint string            `json:"endpoint"`
	Mutating bool              `json:"mutating"`
	Auth     string            `json:"auth"`
	Method   string            `json:"method"`
	URL      string            `json:"url"`
	Headers  map[string]string `json:"headers"`
	Params   map[string]string `json:"params"`
}

// secretParams are redacted in a preview: credentials the client adds, and
// caller-supplied values that are themselves bearer-like secrets.
var secretParams = []string{"signature", "client_secret", "refresh_token", "code", "access_token",
	"signal_token", "recovery_code"}

// Preview describes the request Call would send for normalized params. It
// touches neither the network nor the credential store.
func (c *Client) Preview(ep *Endpoint, params url.Values) Preview {
	mode := ep.AuthMode(params)
	p := Preview{
		DryRun: true, Endpoint: ep.Name(), Mutating: ep.Mutating, Auth: mode,
		Method: ep.HTTPMethod, URL: ep.requestURL(c.BaseURL),
		Headers: map[string]string{}, Params: map[string]string{},
	}
	for k := range params {
		p.Params[k] = params.Get(k)
	}
	if !ep.RPC() {
		p.Params["client_id"] = previewClient
		return p
	}
	p.Params["action"] = ep.Action
	p.Headers["Content-Type"] = "application/x-www-form-urlencoded"
	p.Headers["User-Agent"] = c.UserAgent
	switch mode {
	case AuthBearer:
		p.Headers["Authorization"] = "Bearer " + redacted
	case AuthSignature:
		p.Params["client_id"] = previewClient
		p.Params["signature"] = redacted
		if ep.Action == "getnonce" {
			p.Params["timestamp"] = "<unix seconds when the request is sent>"
		} else {
			p.Params["nonce"] = previewNonce
		}
	}
	for _, k := range secretParams {
		if _, ok := p.Params[k]; ok {
			p.Params[k] = redacted
		}
	}
	return p
}

// Call performs one endpoint call with normalized params (see BuildParams)
// and returns Withings' "body" unwrapped. A non-zero wrapper status, which
// Withings sends with HTTP 200, comes back as an *envelope.Error.
//
// Read-only calls are retried with backoff on transport errors, HTTP 5xx and
// status 522; mutating calls are never retried. A token Withings rejects is
// refreshed once (when Refresh is set) and the call repeated, which is safe
// for any call because the rejected request did nothing.
func (c *Client) Call(ctx context.Context, ep *Endpoint, params url.Values) (json.RawMessage, error) {
	if !ep.RPC() {
		return c.authorizeURL(ctx, ep, params)
	}
	attempts := 1
	if !ep.Mutating {
		attempts = readAttempts
	}
	token, refreshed := "", false
	for try := 1; ; try++ {
		body, retryable, err := c.once(ctx, ep, params, token)
		if err == nil {
			return body, nil
		}
		env := envelope.From(err)
		if env.Kind == envelope.KindAuth && env.Status != 0 && !refreshed &&
			c.Refresh != nil && ep.AuthMode(params) == AuthBearer {
			refreshed = true
			if fresh, rerr := c.Refresh(ctx); rerr == nil && fresh != "" {
				token = fresh
				try--
				continue
			}
		}
		if !retryable || try >= attempts {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, transportError(ctx.Err())
		case <-time.After(c.Backoff << (try - 1)):
		}
	}
}

// once sends the request a single time.
func (c *Client) once(ctx context.Context, ep *Endpoint, params url.Values, token string) (body json.RawMessage, retryable bool, err error) {
	form := url.Values{}
	for k, v := range params {
		form[k] = v
	}
	form.Set("action", ep.Action)

	mode := ep.AuthMode(params)
	switch mode {
	case AuthBearer:
		if token == "" {
			if c.Token == nil {
				return nil, false, envelope.New(envelope.KindAuth, "no_credentials",
					"no Withings credentials are configured", "run 'withings auth login'")
			}
			if token, err = c.Token(ctx); err != nil {
				return nil, false, err
			}
		}
	case AuthSignature:
		if c.ClientCreds == nil {
			return nil, false, envelope.New(envelope.KindAuth, "no_client_credentials",
				"no client id/secret are configured for signed calls", "run 'withings auth login'")
		}
		id, secret, cerr := c.ClientCreds(ctx)
		if cerr != nil {
			return nil, false, cerr
		}
		form.Set("client_id", id)
		if ep.Action == "getnonce" {
			now := time.Now
			if c.Now != nil {
				now = c.Now
			}
			ts := strconv.FormatInt(now().Unix(), 10)
			form.Set("timestamp", ts)
			form.Set("signature", cliauth.Signature(secret, ep.Action, id, ts))
		} else {
			nonce, nerr := c.nonce(ctx)
			if nerr != nil {
				// Say which call the nonce was for; the failure itself is about
				// `signature getnonce` (usually the client id/secret).
				env := *envelope.From(nerr)
				env.Message = "fetching the nonce to sign " + ep.Name() + " failed: " + env.Message
				return nil, false, &env
			}
			form.Set("nonce", nonce)
			form.Set("signature", cliauth.Signature(secret, ep.Action, id, nonce))
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep.requestURL(c.BaseURL), strings.NewReader(form.Encode()))
	if err != nil {
		return nil, false, envelope.New(envelope.KindInternal, "bad_request", err.Error(), "")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.UserAgent)
	if mode == AuthBearer {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, ctx.Err() == nil, transportError(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return nil, ctx.Err() == nil, transportError(err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode >= 500, httpError(ep, resp.StatusCode)
	}

	var wrapper struct {
		Status *int            `json:"status"`
		Body   json.RawMessage `json:"body"`
		Error  string          `json:"error"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil || wrapper.Status == nil {
		return nil, false, envelope.New(envelope.KindAPI, "bad_response",
			ep.Name()+": Withings returned something that is not its {status, body} JSON wrapper",
			"retry; if "+EnvAPIBase+" is set, check it points at a Withings-compatible API")
	}
	if *wrapper.Status != 0 {
		return nil, *wrapper.Status == 522, StatusError(ep, mode, *wrapper.Status, wrapper.Error)
	}
	if len(bytes.TrimSpace(wrapper.Body)) == 0 {
		return json.RawMessage("{}"), false, nil
	}
	return wrapper.Body, false, nil
}

// nonce fetches the single-use nonce a signed call must carry, through the
// registry's own `signature getnonce` endpoint.
func (c *Client) nonce(ctx context.Context) (string, error) {
	body, _, err := c.once(ctx, MustFind("signature", "getnonce"), nil, "")
	if err != nil {
		return "", err
	}
	var out struct {
		Nonce string `json:"nonce"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.Nonce == "" {
		return "", envelope.New(envelope.KindAPI, "bad_response", "signature getnonce returned no nonce", "retry")
	}
	return out.Nonce, nil
}

// authorizeURL "calls" the browser authorize endpoint: it only builds the URL.
func (c *Client) authorizeURL(ctx context.Context, ep *Endpoint, params url.Values) (json.RawMessage, error) {
	q := url.Values{}
	for k, v := range params {
		q[k] = v
	}
	if c.ClientCreds == nil {
		return nil, envelope.New(envelope.KindAuth, "no_client_credentials", "no client id is configured", "run 'withings auth login'")
	}
	id, _, err := c.ClientCreds(ctx)
	if err != nil {
		return nil, err
	}
	q.Set("client_id", id)
	return marshalJSON(map[string]string{
		"url":  ep.requestURL(c.BaseURL) + "?" + q.Encode(),
		"note": "open this URL in a browser; the redirect carries ?code=...&state=... and the code is valid for 30 seconds",
	})
}

// Stream walks every page (and, for window-limited endpoints, every window)
// of ep and passes each record of its list key to emit. Endpoints without a
// list key emit one record per page: the body itself. It returns the number
// of calls made, including one that failed.
func (c *Client) Stream(ctx context.Context, ep *Endpoint, params url.Values, emit func(json.RawMessage) error) (int, error) {
	pages := 0
	for _, win := range ep.windows(params) {
		seen := map[string]bool{win.Get("offset"): true}
		for {
			if pages >= maxPages {
				return pages, envelope.New(envelope.KindAPI, "pagination_runaway",
					fmt.Sprintf("%s: stopped after %d pages", ep.Name(), pages), "narrow the date window")
			}
			pages++ // the request counts whether or not it succeeds
			body, err := c.Call(ctx, ep, win)
			if err != nil {
				return pages, err
			}
			records, err := Records(body, ep.ListKey)
			if err != nil {
				return pages, err
			}
			for _, r := range records {
				if err := emit(r); err != nil {
					return pages, err
				}
			}
			more, next := MoreOffset(body)
			if !ep.Paginated() || !more {
				break
			}
			// An offset already requested (the same one again, or a cycle
			// A, B, A, ...) would loop until the page cap, re-emitting records
			// and burning the rate limit the whole time.
			if seen[next] {
				return pages, envelope.New(envelope.KindAPI, "pagination_stuck",
					fmt.Sprintf("%s: Withings reported more data but did not advance the offset (%s)", ep.Name(), next),
					"retry later; pass --offset to resume manually")
			}
			seen[next] = true
			win = cloneValues(win)
			win.Set("offset", next)
		}
	}
	return pages, nil
}

// windows splits a too-wide startdate..enddate range into consecutive windows
// of the endpoint's maximum span; other calls are a single window.
func (ep *Endpoint) windows(params url.Values) []url.Values {
	s, serr := strconv.ParseInt(params.Get("startdate"), 10, 64)
	e, eerr := strconv.ParseInt(params.Get("enddate"), 10, 64)
	if ep.MaxWindowSeconds <= 0 || serr != nil || eerr != nil || e-s <= ep.MaxWindowSeconds {
		return []url.Values{params}
	}
	var out []url.Values
	for from := s; from <= e; from += ep.MaxWindowSeconds + 1 {
		to := min(from+ep.MaxWindowSeconds, e)
		w := cloneValues(params)
		w.Set("startdate", strconv.FormatInt(from, 10))
		w.Set("enddate", strconv.FormatInt(to, 10))
		out = append(out, w)
	}
	return out
}

func cloneValues(v url.Values) url.Values {
	out := url.Values{}
	for k, vals := range v {
		out[k] = slices.Clone(vals)
	}
	return out
}

// MoreOffset reads the pagination keys of a response body. `more` is an
// integer on measure getmeas and a boolean everywhere else, so it is read as
// "truthy".
func MoreOffset(body json.RawMessage) (more bool, offset string) {
	var page struct {
		More   any `json:"more"`
		Offset any `json:"offset"`
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&page); err != nil {
		return false, ""
	}
	switch m := page.More.(type) {
	case bool:
		more = m
	case json.Number:
		more = m.String() != "0"
	case string:
		more = m != "" && m != "0" && m != "false"
	}
	return more, scalarString(page.Offset)
}

// Records extracts the records under listKey. An array yields its elements.
// An object keyed by timestamp (the intraday `series`) yields one record per
// key in ascending order, with the key added as "timestamp". An empty listKey
// yields the body itself.
func Records(body json.RawMessage, listKey string) ([]json.RawMessage, error) {
	if listKey == "" {
		return []json.RawMessage{body}, nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(body, &obj); err != nil {
		return nil, nil // a body that is not an object has no list
	}
	raw := bytes.TrimSpace(obj[listKey])
	switch {
	case len(raw) == 0 || raw[0] == 'n':
		return nil, nil
	case raw[0] == '[':
		var arr []json.RawMessage
		if err := json.Unmarshal(raw, &arr); err != nil {
			return nil, envelope.New(envelope.KindAPI, "bad_response", "could not decode "+listKey+": "+err.Error(), "")
		}
		return arr, nil
	case raw[0] == '{':
		var keyed map[string]json.RawMessage
		if err := json.Unmarshal(raw, &keyed); err != nil {
			return nil, envelope.New(envelope.KindAPI, "bad_response", "could not decode "+listKey+": "+err.Error(), "")
		}
		keys := make([]string, 0, len(keyed))
		for k := range keyed {
			keys = append(keys, k)
		}
		slices.SortFunc(keys, func(a, b string) int {
			an, aerr := strconv.ParseInt(a, 10, 64)
			bn, berr := strconv.ParseInt(b, 10, 64)
			if aerr == nil && berr == nil {
				return int(min(max(an-bn, -1), 1))
			}
			return strings.Compare(a, b)
		})
		out := make([]json.RawMessage, 0, len(keys))
		for _, k := range keys {
			var ts any = k
			if n, err := strconv.ParseInt(k, 10, 64); err == nil {
				ts = n
			}
			rec := map[string]any{"timestamp": ts}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(keyed[k], &fields); err == nil {
				for fk, fv := range fields {
					rec[fk] = fv
				}
			} else {
				rec["value"] = keyed[k]
			}
			b, _ := marshalJSON(rec)
			out = append(out, b)
		}
		return out, nil
	}
	return []json.RawMessage{raw}, nil
}

func transportError(err error) *envelope.Error {
	if errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err) {
		return envelope.New(envelope.KindNetwork, "timeout", "timed out talking to Withings",
			"retry with backoff, or raise --timeout")
	}
	if errors.Is(err, context.Canceled) {
		return envelope.New(envelope.KindNetwork, "canceled", "the request was canceled", "run the command again")
	}
	// A *url.Error carries the URL, which never holds secrets here (they travel
	// in the form body and the Authorization header).
	return envelope.New(envelope.KindNetwork, "request_failed", "could not reach Withings: "+err.Error(),
		"check connectivity with 'withings doctor', then retry with backoff")
}

func httpError(ep *Endpoint, code int) *envelope.Error {
	msg := fmt.Sprintf("%s: Withings answered HTTP %d", ep.Name(), code)
	switch {
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return envelope.New(envelope.KindAuth, "http_unauthorized", msg, authHint)
	case code == http.StatusTooManyRequests:
		return envelope.New(envelope.KindRateLimit, "rate_limited", msg, rateHint)
	case code >= 500:
		return envelope.New(envelope.KindAPI, "http_server_error", msg, "Withings had a server-side problem; retry with backoff")
	}
	return envelope.New(envelope.KindAPI, "http_error", msg,
		"Withings normally answers HTTP 200; check "+EnvAPIBase+" if it is set")
}

const (
	authHint = "run 'withings auth login' to re-authorize; if WITHINGS_TOKEN is set it is invalid or expired (access tokens last 3 hours)"
	rateHint = "Withings allows 120 requests/minute per application on the free plan and sends no Retry-After: " +
		"wait 60 seconds, then retry with exponential backoff"
	partnerHint = "this is a partner endpoint: it needs a Withings partner/enterprise plan (a signed contract), " +
		"which a self-serve developer app does not have"
)

type statusRange struct{ lo, hi int }

func inRanges(n int, rs []statusRange) bool {
	for _, r := range rs {
		if n >= r.lo && n <= r.hi {
			return true
		}
	}
	return false
}

// The status families Withings documents ("Response Status" in the vendor
// spec; docs/API-ENDPOINTS.md section 5). Anything not listed is the generic
// "An error occurred" family.
var (
	statusAuth          = []statusRange{{100, 102}, {200, 200}, {401, 401}}
	statusInvalidParams = []statusRange{
		{201, 213}, {216, 218}, {220, 221}, {223, 223}, {225, 225}, {227, 230}, {234, 236}, {238, 238},
		{240, 252}, {254, 254}, {260, 267}, {271, 272}, {275, 276}, {283, 288}, {290, 290}, {293, 295},
		{297, 297}, {300, 304}, {321, 321}, {323, 353}, {380, 382}, {400, 400}, {501, 511}, {523, 523},
		{532, 532}, {3017, 3019},
	}
	statusUnauthorized = []statusRange{{214, 214}, {277, 277}, {2553, 2553}, {2555, 2555}}
)

// Reasons for individual invalid-params codes whose meaning is known.
var invalidParamReasons = map[int]string{
	247: "invalid_userid",
	250: "userid_mismatch",
	286: "no_such_subscription",
	293: "bad_callback_url",
	294: "no_notification_callback",
	304: "bad_authorization_code",
	342: "bad_oauth_credentials",
	343: "bad_access_token",
	501: "invalid_session",
}

// StatusFamily names the documented family of a Withings wrapper status.
func StatusFamily(status int) string {
	switch {
	case status == 0:
		return "ok"
	case inRanges(status, statusAuth):
		return "authentication_failed"
	case inRanges(status, statusInvalidParams):
		return "invalid_params"
	case inRanges(status, statusUnauthorized):
		return "unauthorized"
	case status == 601:
		return "too_many_requests"
	case status == 2554:
		return "not_implemented"
	case status == 522:
		return "timeout"
	case status == 524:
		return "bad_state"
	}
	return "error"
}

// StatusError maps a non-zero Withings wrapper status to the error envelope:
// kind by family, a stable reason, Withings' own message, and a hint for the
// next step. mode is the auth mode the call used.
func StatusError(ep *Endpoint, mode string, status int, detail string) *envelope.Error {
	var (
		kind   envelope.Kind
		reason string
		hint   string
		label  string
	)
	switch StatusFamily(status) {
	case "authentication_failed":
		kind, reason, label, hint = envelope.KindAuth, "auth_failed", "authentication failed", authHint
		if status == 401 {
			reason = "invalid_token"
		}
		if mode == AuthSignature {
			hint = "check the client id/secret ('withings auth login' stores them; WITHINGS_CLIENT_ID/WITHINGS_CLIENT_SECRET override) and the system clock"
		}
	case "invalid_params":
		kind, reason, label = envelope.KindUsage, "invalid_params", "invalid params"
		if r, ok := invalidParamReasons[status]; ok {
			reason = r
		}
		hint = "Withings rejected the parameters; compare them with 'withings schema " + ep.Name() + "'"
		switch {
		case status == 286:
			hint = "no subscription matches that callbackurl/appli; list them with 'withings notify list'"
		case status == 293:
			hint = "the callback URL must be HTTPS on a domain name, port 443, at most 255 characters, and answer an HTTP HEAD with 2xx"
		case status == 342 || status == 343 || status == 501:
			hint = "Withings saw no usable credentials; " + authHint
		case mode == AuthSignature:
			hint += "; this status is also returned for a wrong client id/secret"
		}
	case "unauthorized":
		kind, reason, label = envelope.KindForbidden, "not_entitled", "unauthorized"
		hint = "the token's scopes or the application's plan do not allow this call; retrying will not help"
		if len(ep.Scopes) > 0 {
			need := "all of"
			if ep.ScopesMode == "any_of" {
				need = "one of"
			}
			// --scopes replaces the grant, so the command has to carry the
			// scopes the user already has, not only the missing one.
			hint = fmt.Sprintf("this call needs %s the scopes %s: re-authorize with 'withings auth login --scopes %s' "+
				"(the scopes granted now plus the missing one; --scopes replaces the grant, it does not add to it). "+
				"If the scope is already granted, the data needs a higher Withings API plan",
				need, strings.Join(ep.Scopes, ", "),
				strings.Join(cliauth.ScopesWith(ep.Scopes, ep.ScopesMode == "any_of"), ","))
		}
	case "too_many_requests":
		kind, reason, label, hint = envelope.KindRateLimit, "rate_limited", "too many requests", rateHint
	case "timeout":
		kind, reason, label = envelope.KindNetwork, "upstream_timeout", "timeout"
		hint = "Withings timed out server-side; retry with backoff"
	case "not_implemented":
		kind, reason, label = envelope.KindAPI, "not_implemented", "not implemented"
		hint = "Withings does not know this service/action for your application; check " + EnvAPIBase + " if it is set"
	case "bad_state":
		kind, reason, label = envelope.KindAPI, "bad_state", "bad state"
		hint = "the operation is not valid in the resource's current state; inspect it before retrying"
	default:
		kind, reason, label = envelope.KindAPI, "upstream_error", "an error occurred"
		hint = "a generic Withings-side error; verify the parameters and credentials, retry with backoff, then report it"
	}
	// Any rejection of a partner endpoint most likely means "no contract",
	// whichever family Withings chose to report it in.
	if ep.Partner() && kind != envelope.KindRateLimit && kind != envelope.KindNetwork {
		hint = partnerHint + ". " + hint
	}
	msg := fmt.Sprintf("%s: Withings status %d (%s)", ep.Name(), status, label)
	if detail != "" {
		msg += ": " + detail
	}
	e := envelope.New(kind, reason, msg, hint)
	e.Status = status
	return e
}

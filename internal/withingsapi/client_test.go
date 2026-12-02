package withingsapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
)

// fake is an httptest Withings: it records every request and answers with
// whatever the test's handler returns as the JSON wrapper.
type fake struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	calls  []call
	handle func(c call) string
}

type call struct {
	path   string
	form   url.Values
	header http.Header
}

func newFake(t *testing.T, handle func(c call) string) *fake {
	f := &fake{t: t, handle: handle}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/x-www-form-urlencoded" {
			t.Errorf("Content-Type = %q", ct)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("parsing form: %v", err)
		}
		if len(r.URL.RawQuery) > 0 {
			t.Errorf("parameters leaked into the URL: %s", r.URL.RawQuery)
		}
		c := call{path: r.URL.Path, form: r.PostForm, header: r.Header}
		f.mu.Lock()
		f.calls = append(f.calls, c)
		f.mu.Unlock()
		out := f.handle(c)
		if code, rest, ok := strings.Cut(out, "HTTP "); ok && code == "" {
			var status int
			fmt.Sscanf(rest, "%d", &status)
			w.WriteHeader(status)
			return
		}
		fmt.Fprint(w, out)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fake) client() *Client {
	return &Client{
		BaseURL:   f.srv.URL,
		HTTP:      &http.Client{Timeout: 5 * time.Second},
		UserAgent: "withings-cli/test",
		Backoff:   time.Millisecond,
		Token:     func(context.Context) (string, error) { return "tok-1", nil },
		ClientCreds: func(context.Context) (string, string, error) {
			return "client-abc", "secret-xyz", nil
		},
		Now: func() time.Time { return time.Unix(1700000000, 0) },
	}
}

func (f *fake) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func ok(body string) string { return `{"status":0,"body":` + body + `}` }

func TestCallBearerRequestShape(t *testing.T) {
	f := newFake(t, func(call) string { return ok(`{"measuregrps":[],"more":0,"offset":0}`) })
	body, err := f.client().Call(context.Background(), MustFind("measure", "getmeas"),
		url.Values{"meastypes": {"1,6"}, "category": {"1"}})
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != `{"measuregrps":[],"more":0,"offset":0}` {
		t.Errorf("body = %s, want Withings' body unwrapped from the status wrapper", body)
	}
	c := f.calls[0]
	if c.path != "/measure" {
		t.Errorf("path = %q, want /measure (getmeas is not under /v2)", c.path)
	}
	if got := c.header.Get("Authorization"); got != "Bearer tok-1" {
		t.Errorf("Authorization = %q", got)
	}
	if got := c.header.Get("User-Agent"); got != "withings-cli/test" {
		t.Errorf("User-Agent = %q", got)
	}
	want := url.Values{"action": {"getmeas"}, "meastypes": {"1,6"}, "category": {"1"}}
	if c.form.Encode() != want.Encode() {
		t.Errorf("form = %s, want %s", c.form.Encode(), want.Encode())
	}
}

func TestCallPaths(t *testing.T) {
	f := newFake(t, func(call) string { return ok(`{}`) })
	for name, path := range map[string]string{
		"measure getactivity": "/v2/measure", "notify list": "/notify",
		"sleep getsummary": "/v2/sleep", "user getdevice": "/v2/user",
	} {
		service, action, _ := strings.Cut(name, " ")
		if _, err := f.client().Call(context.Background(), MustFind(service, action), nil); err != nil {
			t.Fatal(err)
		}
		if got := f.calls[len(f.calls)-1].path; got != path {
			t.Errorf("%s: path = %q, want %q", name, got, path)
		}
	}
}

// TestSignedCallVector pins the signature scheme to fixed vectors computed
// independently (HMAC-SHA256, hex, key = client secret):
//
//	getnonce: "getnonce,client-abc,1700000000"
//	revoke:   "revoke,client-abc,nonce-123"
func TestSignedCallVector(t *testing.T) {
	const (
		nonceSig  = "785eff7585134f5db51e23b7dd165d7a604fe5918d4ced21f9db61e8af97172f"
		revokeSig = "a1662a68c5d01371a1e1eeccf13757636064b5e296d57acdf90522b6b450e4ea"
	)
	f := newFake(t, func(c call) string {
		if c.form.Get("action") == "getnonce" {
			return ok(`{"nonce":"nonce-123"}`)
		}
		return ok(`{}`)
	})
	if _, err := f.client().Call(context.Background(), MustFind("oauth2", "revoke"), url.Values{"userid": {"42"}}); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 2 {
		t.Fatalf("made %d requests, want 2 (getnonce, then the signed call)", len(f.calls))
	}
	nonce, signed := f.calls[0], f.calls[1]
	if nonce.path != "/v2/signature" {
		t.Errorf("nonce path = %q", nonce.path)
	}
	wantNonce := url.Values{"action": {"getnonce"}, "client_id": {"client-abc"}, "timestamp": {"1700000000"}, "signature": {nonceSig}}
	if nonce.form.Encode() != wantNonce.Encode() {
		t.Errorf("getnonce form = %s\nwant %s", nonce.form.Encode(), wantNonce.Encode())
	}
	wantSigned := url.Values{"action": {"revoke"}, "client_id": {"client-abc"}, "nonce": {"nonce-123"}, "signature": {revokeSig}, "userid": {"42"}}
	if signed.path != "/v2/oauth2" || signed.form.Encode() != wantSigned.Encode() {
		t.Errorf("signed call = %s %s\nwant /v2/oauth2 %s", signed.path, signed.form.Encode(), wantSigned.Encode())
	}
	for _, c := range f.calls {
		if c.header.Get("Authorization") != "" {
			t.Error("a signed call must not carry the user's bearer token")
		}
		if c.form.Get("client_secret") != "" {
			t.Error("the client secret must never be sent")
		}
	}
}

func TestSignatureModeSwitch(t *testing.T) {
	f := newFake(t, func(c call) string {
		if c.form.Get("action") == "getnonce" {
			return ok(`{"nonce":"n"}`)
		}
		return ok(`{}`)
	})
	cases := []struct {
		service, action string
		params          url.Values
		signed          bool
	}{
		{"heart", "get", url.Values{"signalid": {"7"}}, false},
		{"heart", "get", url.Values{"signal_token": {"st"}}, true},
		{"notify", "subscribe", url.Values{"callbackurl": {"https://e.com"}, "appli": {"1"}}, false},
		{"notify", "subscribe", url.Values{"callbackurl": {"https://e.com"}, "appli": {"53"}}, true},
	}
	for _, tc := range cases {
		if _, err := f.client().Call(context.Background(), MustFind(tc.service, tc.action), tc.params); err != nil {
			t.Fatal(err)
		}
		last := f.calls[len(f.calls)-1]
		if signed := last.form.Get("signature") != ""; signed != tc.signed {
			t.Errorf("%s %s %v: signed = %v, want %v", tc.service, tc.action, tc.params, signed, tc.signed)
		}
		if bearer := last.header.Get("Authorization") != ""; bearer == tc.signed {
			t.Errorf("%s %s %v: bearer = %v, want %v", tc.service, tc.action, tc.params, bearer, !tc.signed)
		}
	}
}

func TestStatusMapping(t *testing.T) {
	cases := []struct {
		status int
		kind   envelope.Kind
		code   int
		reason string
	}{
		{100, envelope.KindAuth, 2, "auth_failed"},
		{101, envelope.KindAuth, 2, "auth_failed"},
		{102, envelope.KindAuth, 2, "auth_failed"},
		{200, envelope.KindAuth, 2, "auth_failed"},
		{401, envelope.KindAuth, 2, "invalid_token"},
		{201, envelope.KindUsage, 3, "invalid_params"},
		{213, envelope.KindUsage, 3, "invalid_params"},
		{247, envelope.KindUsage, 3, "invalid_userid"},
		{286, envelope.KindUsage, 3, "no_such_subscription"},
		{293, envelope.KindUsage, 3, "bad_callback_url"},
		{304, envelope.KindUsage, 3, "bad_authorization_code"},
		{343, envelope.KindUsage, 3, "bad_access_token"},
		{400, envelope.KindUsage, 3, "invalid_params"},
		{501, envelope.KindUsage, 3, "invalid_session"},
		{503, envelope.KindUsage, 3, "invalid_params"},
		{3018, envelope.KindUsage, 3, "invalid_params"},
		{214, envelope.KindForbidden, 8, "not_entitled"},
		{277, envelope.KindForbidden, 8, "not_entitled"},
		{2553, envelope.KindForbidden, 8, "not_entitled"},
		{2555, envelope.KindForbidden, 8, "not_entitled"},
		{601, envelope.KindRateLimit, 7, "rate_limited"},
		{522, envelope.KindNetwork, 6, "upstream_timeout"},
		{2554, envelope.KindAPI, 5, "not_implemented"},
		{524, envelope.KindAPI, 5, "bad_state"},
		{215, envelope.KindAPI, 5, "upstream_error"},
		{402, envelope.KindAPI, 5, "upstream_error"},
		{602, envelope.KindAPI, 5, "upstream_error"},
		{2552, envelope.KindAPI, 5, "upstream_error"},
		{5000, envelope.KindAPI, 5, "upstream_error"},
		{10000, envelope.KindAPI, 5, "upstream_error"},
		{99999, envelope.KindAPI, 5, "upstream_error"}, // undocumented: generic
	}
	for _, tc := range cases {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			f := newFake(t, func(call) string {
				return fmt.Sprintf(`{"status":%d,"body":{},"error":"upstream said no"}`, tc.status)
			})
			_, err := f.client().Call(context.Background(), MustFind("measure", "getmeas"), nil)
			env, isEnv := errors.AsType[*envelope.Error](err)
			if !isEnv {
				t.Fatalf("err = %v, want an envelope (HTTP 200 with a non-zero status is an error)", err)
			}
			if env.Kind != tc.kind || env.Code != tc.code || env.Reason != tc.reason {
				t.Errorf("got %s/%d/%s, want %s/%d/%s", env.Kind, env.Code, env.Reason, tc.kind, tc.code, tc.reason)
			}
			if env.Status != tc.status {
				t.Errorf("envelope status = %d, want %d", env.Status, tc.status)
			}
			if !strings.Contains(env.Message, "upstream said no") || !strings.Contains(env.Message, "measure getmeas") {
				t.Errorf("message %q should carry Withings' error text and the endpoint", env.Message)
			}
			if env.Hint == "" {
				t.Error("every status needs an actionable hint")
			}
		})
	}
}

// TestEveryDocumentedStatusHasAFamily walks the family table from
// docs/API-ENDPOINTS.md section 5 and checks each documented code lands in it.
func TestEveryDocumentedStatusHasAFamily(t *testing.T) {
	families := map[string]string{
		"authentication_failed": "100..102, 200, 401",
		"invalid_params": "201..213, 216..218, 220..221, 223, 225, 227..230, 234..236, 238, 240..252, 254, 260..267, " +
			"271..272, 275..276, 283..288, 290, 293..295, 297, 300..304, 321, 323..353, 380..382, 400, 501..511, 523, 532, 3017..3019",
		"unauthorized":      "214, 277, 2553, 2555",
		"too_many_requests": "601",
		"not_implemented":   "2554",
		"timeout":           "522",
		"bad_state":         "524",
		"error": "215, 219, 222, 224, 226, 231..233, 237, 253, 255..259, 268..270, 273..274, 278..282, 289, 291..292, " +
			"296, 298, 305..320, 322, 370..375, 383, 391, 402, 516..521, 525..531, 533, 602, 700, 1051..1054, 2551..2552, " +
			"2556..2559, 3000..3016, 3020..3024, 5000..5006, 6000, 6010..6011, 9000, 10000",
	}
	total := 0
	for family, list := range families {
		for _, part := range strings.Split(list, ",") {
			var lo, hi int
			part = strings.TrimSpace(part)
			if n, _ := fmt.Sscanf(part, "%d..%d", &lo, &hi); n < 2 {
				fmt.Sscanf(part, "%d", &lo)
				hi = lo
			}
			for s := lo; s <= hi; s++ {
				total++
				if got := StatusFamily(s); got != family {
					t.Errorf("status %d: family %q, want %q", s, got, family)
				}
			}
		}
	}
	if StatusFamily(0) != "ok" {
		t.Error("status 0 is success")
	}
	if total < 200 {
		t.Errorf("only %d codes walked; the table was not parsed", total)
	}
}

func TestStatusHints(t *testing.T) {
	partner := StatusError(MustFind("nudge", "list"), AuthSignature, 2554, "Not implemented")
	if !strings.Contains(partner.Hint, "partner/enterprise plan") {
		t.Errorf("a rejected partner call must say it needs a partner plan; hint = %q", partner.Hint)
	}
	public := StatusError(MustFind("measure", "getmeas"), AuthBearer, 2554, "")
	if strings.Contains(public.Hint, "partner") {
		t.Errorf("a public endpoint must not get the partner hint; hint = %q", public.Hint)
	}
	// A missing scope: the suggested login must keep every scope the user has
	// (--scopes replaces the grant), not name the missing one alone.
	scope := StatusError(MustFind("measure", "getmeas"), AuthBearer, 214, "")
	if !strings.Contains(scope.Hint, "'withings auth login --scopes user.info,user.metrics,user.activity'") {
		t.Errorf("logged out, the hint should give the full default set; hint = %q", scope.Hint)
	}
	t.Setenv(cliauth.EnvConfigDir, t.TempDir())
	if err := cliauth.Open(cliauth.ConfigDir()).Save(cliauth.Credentials{
		Method: cliauth.MethodOAuth, AccessToken: "a", Scopes: []string{"user.info", "user.activity", "user.sleepevents"},
	}); err != nil {
		t.Fatal(err)
	}
	scope = StatusError(MustFind("measure", "getmeas"), AuthBearer, 214, "")
	if !strings.Contains(scope.Hint, "'withings auth login --scopes user.info,user.activity,user.sleepevents,user.metrics'") {
		t.Errorf("the hint must carry the granted scopes plus the missing one; hint = %q", scope.Hint)
	}
	anyOf := StatusError(MustFind("user", "getgoals"), AuthBearer, 214, "")
	if !strings.Contains(anyOf.Hint, "--scopes user.info,user.activity,user.sleepevents'") {
		t.Errorf("an any-of scope that is already granted must not add another; hint = %q", anyOf.Hint)
	}
	rate := StatusError(MustFind("nudge", "list"), AuthSignature, 601, "")
	if !strings.Contains(rate.Hint, "wait 60 seconds") || strings.Contains(rate.Hint, "partner") {
		t.Errorf("rate limit hint = %q", rate.Hint)
	}
	if auth := StatusError(MustFind("measure", "getmeas"), AuthBearer, 401, ""); !strings.Contains(auth.Hint, "withings auth login") {
		t.Errorf("auth hint = %q", auth.Hint)
	}
}

func TestHTTPAndTransportErrors(t *testing.T) {
	cases := []struct {
		answer string
		kind   envelope.Kind
		reason string
	}{
		{"HTTP 401", envelope.KindAuth, "http_unauthorized"},
		{"HTTP 429", envelope.KindRateLimit, "rate_limited"},
		{"HTTP 500", envelope.KindAPI, "http_server_error"},
		{"HTTP 404", envelope.KindAPI, "http_error"},
		{"<html>gateway</html>", envelope.KindAPI, "bad_response"},
		{`{"body":{}}`, envelope.KindAPI, "bad_response"},
	}
	for _, tc := range cases {
		f := newFake(t, func(call) string { return tc.answer })
		_, err := f.client().Call(context.Background(), MustFind("measure", "getmeas"), nil)
		env := envelope.From(err)
		if env.Kind != tc.kind || env.Reason != tc.reason {
			t.Errorf("%s: got %s/%s, want %s/%s", tc.answer, env.Kind, env.Reason, tc.kind, tc.reason)
		}
	}

	// A closed server is a network error, not an API one.
	f := newFake(t, func(call) string { return ok(`{}`) })
	c := f.client()
	f.srv.Close()
	_, err := c.Call(context.Background(), MustFind("measure", "getmeas"), nil)
	if env := envelope.From(err); env.Kind != envelope.KindNetwork || env.Code != envelope.ExitNetwork {
		t.Errorf("closed server: got %s/%s, want network", env.Kind, env.Reason)
	}

	// A slow server trips the context timeout.
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer slow.Close()
	c = f.client()
	c.BaseURL = slow.URL
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, err = c.Call(ctx, MustFind("measure", "getmeas"), nil)
	if env := envelope.From(err); env.Kind != envelope.KindNetwork || env.Reason != "timeout" {
		t.Errorf("timeout: got %s/%s, want network/timeout", env.Kind, env.Reason)
	}
}

func TestRetryPolicy(t *testing.T) {
	failing := func(status string) func(call) string {
		return func(call) string { return status }
	}
	cases := []struct {
		name            string
		service, action string
		params          url.Values
		answer          string
		wantRequests    int
	}{
		{"read call retries a server timeout", "measure", "getmeas", nil, `{"status":522}`, readAttempts},
		{"read call retries HTTP 5xx", "measure", "getmeas", nil, "HTTP 503", readAttempts},
		{"read call does not retry a rate limit", "measure", "getmeas", nil, `{"status":601}`, 1},
		{"read call does not retry invalid params", "measure", "getmeas", nil, `{"status":503}`, 1},
		{"mutating call is never retried", "notify", "subscribe",
			url.Values{"callbackurl": {"https://e.com"}, "appli": {"1"}}, `{"status":522}`, 1},
		{"mutating call is not retried on HTTP 5xx", "notify", "revoke",
			url.Values{"callbackurl": {"https://e.com"}}, "HTTP 502", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(t, failing(tc.answer))
			if _, err := f.client().Call(context.Background(), MustFind(tc.service, tc.action), tc.params); err == nil {
				t.Fatal("expected an error")
			}
			if got := f.count(); got != tc.wantRequests {
				t.Errorf("made %d requests, want %d", got, tc.wantRequests)
			}
		})
	}

	t.Run("a transient failure followed by success succeeds", func(t *testing.T) {
		n := 0
		f := newFake(t, func(call) string {
			n++
			if n == 1 {
				return `{"status":522}`
			}
			return ok(`{"devices":[]}`)
		})
		if _, err := f.client().Call(context.Background(), MustFind("user", "getdevice"), nil); err != nil {
			t.Fatal(err)
		}
	})
}

func TestRejectedTokenIsRefreshedOnce(t *testing.T) {
	f := newFake(t, func(c call) string {
		if c.header.Get("Authorization") == "Bearer tok-2" {
			return ok(`{"fresh":true}`)
		}
		return `{"status":401,"error":"invalid_token"}`
	})
	c := f.client()
	refreshes := 0
	c.Refresh = func(context.Context) (string, error) { refreshes++; return "tok-2", nil }
	body, err := c.Call(context.Background(), MustFind("notify", "subscribe"),
		url.Values{"callbackurl": {"https://e.com"}, "appli": {"1"}})
	if err != nil || string(body) != `{"fresh":true}` {
		t.Fatalf("body = %s, err = %v", body, err)
	}
	if refreshes != 1 || f.count() != 2 {
		t.Errorf("refreshes = %d, requests = %d, want 1 and 2", refreshes, f.count())
	}

	// A token that stays rejected is refreshed once, not in a loop.
	c.Refresh = func(context.Context) (string, error) { refreshes++; return "tok-3", nil }
	if _, err := c.Call(context.Background(), MustFind("measure", "getmeas"), nil); envelope.From(err).Kind != envelope.KindAuth {
		t.Errorf("err = %v, want an auth envelope", err)
	}
	if refreshes != 2 {
		t.Errorf("refreshes = %d, want exactly one more", refreshes)
	}
}

func TestMissingCredentialsAreReportedLazily(t *testing.T) {
	f := newFake(t, func(call) string { return ok(`{}`) })
	c := f.client()
	noToken := envelope.New(envelope.KindAuth, "no_credentials", "none", "run 'withings auth login'")
	c.Token = func(context.Context) (string, error) { return "", noToken }
	if _, err := c.Call(context.Background(), MustFind("measure", "getmeas"), nil); err != noToken {
		t.Errorf("err = %v, want the token provider's envelope", err)
	}
	if f.count() != 0 {
		t.Error("nothing may be sent without credentials")
	}
	// A signed call does not need the user token at all.
	f.handle = func(c call) string { return ok(`{"nonce":"n"}`) }
	if _, err := c.Call(context.Background(), MustFind("signature", "getnonce"), nil); err != nil {
		t.Errorf("signed call failed for lack of a user token: %v", err)
	}
}

func TestStreamPagination(t *testing.T) {
	// getmeas reports `more` as 0/1; every other endpoint as a boolean.
	pages := map[string]string{
		"":   `{"measuregrps":[{"grpid":1},{"grpid":2}],"more":1,"offset":2}`,
		"2":  `{"measuregrps":[{"grpid":3}],"more":1,"offset":3}`,
		"3":  `{"measuregrps":[{"grpid":4}],"more":0,"offset":0}`,
		"b":  `{"series":[{"id":1}],"more":true,"offset":10}`,
		"10": `{"series":[{"id":2}],"more":false,"offset":0}`,
	}
	f := newFake(t, func(c call) string {
		key := c.form.Get("offset")
		if c.form.Get("action") == "getsummary" && key == "" {
			key = "b"
		}
		return ok(pages[key])
	})
	collect := func(service, action string, params url.Values) (records []string, requests int) {
		t.Helper()
		requests, err := f.client().Stream(context.Background(), MustFind(service, action), params,
			func(r json.RawMessage) error { records = append(records, string(r)); return nil })
		if err != nil {
			t.Fatal(err)
		}
		return records, requests
	}
	got, requests := collect("measure", "getmeas", url.Values{"category": {"1"}})
	if want := []string{`{"grpid":1}`, `{"grpid":2}`, `{"grpid":3}`, `{"grpid":4}`}; strings.Join(got, "") != strings.Join(want, "") || requests != 3 {
		t.Errorf("getmeas: %v in %d requests, want %v in 3", got, requests, want)
	}
	for _, c := range f.calls {
		if c.form.Get("category") != "1" {
			t.Error("every page must repeat the original parameters")
		}
	}
	got, requests = collect("sleep", "getsummary", nil)
	if len(got) != 2 || requests != 2 {
		t.Errorf("getsummary: %v in %d requests, want 2 records in 2", got, requests)
	}
}

func TestStreamStopsWhenOffsetDoesNotAdvance(t *testing.T) {
	f := newFake(t, func(call) string { return ok(`{"series":[{"id":1}],"more":true,"offset":5}`) })
	n := 0
	_, err := f.client().Stream(context.Background(), MustFind("heart", "list"), nil,
		func(json.RawMessage) error { n++; return nil })
	if env := envelope.From(err); env.Reason != "pagination_stuck" {
		t.Errorf("err = %v, want pagination_stuck", err)
	}
	if f.count() != 2 {
		t.Errorf("made %d requests, want 2", f.count())
	}
}

func TestStreamChunksWideWindows(t *testing.T) {
	f := newFake(t, func(c call) string {
		return ok(`{"series":{"` + c.form.Get("startdate") + `":{"steps":1}}}`)
	})
	ep := MustFind("measure", "getintradayactivity")
	params, err := ep.BuildParams(map[string]string{"startdate": "2026-11-01", "enddate": "2026-11-02"},
		BuildOpts{AllowWideWindow: true})
	if err != nil {
		t.Fatal(err)
	}
	var records []string
	requests, err := f.client().Stream(context.Background(), ep, params,
		func(r json.RawMessage) error { records = append(records, string(r)); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if requests != 2 || len(records) != 2 {
		t.Fatalf("%d requests, %d records; want 2 and 2 (48 hours in 24-hour chunks)", requests, len(records))
	}
	// The object keyed by timestamp becomes records carrying that timestamp.
	want := `{"steps":1,"timestamp":` + epoch(2026, 11, 1, 0, 0, 0) + `}`
	if records[0] != want {
		t.Errorf("record = %s, want %s", records[0], want)
	}
}

func TestRecords(t *testing.T) {
	cases := []struct{ body, key, want string }{
		{`{"devices":[{"a":1},{"a":2}]}`, "devices", `{"a":1}|{"a":2}`},
		{`{"series":{"20":{"hr":2},"3":{"hr":1}}}`, "series", `{"hr":1,"timestamp":3}|{"hr":2,"timestamp":20}`},
		{`{"series":{"3":61}}`, "series", `{"timestamp":3,"value":61}`},
		{`{"series":null}`, "series", ``},
		{`{}`, "series", ``},
		{`{"users":[1]}`, "", `{"users":[1]}`},
	}
	for _, tc := range cases {
		recs, err := Records(json.RawMessage(tc.body), tc.key)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range recs {
			got = append(got, string(r))
		}
		if strings.Join(got, "|") != tc.want {
			t.Errorf("Records(%s, %q) = %v, want %s", tc.body, tc.key, got, tc.want)
		}
	}
}

func TestPreviewSendsNothingAndRedacts(t *testing.T) {
	f := newFake(t, func(call) string { return ok(`{}`) })
	c := f.client()
	c.Token = func(context.Context) (string, error) { t.Error("dry-run resolved the token"); return "", nil }
	c.ClientCreds = func(context.Context) (string, string, error) {
		t.Error("dry-run resolved the client credentials")
		return "", "", nil
	}

	p := c.Preview(MustFind("notify", "subscribe"), url.Values{"callbackurl": {"https://example.com/hook"}, "appli": {"1"}})
	if !p.DryRun || p.Sent || !p.Mutating || p.Method != "POST" || p.URL != f.srv.URL+"/notify" {
		t.Errorf("preview = %+v", p)
	}
	if p.Headers["Authorization"] != "Bearer <redacted>" {
		t.Errorf("Authorization = %q", p.Headers["Authorization"])
	}
	if p.Params["action"] != "subscribe" || p.Params["callbackurl"] != "https://example.com/hook" || p.Params["appli"] != "1" {
		t.Errorf("params = %v", p.Params)
	}

	signed := c.Preview(MustFind("oauth2", "requesttoken"),
		url.Values{"grant_type": {"refresh_token"}, "refresh_token": {"super-secret"}})
	blob, _ := json.Marshal(signed)
	for _, secret := range []string{"super-secret", "secret-xyz", "tok-1"} {
		if strings.Contains(string(blob), secret) {
			t.Errorf("preview leaks %q: %s", secret, blob)
		}
	}
	if signed.Params["signature"] != "<redacted>" || signed.Params["refresh_token"] != "<redacted>" || signed.Params["nonce"] == "" {
		t.Errorf("signed preview params = %v", signed.Params)
	}
	if _, has := signed.Headers["Authorization"]; has {
		t.Error("a signed request carries no Authorization header")
	}
	if f.count() != 0 {
		t.Errorf("dry-run sent %d requests", f.count())
	}
}

func TestAuthorizeURLIsBuiltNotCalled(t *testing.T) {
	f := newFake(t, func(call) string { return ok(`{}`) })
	ep := MustFind("oauth2", "authorize2")
	params, err := ep.BuildParams(map[string]string{"state": "xyz", "scope": "user.info,user.metrics", "redirect_uri": "http://localhost:8989/callback"}, BuildOpts{})
	if err != nil {
		t.Fatal(err)
	}
	body, err := f.client().Call(context.Background(), ep, params)
	if err != nil {
		t.Fatal(err)
	}
	var out struct{ URL string }
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(out.URL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Host != "account.withings.com" || q.Get("client_id") != "client-abc" || q.Get("response_type") != "code" ||
		q.Get("scope") != "user.info,user.metrics" || q.Get("state") != "xyz" {
		t.Errorf("url = %s", out.URL)
	}
	if f.count() != 0 {
		t.Error("the authorize URL is for a browser; nothing may be requested")
	}
}

func TestNewHonorsBaseURLOverride(t *testing.T) {
	t.Setenv(EnvAPIBase, "http://127.0.0.1:9/")
	if c := New("1.2.3", time.Second); c.BaseURL != "http://127.0.0.1:9" || c.UserAgent != "withings-cli/1.2.3" {
		t.Errorf("client = %+v", c)
	}
	t.Setenv(EnvAPIBase, "")
	if c := New("dev", time.Second); c.BaseURL != DefaultBaseURL {
		t.Errorf("BaseURL = %q", c.BaseURL)
	}
}

// A redirect must not be followed: Go re-sends the POST body (signature,
// refresh token, client secret) on a 307/308 to whichever host is named.
func TestRedirectsAreNotFollowed(t *testing.T) {
	var leaked atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked.Add(1)
		fmt.Fprint(w, `{"status":0,"body":{}}`)
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()

	t.Setenv(EnvAPIBase, srv.URL)
	c := New("test", 5*time.Second)
	c.Backoff = time.Millisecond
	c.Token = func(context.Context) (string, error) { return "tok", nil }
	_, err := c.Call(context.Background(), MustFind("measure", "getmeas"), url.Values{})
	if env := envelope.From(err); err == nil || env.Kind != envelope.KindAPI || env.Reason != "http_error" {
		t.Errorf("redirected call: got %v, want api/http_error", err)
	}
	if n := leaked.Load(); n != 0 {
		t.Errorf("the request was re-sent to the redirect target %d time(s)", n)
	}
}

// Offsets that cycle (5, 9, 5, ...) advance on every page, so comparing with
// the previous offset alone never notices; the walk must still stop instead
// of looping to the page cap and re-emitting the same records.
func TestStreamStopsWhenOffsetsCycle(t *testing.T) {
	f := newFake(t, func(c call) string {
		next := "5"
		if c.form.Get("offset") == "5" {
			next = "9"
		}
		return ok(`{"series":[{"id":1}],"more":true,"offset":` + next + `}`)
	})
	_, err := f.client().Stream(context.Background(), MustFind("heart", "list"), nil,
		func(json.RawMessage) error { return nil })
	if env := envelope.From(err); env.Reason != "pagination_stuck" {
		t.Errorf("err = %v, want pagination_stuck", err)
	}
	if f.count() != 3 {
		t.Errorf("made %d requests, want 3", f.count())
	}

	// The decoded measure walk (--latest, --all) has the same guard.
	g := newFake(t, func(c call) string {
		next := "5"
		if c.form.Get("offset") == "5" {
			next = "9"
		}
		return ok(`{"measuregrps":[],"more":1,"offset":` + next + `}`)
	})
	cu, _ := FindCurated("weight")
	_, err = cu.Run(context.Background(), g.client(), map[string]string{"latest": "true"}, BuildOpts{})
	if env := envelope.From(err); env.Reason != "pagination_stuck" || g.count() != 3 {
		t.Errorf("weight --latest: err = %v after %d requests, want pagination_stuck after 3", err, g.count())
	}
}

// Values pass through this package as JSON text more than once (MCP arguments,
// intraday records, the authorize URL); none of those steps may HTML-escape.
func TestJSONIsNeverHTMLEscaped(t *testing.T) {
	if got := ArgString([]any{"a&b", "<c>"}); got != `["a&b","<c>"]` {
		t.Errorf("ArgString = %s", got)
	}
	recs, err := Records(json.RawMessage(`{"series":{"10":{"note":"a&b<c>"}}}`), "series")
	if err != nil || len(recs) != 1 || !strings.Contains(string(recs[0]), `"note":"a&b<c>"`) {
		t.Errorf("Records = %s, %v", recs, err)
	}
	f := newFake(t, func(call) string { return "" })
	body, err := f.client().Call(context.Background(), MustFind("oauth2", "authorize2"),
		url.Values{"state": {"s"}, "scope": {"user.info"}, "redirect_uri": {"http://localhost:8989/callback"}})
	if err != nil || strings.Contains(string(body), "\x5cu0026") || !strings.Contains(string(body), "&state=s") {
		t.Errorf("authorize URL = %s, %v", body, err)
	}
}

// Stream's count includes the call that failed.
func TestStreamCountsTheFailedRequest(t *testing.T) {
	f := newFake(t, func(c call) string {
		if c.form.Get("offset") == "" {
			return ok(`{"series":[{"id":1}],"more":true,"offset":5}`)
		}
		return `{"status":601,"error":"Too many request"}`
	})
	n, err := f.client().Stream(context.Background(), MustFind("sleep", "getsummary"), url.Values{},
		func(json.RawMessage) error { return nil })
	if err == nil || n != 2 || f.count() != 2 {
		t.Errorf("Stream = %d requests, %v (the fake saw %d); want 2", n, err, f.count())
	}
}

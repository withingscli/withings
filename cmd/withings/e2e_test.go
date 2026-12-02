package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
)

// strictWithings is an in-process Withings that behaves like the documented
// API (docs/API-ENDPOINTS.md) and refuses everything the real one would, plus
// everything a correct client never sends: an unknown parameter, a repeated
// parameter, a wrong content type, a query string, a reused nonce, a reused
// authorization code or a superseded refresh token. Each violation fails the
// test and is answered with an error status, so the CLI fails as well.
type strictWithings struct {
	t   *testing.T
	srv *httptest.Server

	mu           sync.Mutex
	clientID     string
	clientSecret string
	userID       string
	redirectURI  string
	scope        string

	seq         int
	code        string // the one outstanding authorization code
	access      string // the one valid access token
	refresh     string // the one valid refresh token
	nonces      map[string]bool
	revoked     bool
	issued      []string // every secret this server handed out or verified
	calls       []string // "<path> <action>" in order
	offsets     []string // the offset of every getmeas call
	rejected401 int
}

func newStrictWithings(t *testing.T) *strictWithings {
	t.Helper()
	f := &strictWithings{
		t: t, clientID: "e2e-client-id", clientSecret: "e2e-client-secret-0123456789",
		userID: "9007199254740993", nonces: map[string]bool{},
	}
	f.srv = httptest.NewServer(f)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *strictWithings) secret(prefix string) string {
	f.seq++
	s := fmt.Sprintf("%s-%d-%x", prefix, f.seq, sha256.Sum256(fmt.Append(nil, prefix, f.seq, time.Now().UnixNano())))[:40]
	f.issued = append(f.issued, s)
	return s
}

func (f *strictWithings) sign(values ...string) string {
	mac := hmac.New(sha256.New, []byte(f.clientSecret))
	mac.Write([]byte(strings.Join(values, ",")))
	sig := hex.EncodeToString(mac.Sum(nil))
	f.issued = append(f.issued, sig)
	return sig
}

func (f *strictWithings) ok(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"status": 0, "body": body})
}

// status answers with a Withings error wrapper (HTTP 200, as the real API).
func (f *strictWithings) status(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"status": status, "body": map[string]any{}, "error": msg})
}

// violation is a request a correct client never sends.
func (f *strictWithings) violation(w http.ResponseWriter, format string, args ...any) {
	f.t.Helper()
	msg := fmt.Sprintf(format, args...)
	f.t.Errorf("fake Withings: %s", msg)
	f.status(w, 503, "Invalid Params: "+msg)
}

// params checks that form holds exactly the required parameters plus any of
// the optional ones, each exactly once.
func (f *strictWithings) params(form url.Values, required, optional []string) error {
	for name, vals := range form {
		if len(vals) != 1 {
			return fmt.Errorf("parameter %s sent %d times", name, len(vals))
		}
		if !slices.Contains(required, name) && !slices.Contains(optional, name) {
			return fmt.Errorf("unknown parameter %s", name)
		}
	}
	for _, name := range required {
		if form.Get(name) == "" {
			return fmt.Errorf("missing parameter %s", name)
		}
	}
	return nil
}

func (f *strictWithings) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/": // doctor's reachability probe
		w.WriteHeader(http.StatusOK)
		return
	case r.URL.Path == "/oauth2_user/authorize2":
		f.authorize(w, r)
		return
	}
	if r.Method != http.MethodPost {
		f.violation(w, "%s %s: the API is POST only", r.Method, r.URL.Path)
		return
	}
	if ct := r.Header.Get("Content-Type"); ct != "application/x-www-form-urlencoded" {
		f.violation(w, "%s: Content-Type %q", r.URL.Path, ct)
		return
	}
	if r.URL.RawQuery != "" {
		f.violation(w, "%s: parameters in the query string (%s); they belong in the form body", r.URL.Path, r.URL.RawQuery)
		return
	}
	raw, _ := io.ReadAll(r.Body)
	form, err := url.ParseQuery(string(raw))
	if err != nil {
		f.violation(w, "%s: body is not form-encoded: %v", r.URL.Path, err)
		return
	}
	action := form.Get("action")
	call := r.URL.Path + " " + action
	f.calls = append(f.calls, call)

	if ua := r.Header.Get("User-Agent"); !strings.HasPrefix(ua, "withings-cli/") {
		f.violation(w, "%s: User-Agent %q, want withings-cli/<version>", call, ua)
		return
	}

	bearer := func() bool {
		if f.access == "" || r.Header.Get("Authorization") != "Bearer "+f.access {
			f.rejected401++
			f.status(w, 401, "XRequestID: Not provided invalid_token: The access token provided is invalid")
			return false
		}
		return true
	}
	// signed verifies client_id + nonce + signature and burns the nonce.
	signed := func() bool {
		if r.Header.Get("Authorization") != "" {
			f.violation(w, "%s: a signed call must not carry a bearer token", call)
			return false
		}
		nonce := form.Get("nonce")
		used, issued := f.nonces[nonce]
		switch {
		case form.Get("client_id") != f.clientID:
			f.violation(w, "%s: client_id %q", call, form.Get("client_id"))
		case !issued:
			f.violation(w, "%s: nonce %q was never issued", call, nonce)
		case used:
			f.violation(w, "%s: nonce %q reused", call, nonce)
		case !hmac.Equal([]byte(form.Get("signature")), []byte(f.sign(action, f.clientID, nonce))):
			f.violation(w, "%s: signature is not HMAC-SHA256(secret, %q)", call, action+","+f.clientID+","+nonce)
		default:
			f.nonces[nonce] = true
			return true
		}
		return false
	}

	switch call {
	case "/v2/signature getnonce":
		if err := f.params(form, []string{"action", "client_id", "timestamp", "signature"}, nil); err != nil {
			f.violation(w, "%s: %v", call, err)
			return
		}
		ts, _ := strconv.ParseInt(form.Get("timestamp"), 10, 64)
		if d := time.Now().Unix() - ts; d < -60 || d > 60 {
			f.violation(w, "%s: timestamp %d is not the current time", call, ts)
			return
		}
		if form.Get("client_id") != f.clientID ||
			!hmac.Equal([]byte(form.Get("signature")), []byte(f.sign("getnonce", f.clientID, form.Get("timestamp")))) {
			f.violation(w, "%s: signature is not HMAC-SHA256(secret, \"getnonce,<client_id>,<timestamp>\")", call)
			return
		}
		nonce := f.secret("nonce")
		f.nonces[nonce] = false
		f.ok(w, map[string]any{"nonce": nonce})

	case "/v2/oauth2 requesttoken":
		f.requestToken(w, r, form)

	case "/v2/oauth2 revoke":
		if err := f.params(form, []string{"action", "client_id", "nonce", "signature", "userid"}, nil); err != nil {
			f.violation(w, "%s: %v", call, err)
			return
		}
		if !signed() {
			return
		}
		if form.Get("userid") != f.userID {
			f.violation(w, "%s: userid %q", call, form.Get("userid"))
			return
		}
		f.revoked, f.access, f.refresh = true, "", ""
		f.ok(w, map[string]any{})

	case "/v2/oauth2 getdemoaccess":
		if err := f.params(form, []string{"action", "client_id", "nonce", "signature"}, []string{"scope_oauth2"}); err != nil {
			f.violation(w, "%s: %v", call, err)
			return
		}
		if !signed() {
			return
		}
		f.ok(w, map[string]any{"access_token": "demo-access", "refresh_token": "demo-refresh", "expires_in": 10800})

	case "/measure getmeas":
		if err := f.params(form, []string{"action"},
			[]string{"meastype", "meastypes", "category", "startdate", "enddate", "lastupdate", "offset"}); err != nil {
			f.violation(w, "%s: %v", call, err)
			return
		}
		if !bearer() {
			return
		}
		start, serr := strconv.ParseInt(form.Get("startdate"), 10, 64)
		end, eerr := strconv.ParseInt(form.Get("enddate"), 10, 64)
		if serr != nil || eerr != nil || end <= start || end > time.Now().Unix()+60 {
			f.violation(w, "%s: bad window startdate=%q enddate=%q", call, form.Get("startdate"), form.Get("enddate"))
			return
		}
		if form.Get("meastypes") != "1" || form.Get("category") != "1" {
			f.violation(w, "%s: meastypes=%q category=%q, want 1 and 1", call, form.Get("meastypes"), form.Get("category"))
			return
		}
		f.offsets = append(f.offsets, form.Get("offset"))
		// Five weights over three pages; `more` is an integer on this endpoint.
		group := func(i int) map[string]any {
			return map[string]any{
				"grpid": 5000000000 + i, "attrib": 0, "date": 1793491200 + i*86400, "category": 1,
				"deviceid": "dev", "model": "Body+", "timezone": "Europe/Paris",
				"measures": []map[string]any{{"value": 70000 + i*125, "type": 1, "unit": -3}},
			}
		}
		page := map[string]any{"updatetime": 1793577600, "timezone": "Europe/Paris"}
		switch form.Get("offset") {
		case "":
			page["measuregrps"], page["more"], page["offset"] = []any{group(0), group(1)}, 1, 2
		case "2":
			page["measuregrps"], page["more"], page["offset"] = []any{group(2), group(3)}, 1, 4
		case "4":
			page["measuregrps"], page["more"], page["offset"] = []any{group(4)}, 0, 0
		default:
			f.violation(w, "%s: offset %q was never handed out", call, form.Get("offset"))
			return
		}
		f.ok(w, page)

	case "/v2/user getdevice":
		if err := f.params(form, []string{"action"}, nil); err != nil {
			f.violation(w, "%s: %v", call, err)
			return
		}
		if !bearer() {
			return
		}
		f.ok(w, map[string]any{"devices": []any{}})

	default:
		f.t.Errorf("fake Withings: unexpected call %q", call)
		f.status(w, 2554, "Not implemented")
	}
}

// authorize is the consent screen: it validates the authorize URL and
// redirects the "browser" back with a single-use code.
func (f *strictWithings) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if err := f.params(q, []string{"response_type", "client_id", "state", "scope", "redirect_uri"}, []string{"mode"}); err != nil {
		f.t.Errorf("fake Withings: authorize URL: %v", err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if r.Method != http.MethodGet || q.Get("response_type") != "code" || q.Get("client_id") != f.clientID ||
		strings.Contains(q.Get("scope"), " ") || len(q.Get("state")) < 16 {
		f.t.Errorf("fake Withings: authorize URL: %s %s", r.Method, r.URL.RawQuery)
		http.Error(w, "bad authorize request", http.StatusBadRequest)
		return
	}
	f.code, f.redirectURI, f.scope = f.secret("code"), q.Get("redirect_uri"), q.Get("scope")
	back := url.Values{"code": {f.code}, "state": {q.Get("state")}}
	http.Redirect(w, r, f.redirectURI+"?"+back.Encode(), http.StatusFound)
}

func (f *strictWithings) requestToken(w http.ResponseWriter, r *http.Request, form url.Values) {
	const call = "/v2/oauth2 requesttoken"
	if r.Header.Get("Authorization") != "" {
		f.violation(w, "%s: must not carry a bearer token", call)
		return
	}
	if form.Get("client_id") != f.clientID || form.Get("client_secret") != f.clientSecret {
		f.violation(w, "%s: wrong client id/secret", call)
		return
	}
	switch form.Get("grant_type") {
	case "authorization_code":
		if err := f.params(form, []string{"action", "grant_type", "client_id", "client_secret", "code", "redirect_uri"}, nil); err != nil {
			f.violation(w, "%s: %v", call, err)
			return
		}
		if f.code == "" || form.Get("code") != f.code {
			f.violation(w, "%s: authorization code is unknown or already used", call)
			return
		}
		if form.Get("redirect_uri") != f.redirectURI {
			f.violation(w, "%s: redirect_uri %q differs from the authorize call's %q", call, form.Get("redirect_uri"), f.redirectURI)
			return
		}
		f.code = "" // single use
	case "refresh_token":
		if err := f.params(form, []string{"action", "grant_type", "client_id", "client_secret", "refresh_token"}, nil); err != nil {
			f.violation(w, "%s: %v", call, err)
			return
		}
		if f.refresh == "" || form.Get("refresh_token") != f.refresh {
			f.violation(w, "%s: refresh token is not the current one (a rotated token was reused)", call)
			return
		}
	default:
		f.violation(w, "%s: grant_type %q", call, form.Get("grant_type"))
		return
	}
	// Every grant rotates both tokens; the previous pair is dead at once.
	f.access, f.refresh = f.secret("access"), f.secret("refresh")
	f.ok(w, map[string]any{
		"userid": json.Number(f.userID), "access_token": f.access, "refresh_token": f.refresh,
		"expires_in": 10800, "scope": f.scope, "csrf_token": f.secret("csrf"), "token_type": "Bearer",
	})
}

// expireAccessToken makes the server forget the access token, as it does
// three hours after issuing it, without the client knowing.
func (f *strictWithings) expireAccessToken() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.access = ""
}

func (f *strictWithings) snapshot() (access, refresh string, calls []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.access, f.refresh, slices.Clone(f.calls)
}

func (f *strictWithings) count(call string) int {
	_, _, calls := f.snapshot()
	n := 0
	for _, c := range calls {
		if c == call {
			n++
		}
	}
	return n
}

// TestEndToEndLifecycle drives the real command tree, through the same
// execute() main() calls, against one strict fake Withings for a whole
// account lifecycle: headless login (--print-url, then --code), a data call,
// an access token the server has expired (refresh, rotation, retry), a locally
// expired token (proactive refresh), a paginated --all stream, a signed call,
// doctor, and logout with revoke. It is the closest thing to a live test this
// project can run, so every step asserts stdout, the exit code and what
// reached the server.
func TestEndToEndLifecycle(t *testing.T) {
	fake := newStrictWithings(t)
	dir := t.TempDir()
	t.Setenv(cliauth.EnvConfigDir, dir)
	t.Setenv(cliauth.EnvKeyringBackend, "file")
	t.Setenv(cliauth.EnvToken, "")
	t.Setenv(cliauth.EnvAPIBase, fake.srv.URL)
	t.Setenv(cliauth.EnvAuthorizeURL, fake.srv.URL+"/oauth2_user/authorize2")
	t.Setenv(cliauth.EnvClientID, fake.clientID)
	t.Setenv(cliauth.EnvClientSecret, fake.clientSecret)

	// Everything the process writes, to prove no secret reaches either stream.
	var transcript bytes.Buffer
	errFile, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	origStderr := os.Stderr
	os.Stderr = errFile
	t.Cleanup(func() { os.Stderr = origStderr; stdout = io.Discard })

	// cli runs one invocation exactly as main() would.
	cli := func(args ...string) (string, int) {
		t.Helper()
		var buf bytes.Buffer
		stdout = &buf
		code := execute(args)
		transcript.WriteString(buf.String())
		return buf.String(), code
	}
	// doc runs a command that must succeed with exactly one JSON document.
	doc := func(args ...string) map[string]any {
		t.Helper()
		out, code := cli(args...)
		if code != 0 {
			t.Fatalf("withings %s: exit %d\n%s", strings.Join(args, " "), code, out)
		}
		if strings.Count(out, "\n") != 1 {
			t.Fatalf("withings %s: stdout is not exactly one line:\n%s", strings.Join(args, " "), out)
		}
		var m map[string]any
		dec := json.NewDecoder(strings.NewReader(out))
		dec.UseNumber()
		if err := dec.Decode(&m); err != nil {
			t.Fatalf("withings %s: stdout is not a JSON object: %v\n%s", strings.Join(args, " "), err, out)
		}
		return m
	}
	stored := func() cliauth.Credentials {
		t.Helper()
		c, err := cliauth.Open(dir).Load()
		if err != nil {
			t.Fatalf("loading stored credentials: %v", err)
		}
		return c
	}

	// 1. Logged out: a data command is an auth error and sends nothing.
	if out, code := cli("weight"); code != envelope.ExitAuth || !strings.Contains(out, `"reason":"no_credentials"`) {
		t.Fatalf("logged out: exit %d, %s", code, out)
	}
	if _, _, calls := fake.snapshot(); len(calls) != 0 {
		t.Fatalf("a logged-out command reached the API: %v", calls)
	}

	// 2. Headless login, step one: print the authorize URL.
	step1 := doc("auth", "login", "--print-url")
	authURL, _ := step1["authorize_url"].(string)
	if !strings.HasPrefix(authURL, fake.srv.URL+"/oauth2_user/authorize2?") {
		t.Fatalf("authorize_url = %q, want it on the overridden authorize host", authURL)
	}
	// The "browser": open the URL, approve, and get redirected with a code.
	browser := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := browser.Get(authURL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	redirected := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusFound || !strings.HasPrefix(redirected, cliauth.DefaultRedirectURI+"?") {
		t.Fatalf("consent screen answered %d, Location %q", resp.StatusCode, redirected)
	}

	// A redirect with the wrong state is refused before anything is sent.
	forged := strings.Replace(redirected, "state=", "state=x", 1)
	if out, code := cli("auth", "login", "--code", forged); code != envelope.ExitAuth || !strings.Contains(out, `"reason":"state_mismatch"`) {
		t.Fatalf("forged state: exit %d, %s", code, out)
	}
	if n := fake.count("/v2/oauth2 requesttoken"); n != 0 {
		t.Fatalf("a forged redirect reached the token endpoint %d time(s)", n)
	}

	// Step two: finish with the redirected URL.
	login := doc("auth", "login", "--code", redirected)
	if login["stored"] != true || login["refreshable"] != true || login["method"] != "oauth" ||
		fmt.Sprint(login["userid"]) != fake.userID || login["backend"] != "encrypted-file" {
		t.Fatalf("login result = %v", login)
	}
	access1, refresh1, _ := fake.snapshot()
	if c := stored(); c.AccessToken != access1 || c.RefreshToken != refresh1 || c.ClientSecret != fake.clientSecret || c.UserID != fake.userID {
		t.Fatalf("stored credentials do not match what Withings issued")
	}
	// From here on the client id and secret come from the store, not the environment.
	t.Setenv(cliauth.EnvClientID, "")
	t.Setenv(cliauth.EnvClientSecret, "")

	// 3. A data call with the fresh token.
	weight := doc("weight")
	measures, _ := weight["measures"].([]any)
	if len(measures) != 2 || weight["more"] != true || fmt.Sprint(weight["offset"]) != "2" {
		t.Fatalf("weight = %v", weight)
	}
	first, _ := measures[0].(map[string]any)
	if fmt.Sprint(first["value"]) != "70" || first["unit"] != "kg" || first["key"] != "weight" ||
		first["time"] != "2026-11-01T01:00:00+01:00" || fmt.Sprint(first["grpid"]) != "5000000000" {
		t.Fatalf("decoded measure = %v", first)
	}

	// 4. The server expires the access token; the client still believes in it.
	// The call is rejected once, the token refreshed and rotated, the call retried.
	fake.expireAccessToken()
	if w := doc("weight", "--latest"); fmt.Sprint(w["count"]) != "1" {
		t.Fatalf("weight --latest after server-side expiry = %v", w)
	}
	access2, refresh2, _ := fake.snapshot()
	if access2 == access1 || refresh2 == refresh1 {
		t.Fatal("the refresh did not rotate the tokens")
	}
	if c := stored(); c.AccessToken != access2 || c.RefreshToken != refresh2 {
		t.Fatal("the rotated tokens were not persisted")
	}
	if fake.rejected401 != 1 {
		t.Errorf("the server rejected %d calls with 401, want exactly 1", fake.rejected401)
	}

	// 5. Now the local clock says the token is due: it is refreshed before the
	// call, the stream uses the new token, and the old refresh token is never
	// presented again (the fake fails the test if it is).
	c := stored()
	c.Expiry = time.Now().Add(-time.Minute)
	if err := cliauth.Open(dir).Save(c); err != nil {
		t.Fatal(err)
	}
	fake.mu.Lock()
	fake.offsets = nil
	fake.mu.Unlock()
	out, code := cli("weight", "--all")
	if code != 0 {
		t.Fatalf("weight --all: exit %d\n%s", code, out)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 6 {
		t.Fatalf("weight --all printed %d lines, want 5 records and a summary:\n%s", len(lines), out)
	}
	for i, line := range lines[:5] {
		var rec struct {
			Key   string      `json:"key"`
			Value json.Number `json:"value"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("NDJSON line %d is not JSON: %q", i, line)
		}
		if want := []string{"70", "70.125", "70.25", "70.375", "70.5"}[i]; rec.Key != "weight" || rec.Value.String() != want {
			t.Errorf("record %d = %s %s, want weight %s", i, rec.Key, rec.Value, want)
		}
	}
	var summary struct {
		Type     string `json:"type"`
		Count    int    `json:"count"`
		OK       bool   `json:"ok"`
		Requests int    `json:"requests"`
	}
	if err := json.Unmarshal([]byte(lines[5]), &summary); err != nil || summary.Type != "summary" || summary.Count != 5 || !summary.OK || summary.Requests != 3 {
		t.Errorf("summary = %s", lines[5])
	}
	fake.mu.Lock()
	offsets := slices.Clone(fake.offsets)
	fake.mu.Unlock()
	if !slices.Equal(offsets, []string{"", "2", "4"}) {
		t.Errorf("getmeas offsets = %q, want the three pages in order", offsets)
	}
	access3, refresh3, _ := fake.snapshot()
	if access3 == access2 || refresh3 == refresh2 {
		t.Fatal("a locally expired token was not refreshed before the call")
	}
	if c := stored(); c.AccessToken != access3 || c.RefreshToken != refresh3 || !c.Expiry.After(time.Now().Add(time.Hour)) {
		t.Fatal("the second rotation was not persisted with a new expiry")
	}
	if n := fake.count("/v2/oauth2 requesttoken"); n != 3 {
		t.Errorf("token endpoint called %d times, want 3 (code exchange and two refreshes)", n)
	}

	// 6. A signed call: the fake recomputes the HMAC and burns the nonce.
	demo := doc("oauth2", "getdemoaccess", "--scope-oauth2", "user.info")
	if demo["access_token"] != "demo-access" {
		t.Fatalf("getdemoaccess = %v", demo)
	}
	if n := fake.count("/v2/signature getnonce"); n != 1 {
		t.Errorf("getnonce called %d times for one signed call, want 1", n)
	}

	// 7. status and doctor agree that all is well, and say nothing secret.
	if st := doc("auth", "status"); st["authenticated"] != true || st["refreshable"] != true || st["expired"] != false {
		t.Errorf("auth status = %v", st)
	}
	if d := doc("doctor"); d["ok"] != true {
		t.Errorf("doctor = %v", d)
	}

	// 8. Logout revokes at Withings (signed, with a fresh nonce) and wipes the store.
	logout := doc("auth", "logout")
	if logout["revoked"] != true || logout["removed"] != true {
		t.Fatalf("logout = %v", logout)
	}
	fake.mu.Lock()
	revoked := fake.revoked
	fake.mu.Unlock()
	if !revoked {
		t.Error("logout did not revoke the grant at Withings")
	}
	if n := fake.count("/v2/signature getnonce"); n != 2 {
		t.Errorf("getnonce called %d times in total, want 2 (one nonce per signed call)", n)
	}
	if st := doc("auth", "status"); st["authenticated"] != false {
		t.Errorf("auth status after logout = %v", st)
	}
	if out, code := cli("weight"); code != envelope.ExitAuth || !strings.Contains(out, `"reason":"no_credentials"`) {
		t.Errorf("after logout: exit %d, %s", code, out)
	}

	// Nothing secret was ever printed, on either stream.
	os.Stderr = origStderr
	errFile.Close()
	stderrBytes, _ := os.ReadFile(errFile.Name())
	fake.mu.Lock()
	secrets := append(slices.Clone(fake.issued), fake.clientSecret)
	fake.mu.Unlock()
	for name, text := range map[string]string{"stdout": transcript.String(), "stderr": string(stderrBytes)} {
		for _, s := range secrets {
			if strings.HasPrefix(s, "csrf-") {
				continue // never stored, never used
			}
			if strings.Contains(text, s) {
				t.Errorf("%s contains the secret %q", name, s)
			}
		}
	}
	if len(stderrBytes) == 0 {
		t.Error("stderr was empty; the capture is not working")
	}
}

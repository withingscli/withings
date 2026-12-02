package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/withingsapi"
)

type doctorReport struct {
	OK     bool
	Checks map[string]doctorCheck
	Order  []string
}

func runDoctorCommand(t *testing.T) doctorReport {
	t.Helper()
	out, env, _ := run(t, "doctor")
	if env != nil {
		t.Fatalf("doctor must always exit 0, got %v", env)
	}
	doc := oneJSONLine(t, "doctor", out)
	report := doctorReport{OK: doc["ok"] == true, Checks: map[string]doctorCheck{}}
	for _, raw := range doc["checks"].([]any) {
		m := raw.(map[string]any)
		c := doctorCheck{Name: m["name"].(string), OK: m["ok"] == true, Detail: m["detail"].(string)}
		if hint, ok := m["hint"].(string); ok {
			c.Hint = hint
		}
		report.Checks[c.Name] = c
		report.Order = append(report.Order, c.Name)
	}
	return report
}

func (r doctorReport) has(name string) bool {
	_, ok := r.Checks[name]
	return ok
}

type doctorFake struct {
	date        func() time.Time
	tokenAnswer string
	userAnswer  string
	userCalls   int
}

func startDoctorFake(t *testing.T) *doctorFake {
	t.Helper()
	f := &doctorFake{date: time.Now, userAnswer: `{"status":0,"body":{"devices":[]}}`}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if date := f.date(); !date.IsZero() {
			w.Header().Set("Date", date.UTC().Format(http.TimeFormat))
		} else {
			w.Header()["Date"] = nil
		}
		switch r.URL.Path {
		case "/v2/oauth2":
			fmt.Fprint(w, f.tokenAnswer)
		case "/v2/user":
			f.userCalls++
			fmt.Fprint(w, f.userAnswer)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv(withingsapi.EnvAPIBase, srv.URL)
	return f
}

func validOAuthCredentials() cliauth.Credentials {
	c := dueOAuthCredentials()
	c.Expiry = time.Now().Add(2 * time.Hour)
	return c
}

func TestDoctorLoggedOutAndOfflineReportsBothAndSkipsTheTokenChecks(t *testing.T) {
	isolate(t)
	report := runDoctorCommand(t)
	if report.OK {
		t.Error("ok is true although nothing works")
	}
	if c := report.Checks["config_dir"]; !c.OK || !strings.Contains(c.Detail, "is writable") {
		t.Errorf("config_dir = %+v", c)
	}
	if c := report.Checks["credential_backend"]; !c.OK || !strings.Contains(c.Detail, "forced by "+cliauth.EnvKeyringBackend) || !strings.Contains(c.Hint, "obfuscation-at-rest") {
		t.Errorf("credential_backend = %+v", c)
	}
	if c := report.Checks["credentials_present"]; c.OK || c.Hint != "run 'withings auth login'" {
		t.Errorf("credentials_present = %+v", c)
	}
	if c := report.Checks["network"]; c.OK || !strings.Contains(c.Detail, "cannot reach 127.0.0.1:1") || c.Hint == "" {
		t.Errorf("network = %+v", c)
	}
	for _, skipped := range []string{"clock_skew", "token_valid", "token_expiry"} {
		if report.has(skipped) {
			t.Errorf("%s was checked without a network or credentials", skipped)
		}
	}
	if !report.Checks["version"].OK {
		t.Error("the version check is missing")
	}
	if left, _ := filepath.Glob(filepath.Join(cliauth.ConfigDir(), ".doctor-probe")); len(left) != 0 {
		t.Error("doctor left its write probe in the config directory")
	}
}

func TestDoctorWithValidStoredCredentialsPassesEveryCheck(t *testing.T) {
	isolate(t)
	creds := validOAuthCredentials()
	creds.Demo = true
	saveCredentials(t, creds)
	fake := startDoctorFake(t)
	report := runDoctorCommand(t)
	if !report.OK {
		t.Fatalf("report = %+v", report)
	}
	want := "config_dir,credential_backend,credentials_present,network,clock_skew,token_valid,token_expiry,version"
	if got := strings.Join(report.Order, ","); got != want {
		t.Errorf("checks = %s, want %s", got, want)
	}
	if c := report.Checks["credentials_present"]; !strings.Contains(c.Detail, `method "oauth"`) || !strings.Contains(c.Detail, "userid 42") || !strings.Contains(c.Detail, "demo user") {
		t.Errorf("credentials_present = %+v", c)
	}
	if c := report.Checks["token_valid"]; c.Detail != "token accepted by Withings" || fake.userCalls != 1 {
		t.Errorf("token_valid = %+v after %d validation call(s)", c, fake.userCalls)
	}
	if c := report.Checks["token_expiry"]; !strings.Contains(c.Detail, "auto-refresh available") {
		t.Errorf("token_expiry = %+v", c)
	}
	if c := report.Checks["clock_skew"]; !strings.Contains(c.Detail, "within") {
		t.Errorf("clock_skew = %+v", c)
	}
}

func TestDoctorWithAnEnvTokenValidatesItAndSaysNothingAboutStoredExpiry(t *testing.T) {
	isolate(t)
	saveCredentials(t, validOAuthCredentials())
	t.Setenv(cliauth.EnvToken, "env-token")
	startDoctorFake(t)
	report := runDoctorCommand(t)
	if !report.OK || report.has("token_expiry") {
		t.Fatalf("report = %+v", report)
	}
	if c := report.Checks["credentials_present"]; !strings.Contains(c.Detail, cliauth.EnvToken+" is set") {
		t.Errorf("credentials_present = %+v", c)
	}
}

func TestDoctorExplainsEachWayWithingsCanAnswerTheTokenCheck(t *testing.T) {
	cases := []struct {
		name       string
		answer     string
		envToken   string
		wantDetail string
		wantHint   string
	}{
		{"rejected stored token", `{"status":401}`, "", "rejected the token (status 401", "run 'withings auth login' to re-authorize"},
		{"rejected env token", `{"status":401}`, "env-token", "rejected the token (status 401", cliauth.EnvToken + " holds an invalid or expired token"},
		{"session family", `{"status":101}`, "", "rejected the token (status 101", "withings auth login"},
		{"rate limited", `{"status":601}`, "", "rate-limited the validation request", "wait a minute"},
		{"missing scope", `{"status":293}`, "", "may lack the user.info scope", "withings auth login --scopes user.info,user.metrics"},
		{"not the wrapper", `<html>`, "", "could not reach Withings to validate the token", "check network connectivity"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			isolate(t)
			saveCredentials(t, validOAuthCredentials())
			t.Setenv(cliauth.EnvToken, tc.envToken)
			fake := startDoctorFake(t)
			fake.userAnswer = tc.answer
			report := runDoctorCommand(t)
			c := report.Checks["token_valid"]
			if report.OK || c.OK || !strings.Contains(c.Detail, tc.wantDetail) || !strings.Contains(c.Hint, tc.wantHint) {
				t.Errorf("token_valid = %+v (ok=%t), want detail %q and hint %q", c, report.OK, tc.wantDetail, tc.wantHint)
			}
		})
	}
}

func TestDoctorReportsARefreshWithingsRejectsWithTheLoginHint(t *testing.T) {
	isolate(t)
	saveCredentials(t, dueOAuthCredentials())
	fake := startDoctorFake(t)
	fake.tokenAnswer = `{"status":401,"error":"invalid refresh_token"}`
	report := runDoctorCommand(t)
	c := report.Checks["token_valid"]
	if c.OK || !strings.Contains(c.Detail, "could not obtain a usable access token (refresh_token_rejected)") || !strings.Contains(c.Hint, "withings auth login") {
		t.Errorf("token_valid = %+v", c)
	}
	if fake.userCalls != 0 || report.has("token_expiry") {
		t.Errorf("doctor went on to validate a token it never obtained (%d calls)", fake.userCalls)
	}
}

func TestDoctorRefreshesADueTokenBeforeValidatingIt(t *testing.T) {
	isolate(t)
	saveCredentials(t, dueOAuthCredentials())
	fake := startDoctorFake(t)
	fake.tokenAnswer = tokenGrant("access-new", "refresh-new")
	report := runDoctorCommand(t)
	if !report.OK || !report.Checks["token_expiry"].OK {
		t.Fatalf("report = %+v", report)
	}
	if c := storedCredentials(t); c.RefreshToken != "refresh-new" {
		t.Errorf("stored refresh token = %q, want the rotated one", c.RefreshToken)
	}
}

func TestDoctorFlagsAClockThatDisagreesWithWithings(t *testing.T) {
	cases := map[string]struct {
		serverOffset time.Duration
		wantOK       bool
		wantDetail   string
	}{
		"server ten minutes behind us": {-10 * time.Minute, false, "ahead of Withings' server time"},
		"server ten minutes ahead":     {10 * time.Minute, false, "behind Withings' server time"},
		"thirty seconds apart":         {30 * time.Second, true, "within"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			fake := startDoctorFake(t)
			fake.date = func() time.Time { return time.Now().Add(tc.serverOffset) }
			c := runDoctorCommand(t).Checks["clock_skew"]
			if c.OK != tc.wantOK || !strings.Contains(c.Detail, tc.wantDetail) {
				t.Errorf("clock_skew = %+v, want ok=%t and %q", c, tc.wantOK, tc.wantDetail)
			}
			if !tc.wantOK && !strings.Contains(c.Hint, "time sync") {
				t.Errorf("hint = %q", c.Hint)
			}
		})
	}
}

func TestClockSkewIsNotJudgedWithoutADateHeader(t *testing.T) {
	c := checkClockSkew(time.Time{}, time.Now())
	if !c.OK || !strings.Contains(c.Detail, "not measured") {
		t.Errorf("clock_skew = %+v", c)
	}
}

func TestDoctorReportsAConfigDirItCannotCreate(t *testing.T) {
	isolate(t)
	blocker := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(cliauth.EnvConfigDir, filepath.Join(blocker, "config"))
	c := runDoctorCommand(t).Checks["config_dir"]
	if c.OK || !strings.Contains(c.Detail, "cannot create") || !strings.Contains(c.Hint, cliauth.EnvConfigDir) {
		t.Errorf("config_dir = %+v", c)
	}
}

func TestDoctorReportsAConfigDirItCannotWriteTo(t *testing.T) {
	if os.Geteuid() <= 0 {
		t.Skip("directory permissions do not bind this user")
	}
	isolate(t)
	dir := cliauth.ConfigDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	c := checkConfigDir()
	if c.OK || !strings.Contains(c.Detail, "is not writable") {
		t.Errorf("config_dir = %+v", c)
	}
}

func TestCredentialsCheckTellsAnUnreadableStoreFromAnEmptyOne(t *testing.T) {
	unreadable := checkCredentialsPresent(cliauth.Credentials{}, errors.New("decrypt credentials: bad key"), "")
	if unreadable.OK || !strings.Contains(unreadable.Detail, "could not be read: decrypt credentials") || !strings.Contains(unreadable.Hint, "logout --no-revoke") {
		t.Errorf("unreadable store = %+v", unreadable)
	}
	empty := checkCredentialsPresent(cliauth.Credentials{}, cliauth.ErrNotFound, "")
	if empty.OK || !strings.Contains(empty.Detail, "no stored credentials") {
		t.Errorf("empty store = %+v", empty)
	}
	blank := checkCredentialsPresent(cliauth.Credentials{}, nil, "")
	if blank.OK {
		t.Errorf("credentials without an access token counted as present: %+v", blank)
	}
}

func TestTokenExpiryCheckSeparatesRefreshableFromDeadTokens(t *testing.T) {
	future, past := time.Now().Add(time.Hour), time.Now().Add(-time.Hour)
	cases := []struct {
		name       string
		creds      cliauth.Credentials
		wantOK     bool
		wantDetail string
		wantHint   string
	}{
		{"valid and refreshable", cliauth.Credentials{Expiry: future, RefreshToken: "r"}, true, "auto-refresh available", ""},
		{"valid raw token", cliauth.Credentials{Expiry: future}, true, "access token valid until", "no refresh token stored"},
		{"expired but refreshable", cliauth.Credentials{Expiry: past, RefreshToken: "r"}, true, "will auto-refresh on the next call", ""},
		{"expired raw token", cliauth.Credentials{Expiry: past}, false, "no refresh token is stored", "withings auth login"},
	}
	for _, tc := range cases {
		c := checkTokenExpiry(tc.creds)
		if c.OK != tc.wantOK || !strings.Contains(c.Detail, tc.wantDetail) || !strings.Contains(c.Hint, tc.wantHint) || (tc.wantHint == "" && c.Hint != "") {
			t.Errorf("%s: token_expiry = %+v", tc.name, c)
		}
	}
}

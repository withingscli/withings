package main

import (
	"bytes"
	"io"
	"net/url"
	"strings"
	"testing"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
)

func executeCapturing(t *testing.T, args ...string) (string, int) {
	t.Helper()
	var buf bytes.Buffer
	stdout = &buf
	t.Cleanup(func() { stdout = io.Discard })
	code := execute(args)
	return buf.String(), code
}

func TestExecuteExitsZeroWithTheResultOnStdout(t *testing.T) {
	isolate(t)
	out, code := executeCapturing(t, "version")
	if code != envelope.ExitOK || oneJSONLine(t, "version", out)["version"] != version {
		t.Errorf("version = %s (exit %d)", out, code)
	}
}

func TestExecuteTurnsABadFlagIntoAUsageEnvelopeAndExitCode(t *testing.T) {
	isolate(t)
	out, code := executeCapturing(t, "weight", "--no-such-flag")
	doc := oneJSONLine(t, "bad flag", out)
	errObj, _ := doc["error"].(map[string]any)
	if code != envelope.ExitUsage || errObj["kind"] != "usage" || errObj["reason"] != "bad_invocation" {
		t.Errorf("stdout = %s (exit %d)", out, code)
	}
}

func TestExecuteLeavesStdoutAloneWhenAStreamAlreadyReportedItsFailure(t *testing.T) {
	isolate(t)
	t.Setenv(cliauth.EnvToken, "tok")
	startFake(t, func(path string, form url.Values) string {
		if form.Get("offset") == "" {
			return `{"status":0,"body":{"measuregrps":[],"more":1,"offset":7}}`
		}
		return `{"status":601,"error":"Too many request"}`
	})
	out, code := executeCapturing(t, "measure", "getmeas", "--all")
	if code != envelope.ExitRateLimit {
		t.Errorf("exit code = %d, want %d", code, envelope.ExitRateLimit)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	last := oneJSONLine(t, "summary", lines[len(lines)-1]+"\n")
	if last["type"] != "summary" || last["ok"] != false {
		t.Errorf("last line = %v, want the failed summary", last)
	}
	if strings.Count(out, `"error"`) != 1 {
		t.Errorf("the failure appears more than once on stdout: %s", out)
	}
}

func TestWelcomeSuggestsLoginWhenLoggedOutAndDataCommandsWhenLoggedIn(t *testing.T) {
	isolate(t)
	out, env, _ := run(t)
	loggedOut := oneJSONLine(t, "welcome", out)
	if env != nil || loggedOut["authenticated"] != false || loggedOut["auth_method"] != nil ||
		!strings.Contains(out, `"withings auth login"`) {
		t.Errorf("logged out welcome = %s (%v)", out, env)
	}

	saveCredentials(t, validOAuthCredentials())
	out, _, _ = run(t)
	stored := oneJSONLine(t, "welcome", out)
	if stored["authenticated"] != true || stored["auth_method"] != "oauth" || !strings.Contains(out, `"withings weight --latest"`) ||
		strings.Contains(out, `"withings auth login"`) {
		t.Errorf("logged in welcome = %s", out)
	}

	out, _, _ = run(t, "--token", "explicit")
	if flagged := oneJSONLine(t, "welcome", out); flagged["authenticated"] != true || flagged["auth_method"] != "flag" {
		t.Errorf("welcome with --token = %s", out)
	}
}

func TestVersionOutputCannotBeMisreadAsATemplate(t *testing.T) {
	original := version
	version = "1.0.0-{{.Evil}}"
	t.Cleanup(func() { version = original })
	if got := versionJSON(); strings.Contains(got, "{{") || strings.Contains(got, "}}") || !strings.Contains(got, "1.0.0-") {
		t.Errorf("versionJSON = %s", got)
	}
}

func TestAnExplicitTokenIsNeverRefreshedWhenWithingsRejectsIt(t *testing.T) {
	isolate(t)
	saveCredentials(t, validOAuthCredentials())
	fake := startFake(t, func(path string, form url.Values) string { return `{"status":401,"error":"invalid token"}` })
	_, env, _ := run(t, "--token", "explicit", "user", "getdevice")
	if env == nil || env.Kind != envelope.KindAuth {
		t.Fatalf("env = %+v, want an auth error", env)
	}
	for _, form := range fake.forms {
		if form.Get("action") == "requesttoken" {
			t.Error("the stored grant was refreshed although the caller supplied the token")
		}
	}
	if c := storedCredentials(t); c.RefreshToken != "refresh-old" {
		t.Errorf("stored refresh token changed to %q", c.RefreshToken)
	}
}

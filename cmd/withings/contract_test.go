package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
)

func oneJSONLine(t *testing.T, label, out string) map[string]any {
	t.Helper()
	if strings.Count(out, "\n") != 1 || !strings.HasSuffix(out, "\n") {
		t.Fatalf("%s: stdout is not exactly one line: %q", label, out)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("%s: stdout is not a JSON object: %v\n%s", label, err, out)
	}
	return m
}

func TestHelpAndVersionKeepStdoutJSON(t *testing.T) {
	isolate(t)
	origStderr := os.Stderr
	devnull, err := os.Open(os.DevNull)
	if err == nil {
		os.Stderr = devnull
		t.Cleanup(func() { os.Stderr = origStderr; devnull.Close() })
	}
	for _, args := range [][]string{
		{"--help"}, {"-h"}, {"help"}, {"measure", "--help"}, {"measure", "getmeas", "-h"},
		{"help", "measure", "getmeas"}, {"auth", "login", "--help"}, {"weight", "--help"}, {"mcp", "serve", "--help"},
	} {
		out, env, _ := run(t, args...)
		if env != nil {
			t.Errorf("%v: %v", args, env)
			continue
		}
		doc := oneJSONLine(t, strings.Join(args, " "), out)
		if s, _ := doc["schema"].(string); !strings.HasPrefix(s, "withings schema") {
			t.Errorf("%v: help document does not point at the schema: %v", args, doc)
		}
	}
	if doc := oneJSONLine(t, "help measure getmeas", first(run(t, "help", "measure", "getmeas"))); doc["schema"] != "withings schema measure getmeas" {
		t.Errorf("schema pointer = %v", doc["schema"])
	}

	out, env, _ := run(t, "--version")
	if doc := oneJSONLine(t, "--version", out); env != nil || doc["version"] != version || doc["commit"] != commit {
		t.Errorf("--version = %s (%v)", out, env)
	}
	if v, _, _ := run(t, "version"); v != out {
		t.Errorf("`version` (%q) and --version (%q) differ", v, out)
	}

	out, env, onStdout := run(t, "help", "frobnicate")
	if env == nil || env.Kind != envelope.KindUsage || !onStdout || out != "" {
		t.Errorf("help frobnicate: env = %+v, stdout = %q", env, out)
	}
}

func first(out string, _ *envelope.Error, _ bool) string { return out }

type panicOnce struct {
	buf  bytes.Buffer
	done bool
}

func (p *panicOnce) Write(b []byte) (int, error) {
	if !p.done {
		p.done = true
		panic("boom")
	}
	return p.buf.Write(b)
}

func TestPanicBecomesAnInternalEnvelope(t *testing.T) {
	isolate(t)
	w := &panicOnce{}
	stdout = w
	t.Cleanup(func() { stdout = io.Discard })
	code := execute([]string{"version"})
	if code != envelope.ExitInternal {
		t.Errorf("exit code = %d, want %d", code, envelope.ExitInternal)
	}
	doc := oneJSONLine(t, "panic", w.buf.String())
	e, _ := doc["error"].(map[string]any)
	if e["kind"] != "internal" || e["reason"] != "panic" || !strings.Contains(e["message"].(string), "boom") {
		t.Errorf("envelope = %v", doc)
	}
}

func TestPanicMidStreamStillWritesTheSummary(t *testing.T) {
	var buf bytes.Buffer
	stdout = &buf
	t.Cleanup(func() { stdout = io.Discard })
	err := streamAll("weight", func(emit func(any) error) (int, error) {
		_ = emit(map[string]int{"n": 1})
		panic("boom")
	})
	se, ok := err.(*stderrOnlyError)
	if !ok || se.env.Kind != envelope.KindInternal || se.env.Reason != "panic" {
		t.Fatalf("err = %v, want a stderr-only internal/panic error", err)
	}
	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	if len(lines) != 2 || !strings.Contains(lines[1], `"type":"summary"`) || !strings.Contains(lines[1], `"ok":false`) ||
		!strings.Contains(lines[1], `"reason":"panic"`) {
		t.Errorf("stdout = %q", buf.String())
	}
}

func TestCleartextEndpointOverrideIsRefused(t *testing.T) {
	isolate(t)
	t.Setenv(cliauth.EnvToken, "tok")
	t.Setenv(cliauth.EnvAPIBase, "http://withings.example.com")
	_, env, onStdout := run(t, "weight")
	if env == nil || env.Kind != envelope.KindConfig || env.Reason != "bad_endpoint_override" || !onStdout {
		t.Errorf("env = %+v", env)
	}
	if _, env, _ = run(t, "weight", "--timeout", "-1"); env == nil || env.Kind != envelope.KindUsage {
		t.Errorf("negative timeout: env = %+v", env)
	}
}

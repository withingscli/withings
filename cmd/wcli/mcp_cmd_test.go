package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/withingscli/withings/internal/envelope"
	"github.com/withingscli/withings/internal/withingsapi"
)

func TestOrdinaryEndsOfAnMCPSessionAreCleanShutdowns(t *testing.T) {
	clean := map[string]error{
		"host closed stdin":         io.EOF,
		"wrapped end of input":      fmt.Errorf("reading message: %w", io.EOF),
		"context cancelled":         context.Canceled,
		"context deadline":          context.DeadlineExceeded,
		"the SDK's closing message": errors.New("jsonrpc2: server is closing: EOF"),
	}
	for name, err := range clean {
		if !isCleanShutdown(err) {
			t.Errorf("%s (%v) was treated as a failure", name, err)
		}
	}
	if isCleanShutdown(errors.New("write |1: broken pipe")) {
		t.Error("a transport failure was treated as a clean shutdown")
	}
}

func TestBareMCPCommandListsItsSubcommandAsJSON(t *testing.T) {
	isolate(t)
	out, env, _ := run(t, "mcp")
	if env != nil || !strings.Contains(out, `"wcli mcp serve"`) {
		t.Fatalf("mcp = %s (%v)", out, env)
	}
	oneJSONLine(t, "mcp", out)
}

func redirectProcessStdout(t *testing.T) *os.File {
	t.Helper()
	sink, err := os.CreateTemp(t.TempDir(), "stdout-*")
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stdout
	os.Stdout = sink
	t.Cleanup(func() {
		os.Stdout = original
		sink.Close()
	})
	return sink
}

func TestMCPServeExitsCleanlyAndSilentlyWhenTheHostClosesStdin(t *testing.T) {
	isolate(t)
	pipeToStdin(t, "")
	sink := redirectProcessStdout(t)
	t.Cleanup(func() { stdoutOwned.Store(false) })

	type result struct {
		out string
		env *envelope.Error
	}
	done := make(chan result, 1)
	go func() {
		out, env, _ := run(t, "mcp", "serve")
		done <- result{out, env}
	}()
	select {
	case res := <-done:
		if res.env != nil || res.out != "" {
			t.Errorf("mcp serve = %q (%v), want a silent exit 0", res.out, res.env)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("mcp serve did not stop after stdin reached EOF")
	}
	if !stdoutOwned.Load() {
		t.Error("mcp serve did not claim stdout for the transport")
	}
	if written, _ := os.ReadFile(sink.Name()); len(written) != 0 {
		t.Errorf("mcp serve wrote to stdout without a request: %q", written)
	}
}

func TestPanicWhileTheMCPTransportOwnsStdoutStaysOffStdout(t *testing.T) {
	var buf strings.Builder
	stdout = &buf
	stdoutOwned.Store(true)
	t.Cleanup(func() {
		stdout = io.Discard
		stdoutOwned.Store(false)
	})
	if code := reportPanic("boom"); code != envelope.ExitInternal {
		t.Errorf("exit code = %d, want %d", code, envelope.ExitInternal)
	}
	if buf.Len() != 0 {
		t.Errorf("a panic envelope reached the MCP transport's stdout: %s", buf.String())
	}
}

func TestStderrOnlyErrorReadsAsItsEnvelope(t *testing.T) {
	env := envelope.New(envelope.KindNetwork, "canceled", "the operation was canceled", "run it again")
	if got := (&stderrOnlyError{env: env}).Error(); got != env.Error() {
		t.Errorf("Error() = %q, want %q", got, env.Error())
	}
}

func TestMCPServeHelpNamesEveryDecodedTool(t *testing.T) {
	help := newMCPServeCmd().Long
	for i := range withingsapi.CuratedCommands {
		if tool := withingsapi.CuratedCommands[i].ToolName(); !strings.Contains(help, tool) {
			t.Errorf("mcp serve help does not mention %s", tool)
		}
	}
}

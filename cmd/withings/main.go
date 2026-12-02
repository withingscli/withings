// Command withings is an agent-first CLI and MCP server for the Withings API.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"

	"github.com/withingscli/withings/internal/envelope"
)

// Set by -ldflags "-X main.version=..." at release time.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() { os.Exit(execute(os.Args[1:])) }

// execute runs the CLI and returns the exit code. Whatever happens — a cobra
// usage error, a failure from Withings, an interrupt, even a panic — stdout
// ends up holding exactly one JSON document (or an NDJSON stream closed by its
// summary line) and the exit code matches the error kind.
func execute(args []string) (code int) {
	// Ctrl-C and SIGTERM cancel the command's context instead of killing the
	// process, so an in-flight --all stream still gets its summary line and
	// every other command its error envelope. A second signal kills as usual.
	ctx, stop := signal.NotifyContext(context.Background(), interruptSignals...)
	defer stop()
	go func() {
		<-ctx.Done()
		stop()
	}()

	defer func() {
		if r := recover(); r != nil {
			code = reportPanic(r)
		}
	}()

	root := newRootCmd()
	root.SetArgs(args)
	err := root.ExecuteContext(ctx)
	if err == nil {
		return envelope.ExitOK
	}
	// stderrOnlyError signals that stdout must be left untouched: the failure is
	// either already on stdout (the --all NDJSON summary line) or stdout is
	// owned by another protocol (the MCP transport). Report it only on stderr
	// and exit with the mapped code.
	if se, ok := err.(*stderrOnlyError); ok {
		fprintStderrSummary(se.env)
		return se.env.Code
	}
	e := envelope.From(classifyCobraError(err))
	e.Write(stdout)
	fprintStderrSummary(e)
	return e.Code
}

// stdoutOwned is set while stdout belongs to something other than "one JSON
// document": the MCP transport. A panic must then stay off stdout.
var stdoutOwned atomic.Bool

// reportPanic turns a panic into the internal-error envelope (exit 1). Without
// it Go would print a stack trace and exit 2, which is the auth exit code.
func reportPanic(r any) int {
	e := panicEnvelope(r)
	if !stdoutOwned.Load() {
		e.Write(stdout)
	}
	fprintStderrSummary(e)
	return e.Code
}

func panicEnvelope(r any) *envelope.Error {
	return envelope.New(envelope.KindInternal, "panic", fmt.Sprintf("internal error: %v", r),
		"this is a bug in withings; report it with the command you ran (never include tokens)")
}

// stderrOnlyError wraps an envelope whose JSON must NOT be written to stdout.
// It is used where stdout has already committed to another shape for the
// invocation: the NDJSON stream emitted by `--all` (whose terminating summary
// line already carries the error) and `mcp serve` (whose stdout belongs to the
// MCP transport). main() prints the human summary to stderr and exits with the
// kind's code, leaving stdout exactly as the command left it.
type stderrOnlyError struct{ env *envelope.Error }

func (e *stderrOnlyError) Error() string { return e.env.Error() }

// classifyCobraError maps cobra's own usage errors into the typed envelope so
// agents get {"error":{"kind":"usage",...}} + exit 3 even for a bad flag.
func classifyCobraError(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := err.(*envelope.Error); ok {
		return err
	}
	msg := err.Error()
	for _, prefix := range []string{
		"unknown flag", "unknown command", "unknown shorthand flag",
		"invalid argument", "flag needs an argument", "accepts",
		"requires", "bad flag syntax", "required flag", "unknown help topic",
		"flag provided but not defined", "if any flags in the group",
	} {
		if strings.HasPrefix(msg, prefix) {
			return envelope.New(envelope.KindUsage, "bad_invocation", msg,
				"run 'withings schema' for the full command manifest")
		}
	}
	return err
}

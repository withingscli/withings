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

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() { os.Exit(execute(os.Args[1:])) }

func execute(args []string) (code int) {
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
	if se, ok := err.(*stderrOnlyError); ok {
		fprintStderrSummary(se.env)
		return se.env.Code
	}
	e := envelope.From(classifyCobraError(err))
	e.Write(stdout)
	fprintStderrSummary(e)
	return e.Code
}

var stdoutOwned atomic.Bool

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

type stderrOnlyError struct{ env *envelope.Error }

func (e *stderrOnlyError) Error() string { return e.env.Error() }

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

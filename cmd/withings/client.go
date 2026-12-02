package main

import (
	"context"
	"time"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/withingsapi"
)

// apiClient builds the withingsapi.Client for a data command, resolving
// credentials in precedence order: --sandbox short-circuits to the
// credential-free sandbox; otherwise the explicit --token flag wins, then the
// WITHINGS_TOKEN env var; otherwise stored credentials are used, with OAuth
// access tokens transparently refreshed (rotation- and concurrency-safe, see
// cliauth.AccessToken) shortly before they expire. With nothing usable it
// returns a KindAuth envelope naming the command that fixes it.
func apiClient(ctx context.Context) (*withingsapi.Client, error) {
	timeout := time.Duration(globals.timeout) * time.Second
	if globals.sandbox {
		return withingsapi.NewSandbox(timeout), nil
	}
	if globals.token != "" {
		return withingsapi.New(globals.token, timeout), nil
	}
	tok, err := cliauth.AccessToken(ctx)
	if err != nil {
		return nil, err
	}
	return withingsapi.New(tok.AccessToken, timeout), nil
}

// storedAuthSummary reports whether the tool currently has credentials and by
// which method, without touching the network. root.go uses it for the
// bare-`withings` welcome object.
func storedAuthSummary() (authed bool, method string) {
	if globals.token != "" {
		return true, "flag"
	}
	st := cliauth.CurrentStatus()
	if !st.Authenticated || st.Method == nil {
		return false, ""
	}
	return true, *st.Method
}

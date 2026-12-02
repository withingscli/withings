package main

import (
	"context"
	"os"
	"time"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
	"github.com/withingscli/withings/internal/withingsapi"
)

// apiClient builds the withingsapi.Client every command and MCP tool uses.
// Credentials are resolved lazily, only when a call needs them:
//
//   - bearer endpoints: the --token flag, then WITHINGS_TOKEN, then stored
//     credentials, with OAuth access tokens refreshed shortly before expiry
//     (rotation- and concurrency-safe, see cliauth.AccessToken). If Withings
//     still rejects a stored token, it is force-refreshed once and the call
//     repeated.
//   - signed endpoints: WITHINGS_CLIENT_ID/WITHINGS_CLIENT_SECRET, then the
//     client id and secret stored by `withings auth login`.
//
// With nothing usable the call fails with a KindAuth envelope naming the
// command that fixes it.
func apiClient() *withingsapi.Client {
	c := withingsapi.New(version, time.Duration(globals.timeout)*time.Second)
	c.Token = func(ctx context.Context) (string, error) {
		if globals.token != "" {
			return globals.token, nil
		}
		tok, err := cliauth.AccessToken(ctx)
		if err != nil {
			return "", err
		}
		return tok.AccessToken, nil
	}
	c.Refresh = func(ctx context.Context) (string, error) {
		if globals.token != "" || os.Getenv(cliauth.EnvToken) != "" {
			// An explicit token is used as given; there is nothing to refresh.
			return "", envelope.New(envelope.KindAuth, "not_refreshable", "an explicit token cannot be refreshed", "")
		}
		creds, err := cliauth.ForceRefresh(ctx, cliauth.Open(cliauth.ConfigDir()))
		if err != nil {
			return "", err
		}
		return creds.AccessToken, nil
	}
	c.ClientCreds = func(context.Context) (string, string, error) {
		return cliauth.ClientCredentials()
	}
	return c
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

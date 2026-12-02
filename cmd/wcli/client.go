package main

import (
	"context"
	"os"
	"time"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
	"github.com/withingscli/withings/internal/withingsapi"
)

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
	c.ClientID = func(context.Context) (string, error) {
		return cliauth.ClientID()
	}
	return c
}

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

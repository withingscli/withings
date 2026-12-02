package main

import (
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
)

func configDirEntries(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(os.Getenv(cliauth.EnvConfigDir))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func saveCredentials(t *testing.T, c cliauth.Credentials) {
	t.Helper()
	if err := cliauth.Open(cliauth.ConfigDir()).Save(c); err != nil {
		t.Fatal(err)
	}
}

func dueOAuthCredentials() cliauth.Credentials {
	return cliauth.Credentials{
		Method: cliauth.MethodOAuth, UserID: "42", AccessToken: "access-old", RefreshToken: "refresh-old",
		Expiry: time.Now().Add(-time.Minute), Scopes: []string{"user.info", "user.metrics"},
		ClientID: "cid", ClientSecret: "csecret",
	}
}

func tokenGrant(access, refresh string) string {
	return `{"status":0,"body":{"userid":"42","access_token":"` + access + `","refresh_token":"` + refresh +
		`","expires_in":10800,"scope":"user.info,user.metrics","token_type":"Bearer"}}`
}

func TestLogoutAfterARefreshLeavesTheConfigDirEmpty(t *testing.T) {
	isolate(t)
	saveCredentials(t, dueOAuthCredentials())
	startFake(t, func(path string, form url.Values) string {
		if form.Get("action") == "requesttoken" {
			return tokenGrant("access-new", "refresh-new")
		}
		return `{"status":0,"body":{"devices":[]}}`
	})
	if out, env, _ := run(t, "user", "getdevice"); env != nil {
		t.Fatalf("data call: %s (%v)", out, env)
	}
	if names := strings.Join(configDirEntries(t), ","); !strings.Contains(names, "refresh.lock") {
		t.Fatalf("setup: the refresh did not leave refresh.lock behind, so this test proves nothing (dir: %s)", names)
	}
	if out, env, _ := run(t, "auth", "logout", "--no-revoke"); env != nil {
		t.Fatalf("logout: %s (%v)", out, env)
	}
	if left := configDirEntries(t); len(left) != 0 {
		t.Errorf("logout left %v in the config directory", left)
	}
}

func TestAuthorizeURLNeedsTheClientIDButNoClientSecret(t *testing.T) {
	isolate(t)
	t.Setenv(cliauth.EnvClientID, "cid-only")
	out, env, _ := run(t, "oauth2", "authorize2", "--redirect-uri", "http://localhost:8989/callback", "--scope", "user.info", "--state", "s")
	if env != nil {
		t.Fatalf("authorize2 with only a client id: %v", env)
	}
	if !strings.Contains(out, "client_id=cid-only&") {
		t.Errorf("authorize URL lacks the client id: %s", out)
	}
}

func TestAuthorizeURLWithoutAClientIDIsAnAuthErrorNamingTheVariable(t *testing.T) {
	isolate(t)
	_, env, _ := run(t, "oauth2", "authorize2", "--redirect-uri", "http://localhost:8989/callback", "--scope", "user.info", "--state", "s")
	if env == nil || env.Kind != envelope.KindAuth || env.Reason != "no_client_id" || !strings.Contains(env.Hint, cliauth.EnvClientID) {
		t.Fatalf("env = %+v, want auth/no_client_id with a hint naming %s", env, cliauth.EnvClientID)
	}
	if strings.Contains(env.Hint, cliauth.EnvClientSecret) {
		t.Errorf("hint asks for a client secret the authorize URL does not need: %s", env.Hint)
	}
}

package cliauth

import (
	"testing"

	"github.com/withingscli/withings/internal/envelope"
)

func isolateStore(t *testing.T) Store {
	t.Helper()
	t.Setenv(EnvConfigDir, t.TempDir())
	t.Setenv(EnvKeyringBackend, "file")
	t.Setenv(EnvToken, "")
	t.Setenv(EnvClientID, "")
	t.Setenv(EnvClientSecret, "")
	return Open(ConfigDir())
}

func TestClientIDPrefersTheEnvironmentAndNeedsNoSecret(t *testing.T) {
	store := isolateStore(t)
	mustSave(t, store, Credentials{Method: MethodOAuth, AccessToken: "a", ClientID: "stored-id", ClientSecret: "stored-secret"})
	t.Setenv(EnvClientID, "env-id")
	if id, err := ClientID(); err != nil || id != "env-id" {
		t.Errorf("ClientID = %q, %v; want env-id", id, err)
	}
}

func TestClientIDFallsBackToTheStoredLogin(t *testing.T) {
	store := isolateStore(t)
	mustSave(t, store, Credentials{Method: MethodOAuth, AccessToken: "a", ClientID: "stored-id"})
	if id, err := ClientID(); err != nil || id != "stored-id" {
		t.Errorf("ClientID = %q, %v; want stored-id", id, err)
	}
}

func TestClientIDMissingIsAnAuthEnvelope(t *testing.T) {
	isolateStore(t)
	_, err := ClientID()
	env, ok := err.(*envelope.Error)
	if !ok || env.Kind != envelope.KindAuth || env.Reason != "no_client_id" {
		t.Fatalf("err = %v, want an auth envelope with reason no_client_id", err)
	}
}

func TestClientCredentialsPrefersTheEnvironmentPair(t *testing.T) {
	store := isolateStore(t)
	mustSave(t, store, Credentials{Method: MethodOAuth, AccessToken: "a", ClientID: "stored-id", ClientSecret: "stored-secret"})
	t.Setenv(EnvClientID, "env-id")
	t.Setenv(EnvClientSecret, "env-secret")
	id, secret, err := ClientCredentials()
	if err != nil || id != "env-id" || secret != "env-secret" {
		t.Errorf("ClientCredentials = %q, %q, %v; want the environment pair", id, secret, err)
	}
}

func TestClientCredentialsIgnoresHalfAnEnvironmentPairAndUsesTheStoredOne(t *testing.T) {
	store := isolateStore(t)
	mustSave(t, store, Credentials{Method: MethodOAuth, AccessToken: "a", ClientID: "stored-id", ClientSecret: "stored-secret"})
	t.Setenv(EnvClientID, "env-id")
	id, secret, err := ClientCredentials()
	if err != nil || id != "stored-id" || secret != "stored-secret" {
		t.Errorf("ClientCredentials = %q, %q, %v; want the stored pair", id, secret, err)
	}
}

func TestClientCredentialsMissingIsAnAuthEnvelopeNamingBothVariables(t *testing.T) {
	store := isolateStore(t)
	mustSave(t, store, Credentials{Method: MethodToken, AccessToken: "raw"})
	_, _, err := ClientCredentials()
	env, ok := err.(*envelope.Error)
	if !ok || env.Kind != envelope.KindAuth || env.Reason != "no_client_credentials" {
		t.Fatalf("err = %v, want an auth envelope with reason no_client_credentials", err)
	}
}

func TestSignatureIsHexHMACSHA256OverTheCommaJoinedValues(t *testing.T) {
	const computedWithOpenSSL = "3572e56e8924f5dcd67b9bfb6fcb70bd566303ae34595867aa8bfdcaadc74f6a"
	if got := Signature("key", "a", "b", "c"); got != computedWithOpenSSL {
		t.Errorf("Signature = %q, want %q", got, computedWithOpenSSL)
	}
}

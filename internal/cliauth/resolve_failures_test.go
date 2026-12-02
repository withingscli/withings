package cliauth

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/withingscli/withings/internal/envelope"
)

func TestConfigDirWithoutAnyHomeFallsBackToADotConfigDirectory(t *testing.T) {
	for _, name := range []string{EnvConfigDir, "HOME", "XDG_CONFIG_HOME", "AppData", "USERPROFILE", "home"} {
		t.Setenv(name, "")
	}
	if _, err := os.UserConfigDir(); err == nil {
		t.Skip("this platform resolves a config directory without the usual variables")
	}
	if got, want := ConfigDir(), filepath.Join(".config", "withings"); got != want {
		t.Errorf("ConfigDir = %q, want %q", got, want)
	}
}

func TestStoredAccessTokenRefusesAnExpiredTokenThatCannotBeRefreshed(t *testing.T) {
	newFakeWithings(t)
	store := testStore(t)
	mustSave(t, store, Credentials{Method: MethodToken, AccessToken: "raw", Expiry: time.Now().Add(-time.Minute)})
	_, err := StoredAccessToken(context.Background(), store)
	wantEnvelope(t, err, envelope.KindAuth, "token_expired")
}

func TestStoredAccessTokenWithAnEmptyAccessTokenIsNoCredentials(t *testing.T) {
	newFakeWithings(t)
	store := testStore(t)
	mustSave(t, store, Credentials{Method: MethodToken})
	_, err := StoredAccessToken(context.Background(), store)
	wantEnvelope(t, err, envelope.KindAuth, "no_credentials")
}

func TestStoredAccessTokenReportsACorruptStoreAsAConfigProblem(t *testing.T) {
	newFakeWithings(t)
	store := testStore(t)
	mustSave(t, store, sampleCreds())
	if err := os.WriteFile(filepath.Join(ConfigDir(), "credentials.enc"), []byte("garbage that is long enough to hold a nonce"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := StoredAccessToken(context.Background(), store)
	wantEnvelope(t, err, envelope.KindConfig, "credential_store")
	_, err = ForceRefresh(context.Background(), store)
	wantEnvelope(t, err, envelope.KindConfig, "credential_store")
	if st := CurrentStatus(); st.Authenticated || !strings.Contains(st.StoreError, "decrypt") {
		t.Errorf("status = %+v, want unauthenticated with the decrypt error", st)
	}
}

func TestForceRefreshWithNothingStoredIsNoCredentials(t *testing.T) {
	newFakeWithings(t)
	_, err := ForceRefresh(context.Background(), testStore(t))
	wantEnvelope(t, err, envelope.KindAuth, "no_credentials")
}

func TestForceRefreshRejectedByWithingsAsksForANewLoginAndKeepsTheStoredToken(t *testing.T) {
	f := newFakeWithings(t)
	store := testStore(t)
	mustSave(t, store, expiredCreds())
	f.token = func(url.Values) (int, any, string) { return 401, nil, "invalid refresh_token" }
	_, err := ForceRefresh(context.Background(), store)
	env := wantEnvelope(t, err, envelope.KindAuth, "refresh_token_rejected")
	if !strings.Contains(env.Hint, "withings auth login") {
		t.Errorf("hint = %q", env.Hint)
	}
	if got, _ := store.Load(); got.RefreshToken != "old-refresh" {
		t.Errorf("stored refresh token = %q after a rejected refresh", got.RefreshToken)
	}
}

func TestRefreshIsNotAttemptedOnceTheContextHasEnded(t *testing.T) {
	f := newFakeWithings(t)
	store := testStore(t)
	mustSave(t, store, expiredCreds())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := StoredAccessToken(ctx, store)
	wantEnvelope(t, err, envelope.KindNetwork, "canceled")
	if n := f.tokens.Load(); n != 0 {
		t.Errorf("%d token request(s) sent after cancellation", n)
	}
}

type storeThatBreaksAfterFirstLoad struct {
	Store
	loads   int
	failure error
}

func (s *storeThatBreaksAfterFirstLoad) Load() (Credentials, error) {
	s.loads++
	if s.loads > 1 {
		return Credentials{}, s.failure
	}
	return s.Store.Load()
}

func TestRefreshStopsWhenTheStoreCannotBeReReadUnderTheLock(t *testing.T) {
	f := newFakeWithings(t)
	store := testStore(t)
	mustSave(t, store, expiredCreds())
	failure := errors.New("keyring went away")
	_, err := StoredAccessToken(context.Background(), &storeThatBreaksAfterFirstLoad{Store: store, failure: failure})
	env := wantEnvelope(t, err, envelope.KindConfig, "credential_store")
	if !strings.Contains(env.Message, "keyring went away") || f.tokens.Load() != 0 {
		t.Errorf("envelope = %v after %d request(s); want the store failure and no refresh", env, f.tokens.Load())
	}
}

func TestStatusDescribesTheEnvTokenAndHidesTheStoredCredentialsItShadows(t *testing.T) {
	newFakeWithings(t)
	stored := expiredCreds()
	stored.Demo = true
	stored.Scopes = []string{"user.info"}
	mustSave(t, testStore(t), stored)

	withoutOverride := CurrentStatus()
	if !withoutOverride.Authenticated || *withoutOverride.Method != "oauth" || *withoutOverride.UserID != "363" ||
		!withoutOverride.Expired || !withoutOverride.Refreshable || !withoutOverride.Demo || withoutOverride.ExpiresAt == nil {
		t.Fatalf("stored status = %+v", withoutOverride)
	}

	t.Setenv(EnvToken, "env-token")
	st := CurrentStatus()
	if !st.Authenticated || !st.EnvOverride || *st.Method != "env" {
		t.Fatalf("status = %+v, want the env token described", st)
	}
	if st.UserID != nil || st.ExpiresAt != nil || st.Expired || st.Refreshable || st.Demo || len(st.Scopes) != 0 {
		t.Errorf("status = %+v leaks facts about the shadowed stored credentials", st)
	}
}

func TestScopesWithAnyOfAddsOnlyTheFirstAlternativeAndOnlyWhenNoneIsGranted(t *testing.T) {
	newFakeWithings(t)
	join := func(s []string) string { return strings.Join(s, ",") }
	if got := join(ScopesWith([]string{"user.metrics", "user.sleepevents"}, true)); got != "user.info,user.metrics,user.activity" {
		t.Errorf("one alternative already in the default set: %s", got)
	}
	if got := join(ScopesWith([]string{"user.sleepevents", "user.other"}, true)); got != "user.info,user.metrics,user.activity,user.sleepevents" {
		t.Errorf("no alternative granted: %s", got)
	}
	if got := join(ScopesWith(nil, true)); got != "user.info,user.metrics,user.activity" {
		t.Errorf("nothing needed: %s", got)
	}
}

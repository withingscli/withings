package cliauth

import (
	"errors"
	"testing"

	"github.com/zalando/go-keyring"
)

func useInMemoryKeyring(t *testing.T) Store {
	t.Helper()
	keyring.MockInit()
	t.Setenv(EnvKeyringBackend, "")
	t.Setenv(EnvConfigDir, t.TempDir())
	t.Setenv(EnvToken, "")
	return Open(ConfigDir())
}

func breakKeyring(t *testing.T, failure error) {
	t.Helper()
	keyring.MockInitWithError(failure)
	t.Cleanup(keyring.MockInit)
}

func TestOpenPrefersAWorkingKeyring(t *testing.T) {
	store := useInMemoryKeyring(t)
	if store.Backend() != "keyring" {
		t.Fatalf("Backend = %q, want keyring", store.Backend())
	}
	if got := BackendLabel(store); got != "OS keyring" {
		t.Errorf("BackendLabel = %q, want OS keyring", got)
	}
}

func TestOpenFallsBackToTheEncryptedFileWhenTheKeyringIsUnusable(t *testing.T) {
	useInMemoryKeyring(t)
	breakKeyring(t, errors.New("no secret service on this machine"))
	store := Open(ConfigDir())
	if store.Backend() != "encrypted-file" {
		t.Fatalf("Backend = %q, want encrypted-file", store.Backend())
	}
	mustSave(t, store, sampleCreds())
	if got, err := store.Load(); err != nil || got.AccessToken != sampleCreds().AccessToken {
		t.Errorf("fallback store round trip = %+v, %v", got, err)
	}
}

func TestKeyringStoreRoundTripsCredentials(t *testing.T) {
	store := useInMemoryKeyring(t)
	if _, err := store.Load(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Load from an empty keyring = %v, want ErrNotFound", err)
	}
	want := sampleCreds()
	mustSave(t, store, want)
	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.AccessToken != want.AccessToken || got.RefreshToken != want.RefreshToken || got.ClientSecret != want.ClientSecret {
		t.Errorf("Load = %+v, want %+v", got, want)
	}
}

func TestKeyringStoreDeleteRemovesCredentialsAndReportsWhenThereWereNone(t *testing.T) {
	store := useInMemoryKeyring(t)
	mustSave(t, store, sampleCreds())
	if err := store.Delete(); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := store.Load(); !errors.Is(err, ErrNotFound) {
		t.Errorf("Load after Delete = %v, want ErrNotFound", err)
	}
	if err := store.Delete(); !errors.Is(err, ErrNotFound) {
		t.Errorf("second Delete = %v, want ErrNotFound", err)
	}
}

func TestKeyringStoreReportsBackendFailuresAsThemselvesNotAsMissingCredentials(t *testing.T) {
	failure := errors.New("keyring is locked")
	breakKeyring(t, failure)
	store := keyringStore{}
	if _, err := store.Load(); !errors.Is(err, failure) || errors.Is(err, ErrNotFound) {
		t.Errorf("Load = %v, want the keyring failure", err)
	}
	if err := store.Save(sampleCreds()); !errors.Is(err, failure) {
		t.Errorf("Save = %v, want the keyring failure", err)
	}
	if err := store.Delete(); !errors.Is(err, failure) || errors.Is(err, ErrNotFound) {
		t.Errorf("Delete = %v, want the keyring failure", err)
	}
}

func TestKeyringStoreRejectsABlobThatIsNotCredentialsJSON(t *testing.T) {
	store := useInMemoryKeyring(t)
	if err := keyring.Set(service, account, "not json"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("Load of a corrupt blob = %v, want a decode error", err)
	}
}

func TestStatusReportsAnUnreadableStoreWithoutClaimingToBeAuthenticated(t *testing.T) {
	useInMemoryKeyring(t)
	if err := keyring.Set(service, account, "not json"); err != nil {
		t.Fatal(err)
	}
	st := CurrentStatus()
	if st.Authenticated || st.StoreError == "" || st.Backend != "keyring" {
		t.Errorf("status = %+v, want unauthenticated with a store error", st)
	}
	if token, source := ResolveToken(); token != "" || source != "" {
		t.Errorf("ResolveToken = %q from %q, want nothing from an unreadable store", token, source)
	}
}

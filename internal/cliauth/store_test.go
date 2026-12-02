package cliauth

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// newTestFileStore returns a fileStore rooted at a fresh temp dir, bypassing
// Open() entirely so these tests never touch the real OS keyring.
func newTestFileStore(t *testing.T) fileStore {
	t.Helper()
	return fileStore{dir: t.TempDir()}
}

func sampleCreds() Credentials {
	return Credentials{
		Method:       MethodOAuth,
		AccessToken:  "access-123",
		RefreshToken: "refresh-456",
		Expiry:       time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC),
		Scopes:       []string{"personal", "daily"},
		ClientID:     "client-id",
		ClientSecret: "client-secret",
		SavedAt:      time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC),
	}
}

func TestFileStoreRoundtrip(t *testing.T) {
	fs := newTestFileStore(t)
	want := sampleCreds()

	if err := fs.Save(want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := fs.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load() = %+v, want %+v", got, want)
	}

	if err := fs.Delete(); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := fs.Load(); err != ErrNotFound {
		t.Errorf("Load after Delete: err = %v, want ErrNotFound", err)
	}
}

func TestFileStoreLoadMissingReturnsErrNotFound(t *testing.T) {
	fs := newTestFileStore(t)
	if _, err := fs.Load(); err != ErrNotFound {
		t.Errorf("Load on empty store: err = %v, want ErrNotFound", err)
	}
}

func TestFileStoreDeleteMissingReturnsErrNotFound(t *testing.T) {
	fs := newTestFileStore(t)
	if err := fs.Delete(); err != ErrNotFound {
		t.Errorf("Delete on empty store: err = %v, want ErrNotFound", err)
	}
}

func TestFileStoreBackend(t *testing.T) {
	fs := newTestFileStore(t)
	if got := fs.Backend(); got != "encrypted-file" {
		t.Errorf("Backend() = %q, want %q", got, "encrypted-file")
	}
}

func TestFileStoreCorruptCredentialsFile(t *testing.T) {
	fs := newTestFileStore(t)
	// Establish the key first (Save would create it, but we want to write a
	// bogus ciphertext directly).
	if err := fs.Save(sampleCreds()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	// Overwrite the encrypted blob with garbage shorter than a valid nonce+tag.
	if err := os.WriteFile(fs.credPath(), []byte("not-encrypted-data"), 0o600); err != nil {
		t.Fatalf("corrupting credentials file: %v", err)
	}
	if _, err := fs.Load(); err == nil {
		t.Error("Load on a corrupted credentials file should error, got nil")
	}
}

func TestFileStoreCorruptKeyFile(t *testing.T) {
	fs := newTestFileStore(t)
	if err := os.MkdirAll(fs.dir, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	// A key file that isn't 32 bytes is corrupt and must be rejected rather
	// than silently used (which would produce cipher.NewCipher errors anyway).
	if err := os.WriteFile(fs.keyPath(), []byte("too-short"), 0o600); err != nil {
		t.Fatalf("writing bogus key: %v", err)
	}
	if err := fs.Save(sampleCreds()); err == nil {
		t.Error("Save with a corrupt (wrong-length) key file should error, got nil")
	}
}

func TestFileStoreKeyFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permission bits are not enforced on Windows")
	}
	if os.Getuid() == 0 {
		t.Skip("running as root; file permission bits are not enforced")
	}
	fs := newTestFileStore(t)
	if err := fs.Save(sampleCreds()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	info, err := os.Stat(fs.keyPath())
	if err != nil {
		t.Fatalf("Stat key file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("key file permissions = %o, want %o", perm, 0o600)
	}
	credInfo, err := os.Stat(fs.credPath())
	if err != nil {
		t.Fatalf("Stat credentials file: %v", err)
	}
	if perm := credInfo.Mode().Perm(); perm != 0o600 {
		t.Errorf("credentials file permissions = %o, want %o", perm, 0o600)
	}
}

func TestFileStoreKeyIsStableAcrossSaves(t *testing.T) {
	fs := newTestFileStore(t)
	if err := fs.Save(sampleCreds()); err != nil {
		t.Fatalf("first Save: %v", err)
	}
	key1, err := os.ReadFile(fs.keyPath())
	if err != nil {
		t.Fatalf("reading key after first save: %v", err)
	}
	c2 := sampleCreds()
	c2.AccessToken = "different-token"
	if err := fs.Save(c2); err != nil {
		t.Fatalf("second Save: %v", err)
	}
	key2, err := os.ReadFile(fs.keyPath())
	if err != nil {
		t.Fatalf("reading key after second save: %v", err)
	}
	if string(key1) != string(key2) {
		t.Error("key file changed between saves; it should be created once and reused")
	}
	got, err := fs.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.AccessToken != "different-token" {
		t.Errorf("AccessToken = %q, want %q", got.AccessToken, "different-token")
	}
}

func TestOpenHonorsFileBackendOverride(t *testing.T) {
	t.Setenv("WITHINGS_KEYRING_BACKEND", "file")
	dir := t.TempDir()
	store := Open(dir)
	if store.Backend() != "encrypted-file" {
		t.Errorf("Open with WITHINGS_KEYRING_BACKEND=file: Backend() = %q, want %q", store.Backend(), "encrypted-file")
	}
	// Sanity: it actually persists under dir.
	if err := store.Save(sampleCreds()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "credentials.enc")); err != nil {
		t.Errorf("expected credentials.enc under %s: %v", dir, err)
	}
}

// Two processes saving for the first time must agree on one key: if the loser
// overwrote the key file, the winner's credentials could never be decrypted.
func TestFileStoreConcurrentFirstSaveSharesOneKey(t *testing.T) {
	for round := 0; round < 20; round++ {
		fs := newTestFileStore(t)
		var wg sync.WaitGroup
		errs := make(chan error, 8)
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs <- fs.Save(sampleCreds())
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("round %d: concurrent Save: %v", round, err)
			}
		}
		if _, err := fs.Load(); err != nil {
			t.Fatalf("round %d: credentials are undecryptable after concurrent first saves: %v", round, err)
		}
		left, _ := filepath.Glob(filepath.Join(fs.dir, "*.tmp-*"))
		if len(left) != 0 {
			t.Errorf("round %d: temp files left behind: %v", round, left)
		}
	}
}

// A key that cannot be read must be reported, not replaced: replacing it
// destroys the only way to decrypt the stored refresh token.
func TestFileStoreUnreadableKeyIsNotReplaced(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs enforced Unix permission bits")
	}
	fs := newTestFileStore(t)
	if err := fs.Save(sampleCreds()); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(fs.keyPath())
	if err := os.Chmod(fs.keyPath(), 0o000); err != nil {
		t.Fatal(err)
	}
	if err := fs.Save(sampleCreds()); err == nil {
		t.Error("Save with an unreadable key must fail")
	}
	if _, err := fs.Load(); err == nil {
		t.Error("Load with an unreadable key must fail")
	}
	if err := os.Chmod(fs.keyPath(), 0o600); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(fs.keyPath())
	if string(before) != string(after) {
		t.Fatal("the unreadable key was overwritten with a new one")
	}
	if _, err := fs.Load(); err != nil {
		t.Errorf("credentials no longer decrypt: %v", err)
	}
}

// Reading never creates a key.
func TestFileStoreLoadDoesNotCreateAKey(t *testing.T) {
	fs := newTestFileStore(t)
	if err := fs.Save(sampleCreds()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(fs.keyPath()); err != nil {
		t.Fatal(err)
	}
	if _, err := fs.Load(); err == nil {
		t.Error("Load without the key must fail")
	}
	if _, err := os.Stat(fs.keyPath()); !os.IsNotExist(err) {
		t.Error("Load created a new key file")
	}
}

// Delete removes the key along with the credentials it sealed, so logout
// leaves nothing in the config directory.
func TestFileStoreDeleteRemovesTheKeyToo(t *testing.T) {
	fs := newTestFileStore(t)
	if err := fs.Save(sampleCreds()); err != nil {
		t.Fatal(err)
	}
	if err := fs.Delete(); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	for _, p := range []string{fs.credPath(), fs.keyPath()} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s still exists after Delete (err %v)", filepath.Base(p), err)
		}
	}
	// An orphaned key (credentials already gone) is cleaned up as well.
	if _, err := fs.loadOrCreateKey(); err != nil {
		t.Fatal(err)
	}
	if err := fs.Delete(); err != ErrNotFound {
		t.Errorf("Delete with no credentials = %v, want ErrNotFound", err)
	}
	if _, err := os.Stat(fs.keyPath()); !os.IsNotExist(err) {
		t.Error("orphaned key survived Delete")
	}
	// Saving again creates a fresh key and round-trips.
	if err := fs.Save(sampleCreds()); err != nil {
		t.Fatal(err)
	}
	if _, err := fs.Load(); err != nil {
		t.Errorf("Load after Delete and Save: %v", err)
	}
}

// The backend is named as prose in messages ("saved to the encrypted file"),
// not as the machine identifier ("in the encrypted-file.").
func TestBackendLabel(t *testing.T) {
	if got := BackendLabel(fileStore{}); got != "encrypted file" {
		t.Errorf("file backend label = %q", got)
	}
	if got := BackendLabel(keyringStore{}); got != "OS keyring" {
		t.Errorf("keyring backend label = %q", got)
	}
}

// A re-login hint must keep the scopes the user already has.
func TestScopesWith(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EnvConfigDir, dir)
	t.Setenv(EnvKeyringBackend, "file")
	t.Setenv(EnvToken, "")
	join := func(s []string) string { return strings.Join(s, ",") }

	// Nothing stored: the full default set plus what is missing.
	if got := join(ScopesWith([]string{"user.metrics"}, false)); got != "user.info,user.metrics,user.activity" {
		t.Errorf("logged out: %s", got)
	}
	if got := join(ScopesWith([]string{"user.sleepevents"}, false)); got != "user.info,user.metrics,user.activity,user.sleepevents" {
		t.Errorf("logged out, opt-in scope: %s", got)
	}
	// Stored grant: its scopes are kept, the missing one is appended.
	c := sampleCreds()
	c.Scopes = []string{"user.activity", "user.sleepevents"}
	if err := Open(dir).Save(c); err != nil {
		t.Fatal(err)
	}
	if got := join(ScopesWith([]string{"user.metrics"}, false)); got != "user.activity,user.sleepevents,user.metrics" {
		t.Errorf("granted + missing: %s", got)
	}
	if got := join(ScopesWith([]string{"user.metrics", "user.info"}, true)); got != "user.activity,user.sleepevents,user.metrics" {
		t.Errorf("any-of, none granted: %s", got)
	}
	if got := join(ScopesWith([]string{"user.metrics", "user.activity"}, true)); got != "user.activity,user.sleepevents" {
		t.Errorf("any-of, one granted: %s", got)
	}
}

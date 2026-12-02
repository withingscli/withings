package cliauth

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fileInsteadOfDirectory(t *testing.T) string {
	t.Helper()
	blocker := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(blocker, "config")
}

func TestFileStoreSaveFailsWhenTheConfigDirCannotBeCreated(t *testing.T) {
	store := fileStore{dir: fileInsteadOfDirectory(t)}
	if err := store.Save(sampleCreds()); err == nil {
		t.Fatal("Save into a directory that cannot exist succeeded")
	}
}

func TestExclusiveKeyCreationWritesAPrivateKeyAndNeverReplacesAnExistingOne(t *testing.T) {
	store := newTestFileStore(t)
	first := bytes.Repeat([]byte{1}, keySize)
	got, err := store.createKeyExclusive(first)
	if err != nil || !bytes.Equal(got, first) {
		t.Fatalf("first create = %v, %v", got, err)
	}
	info, err := os.Stat(store.keyPath())
	if err != nil || info.Size() != keySize {
		t.Fatalf("key file: %v, %v", info, err)
	}
	if mode := info.Mode().Perm(); mode&0o077 != 0 && os.PathSeparator == '/' {
		t.Errorf("key file mode = %o, want owner-only", mode)
	}
	second := bytes.Repeat([]byte{2}, keySize)
	got, err = store.createKeyExclusive(second)
	if err != nil || !bytes.Equal(got, first) {
		t.Errorf("second create returned %v, %v; want the key that already existed", got, err)
	}
}

func TestExclusiveKeyCreationFailsWithoutAConfigDir(t *testing.T) {
	store := fileStore{dir: filepath.Join(t.TempDir(), "missing")}
	if _, err := store.createKeyExclusive(bytes.Repeat([]byte{1}, keySize)); err == nil {
		t.Fatal("created a key in a directory that does not exist")
	}
}

func TestWriteFileAtomicReplacesContentPrivatelyAndLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "credentials.enc")
	for _, content := range []string{"first", "second"} {
		if err := writeFileAtomic(path, []byte(content)); err != nil {
			t.Fatalf("writeFileAtomic(%s): %v", content, err)
		}
		if got, _ := os.ReadFile(path); string(got) != content {
			t.Errorf("content = %q, want %q", got, content)
		}
	}
	if info, _ := os.Stat(path); info.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Errorf("mode = %o, want owner-only", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("directory holds %d entries, want only the file itself", len(entries))
	}
}

func TestWriteFileAtomicFailsWithoutADirectoryAndLeavesNothingBehind(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing")
	if err := writeFileAtomic(filepath.Join(dir, "credentials.enc"), []byte("x")); err == nil {
		t.Fatal("wrote into a directory that does not exist")
	}
}

func TestWriteFileAtomicGivesUpAfterItsRenameAttemptsAndRemovesTheTempFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "credentials.enc")
	if err := os.MkdirAll(filepath.Join(target, "occupied"), 0o700); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if err := writeFileAtomic(target, []byte("x")); err == nil {
		t.Fatal("renamed a file onto a non-empty directory")
	}
	if waited := time.Since(started); waited < (renameAttempts-1)*renameRetryDelay {
		t.Errorf("gave up after %s, before %d attempts", waited, renameAttempts)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("a temp file was left behind: %d entries", len(entries))
	}
}

func TestFileStoreLoadExplainsAMissingKey(t *testing.T) {
	store := newTestFileStore(t)
	if err := store.Save(sampleCreds()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(store.keyPath()); err != nil {
		t.Fatal(err)
	}
	_, err := store.Load()
	if err == nil || errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "key") || !strings.Contains(err.Error(), "missing") {
		t.Errorf("Load = %v, want an error saying the key is missing", err)
	}
}

func TestFileStoreLoadRejectsCiphertextShorterThanANonce(t *testing.T) {
	store := newTestFileStore(t)
	if err := store.Save(sampleCreds()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.credPath(), []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); err == nil || !strings.Contains(err.Error(), "corrupt credentials file") {
		t.Errorf("Load = %v, want a corrupt-file error", err)
	}
}

func TestFileStoreLoadReportsAnUnreadableCredentialsFile(t *testing.T) {
	store := newTestFileStore(t)
	if err := os.MkdirAll(store.credPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("Load of a directory = %v, want a read error", err)
	}
}

func TestFileStoreDeleteKeepsTheKeyWhenTheCredentialsCannotBeRemoved(t *testing.T) {
	store := newTestFileStore(t)
	if err := store.Save(sampleCreds()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(store.credPath()); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(store.credPath(), "occupied"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete = %v, want the removal failure", err)
	}
	if _, err := os.Stat(store.keyPath()); err != nil {
		t.Errorf("the key was removed although the credentials are still there: %v", err)
	}
}

func TestFileStoreDeleteReportsAKeyItCannotRemove(t *testing.T) {
	store := newTestFileStore(t)
	if err := os.MkdirAll(filepath.Join(store.keyPath(), "occupied"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete = %v, want the key removal failure", err)
	}
}

func TestPendingLoginIsIgnoredWhenCorruptOrWithoutAState(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(pendingPath(dir), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := LoadPending(dir); ok {
		t.Error("a corrupt pending file was trusted")
	}
	if err := SavePending(dir, Pending{ClientID: "cid", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, ok := LoadPending(dir); ok {
		t.Error("a pending login without a state was trusted")
	}
}

func TestPendingLoginIsPrivateAndHoldsNoSecret(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "created-on-demand")
	p := Pending{State: "st", ClientID: "cid", RedirectURI: DefaultRedirectURI, Scopes: DefaultScopes, CreatedAt: time.Now()}
	if err := SavePending(dir, p); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(pendingPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"secret", "access_token", "refresh_token"} {
		if strings.Contains(string(raw), forbidden) {
			t.Errorf("pending file mentions %q: %s", forbidden, raw)
		}
	}
	if info, _ := os.Stat(pendingPath(dir)); info.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Errorf("pending file mode = %o, want owner-only", info.Mode().Perm())
	}
}

func TestSavePendingFailsWhenTheConfigDirCannotBeCreated(t *testing.T) {
	if err := SavePending(fileInsteadOfDirectory(t), Pending{State: "st", CreatedAt: time.Now()}); err == nil {
		t.Fatal("SavePending into a directory that cannot exist succeeded")
	}
}

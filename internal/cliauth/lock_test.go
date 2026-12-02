package cliauth

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRefreshLockExcludesASecondHolderUntilItIsReleased(t *testing.T) {
	path := refreshLockPath(t.TempDir())
	unlock, held, err := tryLockFile(path)
	if err != nil || !held {
		t.Fatalf("first lock: held=%t, err=%v", held, err)
	}
	if _, second, err := tryLockFile(path); err != nil || second {
		t.Fatalf("second lock while the first is held: held=%t, err=%v", second, err)
	}
	unlock()
	unlockAgain, third, err := tryLockFile(path)
	if err != nil || !third {
		t.Fatalf("lock after release: held=%t, err=%v", third, err)
	}
	unlockAgain()
}

func TestTryLockFileReportsAPathItCannotOpen(t *testing.T) {
	missingDir := filepath.Join(t.TempDir(), "missing", refreshLockName)
	if _, held, err := tryLockFile(missingDir); err == nil || held {
		t.Errorf("lock in a missing directory: held=%t, err=%v; want an error", held, err)
	}
}

func TestAcquireRefreshLockCreatesTheConfigDirAndHoldsTheFileLock(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "not-yet-created")
	release, held := acquireRefreshLock(context.Background(), dir)
	if !held {
		t.Fatal("the lock was not obtained in a fresh directory")
	}
	if _, second, _ := tryLockFile(refreshLockPath(dir)); second {
		t.Error("another holder got the lock while acquireRefreshLock held it")
	}
	release()
	unlock, free, err := tryLockFile(refreshLockPath(dir))
	if err != nil || !free {
		t.Fatalf("lock after release: held=%t, err=%v", free, err)
	}
	unlock()
}

func TestAcquireRefreshLockGivesUpWhenTheContextEndsAndStaysUsable(t *testing.T) {
	dir := t.TempDir()
	unlock, held, err := tryLockFile(refreshLockPath(dir))
	if err != nil || !held {
		t.Fatalf("setup: held=%t, err=%v", held, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*lockPollInterval)
	defer cancel()
	started := time.Now()
	release, got := acquireRefreshLock(ctx, dir)
	if got {
		t.Fatal("acquired a lock another holder still has")
	}
	if waited := time.Since(started); waited < 2*lockPollInterval {
		t.Errorf("gave up after %s, before the context ended", waited)
	}
	release()
	unlock()

	release, got = acquireRefreshLock(context.Background(), dir)
	if !got {
		t.Error("the in-process mutex or the file lock stayed held after a failed attempt")
	}
	release()
}

func TestAcquireRefreshLockProceedsUnlockedWhenTheLockFileCannotExist(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	release, held := acquireRefreshLock(context.Background(), filepath.Join(blocker, "config"))
	if held {
		t.Error("claimed to hold a lock in a directory that cannot be created")
	}
	release()
	releaseAgain, _ := acquireRefreshLock(context.Background(), t.TempDir())
	releaseAgain()
}

func TestRemoveRefreshLockDeletesTheLockFileAndToleratesItsAbsence(t *testing.T) {
	dir := t.TempDir()
	release, _ := acquireRefreshLock(context.Background(), dir)
	release()
	RemoveRefreshLock(dir)
	if _, err := os.Stat(refreshLockPath(dir)); !os.IsNotExist(err) {
		t.Errorf("refresh.lock still exists: %v", err)
	}
	RemoveRefreshLock(dir)
}

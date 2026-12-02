package cliauth

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	lockPollInterval = 50 * time.Millisecond
	lockWait         = 30 * time.Second
)

const refreshLockName = "refresh.lock"

var refreshMu sync.Mutex

func refreshLockPath(dir string) string { return filepath.Join(dir, refreshLockName) }

func RemoveRefreshLock(dir string) { _ = os.Remove(refreshLockPath(dir)) }

func acquireRefreshLock(ctx context.Context, dir string) (release func(), held bool) {
	refreshMu.Lock()
	release = refreshMu.Unlock
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return release, false
	}
	path := refreshLockPath(dir)
	deadline := time.Now().Add(lockWait)
	for {
		unlock, ok, err := tryLockFile(path)
		if err != nil {
			return release, false
		}
		if ok {
			return func() { unlock(); refreshMu.Unlock() }, true
		}
		if time.Now().After(deadline) {
			return release, false
		}
		select {
		case <-ctx.Done():
			return release, false
		case <-time.After(lockPollInterval):
		}
	}
}

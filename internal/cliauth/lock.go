package cliauth

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Refresh serialization.
//
// Withings rotates the refresh token on every refresh, so two processes that
// both refresh from the same stored token race: one wins, and the loser either
// gets rejected or — worse — wins the write and persists a token the server
// has already superseded. Two layers guard against that:
//
//  1. Mutual exclusion. An advisory lock on <config dir>/refresh.lock (flock
//     on Unix, LockFileEx on Windows; an O_EXCL lock file with staleness
//     detection elsewhere), plus
//     an in-process mutex for concurrent MCP tool calls. A refresher re-reads
//     the store AFTER acquiring the lock and skips the network call entirely
//     if someone else already rotated. A file lock was chosen over a pure
//     optimistic scheme because it makes the common case (N agents waking on
//     the same expired token) cost exactly one refresh instead of N-1
//     rejected ones.
//  2. Re-read after failure. The lock is advisory and best-effort (a network
//     filesystem, a stolen stale lock, a wait that timed out), so if Withings
//     rejects our refresh token we re-read the store once more and, if another
//     process has rotated it in the meantime, use what it saved instead of
//     reporting an auth failure. Withings also keeps the previous refresh
//     token alive for a grace period (8 hours, or until the new access token
//     is first used), which covers the residue.
const (
	lockPollInterval = 50 * time.Millisecond
	// lockWait bounds how long a refresher queues. It exceeds oauthHTTP's
	// timeout so a waiter outlasts one slow in-flight refresh; past it we
	// proceed unlocked and lean on layer 2 rather than fail the command.
	lockWait = 30 * time.Second
)

var refreshMu sync.Mutex

// acquireRefreshLock blocks until the cross-process refresh lock is held, ctx
// ends, or lockWait elapses. The returned release func is always safe to call;
// held reports whether the file lock was actually obtained.
func acquireRefreshLock(ctx context.Context, dir string) (release func(), held bool) {
	refreshMu.Lock()
	release = refreshMu.Unlock
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return release, false
	}
	path := filepath.Join(dir, "refresh.lock")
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

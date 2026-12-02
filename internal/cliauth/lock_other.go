//go:build !unix && !windows

package cliauth

import (
	"errors"
	"io/fs"
	"os"
	"time"
)

// lockStale is how old an O_EXCL lock file may get before it is presumed
// abandoned by a crashed process. It is well above oauthHTTP's timeout, the
// longest a healthy holder keeps it.
const lockStale = 60 * time.Second

// tryLockFile emulates a lock with exclusive file creation on platforms with
// neither flock nor LockFileEx (plan9, wasm). Stealing a stale lock is
// inherently racy; the re-read-after-failure path in refreshStored (see
// lock.go) absorbs that.
func tryLockFile(path string) (unlock func(), ok bool, err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err == nil {
		f.Close()
		return func() { _ = os.Remove(path) }, true, nil
	}
	if !errors.Is(err, fs.ErrExist) {
		return nil, false, err
	}
	if info, serr := os.Stat(path); serr == nil && time.Since(info.ModTime()) > lockStale {
		_ = os.Remove(path)
	}
	return nil, false, nil
}

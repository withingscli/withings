//go:build !unix && !windows

package cliauth

import (
	"errors"
	"io/fs"
	"os"
	"time"
)

const lockStale = 60 * time.Second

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

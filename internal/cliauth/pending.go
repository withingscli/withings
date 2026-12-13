package cliauth

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

type Pending struct {
	State       string    `json:"state"`
	ClientID    string    `json:"client_id"`
	RedirectURI string    `json:"redirect_uri"`
	Scopes      []string  `json:"scopes"`
	Demo        bool      `json:"demo"`
	CreatedAt   time.Time `json:"created_at"`
}

const pendingTTL = time.Hour

var (
	ErrNoPendingAuth  = errors.New("no pending login; begin one first")
	ErrPendingExpired = errors.New("the pending login has expired")
)

func (p Pending) ExpiresAt() time.Time { return p.CreatedAt.Add(pendingTTL) }

func pendingPath(dir string) string { return filepath.Join(dir, "login-pending.json") }

func SavePending(dir string, p Pending) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return writeFileAtomic(pendingPath(dir), b)
}

func LoadPending(dir string) (p Pending, ok bool) {
	p, err := readPending(dir)
	return p, err == nil
}

func readPending(dir string) (Pending, error) {
	var p Pending
	b, err := os.ReadFile(pendingPath(dir))
	if err != nil || json.Unmarshal(b, &p) != nil || p.State == "" {
		return Pending{}, ErrNoPendingAuth
	}
	if !time.Now().Before(p.ExpiresAt()) {
		return Pending{}, ErrPendingExpired
	}
	return p, nil
}

func ClearPending(dir string) { _ = os.Remove(pendingPath(dir)) }

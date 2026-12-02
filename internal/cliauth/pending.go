package cliauth

import (
	"encoding/json"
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
	b, err := os.ReadFile(pendingPath(dir))
	if err != nil || json.Unmarshal(b, &p) != nil {
		return Pending{}, false
	}
	if p.State == "" || time.Since(p.CreatedAt) > pendingTTL {
		return Pending{}, false
	}
	return p, true
}

func ClearPending(dir string) { _ = os.Remove(pendingPath(dir)) }

package cliauth

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Pending records an authorization begun with `auth login --print-url` so the
// later `auth login --code ...` invocation — a different process — can verify
// the state and reuse the exact redirect URI. It holds no secrets.
type Pending struct {
	State       string    `json:"state"`
	ClientID    string    `json:"client_id"`
	RedirectURI string    `json:"redirect_uri"`
	Scopes      []string  `json:"scopes"`
	Demo        bool      `json:"demo"`
	CreatedAt   time.Time `json:"created_at"`
}

// pendingTTL bounds how long a printed authorize URL stays redeemable.
const pendingTTL = time.Hour

func pendingPath(dir string) string { return filepath.Join(dir, "login-pending.json") }

// SavePending writes p under dir (0600).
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

// LoadPending returns the pending authorization, or ok=false when there is
// none or it is too old to trust.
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

// ClearPending removes any pending authorization.
func ClearPending(dir string) { _ = os.Remove(pendingPath(dir)) }

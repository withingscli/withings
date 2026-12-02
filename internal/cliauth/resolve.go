package cliauth

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/withingscli/withings/internal/envelope"
)

// Environment variables understood by the auth layer.
const (
	EnvToken          = "WITHINGS_TOKEN"           // raw access token; overrides stored credentials, never refreshed
	EnvConfigDir      = "WITHINGS_CONFIG_DIR"      // overrides the config directory
	EnvKeyringBackend = "WITHINGS_KEYRING_BACKEND" // "file" forces the encrypted-file store
	EnvClientID       = "WITHINGS_CLIENT_ID"       // OAuth client id for `auth login`
	EnvClientSecret   = "WITHINGS_CLIENT_SECRET"   // OAuth client secret for `auth login`
)

// RefreshWindow is how long before expiry an access token is proactively
// refreshed, so a token that is technically valid but about to lapse mid-call
// is renewed first.
const RefreshWindow = 60 * time.Second

// ConfigDir returns the withings config directory (~/.config/withings or the
// platform equivalent), honoring WITHINGS_CONFIG_DIR for tests and containers.
func ConfigDir() string {
	if d := os.Getenv(EnvConfigDir); d != "" {
		return d
	}
	base, err := os.UserConfigDir()
	if err != nil {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "withings")
}

// Token is a ready-to-use access token plus the non-secret facts about it.
type Token struct {
	AccessToken string
	Source      string    // "env", "keyring" or "encrypted-file"
	Method      Method    // "" when Source is "env"
	UserID      string    // Withings user id, when known
	Scopes      []string  // granted scopes, when known
	Expiry      time.Time // zero when unknown (env or --token-stdin tokens)
}

// AccessToken is the one call other packages need: it returns a valid access
// token, or an *envelope.Error explaining exactly how to get one.
//
// Precedence: WITHINGS_TOKEN (used as-is, never refreshed) > stored
// credentials. Stored OAuth credentials within RefreshWindow of expiry are
// refreshed first; the rotated refresh token is persisted before the new
// access token is returned, and concurrent refreshers (other goroutines or
// other processes) are serialized — see lock.go.
func AccessToken(ctx context.Context) (Token, error) {
	if t := os.Getenv(EnvToken); t != "" {
		return Token{AccessToken: t, Source: "env"}, nil
	}
	return StoredAccessToken(ctx, Open(ConfigDir()))
}

// StoredAccessToken is AccessToken without the environment override.
func StoredAccessToken(ctx context.Context, store Store) (Token, error) {
	creds, err := store.Load()
	if err != nil {
		return Token{}, Envelope(err)
	}
	if NeedsRefresh(creds, time.Now()) {
		creds, err = refreshStored(ctx, store, ConfigDir(), creds, false)
		if err != nil {
			return Token{}, Envelope(err)
		}
	}
	if creds.AccessToken == "" {
		return Token{}, Envelope(ErrNotFound)
	}
	if creds.RefreshToken == "" && !creds.Expiry.IsZero() && !time.Now().Before(creds.Expiry) {
		return Token{}, envelope.New(envelope.KindAuth, "token_expired",
			"the stored access token has expired and there is no refresh token to renew it",
			"run 'withings auth login' to re-authorize")
	}
	return Token{
		AccessToken: creds.AccessToken,
		Source:      store.Backend(),
		Method:      creds.Method,
		UserID:      creds.UserID,
		Scopes:      creds.Scopes,
		Expiry:      creds.Expiry,
	}, nil
}

// ForceRefresh refreshes the stored OAuth credentials now, regardless of how
// long the access token has left (`withings auth refresh`). It returns an
// *envelope.Error on failure.
func ForceRefresh(ctx context.Context, store Store) (Credentials, error) {
	creds, err := store.Load()
	if err != nil {
		return creds, Envelope(err)
	}
	if creds.RefreshToken == "" {
		return creds, Envelope(ErrNoRefreshToken)
	}
	creds, err = refreshStored(ctx, store, ConfigDir(), creds, true)
	if err != nil {
		return creds, Envelope(err)
	}
	return creds, nil
}

// NeedsRefresh reports whether c should be refreshed before use: it has a
// refresh token and is expired or within RefreshWindow of expiry.
func NeedsRefresh(c Credentials, now time.Time) bool {
	if c.RefreshToken == "" || c.Expiry.IsZero() {
		return false
	}
	return now.Add(RefreshWindow).After(c.Expiry)
}

// refreshStored refreshes under the cross-process lock. seen is the
// credential snapshot the caller decided to refresh from. The rationale for
// the lock plus the two re-reads is in lock.go.
func refreshStored(ctx context.Context, store Store, lockDir string, seen Credentials, force bool) (Credentials, error) {
	release, _ := acquireRefreshLock(ctx, lockDir)
	defer release()
	if err := ctx.Err(); err != nil {
		return seen, err
	}

	// Re-read under the lock: whoever held it before us may have rotated.
	current, err := store.Load()
	if err != nil {
		return seen, err
	}
	rotatedByOther := current.RefreshToken != seen.RefreshToken
	if rotatedByOther && !NeedsRefresh(current, time.Now()) {
		return current, nil
	}
	if !force && !NeedsRefresh(current, time.Now()) {
		return current, nil
	}

	refreshed, err := Refresh(ctx, store, current)
	if err == nil {
		return refreshed, nil
	}

	// Re-read after failure: a rejection may just mean we lost a race the
	// advisory lock did not prevent. Only a rejection qualifies — a transient
	// or network error never consumed the token, so there is nothing to adopt.
	if apiErr, ok := errors.AsType[*APIError](err); ok && !apiErr.Transient() {
		if latest, lerr := store.Load(); lerr == nil &&
			latest.RefreshToken != current.RefreshToken && !NeedsRefresh(latest, time.Now()) {
			return latest, nil
		}
	}
	return current, err
}

// ResolveToken returns the access token that would be used and where it came
// from, WITHOUT refreshing or touching the network: "env", "keyring",
// "encrypted-file", or "" when nothing is available. The token may be expired;
// use AccessToken for one that is guaranteed fresh.
func ResolveToken() (token, source string) {
	if t := os.Getenv(EnvToken); t != "" {
		return t, "env"
	}
	store := Open(ConfigDir())
	creds, err := store.Load()
	if err != nil {
		return "", ""
	}
	return creds.AccessToken, store.Backend()
}

// Status is the secret-free description of the current credentials reported
// by `withings auth status` (and suitable for the MCP auth-status tool).
type Status struct {
	Authenticated bool     `json:"authenticated"`
	Method        *string  `json:"method"`  // "env", "oauth", "token" or null
	UserID        *string  `json:"userid"`  // Withings user id, or null when unknown
	Backend       string   `json:"backend"` // "keyring" or "encrypted-file"
	Scopes        []string `json:"scopes"`
	ExpiresAt     *string  `json:"expires_at"` // RFC 3339 access-token expiry, or null
	Expired       bool     `json:"expired"`
	Refreshable   bool     `json:"refreshable"` // a refresh token is stored; expiry renews itself
	Demo          bool     `json:"demo"`        // credentials belong to the Withings demo user
	EnvOverride   bool     `json:"env_override"`
	StoreError    string   `json:"store_error,omitempty"`
}

// CurrentStatus inspects the environment and the credential store without
// touching the network or returning any secret.
func CurrentStatus() Status {
	store := Open(ConfigDir())
	st := Status{Backend: store.Backend(), Scopes: []string{}}
	st.EnvOverride = os.Getenv(EnvToken) != ""

	creds, err := store.Load()
	if err != nil && !errors.Is(err, ErrNotFound) {
		st.StoreError = err.Error()
	}
	if err == nil && creds.AccessToken != "" {
		st.Authenticated = true
		method := string(creds.Method)
		st.Method = &method
		if creds.UserID != "" {
			st.UserID = &creds.UserID
		}
		if creds.Scopes != nil {
			st.Scopes = creds.Scopes
		}
		st.Demo = creds.Demo
		st.Refreshable = creds.RefreshToken != ""
		if !creds.Expiry.IsZero() {
			at := creds.Expiry.UTC().Format(time.RFC3339)
			st.ExpiresAt = &at
			st.Expired = time.Now().After(creds.Expiry)
		}
	}
	if st.EnvOverride {
		// The env token is what will actually be used, and nothing is known
		// about it; stored facts above describe credentials it shadows.
		env := "env"
		st.Authenticated, st.Method = true, &env
		st.UserID, st.ExpiresAt, st.Expired, st.Refreshable, st.Demo = nil, nil, false, false, false
		st.Scopes = []string{}
	}
	return st
}

// ScopesWith returns the scope list a new `withings auth login --scopes ...`
// should carry so that the grant gains needed without losing anything: the
// scopes stored now (DefaultScopes when none are known, e.g. logged out or a
// raw token) plus the missing ones. A new login replaces the grant, so naming
// only the missing scope would drop all the others. With anyOf, one of needed
// is enough and the first is added only when none is present.
func ScopesWith(needed []string, anyOf bool) []string {
	base := CurrentStatus().Scopes
	if len(base) == 0 {
		base = DefaultScopes
	}
	out := slices.Clone(base)
	if anyOf {
		for _, n := range needed {
			if slices.Contains(out, n) {
				return out
			}
		}
		needed = needed[:min(1, len(needed))]
	}
	for _, n := range needed {
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

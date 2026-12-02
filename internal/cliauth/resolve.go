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

const (
	EnvToken          = "WITHINGS_TOKEN"
	EnvConfigDir      = "WITHINGS_CONFIG_DIR"
	EnvKeyringBackend = "WITHINGS_KEYRING_BACKEND"
	EnvClientID       = "WITHINGS_CLIENT_ID"
	EnvClientSecret   = "WITHINGS_CLIENT_SECRET"
)

const RefreshWindow = 60 * time.Second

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

type Token struct {
	AccessToken string
	Source      string
	Method      Method
	UserID      string
	Scopes      []string
	Expiry      time.Time
}

func AccessToken(ctx context.Context) (Token, error) {
	if t := os.Getenv(EnvToken); t != "" {
		return Token{AccessToken: t, Source: "env"}, nil
	}
	return StoredAccessToken(ctx, Open(ConfigDir()))
}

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

func NeedsRefresh(c Credentials, now time.Time) bool {
	if c.RefreshToken == "" || c.Expiry.IsZero() {
		return false
	}
	return now.Add(RefreshWindow).After(c.Expiry)
}

func refreshStored(ctx context.Context, store Store, lockDir string, seen Credentials, force bool) (Credentials, error) {
	release, _ := acquireRefreshLock(ctx, lockDir)
	defer release()
	if err := ctx.Err(); err != nil {
		return seen, err
	}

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

	if apiErr, ok := errors.AsType[*APIError](err); ok && !apiErr.Transient() {
		if latest, lerr := store.Load(); lerr == nil &&
			latest.RefreshToken != current.RefreshToken && !NeedsRefresh(latest, time.Now()) {
			return latest, nil
		}
	}
	return current, err
}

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

type Status struct {
	Authenticated bool     `json:"authenticated"`
	Method        *string  `json:"method"`
	UserID        *string  `json:"userid"`
	Backend       string   `json:"backend"`
	Scopes        []string `json:"scopes"`
	ExpiresAt     *string  `json:"expires_at"`
	Expired       bool     `json:"expired"`
	Refreshable   bool     `json:"refreshable"`
	Demo          bool     `json:"demo"`
	EnvOverride   bool     `json:"env_override"`
	StoreError    string   `json:"store_error,omitempty"`
}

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
		env := "env"
		st.Authenticated, st.Method = true, &env
		st.UserID, st.ExpiresAt, st.Expired, st.Refreshable, st.Demo = nil, nil, false, false, false
		st.Scopes = []string{}
	}
	return st
}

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

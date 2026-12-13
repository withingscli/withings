package cliauth

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"
)

const EnvRedirectURI = "WITHINGS_REDIRECT_URI"

var ErrAppChanged = errors.New("the Withings app credentials changed since the login began")

type AppCredentials struct {
	ClientID     string
	ClientSecret string
	Source       string
}

type MissingAppCredentialsError struct{ Missing []string }

func (e *MissingAppCredentialsError) Error() string {
	return "no Withings app credentials: " + strings.Join(e.Missing, " and ") +
		" not set, and none are stored from an earlier login"
}

type InvalidRedirectURLError struct{ Reason string }

func (e *InvalidRedirectURLError) Error() string { return "invalid redirect URL: " + e.Reason }

func RedirectURI() (string, error) {
	raw := envValue(EnvRedirectURI)
	if raw == "" {
		return DefaultRedirectURI, nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("%s %q is not an absolute http(s) URL", EnvRedirectURI, raw)
	}
	return raw, nil
}

func ResolveAppCredentials(store Store) (AppCredentials, error) {
	id, secret := envValue(EnvClientID), envValue(EnvClientSecret)
	switch {
	case id != "" && secret != "":
		return AppCredentials{ClientID: id, ClientSecret: secret, Source: "env"}, nil
	case id != "":
		return AppCredentials{}, &MissingAppCredentialsError{Missing: []string{EnvClientSecret}}
	case secret != "":
		return AppCredentials{}, &MissingAppCredentialsError{Missing: []string{EnvClientID}}
	}
	if c, err := store.Load(); err == nil && c.ClientID != "" && c.ClientSecret != "" {
		return AppCredentials{ClientID: c.ClientID, ClientSecret: c.ClientSecret, Source: "stored"}, nil
	}
	return AppCredentials{}, &MissingAppCredentialsError{Missing: []string{EnvClientID, EnvClientSecret}}
}

func envValue(name string) string {
	v := strings.TrimSpace(os.Getenv(name))
	if strings.HasPrefix(v, "${") && strings.HasSuffix(v, "}") {
		return ""
	}
	return v
}

func BeginOAuth(dir, clientID string, scopes []string, redirectURI string, demo bool) (string, Pending, error) {
	if len(scopes) == 0 {
		scopes = slices.Clone(DefaultScopes)
	}
	state, err := NewState()
	if err != nil {
		return "", Pending{}, err
	}
	p := Pending{
		State: state, ClientID: clientID, RedirectURI: redirectURI,
		Scopes: scopes, Demo: demo, CreatedAt: time.Now().UTC(),
	}
	if err := SavePending(dir, p); err != nil {
		return "", Pending{}, fmt.Errorf("saving the pending login: %w", err)
	}
	return pendingAuthorizeURL(p), p, nil
}

func ResumeOAuth(dir, clientID, redirectURI string) (string, Pending, bool) {
	p, err := readPending(dir)
	if err != nil || p.ClientID != clientID || p.RedirectURI != redirectURI {
		return "", Pending{}, false
	}
	return pendingAuthorizeURL(p), p, true
}

func pendingAuthorizeURL(p Pending) string {
	return AuthorizeURL(p.ClientID, p.RedirectURI, p.State, p.Scopes, p.Demo)
}

func CompleteOAuth(ctx context.Context, dir string, store Store, app AppCredentials, pasted string) (Credentials, error) {
	address, err := redirectAddress(pasted)
	if err != nil {
		return Credentials{}, err
	}
	p, err := readPending(dir)
	if errors.Is(err, ErrPendingExpired) {
		ClearPending(dir)
	}
	if err != nil {
		return Credentials{}, err
	}
	code, err := ParseRedirect(address, p.State)
	if errors.Is(err, errAuthorizeDenied) {
		ClearPending(dir)
	}
	if err != nil {
		return Credentials{}, err
	}
	if app.ClientID != p.ClientID {
		ClearPending(dir)
		return Credentials{}, ErrAppChanged
	}
	creds, err := ExchangeCode(ctx, app.ClientID, app.ClientSecret, code, p.RedirectURI)
	if err != nil {
		return Credentials{}, err
	}
	if len(creds.Scopes) == 0 {
		creds.Scopes = p.Scopes
	}
	creds.Demo = p.Demo
	if err := store.Save(creds); err != nil {
		return Credentials{}, &SaveError{Err: err}
	}
	ClearPending(dir)
	return creds, nil
}

func redirectAddress(pasted string) (string, error) {
	s := strings.Trim(strings.TrimSpace(pasted), "\"'`<> \t\r\n")
	if s == "" {
		return "", &InvalidRedirectURLError{Reason: "it is empty"}
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", &InvalidRedirectURLError{Reason: "it could not be parsed as a URL"}
	}
	if q := u.Query(); q.Get("code") == "" && q.Get("error") == "" {
		return "", &InvalidRedirectURLError{Reason: "it carries neither a code nor an error parameter"}
	}
	return s, nil
}

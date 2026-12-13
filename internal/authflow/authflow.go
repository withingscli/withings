package authflow

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
)

const developerPortal = "https://developer.withings.com"

type Surface struct {
	Begin        string
	CompleteStep string
	EnvWhere     string
}

var MCP = Surface{
	Begin:        "call withings_auth_begin",
	CompleteStep: "call withings_auth_complete with that address as redirect_url",
	EnvWhere:     "in the MCP host's settings for this server (they become the server's environment)",
}

var CLI = Surface{
	Begin:        "run 'wcli auth begin'",
	CompleteStep: "run: wcli auth complete '<address>' (or pipe it in: wcli auth complete -)",
	EnvWhere:     "in the environment of the wcli process",
}

type BeginResult struct {
	AuthorizeURL string `json:"authorize_url"`
	RedirectURI  string `json:"redirect_uri"`
	ExpiresAt    string `json:"expires_at"`
	Instructions string `json:"instructions"`
}

var beginMu sync.Mutex

func Begin(ctx context.Context, s Surface, scopes []string, demo bool) (BeginResult, error) {
	beginMu.Lock()
	defer beginMu.Unlock()
	return beginLocked(s, scopes, demo)
}

func BeginOrResume(ctx context.Context, s Surface) (BeginResult, error) {
	beginMu.Lock()
	defer beginMu.Unlock()
	redirectURI, err := redirectURI()
	if err != nil {
		return BeginResult{}, err
	}
	app, err := appCredentials(s, redirectURI)
	if err != nil {
		return BeginResult{}, err
	}
	if authURL, p, ok := cliauth.ResumeOAuth(cliauth.ConfigDir(), app.ClientID, redirectURI); ok {
		return beginResult(s, authURL, p), nil
	}
	return beginLocked(s, nil, false)
}

func beginLocked(s Surface, scopes []string, demo bool) (BeginResult, error) {
	redirectURI, err := redirectURI()
	if err != nil {
		return BeginResult{}, err
	}
	app, err := appCredentials(s, redirectURI)
	if err != nil {
		return BeginResult{}, err
	}
	authURL, p, err := cliauth.BeginOAuth(cliauth.ConfigDir(), app.ClientID, scopes, redirectURI, demo)
	if err != nil {
		return BeginResult{}, envelope.New(envelope.KindConfig, "pending_save", err.Error(),
			"the config directory must be writable (set "+cliauth.EnvConfigDir+" to a writable directory); run 'wcli doctor'")
	}
	return beginResult(s, authURL, p), nil
}

func beginResult(s Surface, authURL string, p cliauth.Pending) BeginResult {
	expires := p.ExpiresAt().UTC().Format(time.RFC3339)
	return BeginResult{
		AuthorizeURL: authURL,
		RedirectURI:  p.RedirectURI,
		ExpiresAt:    expires,
		Instructions: fmt.Sprintf("Ask the user to open authorize_url in a web browser on any device (phone or laptop), "+
			"sign in to Withings and approve access. Withings then sends the browser to %s?code=...&state=...; that page "+
			"will fail to load, which is expected (nothing is listening there). Ask the user to copy the full address from "+
			"the browser's address bar and give it to you straight away, then %s: the code in that address expires 30 seconds "+
			"after the redirect, so it must be passed back within 30 seconds of approving. The link can be opened until %s "+
			"(1 hour); after that, or if the code expired, %s again.",
			p.RedirectURI, s.CompleteStep, expires, s.Begin),
	}
}

func Complete(ctx context.Context, s Surface, pasted string) (map[string]any, error) {
	dir := cliauth.ConfigDir()
	store := cliauth.Open(dir)
	redirectURI, err := redirectURI()
	if err != nil {
		return nil, err
	}
	app, err := appCredentials(s, redirectURI)
	if err != nil {
		return nil, err
	}
	creds, err := cliauth.CompleteOAuth(ctx, dir, store, app, pasted)
	if err != nil {
		return nil, classifyComplete(s, redirectURI, err)
	}
	return LoginResult(creds, store.Backend()), nil
}

func classifyComplete(s Surface, redirectURI string, err error) error {
	restart := s.Begin + " to start over"
	if _, ok := errors.AsType[*cliauth.InvalidRedirectURLError](err); ok {
		return envelope.New(envelope.KindUsage, "invalid_redirect_url", err.Error(),
			"pass the full address from the browser's address bar after approving, e.g. "+
				redirectURI+"?code=...&state=... (that page fails to load; that is expected)")
	}
	if _, ok := errors.AsType[*cliauth.DeniedError](err); ok {
		return envelope.New(envelope.KindAuth, "authorization_denied", err.Error(),
			"the user declined the Withings consent screen; "+s.Begin+" again once they are ready to approve")
	}
	if apiErr, ok := errors.AsType[*cliauth.APIError](err); ok && apiErr.CodeRefused() {
		return envelope.New(envelope.KindAuth, "code_exchange_failed", err.Error(),
			"Withings refused the authorization code (it expires 30 seconds after the redirect and works only once): "+
				restart+", have the user approve again and pass the new address within 30 seconds. If it keeps failing, "+
				"check that "+cliauth.EnvClientSecret+" is the app's current client secret and that "+redirectURI+
				" is the app's Callback URL")
	}
	switch {
	case errors.Is(err, cliauth.ErrNoPendingAuth):
		return envelope.New(envelope.KindAuth, "no_pending_authorization", err.Error(),
			s.Begin+" first, have the user approve, then pass the address the browser lands on within 30 seconds")
	case errors.Is(err, cliauth.ErrPendingExpired):
		return envelope.New(envelope.KindAuth, "authorization_expired", err.Error(),
			s.Begin+" again; the link is valid for 1 hour, and the address must be passed back within 30 seconds of approving")
	case errors.Is(err, cliauth.ErrStateMismatch):
		return envelope.New(envelope.KindAuth, "state_mismatch", err.Error(),
			"that address belongs to a different or older login attempt; have the user open the authorize_url "+
				"from the most recent begin and pass the address that one lands on, or "+restart)
	case errors.Is(err, cliauth.ErrAppChanged):
		return envelope.New(envelope.KindConfig, "app_credentials_changed", err.Error(), restart)
	}
	return cliauth.Envelope(err)
}

func redirectURI() (string, error) {
	uri, err := cliauth.RedirectURI()
	if err != nil {
		return "", envelope.New(envelope.KindConfig, "invalid_redirect_uri", err.Error(),
			"set "+cliauth.EnvRedirectURI+" to the exact Callback URL registered on the Withings app, or unset it to use "+
				cliauth.DefaultRedirectURI)
	}
	return uri, nil
}

func appCredentials(s Surface, redirectURI string) (cliauth.AppCredentials, error) {
	app, err := cliauth.ResolveAppCredentials(cliauth.Open(cliauth.ConfigDir()))
	if err != nil {
		return app, envelope.New(envelope.KindConfig, "missing_app_credentials", err.Error(),
			"set "+cliauth.EnvClientID+" and "+cliauth.EnvClientSecret+" "+s.EnvWhere+" (or run 'wcli auth login' in a "+
				"terminal once). They come from an app created at "+developerPortal+", whose Callback URL must be exactly: "+
				redirectURI)
	}
	return app, nil
}

func ParseScopes(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || unicode.IsSpace(r)
	})
}

func LoginResult(c cliauth.Credentials, backend string) map[string]any {
	scopes := c.Scopes
	if scopes == nil {
		scopes = []string{}
	}
	var expiresAt, userID any
	if !c.Expiry.IsZero() {
		expiresAt = c.Expiry.UTC().Format(time.RFC3339)
	}
	if c.UserID != "" {
		userID = c.UserID
	}
	return map[string]any{
		"stored":      true,
		"backend":     backend,
		"method":      string(c.Method),
		"userid":      userID,
		"scopes":      scopes,
		"expires_at":  expiresAt,
		"refreshable": c.RefreshToken != "",
		"demo":        c.Demo,
	}
}

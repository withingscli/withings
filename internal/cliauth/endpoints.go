package cliauth

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"

	"github.com/withingscli/withings/internal/envelope"
)

// Where Withings lives. Every request this tool sends — data calls, the token
// exchange, refresh, getnonce and revoke — goes to the API base; only the
// consent screen the browser opens is on another host.
const (
	// EnvAPIBase overrides the API base URL for every call, including the
	// OAuth token, signature and revoke requests. Tests point it at a fake;
	// contracted US-cloud partners point it at their host.
	EnvAPIBase = "WITHINGS_API_BASE"
	// EnvAuthorizeURL overrides the browser consent URL, which is served by a
	// different host than the API and so needs its own override.
	EnvAuthorizeURL = "WITHINGS_AUTHORIZE_URL"

	DefaultAPIBase      = "https://wbsapi.withings.net"
	DefaultAuthorizeURL = "https://account.withings.com/oauth2_user/authorize2"
)

// APIBase returns the API base URL without a trailing slash.
func APIBase() string {
	if base := strings.TrimRight(strings.TrimSpace(os.Getenv(EnvAPIBase)), "/"); base != "" {
		return base
	}
	return DefaultAPIBase
}

// AuthorizeEndpoint returns the consent-screen URL (without a query).
func AuthorizeEndpoint() string {
	if u := strings.TrimSpace(os.Getenv(EnvAuthorizeURL)); u != "" {
		return u
	}
	return DefaultAuthorizeURL
}

func tokenEndpoint() string     { return APIBase() + "/v2/oauth2" }
func signatureEndpoint() string { return APIBase() + "/v2/signature" }

// CheckEndpoints validates the two overrides. The API base receives the
// client secret, refresh tokens and bearer tokens, so anything but https is
// refused unless it is a loopback address (a local test server): a typo or a
// hostile environment must not send credentials in the clear. The error is a
// config envelope.
func CheckEndpoints() error {
	for _, name := range []string{EnvAPIBase, EnvAuthorizeURL} {
		raw := strings.TrimSpace(os.Getenv(name))
		if raw == "" {
			continue
		}
		if err := checkEndpointURL(raw); err != nil {
			return envelope.New(envelope.KindConfig, "bad_endpoint_override",
				fmt.Sprintf("%s is not usable: %v", name, err),
				"unset "+name+" to use Withings' own host, or set it to an https:// URL (plain http is accepted for localhost only)")
		}
	}
	return nil
}

func checkEndpointURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return fmt.Errorf("not an absolute URL")
	}
	if u.User != nil {
		return fmt.Errorf("it must not contain credentials")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("it must not contain a query or fragment")
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		host := u.Hostname()
		if ip := net.ParseIP(host); host == "localhost" || (ip != nil && ip.IsLoopback()) {
			return nil
		}
		return fmt.Errorf("plain http would send credentials unencrypted to %s", host)
	}
	return fmt.Errorf("unsupported scheme %q", u.Scheme)
}

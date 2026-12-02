package cliauth

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"

	"github.com/withingscli/withings/internal/envelope"
)

const (
	EnvAPIBase      = "WITHINGS_API_BASE"
	EnvAuthorizeURL = "WITHINGS_AUTHORIZE_URL"

	DefaultAPIBase      = "https://wbsapi.withings.net"
	DefaultAuthorizeURL = "https://account.withings.com/oauth2_user/authorize2"
)

func APIBase() string {
	if base := strings.TrimRight(strings.TrimSpace(os.Getenv(EnvAPIBase)), "/"); base != "" {
		return base
	}
	return DefaultAPIBase
}

func AuthorizeEndpoint() string {
	if u := strings.TrimSpace(os.Getenv(EnvAuthorizeURL)); u != "" {
		return u
	}
	return DefaultAuthorizeURL
}

func tokenEndpoint() string     { return APIBase() + "/v2/oauth2" }
func signatureEndpoint() string { return APIBase() + "/v2/signature" }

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

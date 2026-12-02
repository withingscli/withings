package cliauth

import (
	"testing"

	"github.com/withingscli/withings/internal/envelope"
)

func TestEndpointOverrides(t *testing.T) {
	t.Setenv(EnvAPIBase, "")
	t.Setenv(EnvAuthorizeURL, "")
	if APIBase() != DefaultAPIBase || AuthorizeEndpoint() != DefaultAuthorizeURL ||
		tokenEndpoint() != "https://wbsapi.withings.net/v2/oauth2" || signatureEndpoint() != "https://wbsapi.withings.net/v2/signature" {
		t.Errorf("defaults: %s %s %s %s", APIBase(), AuthorizeEndpoint(), tokenEndpoint(), signatureEndpoint())
	}
	if err := CheckEndpoints(); err != nil {
		t.Errorf("defaults rejected: %v", err)
	}

	// Login, refresh and revoke follow the same base as data calls.
	t.Setenv(EnvAPIBase, "https://wbsapi.us.example.com/")
	t.Setenv(EnvAuthorizeURL, "https://account.us.example.com/oauth2_user/authorize2")
	if tokenEndpoint() != "https://wbsapi.us.example.com/v2/oauth2" || signatureEndpoint() != "https://wbsapi.us.example.com/v2/signature" {
		t.Errorf("token = %s, signature = %s", tokenEndpoint(), signatureEndpoint())
	}
	if got := AuthorizeURL("cid", "http://localhost:8989/callback", "st", nil, false); got[:54] != "https://account.us.example.com/oauth2_user/authorize2?" {
		t.Errorf("authorize URL = %s", got)
	}
	if err := CheckEndpoints(); err != nil {
		t.Errorf("https overrides rejected: %v", err)
	}

	for _, ok := range []string{"http://127.0.0.1:8080", "http://localhost:1", "http://[::1]:9"} {
		t.Setenv(EnvAPIBase, ok)
		if err := CheckEndpoints(); err != nil {
			t.Errorf("%s rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"http://wbsapi.withings.net", "http://10.0.0.1", "ftp://x", "wbsapi.withings.net",
		"https://user:pw@host", "https://host/?a=b", "http://localhost.evil.com",
	} {
		t.Setenv(EnvAPIBase, bad)
		env := envelope.From(CheckEndpoints())
		if env == nil || env.Kind != envelope.KindConfig || env.Reason != "bad_endpoint_override" {
			t.Errorf("%s accepted: %v", bad, env)
		}
	}
}

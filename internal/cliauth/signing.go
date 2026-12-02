package cliauth

import (
	"os"

	"github.com/withingscli/withings/internal/envelope"
)

// Signature computes Withings' request signature for the API client's signed
// (client_signature) endpoints, using the same HMAC as login/revoke: hex
// HMAC-SHA256 keyed by the client secret over the comma-joined values, which
// are (action, client_id, timestamp) for getnonce and (action, client_id,
// nonce) for every other signed call.
func Signature(clientSecret string, values ...string) string {
	return sign(clientSecret, values...)
}

// ClientCredentials returns the application's client id and secret for signed
// calls: WITHINGS_CLIENT_ID / WITHINGS_CLIENT_SECRET when both are set,
// otherwise the pair stored by `withings auth login`. The error is an
// *envelope.Error naming how to provide them.
func ClientCredentials() (clientID, clientSecret string, err error) {
	id, secret := os.Getenv(EnvClientID), os.Getenv(EnvClientSecret)
	if id != "" && secret != "" {
		return id, secret, nil
	}
	creds, lerr := Open(ConfigDir()).Load()
	if lerr == nil && creds.ClientID != "" && creds.ClientSecret != "" {
		return creds.ClientID, creds.ClientSecret, nil
	}
	return "", "", envelope.New(envelope.KindAuth, "no_client_credentials",
		"this endpoint is signed with the application's client id and secret, and none are configured",
		"run 'withings auth login' (it stores them), or set "+EnvClientID+" and "+EnvClientSecret)
}

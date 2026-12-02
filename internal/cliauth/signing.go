package cliauth

import (
	"os"

	"github.com/withingscli/withings/internal/envelope"
)

func Signature(clientSecret string, values ...string) string {
	return sign(clientSecret, values...)
}

func ClientID() (string, error) {
	if id := os.Getenv(EnvClientID); id != "" {
		return id, nil
	}
	if creds, err := Open(ConfigDir()).Load(); err == nil && creds.ClientID != "" {
		return creds.ClientID, nil
	}
	return "", envelope.New(envelope.KindAuth, "no_client_id",
		"the authorize URL carries the application's client id, and none is configured",
		"set "+EnvClientID+", or run 'withings auth login' (it stores the client id)")
}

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

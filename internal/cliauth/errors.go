package cliauth

import (
	"context"
	"errors"

	"github.com/withingscli/withings/internal/envelope"
)

const loginHint = "run 'withings auth login' to re-authorize"

// Envelope converts any error produced by this package into the CLI's typed
// error envelope, choosing the kind (and so the exit code) by what the caller
// can do about it: auth errors need a new login, network/ratelimit/api errors
// are worth retrying, config errors point at `withings doctor`.
func Envelope(err error) *envelope.Error {
	if err == nil {
		return nil
	}
	if e, ok := errors.AsType[*envelope.Error](err); ok {
		return e
	}
	switch {
	case errors.Is(err, ErrNotFound):
		return envelope.New(envelope.KindAuth, "no_credentials",
			"no Withings credentials are configured",
			"run 'withings auth login', or set "+EnvToken+" to an access token")
	case errors.Is(err, ErrNoRefreshToken):
		return envelope.New(envelope.KindAuth, "not_refreshable",
			"the stored credentials have no refresh token (a raw token was stored with --token-stdin)",
			"run 'withings auth login' to authorize with OAuth2 and get a refreshable grant")
	case errors.Is(err, ErrStateMismatch):
		return envelope.New(envelope.KindAuth, "state_mismatch", err.Error(),
			"run 'withings auth login' again and paste the redirect from that same attempt")
	case errors.Is(err, errAuthorizeDenied):
		return envelope.New(envelope.KindAuth, "authorization_denied", err.Error(),
			"the user declined the Withings consent screen; run 'withings auth login' once they are ready to approve")
	case errors.Is(err, ErrNoCode):
		return envelope.New(envelope.KindUsage, "no_authorization_code", err.Error(),
			"run 'withings auth login' and paste the full redirected URL, or pass it with --code")
	case errors.Is(err, ErrNotRevocable):
		return envelope.New(envelope.KindAuth, "not_revocable", err.Error(),
			"run 'withings auth logout --no-revoke' to just delete the local credentials")
	case errors.Is(err, context.DeadlineExceeded):
		return envelope.New(envelope.KindNetwork, "timeout", "timed out talking to Withings",
			"retry; run 'withings doctor' if it keeps happening")
	case errors.Is(err, context.Canceled):
		// The same kind data calls report for an interrupt (see
		// withingsapi.transportError): Ctrl-C is not a bug to report.
		return envelope.New(envelope.KindNetwork, "canceled", "the operation was canceled", "run the command again")
	}
	if e, ok := errors.AsType[*ListenError](err); ok {
		return envelope.New(envelope.KindConfig, "callback_listen_failed", e.Error(),
			"free that port, or register a different loopback Callback URL on the Withings app and pass it: "+
				"'withings auth login --redirect-uri http://localhost:PORT/callback'")
	}
	if e, ok := errors.AsType[*SaveError](err); ok {
		return envelope.New(envelope.KindConfig, "credential_save", e.Error(),
			"run 'withings doctor' to fix the credential store, then 'withings auth login'")
	}
	if e, ok := errors.AsType[*NetError](err); ok {
		return envelope.New(envelope.KindNetwork, "oauth_unreachable", e.Error(),
			"check connectivity with 'withings doctor', then retry")
	}
	if e, ok := errors.AsType[*APIError](err); ok {
		return apiEnvelope(e)
	}
	return envelope.New(envelope.KindConfig, "credential_store", err.Error(), "run 'withings doctor'")
}

func apiEnvelope(e *APIError) *envelope.Error {
	switch {
	case e.RateLimited():
		return envelope.New(envelope.KindRateLimit, "oauth_rate_limited", e.Error(),
			"wait a minute before retrying; the stored credentials are unaffected")
	case e.Transient():
		return envelope.New(envelope.KindAPI, "oauth_unavailable", e.Error(),
			"Withings had a server-side problem; retry shortly — the stored credentials are unaffected")
	}
	switch e.Op {
	case opRefresh:
		// Any definitive rejection of a refresh means the grant is unusable:
		// the refresh token expired (1 year), was revoked, was superseded by a
		// rotation that never got saved, or the client secret was regenerated.
		return envelope.New(envelope.KindAuth, "refresh_token_rejected", e.Error(), loginHint)
	case opExchange:
		return envelope.New(envelope.KindAuth, "code_exchange_failed", e.Error(),
			"the code expires 30 seconds after the redirect and works once; check the client id/secret and that "+
				"--redirect-uri matches the app's Callback URL exactly, then run 'withings auth login' again")
	case opRevoke, opNonce:
		return envelope.New(envelope.KindAPI, "revoke_failed", e.Error(),
			"run 'withings auth logout --no-revoke' to delete the local credentials anyway, "+
				"and remove the app's access in the Withings app if needed")
	}
	return envelope.New(envelope.KindAPI, "oauth_failed", e.Error(), loginHint)
}

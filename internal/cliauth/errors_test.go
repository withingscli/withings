package cliauth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/withingscli/withings/internal/envelope"
)

func TestEnvelopeChoosesTheKindByWhatTheCallerCanDoNext(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		kind   envelope.Kind
		reason string
	}{
		{"nothing stored", ErrNotFound, envelope.KindAuth, "no_credentials"},
		{"raw token cannot refresh", ErrNoRefreshToken, envelope.KindAuth, "not_refreshable"},
		{"forged redirect", ErrStateMismatch, envelope.KindAuth, "state_mismatch"},
		{"user declined", &DeniedError{Reason: "access_denied"}, envelope.KindAuth, "authorization_denied"},
		{"no code pasted", fmt.Errorf("%w: nothing pasted", ErrNoCode), envelope.KindUsage, "no_authorization_code"},
		{"raw token cannot be revoked", ErrNotRevocable, envelope.KindAuth, "not_revocable"},
		{"deadline", context.DeadlineExceeded, envelope.KindNetwork, "timeout"},
		{"interrupt", context.Canceled, envelope.KindNetwork, "canceled"},
		{"port taken", &ListenError{Addr: "127.0.0.1:8989", Err: errors.New("address in use")}, envelope.KindConfig, "callback_listen_failed"},
		{"tokens obtained but not saved", &SaveError{Err: errors.New("disk full")}, envelope.KindConfig, "credential_save"},
		{"transport failure", &NetError{Op: opRefresh, Err: errors.New("no route to host")}, envelope.KindNetwork, "oauth_unreachable"},
		{"rate limited by status", &APIError{Op: opRefresh, HTTPStatus: 200, Status: 601}, envelope.KindRateLimit, "oauth_rate_limited"},
		{"rate limited by HTTP", &APIError{Op: opExchange, HTTPStatus: 429}, envelope.KindRateLimit, "oauth_rate_limited"},
		{"server error", &APIError{Op: opRefresh, HTTPStatus: 503}, envelope.KindAPI, "oauth_unavailable"},
		{"server timeout status", &APIError{Op: opExchange, HTTPStatus: 200, Status: 522}, envelope.KindAPI, "oauth_unavailable"},
		{"refresh rejected", &APIError{Op: opRefresh, HTTPStatus: 200, Status: 401}, envelope.KindAuth, "refresh_token_rejected"},
		{"exchange rejected", &APIError{Op: opExchange, HTTPStatus: 200, Status: 503}, envelope.KindAuth, "code_exchange_failed"},
		{"revoke rejected", &APIError{Op: opRevoke, HTTPStatus: 200, Status: 401}, envelope.KindAPI, "revoke_failed"},
		{"nonce rejected", &APIError{Op: opNonce, HTTPStatus: 200, Status: 2555}, envelope.KindAPI, "revoke_failed"},
		{"unlabelled operation", &APIError{Op: "other", HTTPStatus: 200, Status: 1}, envelope.KindAPI, "oauth_failed"},
		{"anything else is a store problem", errors.New("decrypt credentials: bad key"), envelope.KindConfig, "credential_store"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantEnvelope(t, tc.err, tc.kind, tc.reason)
		})
	}
}

func TestEnvelopeOfNilIsNil(t *testing.T) {
	if got := Envelope(nil); got != nil {
		t.Errorf("Envelope(nil) = %v", got)
	}
}

func TestEnvelopeKeepsAnExistingEnvelopeEvenWhenWrapped(t *testing.T) {
	original := envelope.New(envelope.KindForbidden, "missing_scope", "no", "re-login")
	if got := Envelope(fmt.Errorf("calling: %w", original)); got != original {
		t.Errorf("Envelope = %v, want the wrapped envelope unchanged", got)
	}
}

func TestAPIErrorMessageNamesTheOperationTheStatusAndWithingsOwnDetail(t *testing.T) {
	cases := map[string]*APIError{
		"Withings refresh request failed with status 401: invalid_token": {Op: opRefresh, HTTPStatus: 200, Status: 401, Detail: "invalid_token"},
		"Withings exchange request failed with HTTP 502":                 {Op: opExchange, HTTPStatus: 502},
	}
	for want, err := range cases {
		if got := err.Error(); got != want {
			t.Errorf("Error() = %q, want %q", got, want)
		}
	}
}

func TestWrapperErrorsExposeTheirCause(t *testing.T) {
	cause := errors.New("underlying")
	for name, err := range map[string]error{
		"NetError":    &NetError{Op: opNonce, Err: cause},
		"SaveError":   &SaveError{Err: cause},
		"ListenError": &ListenError{Addr: "127.0.0.1:1", Err: cause},
	} {
		if !errors.Is(err, cause) {
			t.Errorf("%s does not unwrap to its cause", name)
		}
		if msg := err.Error(); !strings.Contains(msg, "underlying") {
			t.Errorf("%s message %q does not mention the cause", name, msg)
		}
	}
	if !errors.Is(&DeniedError{Reason: "no"}, errAuthorizeDenied) {
		t.Error("DeniedError does not unwrap to errAuthorizeDenied")
	}
}

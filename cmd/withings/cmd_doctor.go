package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
)

// withingsAPIHost is the single host serving both the OAuth token endpoint and
// every data endpoint.
const withingsAPIHost = "wbsapi.withings.net"

// maxClockSkew is how far the local clock may drift from Withings' before
// doctor flags it. Token expiry is tracked on the local clock and refreshed 60
// seconds early, and signed requests (logout's revoke) carry a timestamp, so a
// clock further out than this causes spurious auth failures.
const maxClockSkew = 60 * time.Second

// doctorCheck is one onboarding diagnostic. Doctor always exits 0 and reports
// the pass/fail of each check in JSON so an agent can branch on results.
type doctorCheck struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
	Hint   string `json:"hint,omitempty"`
}

func newDoctorCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Run onboarding diagnostics (config, keyring, network, clock, token) as JSON",
		Long: "doctor checks everything needed to use withings and reports each result as a\n" +
			"JSON object: config directory, credential backend, stored credentials,\n" +
			"connectivity to " + withingsAPIHost + ", clock skew, and whether Withings accepts\n" +
			"the token (refreshing it first if it is due). It always exits 0 — read\n" +
			"{\"ok\":...} and the per-check hints rather than the exit code.",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{annStdout: "json", annExitCodes: "0"},
		RunE:        func(cmd *cobra.Command, args []string) error { return runDoctor(cmd.Context()) },
	}
}

func runDoctor(ctx context.Context) error {
	checks := []doctorCheck{checkConfigDir()}

	backendCheck, store := checkBackend()
	checks = append(checks, backendCheck)

	creds, credErr := store.Load()
	envToken := os.Getenv(cliauth.EnvToken)
	present := checkCredentialsPresent(creds, credErr, envToken)
	checks = append(checks, present)

	network, serverDate, measuredAt := checkNetwork(ctx)
	checks = append(checks, network)
	if network.OK {
		checks = append(checks, checkClockSkew(serverDate, measuredAt))
	}

	if present.OK && network.OK {
		// AccessToken refreshes a due OAuth token first, so this exercises the
		// same path every data command takes.
		tok, err := cliauth.AccessToken(ctx)
		if err != nil {
			checks = append(checks, tokenResolveFailure(err))
		} else {
			checks = append(checks, checkTokenValid(ctx, tok.AccessToken))
			if envToken == "" {
				if fresh, err := store.Load(); err == nil && !fresh.Expiry.IsZero() {
					checks = append(checks, checkTokenExpiry(fresh))
				}
			}
		}
	}

	checks = append(checks, checkVersion())

	all := true
	for _, c := range checks {
		if !c.OK {
			all = false
		}
	}
	return printResult(map[string]any{"ok": all, "checks": checks})
}

func checkConfigDir() doctorCheck {
	dir := cliauth.ConfigDir()
	c := doctorCheck{Name: "config_dir"}
	hint := "fix directory permissions or set " + cliauth.EnvConfigDir + " to a writable directory"
	if err := os.MkdirAll(dir, 0o700); err != nil {
		c.Detail = fmt.Sprintf("cannot create %s: %v", dir, err)
		c.Hint = hint
		return c
	}
	probe := filepath.Join(dir, ".doctor-probe")
	if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
		c.Detail = fmt.Sprintf("%s is not writable: %v", dir, err)
		c.Hint = hint
		return c
	}
	_ = os.Remove(probe)
	c.OK = true
	c.Detail = dir + " is writable"
	return c
}

func checkBackend() (doctorCheck, cliauth.Store) {
	store := cliauth.Open(cliauth.ConfigDir())
	c := doctorCheck{Name: "credential_backend", OK: true, Detail: "using OS keyring"}
	if store.Backend() == "encrypted-file" {
		if os.Getenv(cliauth.EnvKeyringBackend) == "file" {
			c.Detail = "using encrypted-file backend (forced by " + cliauth.EnvKeyringBackend + "=file)"
		} else {
			c.Detail = "using encrypted-file fallback (no OS keyring available)"
		}
		c.Hint = "an OS keyring (Keychain/Credential Manager/libsecret) is stronger; " +
			"the file fallback is obfuscation-at-rest only"
	}
	return c, store
}

func checkCredentialsPresent(creds cliauth.Credentials, credErr error, envToken string) doctorCheck {
	c := doctorCheck{Name: "credentials_present"}
	switch {
	case envToken != "":
		c.OK = true
		c.Detail = cliauth.EnvToken + " is set (overrides any stored credentials; it is never refreshed)"
	case credErr == nil && creds.AccessToken != "":
		c.OK = true
		c.Detail = fmt.Sprintf("stored credentials found (method %q)", creds.Method)
		if creds.UserID != "" {
			c.Detail += ", Withings userid " + creds.UserID
		}
		if creds.Demo {
			c.Detail += ", demo user"
		}
	case credErr != nil && !errors.Is(credErr, cliauth.ErrNotFound):
		c.Detail = "stored credentials could not be read: " + credErr.Error()
		c.Hint = "run 'withings auth logout --no-revoke' to clear the unreadable store, then 'withings auth login'"
	default:
		c.Detail = "no stored credentials and no " + cliauth.EnvToken + " set"
		c.Hint = "run 'withings auth login'"
	}
	return c
}

// checkNetwork proves the Withings API host is reachable. Any HTTP response
// counts: the point is DNS, TLS and routing, not the status. It also returns
// the server's Date header and when it was observed, for the clock check.
func checkNetwork(ctx context.Context) (doctorCheck, time.Time, time.Time) {
	c := doctorCheck{Name: "network"}
	// The same base every other command talks to, so an override (a test
	// server, a US-cloud host) is what gets diagnosed.
	base := cliauth.APIBase()
	host := base
	if u, perr := url.Parse(base); perr == nil && u.Host != "" {
		host = u.Host
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/", nil)
	if err != nil {
		c.Detail = err.Error()
		return c, time.Time{}, time.Time{}
	}
	req.Header.Set("User-Agent", "withings-cli/"+version)
	client := &http.Client{Timeout: time.Duration(globals.timeout) * time.Second, CheckRedirect: cliauth.NoRedirect}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		c.Detail = "cannot reach " + host + ": " + err.Error()
		c.Hint = "check your internet connection, DNS, or proxy settings, then run 'withings doctor' again"
		return c, time.Time{}, time.Time{}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	elapsed := time.Since(start)
	c.OK = true
	c.Detail = fmt.Sprintf("reached %s (HTTP %d in %s)", host, resp.StatusCode, elapsed.Round(time.Millisecond))
	serverDate, _ := http.ParseTime(resp.Header.Get("Date"))
	// The Date header was stamped roughly mid-request.
	return c, serverDate, start.Add(elapsed / 2)
}

func checkClockSkew(serverDate, measuredAt time.Time) doctorCheck {
	c := doctorCheck{Name: "clock_skew"}
	if serverDate.IsZero() {
		c.OK = true
		c.Detail = "Withings sent no Date header; clock skew not measured"
		return c
	}
	skew := measuredAt.Sub(serverDate)
	abs := skew.Abs().Round(time.Second)
	if abs <= maxClockSkew {
		c.OK = true
		c.Detail = fmt.Sprintf("local clock is within %s of Withings' (tolerance %s)", abs, maxClockSkew)
		return c
	}
	direction := "ahead of"
	if skew < 0 {
		direction = "behind"
	}
	c.Detail = fmt.Sprintf("local clock is %s %s Withings' server time", abs, direction)
	c.Hint = "enable automatic time sync (NTP) on this machine, then run 'withings doctor' again; " +
		"a skewed clock makes token expiry tracking and signed requests fail"
	return c
}

// tokenResolveFailure reports why no usable token could be produced (most
// often a refresh that Withings rejected), reusing the envelope's own hint.
func tokenResolveFailure(err error) doctorCheck {
	env := envelope.From(err)
	return doctorCheck{
		Name:   "token_valid",
		Detail: fmt.Sprintf("could not obtain a usable access token (%s): %s", env.Reason, env.Message),
		Hint:   env.Hint,
	}
}

// checkTokenValid asks Withings whether it accepts the token, using the
// cheapest authenticated call (User v2 - Getdevice, scope user.info). Withings
// answers HTTP 200 with a status field in the body, so the body decides.
func checkTokenValid(ctx context.Context, token string) doctorCheck {
	c := doctorCheck{Name: "token_valid"}
	status, err := withingsStatus(ctx, cliauth.APIBase()+"/v2/user", url.Values{"action": {"getdevice"}}, token)
	if err != nil {
		c.Detail = "could not reach Withings to validate the token: " + err.Error()
		c.Hint = "check network connectivity, then run 'withings doctor' again"
		return c
	}
	fromEnv := os.Getenv(cliauth.EnvToken) != ""
	switch {
	case status == 0:
		c.OK = true
		c.Detail = "token accepted by Withings"
	case status == 401 || status == 200 || (status >= 100 && status <= 102):
		c.Detail = fmt.Sprintf("Withings rejected the token (status %d: authentication failed)", status)
		if fromEnv {
			c.Hint = cliauth.EnvToken + " holds an invalid or expired token; unset it and run 'withings auth login'"
		} else {
			c.Hint = "run 'withings auth login' to re-authorize"
		}
	case status == 601:
		c.Detail = "Withings rate-limited the validation request (status 601)"
		c.Hint = "wait a minute, then run 'withings doctor' again"
	default:
		c.Detail = fmt.Sprintf("Withings answered status %d to a user.info request; the token may lack the user.info scope", status)
		c.Hint = "check granted scopes with 'withings auth status'; to change them run 'withings auth login --scopes " +
			strings.Join(cliauth.ScopesWith([]string{"user.info"}, false), ",") + "' (--scopes replaces the grant)"
	}
	return c
}

func checkTokenExpiry(creds cliauth.Credentials) doctorCheck {
	c := doctorCheck{Name: "token_expiry"}
	canRefresh := creds.RefreshToken != ""
	expiresAt := creds.Expiry.UTC().Format(time.RFC3339)
	if time.Now().Before(creds.Expiry) {
		c.OK = true
		c.Detail = fmt.Sprintf("access token valid until %s (in %s)", expiresAt, time.Until(creds.Expiry).Round(time.Second))
		if canRefresh {
			c.Detail += "; auto-refresh available"
		} else {
			c.Hint = "no refresh token stored; run 'withings auth login' when it expires"
		}
		return c
	}
	if canRefresh {
		c.OK = true
		c.Detail = fmt.Sprintf("access token expired at %s; it will auto-refresh on the next call", expiresAt)
		return c
	}
	c.Detail = fmt.Sprintf("access token expired at %s and no refresh token is stored", expiresAt)
	c.Hint = "run 'withings auth login' to re-authorize"
	return c
}

func checkVersion() doctorCheck {
	return doctorCheck{
		Name:   "version",
		OK:     true,
		Detail: fmt.Sprintf("withings %s (commit %s, built %s)", version, commit, date),
	}
}

// withingsStatus POSTs an authenticated form to a Withings service and
// returns the "status" from its response wrapper. It exists so doctor can
// classify raw statuses that the typed client folds into envelopes.
func withingsStatus(ctx context.Context, endpoint string, form url.Values, token string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "withings-cli/"+version)
	client := &http.Client{Timeout: time.Duration(globals.timeout) * time.Second, CheckRedirect: cliauth.NoRedirect}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return 0, err
	}
	var wrapper struct {
		Status *int `json:"status"`
	}
	if json.Unmarshal(body, &wrapper) != nil || wrapper.Status == nil {
		return 0, fmt.Errorf("unexpected response (HTTP %d, no status field)", resp.StatusCode)
	}
	return *wrapper.Status, nil
}

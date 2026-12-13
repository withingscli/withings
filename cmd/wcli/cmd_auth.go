package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/withingscli/withings/internal/authflow"
	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
	"github.com/withingscli/withings/internal/output"
)

const withingsDevPortal = "https://developer.withings.com"

func newAuthCmd() *cobra.Command {
	auth := &cobra.Command{
		Use:   "auth",
		Short: "Manage Withings credentials (login, begin/complete, status, refresh, logout)",
		Long: "auth stores Withings credentials out-of-band from agent context, in the OS\n" +
			"keyring where available or an encrypted file otherwise. `login` runs the\n" +
			"OAuth2 authorization-code flow against your own Withings developer app;\n" +
			"access tokens (3 hours) are then refreshed automatically. `begin` and\n" +
			"`complete` are the paste-back flow for hosts with no usable browser or\n" +
			"loopback (SSH sessions, containers, a NAS).",
		Annotations: map[string]string{annStdout: "json", annExitCodes: "0,3"},
		RunE: func(cmd *cobra.Command, args []string) error {
			return envelope.New(envelope.KindUsage, "missing_subcommand",
				"auth requires a subcommand",
				"run 'wcli auth login', 'wcli auth begin', 'wcli auth status', 'wcli auth refresh', or 'wcli auth logout'")
		},
	}
	auth.AddCommand(newAuthLoginCmd(), newAuthBeginCmd(), newAuthCompleteCmd(), newAuthStatusCmd(), newAuthRefreshCmd(), newAuthLogoutCmd())
	return auth
}

func newAuthBeginCmd() *cobra.Command {
	var scopes string
	var demo bool
	cmd := &cobra.Command{
		Use:   "begin",
		Short: "Start a paste-back OAuth2 login for hosts without a usable browser",
		Long: "begin starts Withings' authorization-code flow without a local browser or\n" +
			"loopback listener (SSH sessions, containers, a NAS). It prints authorize_url\n" +
			"to open on any device; after approving, the browser lands on redirect_uri,\n" +
			"which fails to load (expected). Pass that full address to `wcli auth\n" +
			"complete` within 30 seconds: Withings codes expire 30 seconds after the\n" +
			"redirect. The link itself stays usable for an hour. The app's client ID and\n" +
			"secret come from " + cliauth.EnvClientID + "/" + cliauth.EnvClientSecret + ", or from an earlier\n" +
			"login's stored credentials. The redirect URI is " + cliauth.EnvRedirectURI + ",\n" +
			"default " + cliauth.DefaultRedirectURI + ", and must be the app's Callback URL.",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{annStdout: "json", annExitCodes: "0,3,4", annTool: "withings_auth_begin"},
		RunE: func(cmd *cobra.Command, args []string) error {
			res, err := authflow.Begin(cmd.Context(), authflow.CLI, authflow.ParseScopes(scopes), demo)
			if err != nil {
				return err
			}
			output.Progressf(os.Stderr, "Open this URL on any device and approve access:")
			output.Progressf(os.Stderr, "  %s", res.AuthorizeURL)
			output.Progressf(os.Stderr, "Then, within 30 seconds, run: wcli auth complete '<the address your browser lands on>'")
			return printResult(res)
		},
	}
	cmd.Flags().StringVar(&scopes, "scopes", "", "scopes, comma or space separated (default "+strings.Join(cliauth.DefaultScopes, ",")+")")
	cmd.Flags().BoolVar(&demo, "demo", false, "authorize as the Withings demo user (mode=demo) instead of a real account")
	return cmd
}

func newAuthCompleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "complete <redirect-url>",
		Short: "Finish a paste-back login from the address the browser landed on",
		Long: "complete finishes the login started by `wcli auth begin`. Pass the full\n" +
			"address the browser landed on after approving (e.g.\n" +
			cliauth.DefaultRedirectURI + "?code=...&state=...), or - to read it from stdin,\n" +
			"within 30 seconds of approving. It checks the state, exchanges the one-time\n" +
			"code, and stores the credentials like `wcli auth login`.",
		Args:        cobra.ExactArgs(1),
		Annotations: map[string]string{annStdout: "json", annExitCodes: "0,2,3,4,5,6,7", annTool: "withings_auth_complete"},
		RunE: func(cmd *cobra.Command, args []string) error {
			pasted := args[0]
			if pasted == "-" {
				line, err := readLine(os.Stdin)
				if err != nil {
					return envelope.New(envelope.KindUsage, "read_redirect_url", err.Error(),
						"pass the address as an argument instead: wcli auth complete '<address>'")
				}
				pasted = line
			}
			res, err := authflow.Complete(cmd.Context(), authflow.CLI, pasted)
			if err != nil {
				return err
			}
			output.Progressf(os.Stderr, "Authorized. Credentials saved (%s).", res["backend"])
			return printResult(res)
		},
	}
}

type authLoginOpts struct {
	clientID     string
	clientSecret string
	scopes       string
	redirectURI  string
	code         string
	demo         bool
	printURL     bool
	tokenStdin   bool
	noBrowser    bool
	loginTimeout int
}

func newAuthLoginCmd() *cobra.Command {
	var opts authLoginOpts
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Authorize wcli via OAuth2 (browser, pasted redirect, or --code)",
		Long: "login runs Withings' OAuth2 authorization-code flow with the client ID and\n" +
			"secret of an app you register at " + withingsDevPortal + ".\n\n" +
			"Default (loopback): register " + cliauth.DefaultRedirectURI + " as the app's\n" +
			"Callback URL. login opens the consent screen and captures the redirect on a\n" +
			"local listener. A localhost callback puts the Withings app in restricted\n" +
			"(development) mode, limited to 10 users — fine for personal use.\n\n" +
			"Headless: the code in the redirect is valid for only 30 seconds, so either\n" +
			"  - run login in a terminal and paste the redirected URL when prompted, or\n" +
			"  - run 'wcli auth login --print-url', open the URL, then immediately run\n" +
			"    'wcli auth login --code <redirected-url-or-code>'.\n" +
			"A public https --redirect-uri (Withings' production requirement) always uses\n" +
			"the paste/--code path, since this process cannot receive that redirect.\n\n" +
			"The client secret is read from WITHINGS_CLIENT_SECRET or a hidden prompt;\n" +
			"--client-secret works but exposes it in the process list. --token-stdin\n" +
			"stores a raw access token instead (no refresh; it dies in about 3 hours).",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{annStdout: "json", annExitCodes: "0,2,3,4,5,6,7"},
		RunE:        func(cmd *cobra.Command, args []string) error { return runAuthLogin(cmd, &opts) },
	}
	f := cmd.Flags()
	f.StringVar(&opts.clientID, "client-id", "", "OAuth client ID of your Withings app (env WITHINGS_CLIENT_ID)")
	f.StringVar(&opts.clientSecret, "client-secret", "", "OAuth client secret (prefer env WITHINGS_CLIENT_SECRET, which keeps it out of argv; prompted securely if omitted on a TTY)")
	f.StringVar(&opts.scopes, "scopes", "", "scopes, comma or space separated (default "+strings.Join(cliauth.DefaultScopes, ",")+"; add user.sleepevents for sleep-event notifications)")
	f.StringVar(&opts.redirectURI, "redirect-uri", "", "redirect URI, exactly as registered as the app's Callback URL (default "+cliauth.DefaultRedirectURI+")")
	f.BoolVar(&opts.demo, "demo", false, "authorize as the Withings demo user (mode=demo) instead of a real account")
	f.BoolVar(&opts.noBrowser, "no-browser", false, "do not launch a browser; print the URL to open manually")
	f.BoolVar(&opts.printURL, "print-url", false, "print the authorize URL as JSON and exit; finish with --code")
	f.StringVar(&opts.code, "code", "", "finish a login: the redirected URL (preferred, state is verified) or the bare authorization code")
	f.BoolVar(&opts.tokenStdin, "token-stdin", false, "read a raw access token from stdin instead of running OAuth")
	f.IntVar(&opts.loginTimeout, "login-timeout", 300,
		"seconds to wait for the authorization redirect before failing with a typed error")
	return cmd
}

func runAuthLogin(cmd *cobra.Command, opts *authLoginOpts) error {
	dir := cliauth.ConfigDir()
	store := cliauth.Open(dir)

	if opts.tokenStdin {
		if opts.code != "" || opts.printURL || opts.demo {
			return envelope.New(envelope.KindUsage, "conflicting_flags",
				"--token-stdin cannot be combined with --code, --print-url or --demo",
				"pipe a token: printf %s \"$TOKEN\" | wcli auth login --token-stdin")
		}
		return runTokenStdinLogin(store)
	}
	if opts.code != "" && opts.printURL {
		return envelope.New(envelope.KindUsage, "conflicting_flags",
			"--print-url starts a login and --code finishes one; pass only one",
			"run 'wcli auth login --print-url' first, then 'wcli auth login --code <redirected-url>'")
	}

	pending, havePending := cliauth.Pending{}, false
	if opts.code != "" {
		pending, havePending = cliauth.LoadPending(dir)
	}
	redirectURI := opts.redirectURI
	if redirectURI == "" && havePending {
		redirectURI = pending.RedirectURI
	}
	if redirectURI == "" {
		redirectURI = cliauth.DefaultRedirectURI
	}
	scopes := authflow.ParseScopes(opts.scopes)
	if len(scopes) == 0 && havePending {
		scopes = pending.Scopes
	}
	if len(scopes) == 0 {
		scopes = cliauth.DefaultScopes
	}

	if opts.clientID == "" {
		opts.clientID = os.Getenv(cliauth.EnvClientID)
	}
	if opts.clientSecret == "" {
		opts.clientSecret = os.Getenv(cliauth.EnvClientSecret)
	}
	if opts.clientID == "" && havePending {
		opts.clientID = pending.ClientID
	}
	if prev, err := store.Load(); err == nil && prev.ClientID != "" {
		if opts.clientID == "" {
			opts.clientID = prev.ClientID
		}
		if opts.clientSecret == "" && opts.clientID == prev.ClientID {
			opts.clientSecret = prev.ClientSecret
		}
	}

	isTTY := term.IsTerminal(int(os.Stdin.Fd()))
	if opts.clientID == "" || (opts.clientSecret == "" && !opts.printURL) {
		output.Progressf(os.Stderr, "Withings OAuth2 login")
		output.Progressf(os.Stderr, "  1. Create an app (Public API integration) at %s", withingsDevPortal)
		output.Progressf(os.Stderr, "  2. Set its Callback URL to exactly: %s", redirectURI)
		output.Progressf(os.Stderr, "  3. Give this command its client ID and client secret.")
	}
	if opts.clientID == "" {
		if !isTTY {
			return envelope.New(envelope.KindUsage, "missing_client_id",
				"no client ID given and stdin is not a terminal to prompt on",
				"set WITHINGS_CLIENT_ID and WITHINGS_CLIENT_SECRET (from your app at "+withingsDevPortal+"), then run 'wcli auth login' again")
		}
		fmt.Fprint(os.Stderr, "Withings client ID: ")
		line, err := readLine(os.Stdin)
		if err != nil {
			return envelope.New(envelope.KindUsage, "read_client_id", err.Error(), "set WITHINGS_CLIENT_ID and run 'wcli auth login' again")
		}
		opts.clientID = strings.TrimSpace(line)
		if opts.clientID == "" {
			return envelope.New(envelope.KindUsage, "empty_client_id", "no client ID entered", "set WITHINGS_CLIENT_ID and run 'wcli auth login' again")
		}
	}

	if opts.printURL {
		return runPrintURL(dir, opts, redirectURI, scopes)
	}

	if opts.clientSecret == "" {
		if !isTTY {
			return envelope.New(envelope.KindUsage, "missing_client_secret",
				"no client secret given and stdin is not a terminal to prompt on",
				"set WITHINGS_CLIENT_SECRET (from your app at "+withingsDevPortal+"), then run 'wcli auth login' again")
		}
		fmt.Fprint(os.Stderr, "Withings client secret (hidden): ")
		secret, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return envelope.New(envelope.KindUsage, "read_client_secret", err.Error(), "set WITHINGS_CLIENT_SECRET and run 'wcli auth login' again")
		}
		opts.clientSecret = strings.TrimSpace(string(secret))
		if opts.clientSecret == "" {
			return envelope.New(envelope.KindUsage, "empty_client_secret", "no client secret entered", "set WITHINGS_CLIENT_SECRET and run 'wcli auth login' again")
		}
	}

	ctx := cmd.Context()
	var creds cliauth.Credentials
	var err error
	if opts.code != "" {
		wantState := ""
		demo := opts.demo
		if havePending {
			wantState, demo = pending.State, pending.Demo || opts.demo
		} else {
			output.Progressf(os.Stderr, "note: no pending 'auth login --print-url' found, so the redirect's state cannot be verified")
		}
		var code string
		if code, err = cliauth.ParseRedirect(opts.code, wantState); err == nil {
			creds, err = cliauth.ExchangeCode(ctx, opts.clientID, opts.clientSecret, code, redirectURI)
			creds.Demo = demo
		}
	} else {
		lo := cliauth.LoginOptions{
			ClientID:     opts.clientID,
			ClientSecret: opts.clientSecret,
			Scopes:       scopes,
			RedirectURI:  redirectURI,
			Demo:         opts.demo,
			Stderr:       os.Stderr,
		}
		_, _, loopback := cliauth.Loopback(redirectURI)
		if !opts.noBrowser {
			lo.OpenBrowser = openInBrowser
		}
		if isTTY || !loopback {
			lo.Paste = os.Stdin
		}
		if opts.loginTimeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, time.Duration(opts.loginTimeout)*time.Second)
			defer cancel()
		}
		creds, err = cliauth.Login(ctx, lo)
		if errors.Is(err, context.DeadlineExceeded) {
			return envelope.New(envelope.KindAuth, "authorization_timeout",
				fmt.Sprintf("no authorization redirect arrived within %d seconds", opts.loginTimeout),
				"the user has to approve access in a browser; run 'wcli auth login' again "+
					"(raise --login-timeout for more time, or use --print-url then --code when headless)")
		}
	}
	if err != nil {
		return cliauth.Envelope(err)
	}
	if len(creds.Scopes) == 0 {
		creds.Scopes = scopes
	}
	if err := store.Save(creds); err != nil {
		return envelope.New(envelope.KindConfig, "credential_save", err.Error(),
			"run 'wcli doctor' to fix the credential store, then 'wcli auth login' again")
	}
	cliauth.ClearPending(dir)
	output.Progressf(os.Stderr, "Authorized. Credentials saved to the %s.", cliauth.BackendLabel(store))
	return printResult(authflow.LoginResult(creds, store.Backend()))
}

func runPrintURL(dir string, opts *authLoginOpts, redirectURI string, scopes []string) error {
	state, err := cliauth.NewState()
	if err != nil {
		return envelope.New(envelope.KindInternal, "state_generation", err.Error(), "run 'wcli auth login --print-url' again")
	}
	p := cliauth.Pending{
		State: state, ClientID: opts.clientID, RedirectURI: redirectURI,
		Scopes: scopes, Demo: opts.demo, CreatedAt: time.Now(),
	}
	if err := cliauth.SavePending(dir, p); err != nil {
		return envelope.New(envelope.KindConfig, "pending_save", err.Error(),
			"run 'wcli doctor' to check the config directory")
	}
	return printResult(map[string]any{
		"authorize_url":      cliauth.AuthorizeURL(opts.clientID, redirectURI, state, scopes, opts.demo),
		"redirect_uri":       redirectURI,
		"scopes":             scopes,
		"demo":               opts.demo,
		"code_valid_seconds": 30,
		"next": "have the user open authorize_url and approve; their browser is redirected to redirect_uri?code=...&state=... " +
			"(the page may fail to load — only the URL matters). Within 30 seconds run: " +
			"wcli auth login --code '<that full redirected URL>' (client secret via WITHINGS_CLIENT_SECRET)",
	})
}

func runTokenStdinLogin(store cliauth.Store) error {
	const hint = "pipe a token: printf %s \"$TOKEN\" | wcli auth login --token-stdin"
	line, err := readLine(os.Stdin)
	if err != nil {
		return envelope.New(envelope.KindUsage, "read_token", err.Error(), hint)
	}
	token := strings.TrimSpace(line)
	if token == "" {
		return envelope.New(envelope.KindUsage, "empty_token", "no token read from stdin", hint)
	}
	creds := cliauth.Credentials{
		Method:      cliauth.MethodToken,
		AccessToken: token,
		SavedAt:     time.Now(),
	}
	if err := store.Save(creds); err != nil {
		return envelope.New(envelope.KindConfig, "credential_save", err.Error(), "run 'wcli doctor'")
	}
	output.Progressf(os.Stderr, "Stored access token in the %s. It cannot be refreshed; Withings expires it after about 3 hours.", cliauth.BackendLabel(store))
	return printResult(authflow.LoginResult(creds, store.Backend()))
}

func newAuthStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Report whether credentials are stored and how (no secrets, no network)",
		Long: "status prints {authenticated, method, userid, scopes, expires_at, expired,\n" +
			"refreshable, demo, backend, env_override}. It never prints a token and never\n" +
			"calls Withings; use 'wcli doctor' to verify the token is accepted.",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{annStdout: "json", annExitCodes: "0", annTool: "withings_auth_status"},
		RunE:        func(cmd *cobra.Command, args []string) error { return printResult(cliauth.CurrentStatus()) },
	}
}

func newAuthRefreshCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "refresh",
		Short: "Refresh the stored OAuth access token now",
		Long: "refresh exchanges the stored refresh token for a new access token and\n" +
			"persists the rotated refresh token. Data commands do this automatically\n" +
			"shortly before expiry; run it by hand only to test the grant.",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{annStdout: "json", annExitCodes: "0,2,4,5,6,7"},
		RunE: func(cmd *cobra.Command, args []string) error {
			store := cliauth.Open(cliauth.ConfigDir())
			creds, err := cliauth.ForceRefresh(cmd.Context(), store)
			if err != nil {
				return err
			}
			res := authflow.LoginResult(creds, store.Backend())
			res["refreshed"] = true
			if os.Getenv(cliauth.EnvToken) != "" {
				output.Progressf(os.Stderr, "note: %s is set and overrides the stored credentials that were just refreshed", cliauth.EnvToken)
			}
			return printResult(res)
		},
	}
}

func newAuthLogoutCmd() *cobra.Command {
	var noRevoke bool
	cmd := &cobra.Command{
		Use:   "logout",
		Short: "Revoke this app's access at Withings and remove stored credentials",
		Long: "logout revokes the OAuth grant at Withings (invalidating its access and\n" +
			"refresh tokens everywhere, and unsubscribing its notifications), then\n" +
			"deletes the stored credentials. Local credentials are deleted even when the\n" +
			"revoke fails; the result reports {removed, revoked} and why.",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{annStdout: "json", annExitCodes: "0,4"},
		RunE:        func(cmd *cobra.Command, args []string) error { return runAuthLogout(cmd, noRevoke) },
	}
	cmd.Flags().BoolVar(&noRevoke, "no-revoke", false, "only delete the local credentials; leave the grant valid at Withings")
	return cmd
}

func runAuthLogout(cmd *cobra.Command, noRevoke bool) error {
	dir := cliauth.ConfigDir()
	store := cliauth.Open(dir)
	creds, loadErr := store.Load()

	out := map[string]any{"removed": false, "revoked": false, "backend": store.Backend()}
	switch {
	case loadErr != nil || noRevoke:
	default:
		if err := cliauth.Revoke(cmd.Context(), creds); err != nil {
			env := cliauth.Envelope(err)
			out["revoke_error"] = env.Message
			if errors.Is(err, cliauth.ErrNotRevocable) {
				out["revoke_hint"] = "a raw token cannot be revoked by the CLI; it expires by itself within 3 hours"
			} else {
				out["revoke_hint"] = "the grant may still be valid at Withings; to revoke it later run 'wcli auth login' and then 'wcli auth logout' again"
			}
			output.Progressf(os.Stderr, "warning: could not revoke access at Withings: %s", env.Message)
		} else {
			out["revoked"] = true
		}
	}

	err := store.Delete()
	if err != nil && !errors.Is(err, cliauth.ErrNotFound) {
		return envelope.New(envelope.KindConfig, "credential_delete", err.Error(), "run 'wcli doctor'")
	}
	cliauth.ClearPending(dir)
	cliauth.RemoveRefreshLock(dir)
	out["removed"] = err == nil
	if os.Getenv(cliauth.EnvToken) != "" {
		output.Progressf(os.Stderr, "note: %s is still set in the environment and will keep being used", cliauth.EnvToken)
	}
	return printResult(out)
}

func readLine(r io.Reader) (string, error) {
	var b strings.Builder
	buf := make([]byte, 1)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if buf[0] == '\n' {
				return b.String(), nil
			}
			b.WriteByte(buf[0])
		}
		if err == io.EOF {
			return b.String(), nil
		}
		if err != nil {
			return b.String(), err
		}
	}
}

func openInBrowser(url string) error {
	name, args := browserCommand(runtime.GOOS, url)
	return exec.Command(name, args...).Start()
}

func browserCommand(goos, url string) (name string, args []string) {
	switch goos {
	case "darwin":
		return "open", []string{url}
	case "windows":
		return "rundll32", []string{"url.dll,FileProtocolHandler", url}
	default:
		return "xdg-open", []string{url}
	}
}

package main

import (
	"maps"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
	"github.com/withingscli/withings/internal/oauthtest"
)

func headlessCLI(t *testing.T, clientID, clientSecret string) *oauthtest.Server {
	t.Helper()
	isolate(t)
	fake := oauthtest.Start(t)
	t.Setenv(cliauth.EnvRedirectURI, "")
	t.Setenv(cliauth.EnvAuthorizeURL, "")
	t.Setenv(cliauth.EnvClientID, clientID)
	t.Setenv(cliauth.EnvClientSecret, clientSecret)
	return fake
}

func beginCLI(t *testing.T, args ...string) (map[string]any, url.Values) {
	t.Helper()
	out, env, _ := run(t, append([]string{"auth", "begin"}, args...)...)
	if env != nil {
		t.Fatalf("auth begin: %v", env)
	}
	res := oneJSONLine(t, "auth begin", out)
	u, err := url.Parse(res["authorize_url"].(string))
	if err != nil {
		t.Fatal(err)
	}
	return res, u.Query()
}

func TestAuthBeginAndCompleteLogInFromAPastedAddress(t *testing.T) {
	for _, viaStdin := range []bool{false, true} {
		name := "address as argument"
		if viaStdin {
			name = "address on stdin"
		}
		t.Run(name, func(t *testing.T) {
			fake := headlessCLI(t, "client-abc", "secret-xyz")
			begun, q := beginCLI(t, "--scopes", "user.info,user.metrics", "--demo")
			if got := slices.Sorted(maps.Keys(begun)); !slices.Equal(got, []string{"authorize_url", "expires_at", "instructions", "redirect_uri"}) {
				t.Errorf("begin keys = %v", got)
			}
			instructions := begun["instructions"].(string)
			if !strings.Contains(instructions, "wcli auth complete") || !strings.Contains(instructions, "within 30 seconds") {
				t.Errorf("instructions = %q", instructions)
			}
			if q.Get("scope") != "user.info,user.metrics" || q.Get("mode") != "demo" || q.Get("client_id") != "client-abc" {
				t.Errorf("authorize_url query = %v", q)
			}

			landed := begun["redirect_uri"].(string) + "?" + url.Values{"code": {"the-code"}, "state": {q.Get("state")}}.Encode()
			args := []string{"auth", "complete", landed}
			if viaStdin {
				args = []string{"auth", "complete", "-"}
				pipeToStdin(t, landed+"\n")
			}
			out, env, _ := run(t, args...)
			if env != nil {
				t.Fatalf("auth complete: %v", env)
			}
			res := oneJSONLine(t, "auth complete", out)
			if res["stored"] != true || res["method"] != "oauth" || res["demo"] != true || res["userid"] != "363" || res["refreshable"] != true {
				t.Errorf("complete = %v", res)
			}
			if c := storedCredentials(t); c.ClientID != "client-abc" || c.ClientSecret != "secret-xyz" || !c.Demo {
				t.Errorf("stored app credentials or demo flag missing: client %q demo %t", c.ClientID, c.Demo)
			}
			if _, ok := cliauth.LoadPending(cliauth.ConfigDir()); ok {
				t.Error("the pending login survived")
			}
			for _, secret := range append(fake.Issued(), "secret-xyz") {
				if strings.Contains(out, secret) || strings.Contains(instructions, secret) {
					t.Errorf("stdout leaks %q", secret)
				}
			}
		})
	}
}

func TestAuthBeginWithoutAppCredentialsIsAConfigError(t *testing.T) {
	headlessCLI(t, "", "")
	_, env, onStdout := run(t, "auth", "begin")
	if env == nil || env.Kind != envelope.KindConfig || env.Reason != "missing_app_credentials" || !onStdout ||
		!strings.Contains(env.Hint, "in the environment of the wcli process") {
		t.Fatalf("env = %+v", env)
	}
}

func TestAuthCompleteWithARefusedCodeSaysToRunBeginAgain(t *testing.T) {
	fake := headlessCLI(t, "client-abc", "secret-xyz")
	_, q := beginCLI(t)
	fake.RefuseTokens(503, "Invalid Params: invalid code")
	_, env, _ := run(t, "auth", "complete", cliauth.DefaultRedirectURI+"?code=stale&state="+url.QueryEscape(q.Get("state")))
	if env == nil || env.Kind != envelope.KindAuth || env.Reason != "code_exchange_failed" ||
		!strings.Contains(env.Hint, "wcli auth begin") || !strings.Contains(env.Hint, "30 seconds") {
		t.Fatalf("env = %+v", env)
	}
}

func TestAuthCompleteNeedsExactlyOneAddress(t *testing.T) {
	headlessCLI(t, "client-abc", "secret-xyz")
	for _, args := range [][]string{{"auth", "complete"}, {"auth", "complete", "a", "b"}} {
		if _, env, _ := run(t, args...); env == nil || env.Kind != envelope.KindUsage {
			t.Errorf("%v: env = %+v, want a usage error", args, env)
		}
	}
}

func TestAuthCompleteReportsAnUnreadableStdin(t *testing.T) {
	headlessCLI(t, "client-abc", "secret-xyz")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	w.Close()
	r.Close()
	original := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = original })
	_, env, _ := run(t, "auth", "complete", "-")
	wantUsage(t, env, "read_redirect_url")
}

func TestAuthBeginAndCompleteAreInTheSchemaWithTheirMCPTools(t *testing.T) {
	isolate(t)
	out, env, _ := run(t, "schema")
	if env != nil {
		t.Fatal(env)
	}
	root := decodeSchema(t, out)
	for path, want := range map[string]struct {
		tool     string
		codes    []int
		mutating bool
	}{
		"begin":    {"withings_auth_begin", []int{0, 3, 4}, false},
		"complete": {"withings_auth_complete", []int{0, 2, 3, 4, 5, 6, 7}, true},
	} {
		c := schemaFind(root.Commands, "auth", path)
		if c == nil {
			t.Fatalf("schema has no auth %s", path)
		}
		if c.Stdout != "json" || c.MCPTool != want.tool || !slices.Equal(c.ExitCodes, want.codes) || c.Mutating != want.mutating {
			t.Errorf("auth %s: stdout %q, mcp_tool %q, exit codes %v, mutating %t", path, c.Stdout, c.MCPTool, c.ExitCodes, c.Mutating)
		}
		for _, f := range c.Flags {
			if strings.Contains(f.Name, "secret") || strings.Contains(f.Name, "client") {
				t.Errorf("auth %s takes app credentials as a flag: --%s", path, f.Name)
			}
		}
	}
}

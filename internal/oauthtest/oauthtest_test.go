package oauthtest

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
)

func post(t *testing.T, path string, form url.Values) map[string]any {
	t.Helper()
	resp, err := http.Post(os.Getenv(envAPIBase)+path, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return map[string]any{"http_status": resp.StatusCode}
	}
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestStartPointsTheAPIBaseAtAFakeThatIssuesRotatingTokens(t *testing.T) {
	s := Start(t)
	for i, want := range []string{"access-1", "access-2"} {
		out := post(t, tokenPath, url.Values{"action": {"requesttoken"}, "grant_type": {"authorization_code"}, "code": {"c"}})
		body, _ := out["body"].(map[string]any)
		if out["status"] != float64(0) || body["access_token"] != want || body["userid"] != "363" {
			t.Errorf("grant %d = %v", i+1, out)
		}
	}
	if got := s.Issued(); !slices.Equal(got, []string{"access-1", "refresh-1", "access-2", "refresh-2"}) {
		t.Errorf("Issued = %v", got)
	}
	forms := s.TokenForms()
	if len(forms) != 2 || forms[0].Get("code") != "c" {
		t.Errorf("TokenForms = %v", forms)
	}
}

func TestRefuseTokensAnswersWithWithingsWrappedStatus(t *testing.T) {
	s := Start(t)
	s.RefuseTokens(503, "Invalid Params: invalid code")
	out := post(t, tokenPath, url.Values{"action": {"requesttoken"}})
	if out["status"] != float64(503) || out["error"] != "Invalid Params: invalid code" {
		t.Errorf("refused grant = %v", out)
	}
	if len(s.Issued()) != 0 {
		t.Errorf("tokens issued while refusing: %v", s.Issued())
	}
}

func TestTheFakeRejectsOtherActionsAndPaths(t *testing.T) {
	Start(t)
	if out := post(t, tokenPath, url.Values{"action": {"revoke"}}); out["status"] != float64(503) {
		t.Errorf("unknown action = %v", out)
	}
	if out := post(t, "/v2/signature", url.Values{"action": {"getnonce"}}); out["http_status"] != http.StatusNotFound {
		t.Errorf("unexpected path = %v", out)
	}
}

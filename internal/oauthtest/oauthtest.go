package oauthtest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
)

const (
	envAPIBase = "WITHINGS_API_BASE"
	tokenPath  = "/v2/oauth2"
)

type Server struct {
	mu          sync.Mutex
	status      int
	errorDetail string
	forms       []url.Values
	issued      int
}

func Start(t testing.TB) *Server {
	t.Helper()
	s := &Server{}
	srv := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(srv.Close)
	t.Setenv(envAPIBase, srv.URL)
	return s
}

func (s *Server) RefuseTokens(status int, detail string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status, s.errorDetail = status, detail
}

func (s *Server) TokenForms() []url.Values {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]url.Values(nil), s.forms...)
}

func (s *Server) Issued() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var secrets []string
	for i := 1; i <= s.issued; i++ {
		secrets = append(secrets, fmt.Sprintf("access-%d", i), fmt.Sprintf("refresh-%d", i))
	}
	return secrets
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != tokenPath {
		http.Error(w, "unexpected request "+r.Method+" "+r.URL.Path, http.StatusNotFound)
		return
	}
	body, _ := io.ReadAll(r.Body)
	form, _ := url.ParseQuery(string(body))
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forms = append(s.forms, form)
	w.Header().Set("Content-Type", "application/json")
	if form.Get("action") != "requesttoken" {
		_ = json.NewEncoder(w).Encode(map[string]any{"status": 503, "body": map[string]any{}, "error": "Invalid Params: unknown action"})
		return
	}
	if s.status != 0 {
		_ = json.NewEncoder(w).Encode(map[string]any{"status": s.status, "body": map[string]any{}, "error": s.errorDetail})
		return
	}
	s.issued++
	_ = json.NewEncoder(w).Encode(map[string]any{"status": 0, "body": map[string]any{
		"userid":        "363",
		"access_token":  fmt.Sprintf("access-%d", s.issued),
		"refresh_token": fmt.Sprintf("refresh-%d", s.issued),
		"expires_in":    10800,
		"scope":         "user.info,user.metrics,user.activity",
		"token_type":    "Bearer",
	}})
}

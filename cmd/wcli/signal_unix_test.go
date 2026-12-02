//go:build unix

package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/withingscli/withings/internal/cliauth"
	"github.com/withingscli/withings/internal/envelope"
)

func TestInterruptMidStreamEndsWithTheSummary(t *testing.T) {
	isolate(t)
	srv := slowSecondPage(t)
	t.Setenv(cliauth.EnvAPIBase, srv.URL)
	t.Setenv(cliauth.EnvToken, "tok")

	out := &syncBuffer{}
	stdout = out
	t.Cleanup(func() { stdout = io.Discard })

	done := make(chan int, 1)
	go func() { done <- execute([]string{"measure", "getmeas", "--all"}) }()

	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(out.String(), "\n") {
		if time.Now().After(deadline) {
			t.Fatal("the first record never arrived")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}

	select {
	case code := <-done:
		if code != envelope.ExitNetwork {
			t.Errorf("exit code = %d, want %d (network/canceled)", code, envelope.ExitNetwork)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the command did not stop after SIGINT")
	}
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	last := lines[len(lines)-1]
	if len(lines) != 2 || !strings.Contains(last, `"type":"summary"`) || !strings.Contains(last, `"ok":false`) ||
		!strings.Contains(last, `"reason":"canceled"`) || !strings.Contains(last, `"count":1`) {
		t.Errorf("stdout after SIGINT = %q", out.String())
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *syncBuffer) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(b)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func slowSecondPage(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.PostForm.Get("offset") == "" {
			io.WriteString(w, `{"status":0,"body":{"measuregrps":[{"grpid":1,"date":1,"measures":[{"value":70,"type":1,"unit":0}]}],"more":1,"offset":1}}`)
			return
		}
		select {
		case <-r.Context().Done():
		case <-time.After(20 * time.Second):
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestSIGTERMCancelsAPlainCommandWithTheCanceledEnvelope(t *testing.T) {
	isolate(t)
	arrived := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		arrived <- struct{}{}
		select {
		case <-r.Context().Done():
		case <-time.After(20 * time.Second):
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv(cliauth.EnvAPIBase, srv.URL)
	t.Setenv(cliauth.EnvToken, "tok")

	out := &syncBuffer{}
	stdout = out
	t.Cleanup(func() { stdout = io.Discard })

	done := make(chan int, 1)
	go func() { done <- execute([]string{"notify", "list"}) }()
	select {
	case <-arrived:
	case <-time.After(10 * time.Second):
		t.Fatal("the request never reached the server")
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-done:
		if code != envelope.ExitNetwork {
			t.Errorf("exit code = %d, want %d (network/canceled)", code, envelope.ExitNetwork)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the command did not stop after SIGTERM")
	}
	doc := oneJSONLine(t, "SIGTERM", out.String())
	errObj, _ := doc["error"].(map[string]any)
	if errObj["kind"] != "network" || errObj["reason"] != "canceled" {
		t.Errorf("stdout after SIGTERM = %s", out.String())
	}
}

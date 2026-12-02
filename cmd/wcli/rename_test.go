package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func oldBinaryInvocations(root *cobra.Command) []string {
	forbidden := []string{"./withings", "'withings'", "use withings", "authorize withings", "bug in withings"}
	for _, c := range root.Commands() {
		forbidden = append(forbidden, "withings "+c.Name())
	}
	return forbidden
}

func TestRootCommandIsNamedWcli(t *testing.T) {
	if name := newRootCmd().Name(); name != "wcli" {
		t.Errorf("root command is %q, want wcli", name)
	}
}

func TestNoHelpTextTellsTheUserToTypeTheOldBinaryName(t *testing.T) {
	root := newRootCmd()
	forbidden := oldBinaryInvocations(root)
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		texts := []string{c.Use, c.Short, c.Long, c.Example}
		c.Flags().VisitAll(func(f *pflag.Flag) { texts = append(texts, f.Usage) })
		for _, text := range texts {
			for _, old := range forbidden {
				if strings.Contains(text, old) {
					t.Errorf("%s: help text still says %q: %s", c.CommandPath(), old, text)
				}
			}
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(root)
}

func TestSchemaAndWelcomeNeverNameTheOldBinary(t *testing.T) {
	isolate(t)
	forbidden := oldBinaryInvocations(newRootCmd())
	for _, args := range [][]string{{"schema"}, {"schema", "--summary"}, {}, {"mcp"}, {"auth", "status"}} {
		out, _, _ := run(t, args...)
		for _, old := range forbidden {
			if strings.Contains(out, old) {
				t.Errorf("wcli %s: output still says %q", strings.Join(args, " "), old)
			}
		}
	}
}

func TestBuildAndReleaseConfigShipABinaryNamedWcli(t *testing.T) {
	wants := map[string][]string{
		"Makefile":         {"BINARY    := wcli", "CMD       := ./cmd/wcli"},
		".gitignore":       {"/wcli\n", "/wcli.exe\n"},
		".goreleaser.yaml": {"project_name: wcli", "main: ./cmd/wcli", "binary: wcli", "- name: wcli", "      - wcli\n", "{{ .StagedPath }}/wcli\"", "name: homebrew-withings", "    name: withings\n"},
	}
	for file, lines := range wants {
		body, err := os.ReadFile(filepath.Join("..", "..", file))
		if err != nil {
			t.Fatal(err)
		}
		text := strings.ReplaceAll(string(body), "\r\n", "\n")
		for _, want := range lines {
			if !strings.Contains(text, want) {
				t.Errorf("%s: missing %q", file, want)
			}
		}
	}
}

func captureStderr(t *testing.T, act func()) string {
	t.Helper()
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stderr
	os.Stderr = write
	defer func() { os.Stderr = original }()
	act()
	write.Close()
	text, err := io.ReadAll(read)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func TestWelcomeBannerOnStderrNamesWcli(t *testing.T) {
	isolate(t)
	banner := captureStderr(t, func() { run(t) })
	if !strings.Contains(banner, "Welcome to wcli.") || !strings.Contains(banner, "  wcli auth login") {
		t.Errorf("welcome banner = %q", banner)
	}
}

package repolint

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	usesStep         = regexp.MustCompile(`^\s*(-\s+)?uses:\s`)
	localWorkflow    = regexp.MustCompile(`^\s*(-\s+)?uses:\s+\./`)
	goInstallVersion = regexp.MustCompile(`go install [^\s@]+@(\S+)`)
	commitSHA        = regexp.MustCompile(`^[0-9a-f]{40}$`)
	releaseDownload  = regexp.MustCompile(`goreleaser-action@|MCP_PUBLISHER_VERSION: `)
	sha256Digest     = regexp.MustCompile(`_SHA256: [0-9a-f]{64}$`)
	sha256Check      = regexp.MustCompile(`_SHA256\}  .*\| sha256sum --check`)
)

func buildFiles(t *testing.T) map[string][]string {
	t.Helper()
	root, err := Root(".")
	if err != nil {
		t.Fatal(err)
	}
	names, err := filepath.Glob(filepath.Join(root, ".github", "workflows", "*.y*ml"))
	if err != nil || len(names) == 0 {
		t.Fatalf("no workflow files found: %v", err)
	}
	files := map[string][]string{}
	for _, name := range append(names, filepath.Join(root, "Makefile")) {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		files[filepath.Base(name)] = splitLines(src)
	}
	return files
}

func TestEveryActionIsPinnedToACommitSHA(t *testing.T) {
	for name, content := range buildFiles(t) {
		for i, line := range content {
			if usesStep.MatchString(line) && !localWorkflow.MatchString(line) && !pinnedActionTag.MatchString(line) {
				t.Errorf("%s:%d: not pinned to a commit SHA: %s", name, i+1, strings.TrimSpace(line))
			}
		}
	}
}

func TestEveryGoInstallIsPinnedToACommitSHA(t *testing.T) {
	for name, content := range buildFiles(t) {
		for i, line := range content {
			if m := goInstallVersion.FindStringSubmatch(line); m != nil && !commitSHA.MatchString(m[1]) {
				t.Errorf("%s:%d: %q is not a commit SHA", name, i+1, m[1])
			}
		}
	}
}

func TestEveryDownloadedReleaseToolIsCheckedAgainstAPinnedDigest(t *testing.T) {
	for name, content := range buildFiles(t) {
		var downloads, digests, checks int
		for _, line := range content {
			if releaseDownload.MatchString(line) {
				downloads++
			}
			if sha256Digest.MatchString(line) {
				digests++
			}
			if sha256Check.MatchString(line) {
				checks++
			}
		}
		if digests != downloads || checks != downloads {
			t.Errorf("%s: %d tool downloads, %d pinned SHA-256 digests, %d digest checks", name, downloads, digests, checks)
		}
	}
}

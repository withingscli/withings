package output

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"regexp"
	"strings"
)

func JSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func PrettyJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

type NDJSON struct {
	w       io.Writer
	count   int
	errored bool
}

func NewNDJSON(w io.Writer) *NDJSON { return &NDJSON{w: w} }

func (n *NDJSON) Emit(v any) error {
	if err := JSON(n.w, v); err != nil {
		n.errored = true
		return err
	}
	n.count++
	return nil
}

func (n *NDJSON) Summary(extra map[string]any) error {
	s := map[string]any{"type": "summary", "count": n.count, "ok": !n.errored}
	maps.Copy(s, extra)
	return JSON(n.w, s)
}

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b[@-_]`)

func Sanitize(s string) string {
	s = ansiRe.ReplaceAllString(s, "")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case isControl(r), isZeroWidthOrDirectionMark(r), isBidiEmbeddingOrOverride(r), isBidiIsolate(r), r == byteOrderMark:
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

const byteOrderMark = 0xfeff

func isControl(r rune) bool {
	return r < 0x20 || (r >= 0x7f && r <= 0x9f)
}

func isZeroWidthOrDirectionMark(r rune) bool {
	return r >= 0x200b && r <= 0x200f
}

func isBidiEmbeddingOrOverride(r rune) bool {
	return r >= 0x202a && r <= 0x202e
}

func isBidiIsolate(r rune) bool {
	return r >= 0x2066 && r <= 0x2069
}

type Stderr struct{ W io.Writer }

func (s Stderr) Write(p []byte) (int, error) {
	clean := Sanitize(string(bytes.ToValidUTF8(p, []byte("�"))))
	if _, err := io.WriteString(s.W, clean); err != nil {
		return 0, err
	}
	return len(p), nil
}

func Progressf(w io.Writer, format string, args ...any) {
	fmt.Fprintln(w, Sanitize(fmt.Sprintf(format, args...)))
}

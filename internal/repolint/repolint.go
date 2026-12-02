package repolint

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type Finding struct {
	File string
	Line int
	Text string
}

func (f Finding) String() string {
	return fmt.Sprintf("%s:%d: %s", f.File, f.Line, f.Text)
}

var (
	goDirective          = regexp.MustCompile(`^//(go:(build|embed|generate) |nolint($|[: ])|lint:ignore )`)
	pinnedActionTag      = regexp.MustCompile(`^\s*(-\s+)?uses:\s+[\w./-]+@[0-9a-f]{40}\s+#\s+v[0-9][\w.-]*\s*$`)
	blockScalarIndicator = regexp.MustCompile(`(^|[:-]\s+)[|>][0-9+-]*$`)
	makeTarget           = regexp.MustCompile(`^[A-Za-z0-9_./-]+(\s+[A-Za-z0-9_./-]+)*\s*:([^=]|$)`)
	makeAnnotation       = regexp.MustCompile(`^## \S`)
)

const exampleOutputMarker = "// Output:"

func GoComments(filename string, src []byte) ([]Finding, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	if ast.IsGenerated(file) {
		return nil, nil
	}
	exampleOutput := exampleOutputComments(filename, file)
	var findings []Finding
	for _, group := range file.Comments {
		for _, comment := range group.List {
			if goDirective.MatchString(comment.Text) || exampleOutput[comment] {
				continue
			}
			findings = append(findings, Finding{
				Line: fset.Position(comment.Pos()).Line,
				Text: firstLine(comment.Text),
			})
		}
	}
	return findings, nil
}

func exampleOutputComments(filename string, file *ast.File) map[*ast.Comment]bool {
	parsed := map[*ast.Comment]bool{}
	if !strings.HasSuffix(filename, "_test.go") {
		return parsed
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Example") {
			continue
		}
		for _, group := range file.Comments {
			if group.Pos() < fn.Body.Pos() || group.End() > fn.Body.End() {
				continue
			}
			inOutput := false
			for _, comment := range group.List {
				inOutput = inOutput || strings.HasPrefix(comment.Text, exampleOutputMarker)
				if inOutput {
					parsed[comment] = true
				}
			}
		}
	}
	return parsed
}

func firstLine(text string) string {
	if at := strings.IndexByte(text, '\n'); at >= 0 {
		text = text[:at]
	}
	return strings.TrimSpace(text)
}

type shellQuoting struct {
	quote byte
}

func (q *shellQuoting) commentStart(line string) int {
	escaped := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case escaped:
			escaped = false
		case q.quote == '\'':
			if c == '\'' {
				q.quote = 0
			}
		case c == '\\':
			escaped = true
		case q.quote == '"':
			if c == '"' {
				q.quote = 0
			}
		case c == '\'' || c == '"':
			q.quote = c
		case c == '#' && startsShellWord(line, i):
			return i
		}
	}
	return -1
}

func startsShellWord(line string, at int) bool {
	return at == 0 || strings.IndexByte(" \t;|&(", line[at-1]) >= 0
}

func splitLines(src []byte) []string {
	return strings.Split(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n")
}

func commentFinding(lineIndex int, line string, at int) Finding {
	return Finding{Line: lineIndex + 1, Text: strings.TrimSpace(line[at:])}
}

func ShellComments(src []byte) []Finding {
	var findings []Finding
	var quoting shellQuoting
	for i, line := range splitLines(src) {
		if i == 0 && strings.HasPrefix(line, "#!") {
			continue
		}
		if at := quoting.commentStart(line); at >= 0 {
			findings = append(findings, commentFinding(i, line, at))
		}
	}
	return findings
}

type yamlQuoting struct {
	quote byte
}

func (q *yamlQuoting) commentStart(line string) int {
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case q.quote == '\'':
			if c != '\'' {
				continue
			}
			if i+1 < len(line) && line[i+1] == '\'' {
				i++
				continue
			}
			q.quote = 0
		case q.quote == '"':
			if c == '\\' {
				i++
			} else if c == '"' {
				q.quote = 0
			}
		case (c == '\'' || c == '"') && startsYAMLScalar(line, i):
			q.quote = c
		case c == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t'):
			return i
		}
	}
	return -1
}

func startsYAMLScalar(line string, at int) bool {
	before := strings.TrimRight(line[:at], " \t")
	if before == "" {
		return true
	}
	last := before[len(before)-1]
	if strings.IndexByte("[{,", last) >= 0 {
		return true
	}
	return (last == ':' || last == '-') && len(before) < at
}

func yamlKeyColumn(line string) int {
	column := 0
	for column < len(line) {
		switch {
		case line[column] == ' ':
			column++
		case strings.HasPrefix(line[column:], "- "):
			column += 2
		default:
			return column
		}
	}
	return column
}

func YAMLComments(src []byte) []Finding {
	var findings []Finding
	var document yamlQuoting
	var script shellQuoting
	blockColumn := -1
	for i, line := range splitLines(src) {
		if blockColumn >= 0 {
			if strings.TrimSpace(line) == "" || yamlKeyColumn(line) > blockColumn {
				if at := script.commentStart(line); at >= 0 {
					findings = append(findings, commentFinding(i, line, at))
				}
				continue
			}
			blockColumn = -1
		}
		content := line
		if at := document.commentStart(line); at >= 0 {
			content = line[:at]
			if !pinnedActionTag.MatchString(line) {
				findings = append(findings, commentFinding(i, line, at))
			}
		}
		if document.quote == 0 && blockScalarIndicator.MatchString(strings.TrimRight(content, " \t")) {
			blockColumn = yamlKeyColumn(line)
			script = shellQuoting{}
		}
	}
	return findings
}

func MakefileComments(src []byte) []Finding {
	var findings []Finding
	var recipe shellQuoting
	continued := false
	for i, line := range splitLines(src) {
		if strings.HasPrefix(line, "\t") {
			if !continued {
				recipe = shellQuoting{}
			}
			if at := recipe.commentStart(line); at >= 0 {
				findings = append(findings, commentFinding(i, line, at))
			}
			continued = strings.HasSuffix(line, `\`)
			continue
		}
		continued = false
		at := unescapedHash(line)
		if at < 0 {
			continue
		}
		if makeTarget.MatchString(line) && makeAnnotation.MatchString(line[at:]) {
			continue
		}
		findings = append(findings, commentFinding(i, line, at))
	}
	return findings
}

func unescapedHash(line string) int {
	for i := 0; i < len(line); i++ {
		if line[i] == '#' && (i == 0 || line[i-1] != '\\') {
			return i
		}
	}
	return -1
}

func JSONComments(src []byte) []Finding {
	var findings []Finding
	inString := false
	for i, line := range splitLines(src) {
		for at := 0; at < len(line); at++ {
			c := line[at]
			switch {
			case inString && c == '\\':
				at++
			case c == '"':
				inString = !inString
			case !inString && c == '/' && at+1 < len(line) && (line[at+1] == '/' || line[at+1] == '*'):
				findings = append(findings, commentFinding(i, line, at))
				at = len(line)
			}
		}
	}
	return findings
}

var skippedDirectories = map[string]bool{".git": true, ".claude": true, "dist": true}

var vendoredFiles = map[string]bool{"internal/withingsapi/testdata/withings-openapi.yaml": true}

func withoutError(scan func([]byte) []Finding) func(string, []byte) ([]Finding, error) {
	return func(_ string, src []byte) ([]Finding, error) { return scan(src), nil }
}

func scannerFor(rel string) func(string, []byte) ([]Finding, error) {
	if vendoredFiles[rel] {
		return nil
	}
	base := path.Base(rel)
	switch path.Ext(base) {
	case ".go":
		return GoComments
	case ".sh", ".bash":
		return withoutError(ShellComments)
	case ".yml", ".yaml":
		return withoutError(YAMLComments)
	case ".json", ".jsonc":
		return withoutError(JSONComments)
	case ".mk":
		return withoutError(MakefileComments)
	}
	if base == "Makefile" {
		return withoutError(MakefileComments)
	}
	return nil
}

func Repository(root string) ([]Finding, error) {
	var findings []Finding
	err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if name != root && skippedDirectories[entry.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		relative, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(relative)
		scan := scannerFor(rel)
		if scan == nil || !entry.Type().IsRegular() {
			return nil
		}
		src, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		found, err := scan(rel, src)
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		for _, f := range found {
			f.File = rel
			findings = append(findings, f)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].File != findings[j].File {
			return findings[i].File < findings[j].File
		}
		return findings[i].Line < findings[j].Line
	})
	return findings, nil
}

func Root(dir string) (string, error) {
	current, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(current, "go.mod")); err == nil {
			return current, nil
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", errors.New("no go.mod found above " + dir)
		}
		current = parent
	}
}

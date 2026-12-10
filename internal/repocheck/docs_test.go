package repocheck

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const maxAgentsLines = 100

var (
	mdLink      = regexp.MustCompile(`!?\[[^\]]*\]\(\s*<?([^)\s>]+)>?(?:\s+"[^"]*")?\s*\)`)
	fencedBlock = regexp.MustCompile("(?s)```.*?```")
	inlineCode  = regexp.MustCompile("`[^`\n]*`")
	scheme      = regexp.MustCompile(`^(?i:[a-z][a-z0-9+.-]*:|#|//)`)
)

func TestAgentsIsAMap(t *testing.T) {
	r := loadRepo(t)
	data, err := os.ReadFile(filepath.Join(r.root, "AGENTS.md"))
	if err != nil {
		t.Fatalf("reading AGENTS.md: %v", err)
	}
	n := len(strings.Split(strings.TrimSuffix(string(data), "\n"), "\n"))
	if n > maxAgentsLines {
		report(t, []violation{{"AGENTS.md", maxAgentsLines + 1, fmt.Sprintf("%d lines; the limit is %d", n, maxAgentsLines),
			"AGENTS.md is a map, not the manual: move the detail into ARCHITECTURE.md, a doc under docs/ or a " +
				"package's doc.go, and link to it from the table at the top of AGENTS.md."}})
	}
}

// repoPath matches inline-code text that names a path in this repo, e.g. `internal/store` or `docs/plans/`.
var repoPath = regexp.MustCompile(`^(?:(?:internal|cmd|docs|testdata|\.github|\.githooks)/[^\s<>*]*|[A-Z_]+\.md|Makefile|go\.mod)$`)

// TestDocPaths checks that paths written as code in the two map documents exist, so the maps don't drift
// from the tree. Templates with <placeholders> or * are skipped.
func TestDocPaths(t *testing.T) {
	r := loadRepo(t)
	var vs []violation
	for _, doc := range []string{"AGENTS.md", "ARCHITECTURE.md"} {
		data, err := os.ReadFile(filepath.Join(r.root, doc))
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(data), "\n") {
			for _, m := range inlineCode.FindAllString(line, -1) {
				p := strings.Trim(m, "`")
				if !repoPath.MatchString(p) {
					continue
				}
				if _, err := os.Stat(filepath.Join(r.root, p)); err == nil {
					continue
				}
				vs = append(vs, violation{doc, i + 1, fmt.Sprintf("names %q, which does not exist", p),
					"update the path to where the thing lives now, or remove the mention if it is gone. If it is " +
						"planned but not built yet, describe it in words instead of as a path."})
			}
		}
	}
	report(t, vs)
}

func TestDocLinks(t *testing.T) {
	r := loadRepo(t)
	var files []string
	for _, f := range []string{"AGENTS.md", "ARCHITECTURE.md", "README.md"} {
		if _, err := os.Stat(filepath.Join(r.root, f)); err == nil {
			files = append(files, filepath.Join(r.root, f))
		}
	}
	for _, top := range []string{"docs", "internal", "cmd"} {
		_ = filepath.WalkDir(filepath.Join(r.root, top), func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(path, ".md") {
				files = append(files, path)
			}
			return nil
		})
	}

	var vs []violation
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		// Links inside code are examples, not links: blank code first, keeping line numbers.
		blank := func(s string) string { return regexp.MustCompile(`[^\n]`).ReplaceAllString(s, " ") }
		text := fencedBlock.ReplaceAllStringFunc(string(data), blank)
		text = inlineCode.ReplaceAllStringFunc(text, blank)
		rel, _ := filepath.Rel(r.root, file)
		for _, m := range mdLink.FindAllStringSubmatchIndex(text, -1) {
			target := text[m[2]:m[3]]
			if scheme.MatchString(target) {
				continue
			}
			p := strings.SplitN(strings.SplitN(target, "#", 2)[0], "?", 2)[0]
			if p == "" {
				continue
			}
			if dec, err := url.PathUnescape(p); err == nil {
				p = dec
			}
			resolved := filepath.Join(filepath.Dir(file), p)
			if strings.HasPrefix(p, "/") {
				resolved = filepath.Join(r.root, p)
			}
			if _, err := os.Stat(resolved); err == nil {
				continue
			}
			vs = append(vs, violation{filepath.ToSlash(rel), strings.Count(text[:m[0]], "\n") + 1,
				fmt.Sprintf("broken link %q", target),
				"point the link at the file or folder it means (paths are relative to the markdown file), or " +
					"remove it if the target is gone. AGENTS.md is the map of the docs; keep its table in step."})
		}
	}
	report(t, vs)
}

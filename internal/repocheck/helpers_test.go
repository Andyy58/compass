package repocheck

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// violation is one broken rule, reported as file:line, what is wrong, and how to fix it.
type violation struct {
	file string // relative to the repo root
	line int
	msg  string
	fix  string
}

func report(t *testing.T, vs []violation) {
	t.Helper()
	sort.Slice(vs, func(i, j int) bool {
		if vs[i].file != vs[j].file {
			return vs[i].file < vs[j].file
		}
		return vs[i].line < vs[j].line
	})
	for _, v := range vs {
		t.Errorf("%s:%d: %s\n    fix: %s", v.file, v.line, v.msg, v.fix)
	}
}

// goFile is one parsed Go file of ours (not testdata).
type goFile struct {
	rel     string // path relative to the repo root
	pkg     string // package key as used in ARCHITECTURE.md: "model", "cmd/compass"
	isTest  bool
	ast     *ast.File
	fset    *token.FileSet
	imports map[string]string // local name → import path
	impLine map[string]int    // import path → line of its import
	lines   int
}

type repo struct {
	root   string
	module string
	files  []*goFile
	pkgs   map[string]string // package key → directory relative to root
}

var (
	loadOnce   sync.Once
	loadedRepo *repo
	loadErr    error
)

func loadRepo(t *testing.T) *repo {
	t.Helper()
	loadOnce.Do(func() { loadedRepo, loadErr = scan() })
	if loadErr != nil {
		t.Fatalf("scanning the repo: %v", loadErr)
	}
	return loadedRepo
}

func scan() (*repo, error) {
	root, err := findRoot()
	if err != nil {
		return nil, err
	}
	module, err := modulePath(filepath.Join(root, "go.mod"))
	if err != nil {
		return nil, err
	}
	r := &repo{root: root, module: module, pkgs: map[string]string{}}
	fset := token.NewFileSet()
	for _, top := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") {
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			rel = filepath.ToSlash(rel)
			f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
			if err != nil {
				return err
			}
			dir := filepath.ToSlash(filepath.Dir(rel))
			key := strings.TrimPrefix(dir, "internal/")
			gf := &goFile{
				rel: rel, pkg: key, isTest: strings.HasSuffix(rel, "_test.go"),
				ast: f, fset: fset, imports: map[string]string{}, impLine: map[string]int{}, lines: countLines(path),
			}
			for _, imp := range f.Imports {
				p, _ := strconv.Unquote(imp.Path.Value)
				name := p[strings.LastIndex(p, "/")+1:]
				if imp.Name != nil {
					name = imp.Name.Name
				}
				gf.imports[name] = p
				gf.impLine[p] = fset.Position(imp.Pos()).Line
			}
			r.files = append(r.files, gf)
			r.pkgs[key] = dir
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return r, nil
}

func findRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no go.mod above the test's folder")
		}
		dir = parent
	}
}

func modulePath(gomod string) (string, error) {
	data, err := os.ReadFile(gomod)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(data), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			return strings.TrimSpace(rest), nil
		}
	}
	return "", fmt.Errorf("no module line in %s", gomod)
}

func countLines(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	n := 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		n++
	}
	return n
}

func (f *goFile) line(pos token.Pos) int { return f.fset.Position(pos).Line }

// ourPackage returns the ARCHITECTURE.md key for an import path inside this module, or "" if it is not ours.
func (r *repo) ourPackage(importPath string) string {
	rest, ok := strings.CutPrefix(importPath, r.module+"/")
	if !ok {
		return ""
	}
	return strings.TrimPrefix(rest, "internal/")
}

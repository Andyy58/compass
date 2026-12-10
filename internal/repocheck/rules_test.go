package repocheck

import (
	"fmt"
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const maxFileLines = 500

// readLayers parses the ```imports block in ARCHITECTURE.md § Layers: "pkg → a, b" per line, "*" for any.
func readLayers(t *testing.T, r *repo) map[string][]string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(r.root, "ARCHITECTURE.md"))
	if err != nil {
		t.Fatalf("reading ARCHITECTURE.md: %v", err)
	}
	_, after, ok := strings.Cut(string(data), "```imports\n")
	if !ok {
		t.Fatal("ARCHITECTURE.md has no ```imports block; the layer check reads its rules from there (§ Layers)")
	}
	block, _, _ := strings.Cut(after, "```")
	layers := map[string][]string{}
	for _, line := range strings.Split(block, "\n") {
		from, to, ok := strings.Cut(line, "→")
		if !ok {
			continue
		}
		var allowed []string
		for _, p := range strings.Split(to, ",") {
			if p = strings.TrimSpace(p); p != "" {
				allowed = append(allowed, p)
			}
		}
		layers[strings.TrimSpace(from)] = allowed
	}
	return layers
}

func TestImportLayers(t *testing.T) {
	r := loadRepo(t)
	layers := readLayers(t, r)
	var vs []violation
	for _, f := range r.files {
		if f.isTest {
			continue
		}
		allowed, listed := layers[f.pkg]
		if !listed {
			continue // reported by TestPackagesListed
		}
		for _, p := range f.imports {
			target := r.ourPackage(p)
			if target == "" || target == f.pkg || contains(allowed, "*") || contains(allowed, target) {
				continue
			}
			vs = append(vs, violation{f.rel, f.impLine[p],
				fmt.Sprintf("%s imports %s, which ARCHITECTURE.md § Layers does not allow", f.pkg, target),
				fmt.Sprintf("%s may import only: %s. Move the code to the package that owns it, or pass the "+
					"value in as an argument. If the layering itself should change, ask the owner and update the "+
					"table in ARCHITECTURE.md.", f.pkg, orNone(allowed))})
		}
	}
	report(t, vs)
}

func TestPackagesListed(t *testing.T) {
	r := loadRepo(t)
	layers := readLayers(t, r)
	var vs []violation
	for key, dir := range r.pkgs {
		if _, ok := layers[key]; !ok {
			vs = append(vs, violation{dir, 1, fmt.Sprintf("package %s is not in ARCHITECTURE.md's import table", key),
				"add it to the ```imports block in ARCHITECTURE.md § Layers and to § Packages, with what it owns."})
		}
	}
	for key := range layers {
		if _, ok := r.pkgs[key]; !ok {
			vs = append(vs, violation{"ARCHITECTURE.md", 1,
				fmt.Sprintf("ARCHITECTURE.md lists package %s, which does not exist", key),
				"remove it from § Layers and § Packages, or create the package with a doc.go."})
		}
	}
	report(t, vs)
}

func TestModelIsPlain(t *testing.T) {
	r := loadRepo(t)
	var vs []violation
	for _, f := range r.files {
		if f.pkg != "model" || f.isTest {
			continue
		}
		for _, p := range f.imports {
			if strings.HasPrefix(p, "go/") || strings.HasPrefix(p, "golang.org/x/tools") {
				vs = append(vs, violation{f.rel, f.impLine[p], "model imports analyzer package " + p,
					"model holds plain data with string IDs (ARCHITECTURE.md § Design rules 1). Keep analyzer " +
						"types in extract and link, and convert them to model values there."})
			}
		}
	}
	report(t, vs)
}

func TestSQLiteOnlyInStore(t *testing.T) {
	r := loadRepo(t)
	var vs []violation
	for _, f := range r.files {
		if f.pkg == "store" {
			continue
		}
		for _, p := range f.imports {
			if p == "database/sql" || strings.Contains(p, "sqlite") {
				vs = append(vs, violation{f.rel, f.impLine[p], f.pkg + " imports " + p,
					"only store talks to SQLite. Add a function to store that returns model values, and call it."})
			}
		}
	}
	report(t, vs)
}

func TestStdout(t *testing.T) {
	r := loadRepo(t)
	var vs []violation
	for _, f := range r.files {
		for name, p := range f.imports {
			if p == "log" {
				vs = append(vs, violation{f.rel, f.impLine[p], fmt.Sprintf("imports %q (as %s)", p, name),
					"use log/slog, which writes to stderr. stdout is the MCP channel in `compass serve`."})
			}
		}
		if f.isTest || f.pkg == "cmd/compass" || f.pkg == "mcpserver" {
			continue
		}
		ast.Inspect(f.ast, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			path := f.imports[id.Name]
			bad := (path == "fmt" && (sel.Sel.Name == "Print" || sel.Sel.Name == "Printf" || sel.Sel.Name == "Println")) ||
				(path == "os" && sel.Sel.Name == "Stdout")
			if bad {
				vs = append(vs, violation{f.rel, f.line(sel.Pos()), fmt.Sprintf("%s.%s writes to stdout", id.Name, sel.Sel.Name),
					"only cmd/compass and mcpserver write to stdout. Return the value to the caller, take an " +
						"io.Writer argument, or log it with log/slog (stderr)."})
			}
			return true
		})
	}
	report(t, vs)
}

func TestNoPackageState(t *testing.T) {
	r := loadRepo(t)
	var vs []violation
	for _, f := range r.files {
		if f.isTest || (f.pkg != "graph" && f.pkg != "query") {
			continue
		}
		for _, decl := range f.ast.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, spec := range gd.Specs {
				for _, name := range spec.(*ast.ValueSpec).Names {
					if name.Name == "_" || strings.HasPrefix(name.Name, "Err") || strings.HasPrefix(name.Name, "err") {
						continue
					}
					vs = append(vs, violation{f.rel, f.line(name.Pos()), "package-level var " + name.Name + " in " + f.pkg,
						"queries take a Snapshot argument and read nothing else (ARCHITECTURE.md § Design rules 5), " +
							"so M4 can swap snapshots under running queries. Put it in the Snapshot or pass it in; " +
							"a fixed value can be a const. Error values (Err...) are allowed."})
				}
			}
		}
	}
	report(t, vs)
}

func TestDocGo(t *testing.T) {
	r := loadRepo(t)
	var vs []violation
	keys := make([]string, 0, len(r.pkgs))
	for key := range r.pkgs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		dir := r.pkgs[key]
		want := "doc.go"
		if strings.HasPrefix(key, "cmd/") {
			want = "main.go"
		}
		var found *goFile
		for _, f := range r.files {
			if f.rel == dir+"/"+want {
				found = f
			}
		}
		switch {
		case found == nil:
			vs = append(vs, violation{dir, 1, "no " + want,
				"add " + want + " with a package comment saying what the package owns and what it never does " +
					"(see internal/extract/doc.go)."})
		case found.ast.Doc == nil || strings.TrimSpace(found.ast.Doc.Text()) == "":
			vs = append(vs, violation{found.rel, 1, "no package comment",
				"start the file with a // comment (Package <name> ... / Command <name> ...) saying what the " +
					"package owns and what it never does."})
		}
	}
	report(t, vs)
}

func TestFileSize(t *testing.T) {
	r := loadRepo(t)
	var vs []violation
	for _, f := range r.files {
		if !f.isTest && f.lines > maxFileLines {
			vs = append(vs, violation{f.rel, maxFileLines + 1, fmt.Sprintf("%d lines; the limit is %d", f.lines, maxFileLines),
				"split the file by responsibility (one concept per file), not at an arbitrary line."})
		}
	}
	report(t, vs)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func orNone(list []string) string {
	if len(list) == 0 {
		return "nothing of ours"
	}
	return strings.Join(list, ", ")
}

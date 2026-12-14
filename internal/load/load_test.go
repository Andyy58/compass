package load

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"go/ast"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

func TestLoadShop(t *testing.T) {
	res, err := Load(context.Background(), "../../testdata/shop", []string{"./..."})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if res.Module != "example.com/shop" {
		t.Errorf("Module = %q, want example.com/shop", res.Module)
	}
	want := []Package{
		{Path: "example.com/shop/api", Name: "api", Dir: "api", Files: files("api/handler.go")},
		{Path: "example.com/shop/auth", Name: "auth", Dir: "auth", Files: files("auth/store.go", "auth/token.go")},
		{Path: "example.com/shop/cmd/server", Name: "main", Dir: "cmd/server", Files: files("cmd/server/main.go")},
		{Path: "example.com/shop/db", Name: "db", Dir: "db", Files: files("db/store.go")},
	}
	if len(res.Packages) != len(want) {
		t.Fatalf("got %d packages %v, want %d", len(res.Packages), paths(res), len(want))
	}
	for i, w := range want {
		got := res.Packages[i]
		if got.Path != w.Path || got.Name != w.Name || got.Dir != w.Dir || !slices.Equal(got.FilePaths(), w.FilePaths()) {
			t.Errorf("package %d = {%s %s %s %v}, want {%s %s %s %v}",
				i, got.Path, got.Name, got.Dir, got.FilePaths(), w.Path, w.Name, w.Dir, w.FilePaths())
		}
		if got.Status != StatusOK || len(got.Errors) != 0 {
			t.Errorf("%s: status %s, errors %v; want ok with no errors", got.Path, got.Status, got.Errors)
		}
		if got.Pkg == nil {
			t.Errorf("%s: Pkg is nil", got.Path)
		}
	}
}

func TestLoadShopResolvesAcrossPackages(t *testing.T) {
	res, err := Load(context.Background(), "../../testdata/shop", []string{"./..."})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	api := find(res, "example.com/shop/api")
	if api == nil {
		t.Fatalf("package api not loaded; got %v", paths(res))
	}
	for id, obj := range api.Pkg.TypesInfo.Uses {
		if id.Name != "Parse" {
			continue
		}
		if _, ok := obj.(*types.Func); !ok || obj.Pkg() == nil || obj.Pkg().Path() != "example.com/shop/auth" {
			t.Fatalf("Parse in api resolves to %v; want func from example.com/shop/auth "+
				"(steps 3-4 rely on uses resolving across packages)", obj)
		}
		return
	}
	t.Fatal("no use of Parse in api's TypesInfo.Uses; steps 3-4 rely on uses resolving across packages")
}

// TestLoadShopSources checks that each syntax tree comes with the bytes it was parsed from, named relative to
// the root, in Syntax order (which follows CompiledGoFiles).
// TestInModuleAfterSubsetLoad checks that module membership covers packages a subset load did not load.
func TestInModuleAfterSubsetLoad(t *testing.T) {
	res, err := Load(context.Background(), "../../testdata/shop", []string{"./api"})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(res.Packages) != 1 {
		t.Fatalf("loaded %d packages, want only api", len(res.Packages))
	}
	in := res.InModule()
	for path, want := range map[string]bool{
		"example.com/shop/api": true, "example.com/shop/auth": true, "example.com/shop/db": true,
		"example.com/shop/nope": false, "fmt": false,
	} {
		if in(path) != want {
			t.Errorf("InModule(%q) = %v, want %v", path, !want, want)
		}
	}
}

// files makes File values with only their paths set, for comparing by path.
func files(paths ...string) []File {
	out := make([]File, len(paths))
	for i, p := range paths {
		out[i] = File{Path: p}
	}
	return out
}

// TestLoadShopFileFacts checks each file's size and hash against the file on disk, and that it has a time.
func TestLoadShopFileFacts(t *testing.T) {
	res, err := Load(context.Background(), "../../testdata/shop", []string{"./..."})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	n := 0
	for _, p := range res.Packages {
		for _, f := range p.Files {
			n++
			text, err := os.ReadFile(filepath.Join(res.Root, f.Path))
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(text)
			if want := hex.EncodeToString(sum[:])[:16]; f.Hash != want || f.Size != int64(len(text)) {
				t.Errorf("%s: hash %s size %d, want %s %d", f.Path, f.Hash, f.Size, want, len(text))
			}
			if f.ModTime.IsZero() {
				t.Errorf("%s: no modification time", f.Path)
			}
		}
	}
	if n != 5 {
		t.Errorf("got %d files, want shop's 5", n)
	}
}

func TestLoadShopSources(t *testing.T) {
	res, err := Load(context.Background(), "../../testdata/shop", []string{"./..."})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	auth := find(res, "example.com/shop/auth")
	if auth == nil {
		t.Fatalf("package auth not loaded; got %v", paths(res))
	}
	if len(auth.Sources) != 2 || len(auth.Pkg.CompiledGoFiles) != 2 {
		t.Fatalf("auth: %d sources, %d compiled files; want 2 of each", len(auth.Sources), len(auth.Pkg.CompiledGoFiles))
	}
	for i, src := range auth.Sources {
		want := relPath(res.Root, auth.Pkg.CompiledGoFiles[i])
		if src.File != want || len(src.Text) == 0 {
			t.Errorf("source %d = %q with %d bytes; want %q with its text", i, src.File, len(src.Text), want)
		}
	}
}

func TestLoadBroken(t *testing.T) {
	res, err := Load(context.Background(), "../../testdata/broken", []string{"./..."})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	tests := []struct {
		dir    string // also the package's last path element
		status Status
	}{
		{"badimport", StatusTypeErrors}, // the not-found error sits on the placeholder import, not here
		{"cyclea", StatusTypeErrors},    // go list reports the cycle on cyclea only
		{"cycleb", StatusOK},
		{"importsbroken", StatusOK}, // a broken import must not spread to a package using only its good parts
		{"mixedpkg", StatusTypeErrors},
		{"ok", StatusOK},
		{"parseerr", StatusParseError},
		{"typeerr", StatusTypeErrors},
	}
	if got := paths(res); len(got) != len(tests) {
		t.Fatalf("got packages %v, want %d", got, len(tests))
	}
	for _, tt := range tests {
		path := "example.com/broken/" + tt.dir
		p := find(res, path)
		if p == nil {
			t.Errorf("%s: not loaded", path)
			continue
		}
		if p.Status != tt.status {
			t.Errorf("%s: status %s, want %s (errors %q)", path, p.Status, tt.status, p.Errors)
		}
		if (tt.status == StatusOK) != (len(p.Errors) == 0) {
			t.Errorf("%s: status %s with errors %q", path, tt.status, p.Errors)
		}
		for _, e := range p.Errors {
			if strings.HasPrefix(e, "# example.com/broken/") && tt.status != StatusLoadFailed {
				t.Errorf("%s: compiler echo kept alongside our own errors: %q", path, e)
			}
			if strings.Contains(e, res.Root) {
				t.Errorf("%s: error contains the absolute repo path, so output depends on the machine: %q", path, e)
			}
			if strings.Contains(e, ".go:") && !strings.HasPrefix(e, tt.dir+"/") {
				t.Errorf("%s: positioned error not relative to its own folder: %q", path, e)
			}
		}
	}
}

func TestStatusOf(t *testing.T) {
	listErr := packages.Error{Kind: packages.ListError, Msg: "listing failed"}
	syntax := []*ast.File{{}}
	tests := []struct {
		name string
		pkg  packages.Package
		want Status
	}{
		{"no syntax, list error", packages.Package{Errors: []packages.Error{listErr}}, StatusLoadFailed},
		{"syntax, list error only", packages.Package{Syntax: syntax, Errors: []packages.Error{listErr}}, StatusOK},
		{"parse beats type", packages.Package{Syntax: syntax, Errors: []packages.Error{
			{Kind: packages.TypeError}, {Kind: packages.ParseError}, listErr}}, StatusParseError},
		{"type error", packages.Package{Syntax: syntax, Errors: []packages.Error{{Kind: packages.TypeError}}}, StatusTypeErrors},
		{"no errors", packages.Package{Syntax: syntax}, StatusOK},
	}
	for _, tt := range tests {
		if got := statusOf(&tt.pkg); got != tt.want {
			t.Errorf("%s: statusOf = %s, want %s", tt.name, got, tt.want)
		}
	}
}

// TestLoadThroughSymlink: a repo reached through a symlink still comes out with relative paths. The go command
// reports paths under the folder as we name it, not the resolved one; this guards that.
func TestLoadThroughSymlink(t *testing.T) {
	target, err := filepath.Abs("../../testdata/shop")
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "shop")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	res, err := Load(context.Background(), link, []string{"./..."})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	auth := find(res, "example.com/shop/auth")
	if auth == nil || auth.Dir != "auth" || !slices.Equal(auth.FilePaths(), []string{"auth/store.go", "auth/token.go"}) {
		t.Fatalf("through a symlink, auth = %+v; want Dir auth and relative files", auth)
	}
}

func TestLoadNotAModule(t *testing.T) {
	_, err := Load(context.Background(), t.TempDir(), []string{"./..."})
	if err == nil || !strings.Contains(err.Error(), "go.mod") {
		t.Fatalf("Load on a folder with no go.mod: err = %v, want an error mentioning go.mod", err)
	}
}

func paths(res Result) []string {
	var out []string
	for _, p := range res.Packages {
		out = append(out, p.Path)
	}
	return out
}

func find(res Result, path string) *Package {
	for i := range res.Packages {
		if res.Packages[i].Path == path {
			return &res.Packages[i]
		}
	}
	return nil
}

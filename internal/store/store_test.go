package store

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andyy58/compass/internal/model"
)

// sample is a small index with one of every kind of row, including two identical uses and a two-line doc.
func sample() model.Index {
	return model.Index{
		Module:    "example.com/m",
		Root:      "/somewhere/m",
		IndexedAt: time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC),
		Packages: []model.Package{
			{Path: "example.com/m/a", Name: "a", Dir: "a", Status: "ok"},
			{Path: "example.com/m/b", Name: "b", Dir: "b", Status: "type_errors", Errors: []string{"b/b.go:3:2: undefined: x"}},
		},
		Files: []model.File{
			{Path: "a/a.go", Pkg: "example.com/m/a", Hash: "0123456789abcdef", Size: 40, MTime: 1},
			{Path: "b/b.go", Pkg: "example.com/m/b", Hash: "fedcba9876543210", Size: 50, MTime: 2},
		},
		Facts: []model.PackageFacts{
			{Package: "example.com/m/a", Symbols: []model.Symbol{
				{ID: "example.com/m/a#I", Kind: model.KindInterface, Name: "I", Pkg: "example.com/m/a",
					File: "a/a.go", StartLine: 3, EndLine: 3, Signature: "type I interface", Doc: "I is it.\nTwo lines.", Hash: "h1"},
				{ID: "example.com/m/a#I.M", Kind: model.KindIfaceMethod, Name: "M", Parent: "example.com/m/a#I",
					Pkg: "example.com/m/a", File: "a/a.go", StartLine: 3, EndLine: 3, Signature: "M()", Hash: "h2"},
			}},
			{Package: "example.com/m/b", Symbols: []model.Symbol{
				{ID: "example.com/m/b#T.M", Kind: model.KindMethod, Name: "M", Parent: "example.com/m/b#T",
					Pkg: "example.com/m/b", File: "b/b.go", StartLine: 5, EndLine: 5, Signature: "func (T) M()", Hash: "h3"},
			}, Uses: []model.Use{
				{From: "example.com/m/b#T.M", To: "example.com/m/a#I", File: "b/b.go", Line: 5, How: model.HowOther},
				{From: "example.com/m/b#T.M", To: "example.com/m/a#I", File: "b/b.go", Line: 5, How: model.HowOther},
			}},
		},
		Implements: []model.Implements{
			{Rel: model.RelDispatch, From: "example.com/m/a#I.M", To: "example.com/m/b#T.M"},
			{Rel: model.RelImplements, From: "example.com/m/b#T", To: "example.com/m/a#I"},
		},
	}
}

const sampleDump = `== meta
module | example.com/m
schema_version | 1
== packages
example.com/m/a | a | a | ok | []
example.com/m/b | b | b | type_errors | ["b/b.go:3:2: undefined: x"]
== files
a/a.go | example.com/m/a | 0123456789abcdef | 40
b/b.go | example.com/m/b | fedcba9876543210 | 50
== symbols
example.com/m/a#I | interface | I |  | example.com/m/a | a/a.go | 3 | 3 | type I interface | I is it.\nTwo lines. | h1
example.com/m/a#I.M | iface_method | M | example.com/m/a#I | example.com/m/a | a/a.go | 3 | 3 | M() |  | h2
example.com/m/b#T.M | method | M | example.com/m/b#T | example.com/m/b | b/b.go | 5 | 5 | func (T) M() |  | h3
== uses
example.com/m/b#T.M | example.com/m/a#I | b/b.go | 5 | other | example.com/m/b
example.com/m/b#T.M | example.com/m/a#I | b/b.go | 5 | other | example.com/m/b
== implements
dispatches_to | example.com/m/a#I.M | example.com/m/b#T.M
implements | example.com/m/b#T | example.com/m/a#I
`

func dump(t *testing.T, path string) string {
	t.Helper()
	got, err := Dump(path)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// entries lists the names in dir.
func entries(t *testing.T, dir string) []string {
	t.Helper()
	des, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, de := range des {
		names = append(names, de.Name())
	}
	return names
}

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "index.db") // the folder is created
	if err := Write(path, sample()); err != nil {
		t.Fatal(err)
	}
	if got := dump(t, path); got != sampleDump {
		t.Errorf("dump:\n%s\nwant:\n%s", got, sampleDump)
	}
}

// TestReplace checks that a write replaces the index at path, and that a failed write leaves it untouched and
// leaves no temp file behind.
func TestReplace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "index.db")
	first := sample()
	first.Module = "example.com/first"
	if err := Write(path, first); err != nil {
		t.Fatal(err)
	}
	if err := Write(path, sample()); err != nil {
		t.Fatal(err)
	}
	if got := dump(t, path); got != sampleDump {
		t.Fatalf("after a second write, dump:\n%s\nwant the second index", got)
	}
	bad := sample()
	bad.Facts[1].Symbols = append(bad.Facts[1].Symbols, bad.Facts[1].Symbols[0]) // the same ID twice
	if err := Write(path, bad); err == nil {
		t.Fatal("a write with a duplicate symbol ID succeeded")
	}
	if got := dump(t, path); got != sampleDump {
		t.Errorf("a failed write changed the index:\n%s", got)
	}
	if got := entries(t, dir); !slices.Equal(got, []string{"index.db"}) {
		t.Errorf("folder holds %v, want only index.db", got)
	}
}

// TestNoSideFiles checks that writing and then reading leaves only index.db: no -wal, -shm or -journal file
// that a reader of a later index could pick up by name (docs/decisions.md, 2026-12-14).
func TestNoSideFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "index.db")
	if err := Write(path, sample()); err != nil {
		t.Fatal(err)
	}
	// Bytes 18 and 19 of the header are the file format's write and read versions: 1 for a rollback journal,
	// 2 for WAL. A WAL database stays WAL after its last connection closes, and a reader opened immutable does
	// not report it, so the header is the place to look.
	header := make([]byte, 20)
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Read(header); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if header[18] != 1 || header[19] != 1 {
		t.Errorf("file format versions %d/%d, want 1/1 (rollback journal, not WAL)", header[18], header[19])
	}
	db, err := openReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM symbols`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("read %d symbols (%v), want 3", n, err)
	}
	if got := entries(t, dir); !slices.Equal(got, []string{"index.db"}) {
		t.Errorf("while open for reading, folder holds %v, want only index.db", got)
	}
	if _, err := db.Exec(`DELETE FROM meta`); err == nil || !strings.Contains(err.Error(), "readonly") {
		t.Errorf("a write through the read-only open gave %v, want a readonly error", err)
	}
	db.Close()
	if got := entries(t, dir); !slices.Equal(got, []string{"index.db"}) {
		t.Errorf("folder holds %v, want only index.db", got)
	}
}

// TestOddPath writes and reads an index in a folder whose name holds '?' and '#', which a plain file name would
// cut short (fileURI).
func TestOddPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a?b#c")
	path := filepath.Join(dir, "index.db")
	if err := Write(path, sample()); err != nil {
		t.Fatal(err)
	}
	if got := dump(t, path); got != sampleDump {
		t.Errorf("dump:\n%s\nwant the sample", got)
	}
	if got := entries(t, dir); !slices.Equal(got, []string{"index.db"}) {
		t.Errorf("folder holds %v, want only index.db", got)
	}
}

func TestDefaultPath(t *testing.T) {
	a, err := DefaultPath("/repos/one")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := DefaultPath("/repos/two")
	cache, _ := os.UserCacheDir()
	if a == b || !strings.HasPrefix(a, filepath.Join(cache, "compass")+string(filepath.Separator)) ||
		filepath.Base(a) != "index.db" || len(filepath.Base(filepath.Dir(a))) != 16 {
		t.Errorf("DefaultPath gave %s and %s, want distinct <cache>/compass/<16 hex>/index.db", a, b)
	}
}

func TestDumpMissing(t *testing.T) {
	if _, err := Dump(filepath.Join(t.TempDir(), "none.db")); err == nil {
		t.Error("Dump of a missing file succeeded")
	}
}

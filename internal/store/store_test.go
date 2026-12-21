package store

import (
	"database/sql"
	"os"
	"path/filepath"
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
			}, Docs: []model.SearchDoc{
				{ID: "example.com/m/a#I", NameWords: "i", PathWords: "a a", Signature: "type i interface",
					Doc: "i is it two lines m"},
			}},
			{Package: "example.com/m/b", Symbols: []model.Symbol{
				{ID: "example.com/m/b#T.M", Kind: model.KindMethod, Name: "M", Parent: "example.com/m/b#T",
					Pkg: "example.com/m/b", File: "b/b.go", StartLine: 5, EndLine: 5, Signature: "func (T) M()", Hash: "h3"},
			}, Uses: []model.Use{
				{From: "example.com/m/b#T.M", To: "example.com/m/a#I", File: "b/b.go", Line: 5, How: model.HowOther},
				{From: "example.com/m/b#T.M", To: "example.com/m/a#I", File: "b/b.go", Line: 5, How: model.HowOther},
			}, Docs: []model.SearchDoc{
				{ID: "example.com/m/b#T.M", NameWords: "t m", PathWords: "b b", Signature: "func t m",
					BodyWords: "expired tokens expires"},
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
schema_version | 3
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
== symbols_fts
example.com/m/a#I | i | a a | type i interfac | i is it two line m | 
example.com/m/b#T.M | t m | b b | func t m |  | expir token expir
`

func dump(t *testing.T, path string) string {
	t.Helper()
	got, err := Dump(path)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// TestRoundTrip writes and dumps the sample, in a new folder whose name holds '?' and '#', which a plain file
// name would cut short (fileURI).
func TestRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a?b#c") // the folder is created
	path := filepath.Join(dir, "index.db")
	if err := Write(path, sample()); err != nil {
		t.Fatal(err)
	}
	if got := dump(t, path); got != sampleDump {
		t.Errorf("dump:\n%s\nwant:\n%s", got, sampleDump)
	}
	sidesOnly(t, dir)
}

// sidesOnly fails unless dir holds index.db and, at most, its WAL side files: no temp or journal file.
func sidesOnly(t *testing.T, dir string) {
	t.Helper()
	des, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, de := range des {
		if name := de.Name(); name != "index.db" && name != "index.db-wal" && name != "index.db-shm" {
			t.Errorf("folder holds %s; want only index.db and its WAL files", name)
		}
	}
}

// TestReplace checks that a write over an existing index replaces it, that writing the same index twice gives
// the same dump, and that a write failing partway rolls back to the previous index.
func TestReplace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "index.db")
	first := sample()
	first.Module = "example.com/first"
	for _, idx := range []model.Index{first, sample(), sample()} {
		if err := Write(path, idx); err != nil {
			t.Fatal(err)
		}
	}
	if got := dump(t, path); got != sampleDump {
		t.Fatalf("after writing over an index, dump:\n%s\nwant the sample", got)
	}
	bad := sample()
	bad.Module = "example.com/bad"
	bad.Facts[1].Symbols = append(bad.Facts[1].Symbols, bad.Facts[1].Symbols[0]) // the same ID twice
	if err := Write(path, bad); err == nil {
		t.Fatal("a write with a duplicate symbol ID succeeded")
	}
	if got := dump(t, path); got != sampleDump {
		t.Errorf("a failed write changed the index:\n%s", got)
	}
	sidesOnly(t, dir)
}

// TestRemovedPackage checks that a package no longer in the index loses its rows: writing a smaller index over
// the sample gives the same dump as writing it to a new file.
func TestRemovedPackage(t *testing.T) {
	small := sample()
	small.Packages, small.Files, small.Facts = small.Packages[:1], small.Files[:1], small.Facts[:1]
	small.Implements = nil
	over := filepath.Join(t.TempDir(), "index.db")
	fresh := filepath.Join(t.TempDir(), "index.db")
	for _, w := range []struct {
		path string
		idx  model.Index
	}{{over, sample()}, {over, small}, {fresh, small}} {
		if err := Write(w.path, w.idx); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := dump(t, over), dump(t, fresh); got != want {
		t.Errorf("written over the sample:\n%s\nwritten fresh:\n%s", got, want)
	}
}

// TestReplacePackage checks M3's update: replacing packages' rows in place gives the same dump as writing the
// whole changed index, and leaves no search document without its symbol. Package a is replaced too: its
// symbols' nums come first, so new rows cannot reuse them and a leftover document would show.
func TestReplacePackage(t *testing.T) {
	changed := sample()
	b := &changed.Facts[1]
	b.Symbols[0].EndLine = 7
	b.Uses = b.Uses[:1]
	b.Docs[0].BodyWords = "valid" // the old document must go, not stay beside the new one
	a := &changed.Facts[0]
	a.Docs[0].Doc = "renamed"
	path := filepath.Join(t.TempDir(), "index.db")
	want := filepath.Join(t.TempDir(), "index.db")
	if err := Write(path, sample()); err != nil {
		t.Fatal(err)
	}
	if err := Write(want, changed); err != nil {
		t.Fatal(err)
	}
	uri, err := fileURI(path, writerParams)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for _, pf := range []model.PackageFacts{*a, *b} {
		if err := replacePackage(tx, pf); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	got := dump(t, path)
	if w := dump(t, want); got != w {
		t.Errorf("after replacePackage:\n%s\nwant:\n%s", got, w)
	}
	if strings.Contains(got, "\n#") {
		t.Errorf("after replacePackage, a search document has no symbol (a #<rowid> line):\n%s", got)
	}
}

// TestSchemaBump checks that an index with another schema version is rebuilt in place: its old tables go (an
// FTS5 table among them, whose shadow tables go with it), the new index is whole, and the file is the same file.
func TestSchemaBump(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	if err := Write(path, sample()); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE meta SET value = '0' WHERE key = 'schema_version';
		CREATE TABLE leftover (x); CREATE VIRTUAL TABLE old_fts USING fts5(x); DROP INDEX uses_from`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if err := Write(path, sample()); err != nil {
		t.Fatal(err)
	}
	if got := dump(t, path); got != sampleDump {
		t.Errorf("after a schema bump, dump:\n%s\nwant the sample", got)
	}
	r, err := openReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var leftover, usesFrom int
	r.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name LIKE 'leftover' OR name LIKE 'old_fts%'`).Scan(&leftover)
	r.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name = 'uses_from'`).Scan(&usesFrom)
	if leftover != 0 || usesFrom != 1 {
		t.Errorf("after a schema bump: leftover table %d, uses_from index %d; want 0 and 1", leftover, usesFrom)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Error("the schema bump replaced the file; it must be rebuilt in place")
	}
}

// TestReaderDuringWrite checks that a reader inside a read transaction keeps seeing the index it started with
// while a write replaces it, and that a read after the write sees the new index.
func TestReaderDuringWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	if err := Write(path, sample()); err != nil {
		t.Fatal(err)
	}
	r, err := openReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	count := func(q interface {
		QueryRow(string, ...any) *sql.Row
	}) int {
		var n int
		if err := q.QueryRow(`SELECT count(*) FROM symbols`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	tx, err := r.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if n := count(tx); n != 3 {
		t.Fatalf("before the write: %d symbols, want 3", n)
	}
	bigger := sample()
	bigger.Facts[0].Symbols = append(bigger.Facts[0].Symbols, model.Symbol{ID: "example.com/m/a#J",
		Kind: model.KindInterface, Name: "J", Pkg: "example.com/m/a", File: "a/a.go", StartLine: 9, EndLine: 9})
	if err := Write(path, bigger); err != nil {
		t.Fatalf("write while a reader is open: %v", err)
	}
	if n := count(tx); n != 3 {
		t.Errorf("inside the read transaction after the write: %d symbols, want still 3", n)
	}
	tx.Rollback()
	if n := count(r); n != 4 {
		t.Errorf("after the write: %d symbols, want 4", n)
	}
}

// TestWAL checks the file is in WAL mode (header bytes 18 and 19, the write and read versions, are 2) and that a
// read-only open cannot write.
func TestWAL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	if err := Write(path, sample()); err != nil {
		t.Fatal(err)
	}
	header := make([]byte, 20)
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Read(header); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if header[18] != 2 || header[19] != 2 {
		t.Errorf("file format versions %d/%d, want 2/2 (WAL)", header[18], header[19])
	}
	db, err := openReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`DELETE FROM meta`); err == nil || !strings.Contains(err.Error(), "readonly") {
		t.Errorf("a write through the read-only open gave %v, want a readonly error", err)
	}
}

// TestForeignFile checks that Write refuses a SQLite file that is not an index rather than drop its tables.
func TestForeignFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE app (x); INSERT INTO app VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if err := Write(path, sample()); err == nil || !strings.Contains(err.Error(), "not a compass index") {
		t.Fatalf("Write over another app's database gave %v, want a refusal", err)
	}
	r, err := openReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var n int
	if err := r.QueryRow(`SELECT count(*) FROM app`).Scan(&n); err != nil || n != 1 {
		t.Errorf("the other app's table holds %d rows (%v), want its 1 row untouched", n, err)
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
	// One repo reached through a symlink gets the same index.
	dir := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	viaDir, _ := DefaultPath(dir)
	viaLink, _ := DefaultPath(link)
	if viaDir != viaLink {
		t.Errorf("DefaultPath gave %s for the folder and %s through a symlink to it, want the same", viaDir, viaLink)
	}
}

func TestDumpMissing(t *testing.T) {
	if _, err := Dump(filepath.Join(t.TempDir(), "none.db")); err == nil {
		t.Error("Dump of a missing file succeeded")
	}
}

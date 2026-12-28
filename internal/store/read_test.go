package store

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andyy58/compass/internal/model"
)

// readAll streams every table of the index at path into text, one line per row, in the order the reader gives.
func readAll(t *testing.T, path string) string {
	t.Helper()
	r, err := OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var b strings.Builder
	m, err := r.Meta()
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(&b, "meta %s %s\n", m.Module, m.Root)
	if err := r.Packages(func(p model.Package) error {
		fmt.Fprintf(&b, "package %s %s %s %s %d\n", p.Path, p.Name, p.Dir, p.Status, len(p.Errors))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.Files(func(f model.File) error {
		fmt.Fprintf(&b, "file %s %s %s %d %d\n", f.Path, f.Pkg, f.Hash, f.Size, f.MTime)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.Symbols(func(s model.Symbol) error {
		fmt.Fprintf(&b, "symbol %s %s %s %q %s %s %d-%d %q %q %q\n", s.ID, s.Kind, s.Name, s.Parent, s.Pkg,
			s.File, s.StartLine, s.EndLine, s.Signature, s.Doc, s.Hash)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.Uses(func(u model.Use) error {
		fmt.Fprintf(&b, "use %s %s %s:%d %s\n", u.From, u.To, u.File, u.Line, u.How)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.Implements(func(im model.Implements) error {
		fmt.Fprintf(&b, "%s %s %s\n", im.Rel, im.From, im.To)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// TestReader writes the sample with its uses out of order and checks that the reader streams every table in the
// stated order, without the symbol columns it leaves in SQLite.
func TestReader(t *testing.T) {
	idx := sample()
	idx.Facts[1].Uses = []model.Use{
		{From: "example.com/m/b#T.M", To: "example.com/m/a#I.M", File: "b/b.go", Line: 6, How: model.HowIfaceCall},
		{From: "example.com/m/b#T.M", To: "example.com/m/a#I", File: "b/b.go", Line: 7, How: model.HowOther},
		{From: "example.com/m/b#T.M", To: "example.com/m/a#I", File: "b/b.go", Line: 5, How: model.HowOther},
		{From: "example.com/m/a#I.M", To: "example.com/m/a#I", File: "a/a.go", Line: 3, How: model.HowOther},
	}
	path := filepath.Join(t.TempDir(), "index.db")
	if err := Write(path, idx); err != nil {
		t.Fatal(err)
	}
	want := `meta example.com/m /somewhere/m
package example.com/m/a a a ok 0
package example.com/m/b b b type_errors 0
file a/a.go example.com/m/a 0123456789abcdef 40 1
file b/b.go example.com/m/b fedcba9876543210 50 2
symbol example.com/m/a#I interface I "" example.com/m/a a/a.go 3-3 "" "" ""
symbol example.com/m/a#I.M iface_method M "example.com/m/a#I" example.com/m/a a/a.go 3-3 "" "" ""
symbol example.com/m/b#T.M method M "example.com/m/b#T" example.com/m/b b/b.go 5-5 "" "" ""
use example.com/m/a#I.M example.com/m/a#I a/a.go:3 other
use example.com/m/b#T.M example.com/m/a#I b/b.go:5 other
use example.com/m/b#T.M example.com/m/a#I b/b.go:7 other
use example.com/m/b#T.M example.com/m/a#I.M b/b.go:6 iface_call
dispatches_to example.com/m/a#I.M example.com/m/b#T.M
implements example.com/m/b#T example.com/m/a#I
`
	if got := readAll(t, path); got != want {
		t.Errorf("read:\n%s\nwant:\n%s", got, want)
	}
}

// TestReaderStops checks that an error from a callback stops the scan and comes back from it.
func TestReaderStops(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	if err := Write(path, sample()); err != nil {
		t.Fatal(err)
	}
	r, err := OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	stop := errors.New("stop")
	calls := 0
	err = r.Symbols(func(model.Symbol) error { calls++; return stop })
	if !errors.Is(err, stop) || calls != 1 {
		t.Errorf("Symbols: err %v after %d calls; want the callback's error after 1", err, calls)
	}
}

// TestReaderRefuses checks that another schema version, a SQLite file that is not an index and a missing file
// are refused, the first and last with a message saying to run compass index.
func TestReaderRefuses(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "old.db")
	if err := Write(old, sample()); err != nil {
		t.Fatal(err)
	}
	foreign := filepath.Join(dir, "foreign.db")
	for p, stmt := range map[string]string{
		old:     `UPDATE meta SET value = '1' WHERE key = 'schema_version'`,
		foreign: `CREATE TABLE notes (x)`,
	} {
		db, err := sql.Open("sqlite", "file:"+p)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
		db.Close()
	}
	if _, err := OpenReader(old); err == nil || !strings.Contains(err.Error(), "run compass index") {
		t.Errorf("old schema: err %v; want one saying to run compass index", err)
	}
	if _, err := OpenReader(foreign); err == nil {
		t.Error("a SQLite file with no meta table was read as an index")
	}
	if _, err := OpenReader(filepath.Join(dir, "missing.db")); err == nil || !strings.Contains(err.Error(), "run compass index") {
		t.Errorf("missing file: err %v; want one saying to run compass index", err)
	}
}

// TestReadSymbol checks that one symbol comes back whole, doc and signature included, and a missing one is
// reported as not found.
func TestReadSymbol(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	if err := Write(path, sample()); err != nil {
		t.Fatal(err)
	}
	r := testReader(t, path)
	got, ok, err := r.ReadSymbol("example.com/m/a#I")
	if err != nil || !ok {
		t.Fatalf("ReadSymbol: %v, found %v", err, ok)
	}
	if want := sample().Facts[0].Symbols[0]; got != want {
		t.Errorf("ReadSymbol = %+v; want %+v", got, want)
	}
	if _, ok, err := r.ReadSymbol("example.com/m/a#Nope"); ok || err != nil {
		t.Errorf("missing symbol: found %v, err %v; want not found and no error", ok, err)
	}
}

func testReader(t *testing.T, path string) *Reader {
	t.Helper()
	r, err := OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r
}

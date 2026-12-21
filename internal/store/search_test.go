package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andyy58/compass/internal/model"
)

// searchIndex writes an index of three documents, one per package so each has its own file, and returns its path.
func searchIndex(t *testing.T) string {
	t.Helper()
	idx := model.Index{Module: "example.com/m"}
	for _, d := range []model.SearchDoc{
		{ID: "example.com/m/a#Login", NameWords: "login", PathWords: "a session", Signature: "func login",
			Doc: "checks a user", BodyWords: "user password"},
		{ID: "example.com/m/b#Token.Valid", NameWords: "token valid", PathWords: "b token", Signature: "func t token valid",
			Doc: "valid reports whether the token has not expired", BodyWords: "now expires"},
		{ID: "example.com/m/c#Parse", NameWords: "parse", PathWords: "c parse", Signature: "func parse s string",
			Doc: "parse turns text into a login token", BodyWords: "split"},
	} {
		pkg, name, _ := strings.Cut(string(d.ID), "#")
		file := strings.TrimPrefix(pkg, "example.com/m/") + "/x.go"
		idx.Files = append(idx.Files, model.File{Path: file, Pkg: pkg, Hash: "h" + file, Size: 9, MTime: 1})
		idx.Facts = append(idx.Facts, model.PackageFacts{Package: pkg,
			Symbols: []model.Symbol{{ID: d.ID, Kind: model.KindFunc, Name: name, Pkg: pkg, File: file,
				StartLine: 1, EndLine: 2, Signature: "func " + name + "()", Doc: d.Doc}},
			Docs: []model.SearchDoc{d}})
	}
	path := filepath.Join(t.TempDir(), "index.db")
	if err := Write(path, idx); err != nil {
		t.Fatal(err)
	}
	return path
}

var equal = [5]float64{1, 1, 1, 1, 1}

// ids returns the IDs of a search, in order.
func ids(t *testing.T, path, match string, weights [5]float64, limit int) string {
	t.Helper()
	hits, err := testReader(t, path).Search(match, weights, limit)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, h := range hits {
		out = append(out, string(h.Symbol.ID))
	}
	return strings.Join(out, " ")
}

// TestSearchColumns checks that a word is found in each of the five columns, stemmed, and that a hit carries
// its full symbol row and a negative score.
func TestSearchColumns(t *testing.T) {
	path := searchIndex(t)
	for _, tc := range []struct{ match, want string }{
		{`"login"`, "example.com/m/a#Login example.com/m/c#Parse"}, // name; doc
		{`"session"`, "example.com/m/a#Login"},                     // path
		{`"string"`, "example.com/m/c#Parse"},                      // signature
		{`"expire"`, "example.com/m/b#Token.Valid"},                // doc and body, stemmed
		{`"password"`, "example.com/m/a#Login"},                    // body
		{`"nothing"`, ""},
	} {
		if got := ids(t, path, tc.match, equal, 10); got != tc.want {
			t.Errorf("Search(%s) = %q, want %q", tc.match, got, tc.want)
		}
	}
	hits, err := testReader(t, path).Search(`"password"`, equal, 10)
	if err != nil {
		t.Fatal(err)
	}
	if h := hits[0]; h.Symbol.Signature != "func Login()" || h.Symbol.Doc != "checks a user" ||
		h.Symbol.File != "a/x.go" || h.Symbol.EndLine != 2 || h.Score >= 0 {
		t.Errorf("hit = %+v, want Login's full row and a negative score", h)
	}
}

// TestSearchWeights checks that the column weights decide the order, and that limit caps the hits.
func TestSearchWeights(t *testing.T) {
	path := searchIndex(t)
	// "login" is Login's name and in Parse's doc.
	if got := ids(t, path, `"login"`, [5]float64{1, 1, 1, 10, 1}, 10); got != "example.com/m/c#Parse example.com/m/a#Login" {
		t.Errorf("with doc weighted 10x: %q, want Parse first", got)
	}
	if got := ids(t, path, `"login"`, [5]float64{10, 1, 1, 1, 1}, 1); got != "example.com/m/a#Login" {
		t.Errorf("with name weighted 10x, limit 1: %q, want Login only", got)
	}
}

// TestSearchAfterVacuum checks that documents still join to their symbols after VACUUM, which may renumber a
// table's implicit rowids (the reason for symbols.num).
func TestSearchAfterVacuum(t *testing.T) {
	path := searchIndex(t)
	uri, err := fileURI(path, writerParams)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		t.Fatal(err)
	}
	// Delete the first symbol and its document so the remaining nums have a gap VACUUM could close.
	for _, q := range []string{
		`DELETE FROM symbols_fts WHERE rowid = (SELECT num FROM symbols WHERE id = 'example.com/m/a#Login')`,
		`DELETE FROM symbols WHERE id = 'example.com/m/a#Login'`,
		`VACUUM`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	db.Close()
	if got := ids(t, path, `"login"`, equal, 10); got != "example.com/m/c#Parse" {
		t.Errorf("after VACUUM: %q, want Parse", got)
	}
	if got := ids(t, path, `"expire"`, equal, 10); got != "example.com/m/b#Token.Valid" {
		t.Errorf("after VACUUM: %q, want Token.Valid", got)
	}
}

func TestReadFiles(t *testing.T) {
	path := searchIndex(t)
	r := testReader(t, path)
	got, err := r.ReadFiles([]string{"b/x.go", "gone.go", "a/x.go"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["a/x.go"].Hash != "ha/x.go" || got["b/x.go"].Pkg != "example.com/m/b" {
		t.Errorf("ReadFiles = %+v, want a/x.go and b/x.go only", got)
	}
	if none, err := r.ReadFiles(nil); err != nil || len(none) != 0 {
		t.Errorf("ReadFiles(nil) = %v, %v", none, err)
	}
}

// TestOpenSearchIndex checks that a search of a missing index or one of another schema version says to run
// compass index.
func TestOpenSearchIndex(t *testing.T) {
	path := searchIndex(t)
	uri, _ := fileURI(path, writerParams)
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE meta SET value = '2' WHERE key = 'schema_version'`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	for _, p := range []string{path, filepath.Join(t.TempDir(), "none.db")} {
		if _, err := OpenReader(p); err == nil || !strings.Contains(err.Error(), "run compass index") {
			t.Errorf("OpenReader(%s) error = %v, want one saying to run compass index", p, err)
		}
	}
}

// A reindex between reading a declaration and checking its file must not mix versions.
func TestSearchDuringReindex(t *testing.T) {
	path := searchIndex(t)
	r := testReader(t, path)
	hits, err := r.Search(`"password"`, equal, 1)
	if err != nil || len(hits) != 1 {
		t.Fatalf("search: %v, %v", hits, err)
	}
	if err := Write(path, model.Index{Module: "example.com/m"}); err != nil {
		t.Fatal(err)
	}
	h := hits[0].Symbol
	row, ok, err := r.ReadSymbol(h.ID)
	if err != nil || !ok || row != h {
		t.Fatalf("symbol after reindex: %+v, %v, %v", row, ok, err)
	}
	files, err := r.ReadFiles([]string{h.File})
	if err != nil || files[h.File].Hash != "ha/x.go" {
		t.Fatalf("file after reindex: %+v, %v", files, err)
	}
}

// A broad explore query can span more files than SQLite allows parameters in one statement.
func TestReadFilesLargeLimit(t *testing.T) {
	r := testReader(t, searchIndex(t))
	paths := make([]string, 32767)
	paths[0], paths[len(paths)-1] = "a/x.go", "b/x.go"
	files, err := r.ReadFiles(paths)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files["a/x.go"].Hash != "ha/x.go" || files["b/x.go"].Hash != "hb/x.go" {
		t.Fatalf("want files from both ends of the request, got %v", files)
	}
}

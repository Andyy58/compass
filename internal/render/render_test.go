package render

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andyy58/compass/internal/graph"
	"github.com/andyy58/compass/internal/indexer"
	"github.com/andyy58/compass/internal/model"
	"github.com/andyy58/compass/internal/query"
)

// load indexes the fixture into a temp file and builds its Snapshot.
func load(t *testing.T, name string) *graph.Snapshot {
	t.Helper()
	path := filepath.Join(t.TempDir(), "index.db")
	if _, err := indexer.Index(context.Background(), indexer.Options{Dir: filepath.Join("..", "..", "testdata", name),
		IndexPath: path}); err != nil {
		t.Fatal(err)
	}
	s, err := graph.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// answer writes what `compass <cmd> <name>` prints, an error as "error: ..." in its place.
func answer(b *strings.Builder, s *graph.Snapshot, cmd, name string, depth int, flag bool) {
	err := func() error {
		id, err := query.Resolve(s, name)
		if err != nil {
			return err
		}
		switch cmd {
		case "symbol":
			info, err := query.Symbol(s, id)
			if err != nil {
				return err
			}
			return Symbol(b, s.Module, info)
		case "callers":
			c, err := query.Callers(s, id, query.CallersOptions{Depth: depth, CallsOnly: flag})
			if err != nil {
				return err
			}
			return Calls(b, s.Module, cmd, c)
		case "callees":
			c, err := query.Callees(s, id, query.CalleesOptions{Depth: depth, Values: flag})
			if err != nil {
				return err
			}
			return Calls(b, s.Module, cmd, c)
		default:
			im, err := query.Implementations(s, id)
			if err != nil {
				return err
			}
			return Implementations(b, s.Module, im)
		}
	}()
	if err != nil {
		b.WriteString("error: " + err.Error() + "\n")
	}
}

type q struct {
	line  string // the command as typed, shown in the golden file
	cmd   string
	name  string
	depth int
	flag  bool // -calls-only for callers, -values for callees
}

func run(t *testing.T, fixture string, qs []q) string {
	s := load(t, fixture)
	var b strings.Builder
	for i, q := range qs {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("$ compass " + q.line + "\n")
		answer(&b, s, q.cmd, q.name, q.depth, q.flag)
	}
	return b.String()
}

// TestShopQueries is the four outputs on shop, the step's check first (docs/design.md § Step 6).
func TestShopQueries(t *testing.T) {
	checkGolden(t, "shop.queries.golden", run(t, "shop", []q{
		{"callers MemStore.Get", "callers", "MemStore.Get", 1, false},
		{"callers -depth 2 MemStore.Get", "callers", "MemStore.Get", 2, false},
		{"callees Server.HandleLogin", "callees", "Server.HandleLogin", 1, false},
		{"callees -depth 3 main", "callees", "main", 3, false},
		{"implementations Store", "implementations", "Store", 0, false},
		{"implementations DBStore", "implementations", "DBStore", 0, false},
		{"implementations Store.Get", "implementations", "Store.Get", 0, false},
		{"implementations MemStore.Get", "implementations", "MemStore.Get", 0, false},
		{"symbol MemStore", "symbol", "MemStore", 0, false},
		{"symbol Store.Get", "symbol", "Store.Get", 0, false},
		{"symbol Get", "symbol", "Get", 0, false},
		{"callers main", "callers", "main", 1, false},
		{"callers Token", "callers", "Token", 1, false},
		{"symbol Nope", "symbol", "Nope", 0, false},
	}))
}

// TestKindsQueries is value references on kinds, with and without their flags, and a numbered init.
func TestKindsQueries(t *testing.T) {
	checkGolden(t, "kinds.queries.golden", run(t, "kinds", []q{
		{"callers Name.String", "callers", "Name.String", 1, false},
		{"callers -calls-only Name.String", "callers", "Name.String", 1, true},
		{"callees Run", "callees", "Run", 1, false},
		{"callees -values Run", "callees", "Run", 1, true},
		{"symbol inits.init@inits/a.go#2", "symbol", "inits.init@inits/a.go#2", 0, false},
	}))
}

// checkGolden compares got with testdata/<name>, or rewrites it when UPDATE_GOLDEN=1 (make golden). On a
// mismatch it shows the first line that differs.
func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("..", "..", "testdata", name)
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v; run `make golden` to create it, then review it", err)
	}
	g, w := strings.Split(got, "\n"), strings.Split(string(want), "\n")
	for i := 0; i < len(g) || i < len(w); i++ {
		var gl, wl string
		if i < len(g) {
			gl = g[i]
		}
		if i < len(w) {
			wl = w[i]
		}
		if gl != wl {
			t.Fatalf("%s differs at line %d:\n got  %q\n want %q\n"+
				"run `make golden` if the change is intended, then review the golden diff", name, i+1, gl, wl)
		}
	}
}

// TestShort: the module path is dropped only at a package boundary.
func TestShort(t *testing.T) {
	for id, want := range map[string]string{
		"example.com/shop/auth#Store": "auth#Store",
		"example.com/shop#Main":       "#Main",
		"example.com/shopping#X":      "example.com/shopping#X",
		"other.org/x#Y":               "other.org/x#Y",
	} {
		if got := short("example.com/shop", model.SymbolID(id)); got != want {
			t.Errorf("short(%s) = %s; want %s", id, got, want)
		}
	}
}

// TestMore: the count of what the cap cut, with "+" only when there are known to be more.
func TestMore(t *testing.T) {
	hit := query.Hit{Ref: query.Ref{ID: "m/a#F", HasRow: true}, Depth: 1, Sites: []query.Site{{File: "a.go", Line: 3}}}
	of := query.Ref{ID: "m/a#G", Kind: model.KindFunc, File: "a.go", Line: 1, HasRow: true}
	for _, tc := range []struct {
		c    query.Calls
		want string
	}{
		{query.Calls{Of: of, Hits: []query.Hit{hit}, More: 3}, "  … 3 more\n"},
		{query.Calls{Of: of, Hits: []query.Hit{hit}, More: 4, MoreAtLeast: true}, "  … 4+ more\n"},
	} {
		var b strings.Builder
		if err := Calls(&b, "m", "callers", tc.c); err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(b.String(), tc.want) {
			t.Errorf("got %q; want it to end in %q", b.String(), tc.want)
		}
	}
}

// TestDispatchTarget: under an interface call, each deeper hit names the implementation it was reached through.
func TestDispatchTarget(t *testing.T) {
	ref := func(id string) query.Ref {
		return query.Ref{ID: model.SymbolID(id), Kind: model.KindMethod, HasRow: true}
	}
	site := []query.Site{{File: "a.go", Line: 1}}
	c := query.Calls{Of: query.Ref{ID: "m/a#F", Kind: model.KindFunc, File: "a.go", Line: 1, HasRow: true}, Hits: []query.Hit{
		{Ref: ref("m/a#I.M"), Depth: 1, Sites: site, Dispatch: []query.Ref{ref("m/a#A.M"), ref("m/a#B.M")}},
		{Ref: ref("m/a#X"), Depth: 2, Sites: site, Path: []model.SymbolID{"m/a#I.M", "m/a#A.M"}},
		{Ref: ref("m/a#Y"), Depth: 2, Sites: site, Path: []model.SymbolID{"m/a#I.M", "m/a#B.M"}},
	}}
	var b strings.Builder
	if err := Calls(&b, "m", "callees", c); err != nil {
		t.Fatal(err)
	}
	want := `callees of a#F (func, a.go:1)
  a#I.M  a.go:1  interface call → a#A.M, a#B.M
    a#X  a.go:1  in a#A.M
    a#Y  a.go:1  in a#B.M
`
	if b.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", b.String(), want)
	}
}

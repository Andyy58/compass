package query

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/andyy58/compass/internal/graph"
	"github.com/andyy58/compass/internal/indexer"
	"github.com/andyy58/compass/internal/model"
	"github.com/andyy58/compass/internal/store"
)

// load indexes the module at dir into a temp file and builds its Snapshot.
func load(t *testing.T, dir string) *graph.Snapshot {
	t.Helper()
	path := filepath.Join(t.TempDir(), "index.db")
	if _, err := indexer.Index(context.Background(), indexer.Options{Dir: dir, IndexPath: path}); err != nil {
		t.Fatal(err)
	}
	s, err := graph.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func fixture(name string) string { return filepath.Join("..", "..", "testdata", name) }

// show writes hits one per line: depth, ID, sites, then via, as value, dispatch and path when set.
func show(c Calls) string {
	var b strings.Builder
	for _, h := range c.Hits {
		fmt.Fprintf(&b, "%d %s", h.Depth, h.ID)
		for _, st := range h.Sites {
			fmt.Fprintf(&b, " %s:%d", st.File, st.Line)
		}
		if h.Via != "" {
			fmt.Fprintf(&b, " via %s", h.Via)
		}
		if h.AsValue {
			b.WriteString(" as-value")
		}
		for _, d := range h.Dispatch {
			fmt.Fprintf(&b, " =>%s", d.ID)
		}
		for _, p := range h.Path {
			fmt.Fprintf(&b, " <%s", p)
		}
		b.WriteByte('\n')
	}
	if c.More > 0 {
		fmt.Fprintf(&b, "more %d%s\n", c.More, map[bool]string{true: "+"}[c.MoreAtLeast])
	}
	return b.String()
}

func check(t *testing.T, what string, c Calls, err error, want string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	if got := show(c); got != want {
		t.Errorf("%s:\n%s\nwant:\n%s", what, got, want)
	}
}

// TestStepCheck is the step's check: callers of MemStore.Get is HandleLogin at handler.go:23, through the
// interface method Store.Get; at depth 2, main calls HandleLogin.
func TestStepCheck(t *testing.T) {
	s := load(t, fixture("shop"))
	c, err := Callers(s, "example.com/shop/auth#MemStore.Get", CallersOptions{})
	check(t, "callers", c, err,
		"1 example.com/shop/api#Server.HandleLogin api/handler.go:23 via example.com/shop/auth#Store.Get\n")
	c, err = Callers(s, "example.com/shop/auth#MemStore.Get", CallersOptions{Depth: 2})
	check(t, "callers depth 2", c, err,
		`1 example.com/shop/api#Server.HandleLogin api/handler.go:23 via example.com/shop/auth#Store.Get
2 example.com/shop/cmd/server#main cmd/server/main.go:12 <example.com/shop/api#Server.HandleLogin
`)
}

func TestCalleesShop(t *testing.T) {
	s := load(t, fixture("shop"))
	c, err := Callees(s, "example.com/shop/api#Server.HandleLogin", CalleesOptions{})
	check(t, "callees", c, err, `1 example.com/shop/auth#Parse api/handler.go:16
1 example.com/shop/auth#Store.Get api/handler.go:23 =>example.com/shop/auth#MemStore.Get =>example.com/shop/db#DBStore.Get
1 example.com/shop/auth#Token.Valid api/handler.go:20
`)
	c, err = Callees(s, "example.com/shop/cmd/server#main", CalleesOptions{Depth: 3})
	if err != nil {
		t.Fatal(err)
	}
	// Level 3 is what HandleLogin's callees call; the dispatch targets are walked from, not listed again.
	if got := show(c); !strings.Contains(got, "2 example.com/shop/auth#Store.Get api/handler.go:23 =>") ||
		strings.Contains(got, "3 example.com/shop/auth#MemStore.Get") {
		t.Errorf("callees of main at depth 3:\n%s", got)
	}
}

// TestValueReferences: Run takes the method value p.Left.String (line 62) and calls p.Right.String() (line 63).
func TestValueReferences(t *testing.T) {
	s := load(t, fixture("kinds"))
	str, run := model.SymbolID("example.com/kinds/uses#Name.String"), model.SymbolID("example.com/kinds/uses#Run")
	c, err := Callers(s, str, CallersOptions{})
	// Name implements Stringer, so calls to Stringer.String reach it too.
	via := `1 example.com/kinds/uses#Run uses/uses.go:64 uses/uses.go:68 via example.com/kinds/uses#Stringer.String
1 example.com/kinds/uses#Show uses/uses.go:52 via example.com/kinds/uses#Stringer.String
`
	check(t, "callers", c, err, `1 example.com/kinds/uses#Run uses/uses.go:62 as-value
1 example.com/kinds/uses#Run uses/uses.go:63
`+via)
	c, err = Callers(s, str, CallersOptions{CallsOnly: true})
	check(t, "callers, calls only", c, err, "1 example.com/kinds/uses#Run uses/uses.go:63\n"+via)
	for _, values := range []bool{false, true} {
		c, err := Callees(s, run, CalleesOptions{Values: values})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(show(c), "uses#Name.String uses/uses.go:62 as-value"); got != values {
			t.Errorf("callees of Run with values %v: value reference listed %v:\n%s", values, got, show(c))
		}
	}
}

func TestResolve(t *testing.T) {
	s := load(t, fixture("shop"))
	for name, want := range map[string]model.SymbolID{
		"example.com/shop/auth#Store.Get": "example.com/shop/auth#Store.Get", // 1
		"auth#Store.Get":                  "example.com/shop/auth#Store.Get", // 2
		"cmd/server#main":                 "example.com/shop/cmd/server#main",
		"auth.Store.Get":                  "example.com/shop/auth#Store.Get",         // 3
		"main.main":                       "example.com/shop/cmd/server#main",        // package name, not folder
		"MemStore.Get":                    "example.com/shop/auth#MemStore.Get",      // 4
		"HandleLogin":                     "example.com/shop/api#Server.HandleLogin", // 5
	} {
		if got, err := Resolve(s, name); got != want || err != nil {
			t.Errorf("Resolve(%q) = %q, %v; want %q", name, got, err, want)
		}
	}
	_, err := Resolve(s, "Get")
	var amb *AmbiguousError
	if !errors.As(err, &amb) || len(amb.Candidates) != 3 || amb.Candidates[0].ID != "example.com/shop/auth#MemStore.Get" {
		t.Errorf("Resolve(Get): %v; want three candidates sorted by ID", err)
	}
	// A numbered init's ID holds a second "#": tier 3 still finds it.
	if got, err := Resolve(load(t, fixture("kinds")), "inits.init@inits/a.go#2"); got != "example.com/kinds/inits#init@inits/a.go#2" || err != nil {
		t.Errorf("Resolve(inits.init@inits/a.go#2) = %q, %v", got, err)
	}
	var nf *NotFoundError
	for _, name := range []string{"Nope", "memstore.get", "example.com/shop/auth"} {
		if _, err := Resolve(s, name); !errors.As(err, &nf) {
			t.Errorf("Resolve(%q): %v; want not found", name, err)
		}
	}
}

// symbols writes an index of functions in the module m, with a call from each pair's first
// ID to its second, all in a/a.go at line 10+i, and builds its Snapshot. An ID with "#I." is an interface method,
// called through the interface; a second ID starting with "&" is referenced as a value, not called.
// symbolsDispatch also takes dispatch rows.
func symbols(t *testing.T, calls [][2]string) *graph.Snapshot { return symbolsDispatch(t, calls, nil) }

func symbolsDispatch(t *testing.T, calls, dispatch [][2]string) *graph.Snapshot {
	t.Helper()
	var syms []model.Symbol
	var uses []model.Use
	seen := map[string]bool{}
	for i, c := range calls {
		how := model.HowCall
		if strings.Contains(c[1], "#I.") {
			how = model.HowIfaceCall
		}
		if to, ok := strings.CutPrefix(c[1], "&"); ok {
			c[1], how = to, model.HowOther
		}
		for _, id := range c {
			if !seen[id] {
				seen[id] = true
				name := id[strings.LastIndexAny(id, "#.")+1:]
				kind := model.KindFunc
				if strings.Contains(id, "#I.") {
					kind = model.KindIfaceMethod
				}
				syms = append(syms, model.Symbol{ID: model.SymbolID(id), Kind: kind, Name: name,
					Pkg: id[:strings.IndexByte(id, '#')], File: "a/a.go", StartLine: 1, EndLine: 1})
			}
		}
		uses = append(uses, model.Use{From: model.SymbolID(c[0]), To: model.SymbolID(c[1]), File: "a/a.go",
			Line: 10 + i, How: how})
	}
	slices.SortFunc(syms, func(a, b model.Symbol) int { return strings.Compare(string(a.ID), string(b.ID)) })
	idx := model.Index{Module: "m", Root: t.TempDir(), Files: []model.File{{Path: "a/a.go", Pkg: "m/a"}},
		Packages: []model.Package{{Path: "m/a", Name: "a"}, {Path: "m/x/store", Name: "store"}, {Path: "m/y/store", Name: "store"}},
		Facts:    []model.PackageFacts{{Package: "m/a", Symbols: syms, Uses: uses}}}
	for _, d := range dispatch {
		idx.Implements = append(idx.Implements, model.Implements{Rel: model.RelDispatch, From: model.SymbolID(d[0]),
			To: model.SymbolID(d[1])})
	}
	path := filepath.Join(t.TempDir(), "index.db")
	if err := store.Write(path, idx); err != nil {
		t.Fatal(err)
	}
	s, err := graph.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// TestTiers: the first tier with a match decides, even when a vaguer tier would match something else, and a tie
// at a tier is returned as candidates rather than settled by another tier.
func TestTiers(t *testing.T) {
	// m/x/store#a.F and m/a#store.Get are vaguer-tier matches for "a.F" and "store.Get" (a method F of a type a,
	// a method Get of a type store): neither may win over, or break a tie at, a more specific tier.
	s := symbols(t, [][2]string{{"m/a#p.Q", "m/a#F"}, {"m/x/store#Get", "m/y/store#Get"},
		{"m/x/store#a.F", "m/a#store.Get"}})
	// "a.F" is tier 3 (package a, func F), though tier 4 also has an "a.F".
	if got, err := Resolve(s, "a.F"); got != "m/a#F" || err != nil {
		t.Errorf("Resolve(a.F) = %q, %v", got, err)
	}
	// "p.Q" is not tier 3 (no package p) but is tier 4: the method Q of type p.
	if got, err := Resolve(s, "p.Q"); got != "m/a#p.Q" || err != nil {
		t.Errorf("Resolve(p.Q) = %q, %v", got, err)
	}
	// "store.Get": two packages named store, so two candidates at tier 3; tier 4's unique m/a#store.Get does not
	// settle the tie.
	var amb *AmbiguousError
	if _, err := Resolve(s, "store.Get"); !errors.As(err, &amb) || len(amb.Candidates) != 2 ||
		amb.Candidates[0].ID != "m/x/store#Get" || amb.Candidates[1].ID != "m/y/store#Get" {
		t.Errorf("Resolve(store.Get): %v; want the two tier-3 candidates", err)
	}
}

// TestDepth walks a cycle a → b → c → a with a recursive r, past its length, and checks breadth-first order,
// paths, the visited set and the cap.
func TestDepth(t *testing.T) {
	calls := [][2]string{{"m/a#A", "m/a#B"}, {"m/a#B", "m/a#C"}, {"m/a#C", "m/a#A"}, {"m/a#R", "m/a#R"}, {"m/a#R", "m/a#A"}}
	s := symbols(t, calls)
	c, err := Callees(s, "m/a#A", CalleesOptions{Depth: 100})
	check(t, "callees of a cycle", c, err, `1 m/a#B a/a.go:10
2 m/a#C a/a.go:11 <m/a#B
`)
	c, err = Callers(s, "m/a#A", CallersOptions{Depth: 100})
	check(t, "callers of a cycle", c, err, `1 m/a#C a/a.go:12
1 m/a#R a/a.go:14
2 m/a#B a/a.go:11 <m/a#C
`)
	c, err = Callers(s, "m/a#R", CallersOptions{})
	check(t, "callers of a recursive function", c, err, "1 m/a#R a/a.go:13\n")

	// An interface method listed with its dispatch at level 1 is not listed again at level 2, though B calls it.
	s = symbolsDispatch(t, [][2]string{{"m/a#A", "m/a#B"}, {"m/a#A", "m/a#I.M"}, {"m/a#B", "m/a#I.M"},
		{"m/a#T.M", "m/a#C"}}, [][2]string{{"m/a#I.M", "m/a#T.M"}})
	c, err = Callees(s, "m/a#A", CalleesOptions{Depth: 2})
	check(t, "callees through an interface", c, err, `1 m/a#B a/a.go:10
1 m/a#I.M a/a.go:11 =>m/a#T.M
2 m/a#C a/a.go:13 <m/a#I.M <m/a#T.M
`)

	// An interface method taken as a value (i.M) carries its dispatch like a call does: the walk goes on from
	// T.M, though B's later call to I.M is not listed again.
	s = symbolsDispatch(t, [][2]string{{"m/a#A", "&m/a#I.M"}, {"m/a#A", "m/a#B"}, {"m/a#B", "m/a#I.M"},
		{"m/a#T.M", "m/a#C"}, {"m/a#X", "&m/a#I.M"}}, [][2]string{{"m/a#I.M", "m/a#T.M"}})
	c, err = Callees(s, "m/a#A", CalleesOptions{Depth: 3, Values: true})
	check(t, "callees through an interface method value", c, err, `1 m/a#B a/a.go:11
1 m/a#I.M a/a.go:10 as-value =>m/a#T.M
2 m/a#C a/a.go:13 <m/a#I.M <m/a#T.M
`)
	// Callers of T.M: a value reference to I.M may run T.M too, so A and X are callers as values via I.M; B's
	// interface call is a caller via I.M.
	c, err = Callers(s, "m/a#T.M", CallersOptions{})
	check(t, "callers through an interface method value", c, err, `1 m/a#A a/a.go:10 via m/a#I.M as-value
1 m/a#B a/a.go:12 via m/a#I.M
1 m/a#X a/a.go:14 via m/a#I.M as-value
`)
	c, err = Callers(s, "m/a#T.M", CallersOptions{CallsOnly: true})
	check(t, "calls only through an interface method", c, err, "1 m/a#B a/a.go:12 via m/a#I.M\n")

	// The cap: the walk stops after the level that reaches MaxResults. More is a lower bound only when a level
	// after it is known to hold a hit.
	hub := func(callers int, second, inner bool) *graph.Snapshot {
		var calls [][2]string
		for i := range callers {
			f := fmt.Sprintf("m/a#F%02d", i)
			calls = append(calls, [2]string{f, "m/a#Hub"})
			if second {
				calls = append(calls, [2]string{fmt.Sprintf("m/a#G%02d", i), f})
			}
		}
		if inner {
			calls = append(calls, [2]string{"m/a#F01", "m/a#F00"}) // a use, one level on, of a node already listed
		}
		return symbols(t, calls)
	}
	for _, tc := range []struct {
		name    string
		s       *graph.Snapshot
		depth   int
		more    int
		atLeast bool
	}{
		{"60 callers, depth 1: the crossing level is the last", hub(60, true, false), 1, 10, false},
		{"60 callers with callers, depth 2: one more found past the cut", hub(60, true, false), 2, 11, true},
		{"60 callers without callers: the next level is empty", hub(60, false, false), 5, 10, false},
		{"60 callers, one calling another: nothing new past the cut", hub(60, false, true), 5, 10, false},
		{"exactly 50 callers with callers: only the probe's hit is counted", hub(50, true, false), 2, 1, true},
		{"exactly 50 callers without callers", hub(50, false, false), 2, 0, false},
	} {
		c, err := Callers(tc.s, "m/a#Hub", CallersOptions{Depth: tc.depth})
		if err != nil {
			t.Fatal(err)
		}
		last := c.Hits[len(c.Hits)-1]
		if len(c.Hits) != MaxResults || c.More != tc.more || c.MoreAtLeast != tc.atLeast || last.Depth != 1 ||
			last.ID != "m/a#F49" {
			t.Errorf("%s: %d hits, more %d (at least %v), last %s at depth %d; want more %d (at least %v)",
				tc.name, len(c.Hits), c.More, c.MoreAtLeast, last.ID, last.Depth, tc.more, tc.atLeast)
		}
	}
}

func TestImplementations(t *testing.T) {
	s := load(t, fixture("shop"))
	for id, want := range map[model.SymbolID]string{
		"example.com/shop/auth#Store":        "implemented by example.com/shop/auth#MemStore example.com/shop/db#DBStore",
		"example.com/shop/db#DBStore":        "implements example.com/shop/auth#Store",
		"example.com/shop/auth#Store.Get":    "dispatches to example.com/shop/auth#MemStore.Get example.com/shop/db#DBStore.Get",
		"example.com/shop/auth#MemStore.Get": "dispatched from example.com/shop/auth#Store.Get",
	} {
		im, err := Implementations(s, id)
		if err != nil {
			t.Fatal(err)
		}
		got := im.Relation
		for _, r := range im.Items {
			got += " " + string(r.ID)
		}
		if got != want {
			t.Errorf("Implementations(%s) = %q; want %q", id, got, want)
		}
	}
	if _, err := Implementations(s, "example.com/shop/auth#Parse"); err == nil {
		t.Error("implementations of a func: no error")
	}
}

func TestNotAFunction(t *testing.T) {
	s := load(t, fixture("shop"))
	_, err := Callers(s, "example.com/shop/auth#Token", CallersOptions{})
	if err == nil || !strings.Contains(err.Error(), "is a struct") || !strings.Contains(err.Error(), "symbol or implementations") {
		t.Errorf("callers of a struct: %v", err)
	}
	if _, err := Callees(s, "example.com/shop/auth#Token.UserID", CalleesOptions{}); err == nil {
		t.Error("callees of a field: no error")
	}
	// An interface method has no body: callees of it points to implementations, not an empty answer.
	if _, err := Callees(s, "example.com/shop/auth#Store.Get", CalleesOptions{}); err == nil ||
		!strings.Contains(err.Error(), "try implementations") {
		t.Errorf("callees of an interface method: %v", err)
	}
}

func TestSymbol(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	if err := os.CopyFS(dir, os.DirFS(fixture("shop"))); err != nil {
		t.Fatal(err)
	}
	s := load(t, dir)
	info, err := Symbol(s, "example.com/shop/auth#Store")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"type Store interface {", "\tGet(id string) (*Token, error)", "}"}
	if info.Symbol.Doc != "Store looks up tokens by user ID." || info.Note != "" || !slices.Equal(info.Source, want) ||
		len(info.Members) != 1 || info.Members[0].ID != "example.com/shop/auth#Store.Get" {
		t.Errorf("Symbol(Store) = %+v", info)
	}
	// Members of MemStore are its field and method, not MemStore.Get's own (it has none) or another type's.
	info, err = Symbol(s, "example.com/shop/auth#MemStore")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range info.Members {
		got = append(got, string(m.ID))
	}
	if !slices.Equal(got, []string{"example.com/shop/auth#MemStore.Get", "example.com/shop/auth#MemStore.tokens"}) {
		t.Errorf("members of MemStore: %v", got)
	}
	if err := os.Remove(filepath.Join(dir, "auth", "store.go")); err != nil {
		t.Fatal(err)
	}
	info, err = Symbol(s, "example.com/shop/auth#Store")
	if err != nil || info.Source != nil || !strings.Contains(info.Note, "source not shown") {
		t.Errorf("Symbol with its file gone: %+v, %v", info, err)
	}
	// A file shorter than the declaration has changed: its lines may not be this declaration, so none are shown.
	if err := os.WriteFile(filepath.Join(dir, "auth", "store.go"), []byte("package auth\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err = Symbol(s, "example.com/shop/auth#Store")
	if err != nil || info.Source != nil || !strings.Contains(info.Note, "has changed") {
		t.Errorf("Symbol with its file cut short: %+v, %v", info, err)
	}
}

// TestSameLine: two uses of one callee on one line (f(1) + f(2)) are one site.
func TestSameLine(t *testing.T) {
	fn := func(id string) model.Symbol {
		return model.Symbol{ID: model.SymbolID(id), Kind: model.KindFunc, Name: id[strings.IndexByte(id, '#')+1:],
			Pkg: "m/a", File: "a/a.go", StartLine: 1, EndLine: 1}
	}
	use := model.Use{From: "m/a#A", To: "m/a#F", File: "a/a.go", Line: 42, How: model.HowCall}
	idx := model.Index{Module: "m", Root: t.TempDir(), Files: []model.File{{Path: "a/a.go", Pkg: "m/a"}},
		Packages: []model.Package{{Path: "m/a", Name: "a"}},
		Facts:    []model.PackageFacts{{Package: "m/a", Symbols: []model.Symbol{fn("m/a#A"), fn("m/a#F")}, Uses: []model.Use{use, use}}}}
	path := filepath.Join(t.TempDir(), "index.db")
	if err := store.Write(path, idx); err != nil {
		t.Fatal(err)
	}
	s, err := graph.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	c, err := Callees(s, "m/a#A", CalleesOptions{})
	check(t, "two calls on one line", c, err, "1 m/a#F a/a.go:42\n")
}

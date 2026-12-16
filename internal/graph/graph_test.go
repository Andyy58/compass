package graph

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/andyy58/compass/internal/indexer"
	"github.com/andyy58/compass/internal/model"
	"github.com/andyy58/compass/internal/store"
)

// load indexes the fixture testdata/<name> into a temp file and builds its Snapshot.
func load(t *testing.T, name string) *Snapshot {
	t.Helper()
	path := filepath.Join(t.TempDir(), "index.db")
	dir := filepath.Join("..", "..", "testdata", name)
	if _, err := indexer.Index(context.Background(), indexer.Options{Dir: dir, IndexPath: path}); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// node returns the node of id, failing the test if there is none.
func node(t *testing.T, s *Snapshot, id string) int32 {
	t.Helper()
	i, ok := s.Lookup(model.SymbolID(id))
	if !ok {
		t.Fatalf("no node for %s", id)
	}
	return i
}

// edges writes edges as "<other ID> <file>:<line> <how>", one per line, in the order given.
func edges(s *Snapshot, es []Edge) string {
	var b strings.Builder
	for _, e := range es {
		fmt.Fprintf(&b, "%s %s:%d %s\n", s.Node(e.Other).ID, s.File(e.File), e.Line, e.How())
	}
	return b.String()
}

// ids writes the IDs of nodes, space-separated.
func ids(s *Snapshot, nodes []int32) string {
	var out []string
	for _, i := range nodes {
		out = append(out, string(s.Node(i).ID))
	}
	return strings.Join(out, " ")
}

func TestShop(t *testing.T) {
	s := load(t, "shop")
	if s.Rows() != 20 || s.Len() != 20 {
		t.Errorf("%d nodes, %d with a row; want 20 and 20", s.Len(), s.Rows())
	}
	for i := range int32(s.Len()) {
		if s.Node(i).HasRow != (int(i) < s.Rows()) {
			t.Errorf("node %d (%s): HasRow %v with %d rows", i, s.Node(i).ID, s.Node(i).HasRow, s.Rows())
		}
	}
	if s.Module != "example.com/shop" || !filepath.IsAbs(s.Root) {
		t.Errorf("meta: module %q, root %q", s.Module, s.Root)
	}

	login := node(t, s, "example.com/shop/api#Server.HandleLogin")
	n := s.Node(login)
	if n.Kind != model.KindMethod || s.File(n.File) != "api/handler.go" ||
		n.Start != 15 || n.End != 28 || s.Node(n.Parent).ID != "example.com/shop/api#Server" ||
		n.Pkg() != "example.com/shop/api" {
		t.Errorf("HandleLogin's node: %+v", n)
	}
	// Field reads (Server.Store, Token.UserID) and a var (ErrMalformed) are not kept.
	wantOut := `example.com/shop/auth#Parse api/handler.go:16 call
example.com/shop/auth#Store.Get api/handler.go:23 iface_call
example.com/shop/auth#Token.Valid api/handler.go:20 call
`
	if got := edges(s, s.Out(login)); got != wantOut {
		t.Errorf("HandleLogin out:\n%s\nwant:\n%s", got, wantOut)
	}
	if got, want := edges(s, s.In(login)), "example.com/shop/cmd/server#main cmd/server/main.go:12 call\n"; got != want {
		t.Errorf("HandleLogin in:\n%s\nwant:\n%s", got, want)
	}

	get := node(t, s, "example.com/shop/auth#Store.Get")
	mem := node(t, s, "example.com/shop/auth#MemStore.Get")
	if got, want := ids(s, s.DispatchesTo(get)), "example.com/shop/auth#MemStore.Get example.com/shop/db#DBStore.Get"; got != want {
		t.Errorf("Store.Get dispatches to %q; want %q", got, want)
	}
	if got, want := ids(s, s.DispatchedFrom(mem)), "example.com/shop/auth#Store.Get"; got != want {
		t.Errorf("MemStore.Get dispatched from %q; want %q", got, want)
	}
	store := node(t, s, "example.com/shop/auth#Store")
	if got, want := ids(s, s.ImplementedBy(store)), "example.com/shop/auth#MemStore example.com/shop/db#DBStore"; got != want {
		t.Errorf("Store implemented by %q; want %q", got, want)
	}
	if got, want := ids(s, s.Implements(node(t, s, "example.com/shop/db#DBStore"))), "example.com/shop/auth#Store"; got != want {
		t.Errorf("DBStore implements %q; want %q", got, want)
	}

	if got, want := ids(s, s.ByQualified("MemStore.Get")), "example.com/shop/auth#MemStore.Get"; got != want {
		t.Errorf("ByQualified(MemStore.Get) = %q; want %q", got, want)
	}
	if got := ids(s, s.ByName("Get")); got != "example.com/shop/auth#MemStore.Get example.com/shop/auth#Store.Get example.com/shop/db#DBStore.Get" {
		t.Errorf("ByName(Get) = %q", got)
	}
	if got := s.PackagesNamed("main"); !slices.Equal(got, []string{"example.com/shop/cmd/server"}) {
		t.Errorf("PackagesNamed(main) = %v", got)
	}
	mirrored(t, s)
}

// mirrored checks that every outgoing edge appears once as an incoming edge of its target, with the same file,
// line and how, and nothing else does.
func mirrored(t *testing.T, s *Snapshot) {
	t.Helper()
	type key struct {
		from, to, file, line int32
		how                  model.How
	}
	count := map[key]int{}
	for i := range int32(s.Len()) {
		for _, e := range s.Out(i) {
			count[key{i, e.Other, e.File, e.Line, e.How()}]++
		}
		for _, e := range s.In(i) {
			count[key{e.Other, i, e.File, e.Line, e.How()}]--
		}
	}
	for k, c := range count {
		if c != 0 {
			t.Errorf("edge %s -> %s line %d: out and in differ by %d", s.Node(k.from).ID, s.Node(k.to).ID, k.line, c)
		}
	}
}

// TestValueReferences checks on kinds, whose other uses name 15 types, 13 structs, 13 fields, 10 vars, 7
// interfaces and one method, that exactly the method's is kept: Run's reference to the method value Name.String.
func TestValueReferences(t *testing.T) {
	s := load(t, "kinds")
	var got strings.Builder
	for i := range int32(s.Len()) {
		for _, e := range s.Out(i) {
			if e.How() == model.HowOther {
				fmt.Fprintf(&got, "%s -> %s %s:%d\n", s.Node(i).ID, s.Node(e.Other).ID, s.File(e.File), e.Line)
			}
		}
	}
	want := "example.com/kinds/uses#Run -> example.com/kinds/uses#Name.String uses/uses.go:62\n"
	if got.String() != want {
		t.Errorf("kept other uses:\n%s\nwant:\n%s", got.String(), want)
	}
	mirrored(t, s)
}

// TestRowless builds from an index whose uses and dispatch rows name IDs with no symbol row, one of them as a
// use's source, so the outgoing edges need regrouping.
func TestRowless(t *testing.T) {
	sym := func(id string, kind model.Kind) model.Symbol {
		name := id[strings.LastIndexAny(id, "#.")+1:]
		return model.Symbol{ID: model.SymbolID(id), Kind: kind, Name: name, Pkg: id[:strings.IndexByte(id, '#')],
			File: "a/a.go", StartLine: 1, EndLine: 2}
	}
	orphan := sym("m/a#T.M", model.KindMethod) // its type T has no row
	orphan.Parent = "m/a#T"
	idx := model.Index{Module: "m", Root: "/r",
		Files: []model.File{{Path: "a/a.go", Pkg: "m/a"}},
		Facts: []model.PackageFacts{{Package: "m/a",
			Symbols: []model.Symbol{sym("m/a#F", model.KindFunc), sym("m/a#G", model.KindFunc), orphan},
			Uses: []model.Use{
				{From: "m/a#F", To: "m/broken#Gone", File: "a/a.go", Line: 3, How: model.HowCall},
				{From: "m/a#F", To: "m/broken#Value", File: "a/a.go", Line: 4, How: model.HowOther},
				{From: "m/a#G", To: "m/a#F", File: "a/a.go", Line: 5, How: model.HowCall},
				{From: "m/a#Dropped", To: "m/a#G", File: "b/b.go", Line: 6, How: model.HowCall},
			}}},
		Implements: []model.Implements{{Rel: model.RelDispatch, From: "m/broken#I.M", To: "m/a#F"}},
	}
	path := filepath.Join(t.TempDir(), "index.db")
	if err := store.Write(path, idx); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	gone := node(t, s, "m/broken#Gone")
	if n := s.Node(gone); n.HasRow || n.Kind != "" || n.Parent != -1 || n.File != -1 {
		t.Errorf("rowless node: %+v", n)
	}
	if got, want := edges(s, s.In(gone)), "m/a#F a/a.go:3 call\n"; got != want {
		t.Errorf("in of a rowless target: %q; want %q", got, want)
	}
	if _, ok := s.Lookup("m/broken#Value"); ok {
		t.Error("an other use of a rowless target was kept (its kind is unknown)")
	}
	g := node(t, s, "m/a#G")
	if got, want := edges(s, s.In(g)), "m/a#Dropped b/b.go:6 call\n"; got != want {
		t.Errorf("in of G: %q; want %q", got, want)
	}
	if got, want := edges(s, s.Out(node(t, s, "m/a#Dropped"))), "m/a#G b/b.go:6 call\n"; got != want {
		t.Errorf("out of a rowless source: %q; want %q", got, want)
	}
	if got, want := ids(s, s.DispatchedFrom(node(t, s, "m/a#F"))), "m/broken#I.M"; got != want {
		t.Errorf("F dispatched from %q; want %q", got, want)
	}
	if p := s.Node(node(t, s, "m/a#T.M")).Parent; p < 0 || s.Node(p).ID != "m/a#T" || s.Node(p).HasRow {
		t.Errorf("T.M's parent is node %d; want a rowless node for m/a#T", p)
	}
	if s.Rows() != 3 {
		t.Errorf("%d nodes with a row; want 3 (rowless parents come after them)", s.Rows())
	}
	if len(s.ByName("Gone")) != 0 {
		t.Error("a rowless node is named")
	}
	mirrored(t, s)
}

package extract

import (
	"context"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"testing"

	"github.com/andyy58/compass/internal/load"
	"github.com/andyy58/compass/internal/model"
)

func loadShop(t *testing.T) load.Result {
	t.Helper()
	res, err := load.Load(context.Background(), "../../testdata/shop", []string{"./..."})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return res
}

// TestShopIDs checks that exactly shop's 20 symbols get IDs from their definitions, and that locals,
// parameters, receivers and results get none.
func TestShopIDs(t *testing.T) {
	r := newIDResolver()
	var got []string
	for _, p := range loadShop(t).Packages {
		for _, obj := range p.Pkg.TypesInfo.Defs {
			if id, ok := r.objectID(obj); ok && strings.HasPrefix(string(id), "example.com/shop/") {
				got = append(got, strings.TrimPrefix(string(id), "example.com/shop/"))
			}
		}
	}
	slices.Sort(got)
	want := []string{
		"api#Server", "api#Server.HandleLogin", "api#Server.Store",
		"auth#ErrMalformed", "auth#ErrNotFound", "auth#MemStore", "auth#MemStore.Get", "auth#MemStore.tokens",
		"auth#Parse", "auth#Store", "auth#Store.Get", "auth#Token", "auth#Token.Expires", "auth#Token.UserID",
		"auth#Token.Valid", "cmd/server#main", "db#DBStore", "db#DBStore.Get", "db#DBStore.rows", "db#New",
	}
	if !slices.Equal(got, want) {
		t.Errorf("IDs:\n got %q\nwant %q", got, want)
	}
}

// TestShopUsesResolve checks that objects api reaches in auth resolve to the same IDs as their definitions.
// Step 3's uses rely on it. (go/packages type-checks auth from source and shares it with api, so these are
// not export-data objects; TestIDShapes covers those through the standard library.)
func TestShopUsesResolve(t *testing.T) {
	var api load.Package
	for _, p := range loadShop(t).Packages {
		if p.Path == "example.com/shop/api" {
			api = p
		}
	}
	want := map[string]model.SymbolID{
		"Parse":        "example.com/shop/auth#Parse",
		"ErrMalformed": "example.com/shop/auth#ErrMalformed",
		"Valid":        "example.com/shop/auth#Token.Valid",
		"UserID":       "example.com/shop/auth#Token.UserID",
		"Store":        "example.com/shop/api#Server.Store",
		"Get":          "example.com/shop/auth#Store.Get",
	}
	counts := map[string]int{}
	r := newIDResolver()
	for ident, obj := range api.Pkg.TypesInfo.Uses {
		w, ok := want[ident.Name]
		if !ok {
			continue
		}
		if _, isType := obj.(*types.TypeName); isType {
			continue // auth.Store the type, in Server's field list
		}
		counts[ident.Name]++
		if got, ok := r.objectID(obj); !ok || got != w {
			t.Errorf("use of %s at %v: got %q, %v; want %q", ident.Name, api.Pkg.Fset.Position(ident.Pos()), got, ok, w)
		}
	}
	wantCounts := map[string]int{"Parse": 1, "ErrMalformed": 1, "Valid": 1, "UserID": 2, "Store": 1, "Get": 1}
	for name, n := range wantCounts {
		if counts[name] != n {
			t.Errorf("uses of %s: got %d, want %d", name, counts[name], n)
		}
	}
}

const shapesSrc = `package x

import (
	"go/token"
	"io"
)

type List[T any] struct{ head T }

func (l *List[T]) Push(v T) { l.head = v }

type V struct{ n int }

func (v V) Get() int   { return v.n }
func (v *V) Set(n int) { v.n = n }

type Inner struct{ Deep int }
type Outer struct{ Inner }

type B struct{ y int }
type A = B
type C B

type Early Late // declared before the struct it copies, and sorts first
type Late struct{ w int }

type I interface{ M() }

var anon struct{ Z int }
var lit interface{ L() }

func init() {}

func use() {
	var l List[int]
	l.Push(1)
	_ = l.head
	var o Outer
	_ = o.Deep
	var c C
	_ = c.y
	var el Early
	_ = el.w
	_ = anon.Z
	lit.L()
	type Local struct{ Q int }
	_ = Local{}.Q
	var e error
	_ = e.Error()
	var rd io.Reader
	rd.Read(nil)
	_ = token.Position{}.Line
	_ = io.EOF
}
`

// TestIDShapes checks the ID of each tricky declaration shape, through its definition or a use.
func TestIDShapes(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", shapesSrc, 0)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
	if _, err := (&types.Config{Importer: importer.Default()}).Check("example.com/x", fset, []*ast.File{f}, info); err != nil {
		t.Fatal(err)
	}
	// find returns the object of the n-th (from 0) identifier named name in table.
	find := func(table map[*ast.Ident]types.Object, name string, n int) types.Object {
		var ids []*ast.Ident
		for id := range table {
			if id.Name == name {
				ids = append(ids, id)
			}
		}
		slices.SortFunc(ids, func(a, b *ast.Ident) int { return int(a.Pos() - b.Pos()) })
		if n >= len(ids) {
			t.Fatalf("no identifier %s #%d", name, n)
		}
		return table[ids[n]]
	}
	tests := []struct {
		what string
		obj  types.Object
		want model.SymbolID // "" means no ID
	}{
		{"generic type", find(info.Defs, "List", 0), "example.com/x#List"},
		{"generic method def", find(info.Defs, "Push", 0), "example.com/x#List.Push"},
		{"generic field def", find(info.Defs, "head", 0), "example.com/x#List.head"},
		{"method via List[int]", find(info.Uses, "Push", 0), "example.com/x#List.Push"},
		{"field via List[int]", find(info.Uses, "head", 1), "example.com/x#List.head"},
		{"value receiver", find(info.Defs, "Get", 0), "example.com/x#V.Get"},
		{"pointer receiver", find(info.Defs, "Set", 0), "example.com/x#V.Set"},
		{"embedded field", find(info.Defs, "Inner", 1), "example.com/x#Outer.Inner"},
		{"promoted field via Outer", find(info.Uses, "Deep", 0), "example.com/x#Inner.Deep"},
		{"alias", find(info.Defs, "A", 0), "example.com/x#A"},
		{"field via type C B", find(info.Uses, "y", 0), "example.com/x#B.y"},
		{"field via type Early Late, Early first", find(info.Uses, "w", 0), "example.com/x#Late.w"},
		{"named interface method", find(info.Defs, "M", 0), "example.com/x#I.M"},
		{"anonymous struct field", find(info.Uses, "Z", 0), ""},
		{"unnamed interface method", find(info.Uses, "L", 0), ""},
		{"local type", find(info.Defs, "Local", 0), ""},
		{"local type's field", find(info.Uses, "Q", 0), ""},
		{"type parameter", find(info.Defs, "T", 0), ""},
		{"receiver", find(info.Defs, "l", 0), ""},
		{"local var", find(info.Defs, "o", 0), ""},
		{"init", find(info.Defs, "init", 0), ""},
		{"error.Error", find(info.Uses, "Error", 0), ""},
		{"universe type", find(info.Uses, "error", 0), ""},
		{"package name", find(info.Uses, "io", 0), ""},
		{"export data: interface method", find(info.Uses, "Read", 0), "io#Reader.Read"},
		{"export data: struct field", find(info.Uses, "Line", 0), "go/token#Position.Line"},
		{"export data: var", find(info.Uses, "EOF", 0), "io#EOF"},
	}
	r := newIDResolver()
	for _, tt := range tests {
		got, ok := r.objectID(tt.obj)
		if ok != (tt.want != "") || got != tt.want {
			t.Errorf("%s: got %q, %v; want %q", tt.what, got, ok, tt.want)
		}
	}
	if got := initID("example.com/x", "x/a.go", 1); got != "example.com/x#init@x/a.go" {
		t.Errorf("initID 1 = %q", got)
	}
	if got := initID("example.com/x", "x/a.go", 2); got != "example.com/x#init@x/a.go#2" {
		t.Errorf("initID 2 = %q", got)
	}
}

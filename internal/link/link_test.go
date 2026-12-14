package link

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/andyy58/compass/internal/extract"
	"github.com/andyy58/compass/internal/load"
	"github.com/andyy58/compass/internal/model"
)

// loadAll loads the module at dir; fixtures must load cleanly.
func loadAll(t *testing.T, dir string) load.Result {
	t.Helper()
	res, err := load.Load(context.Background(), dir, []string{"./..."})
	if err != nil {
		t.Fatalf("Load %s: %v", dir, err)
	}
	return res
}

// render writes rows one per line, then the count of rows dropped for an end outside the module.
func render(rows []model.Implements, external int) string {
	var b strings.Builder
	for _, r := range rows {
		fmt.Fprintf(&b, "%-13s %s → %s\n", r.Rel, r.From, r.To)
	}
	fmt.Fprintf(&b, "%d rows outside the module dropped\n", external)
	return b.String()
}

// checkGolden compares got with the golden file, or rewrites it when UPDATE_GOLDEN=1 (make golden).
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
	if got != string(want) {
		t.Fatalf("%s differs:\n got:\n%s\nwant:\n%s\nrun `make golden` if the change is intended, then review the diff",
			name, got, want)
	}
}

func TestShopGolden(t *testing.T) {
	res := loadAll(t, "../../testdata/shop")
	checkGolden(t, "shop.links.golden", render(Implements(res.Packages, res.InModule())))
}

func TestKindsGolden(t *testing.T) {
	res := loadAll(t, "../../testdata/kinds")
	checkGolden(t, "kinds.links.golden", render(Implements(res.Packages, res.InModule())))
}

// TestShopImplements is the step's check (docs/design.md § Step 4).
func TestShopImplements(t *testing.T) {
	res := loadAll(t, "../../testdata/shop")
	want := `dispatches_to example.com/shop/auth#Store.Get → example.com/shop/auth#MemStore.Get
dispatches_to example.com/shop/auth#Store.Get → example.com/shop/db#DBStore.Get
implements    example.com/shop/auth#MemStore → example.com/shop/auth#Store
implements    example.com/shop/db#DBStore → example.com/shop/auth#Store
0 rows outside the module dropped
`
	if got := render(Implements(res.Packages, res.InModule())); got != want {
		t.Errorf("shop rows:\n%s\nwant:\n%s", got, want)
	}
}

// symbolsOf extracts every package and returns the symbol rows by ID, and the uses.
func symbolsOf(res load.Result) (map[model.SymbolID]model.Symbol, []model.Use) {
	syms := map[model.SymbolID]model.Symbol{}
	var uses []model.Use
	for _, p := range res.Packages {
		facts := extract.Package(p, res.InModule())
		for _, s := range facts.Symbols {
			syms[s.ID] = s
		}
		uses = append(uses, facts.Uses...)
	}
	return syms, uses
}

// TestEndsExist checks that every row joins symbol rows of the right kinds, as extract built them: link and
// extract must give the same object the same ID.
func TestEndsExist(t *testing.T) {
	for _, dir := range []string{"../../testdata/shop", "../../testdata/kinds"} {
		res := loadAll(t, dir)
		syms, _ := symbolsOf(res)
		rows, _ := Implements(res.Packages, res.InModule())
		for _, r := range rows {
			from, to := syms[r.From], syms[r.To]
			var ok bool
			switch r.Rel {
			case model.RelImplements:
				ok = (from.Kind == model.KindStruct || from.Kind == model.KindType) && to.Kind == model.KindInterface
			case model.RelDispatch:
				ok = from.Kind == model.KindIfaceMethod && to.Kind == model.KindMethod
			}
			if !ok {
				t.Errorf("%s %s (%q) → %s (%q): ends are not symbols of the right kinds",
					r.Rel, r.From, from.Kind, r.To, to.Kind)
			}
		}
	}
}

// TestIfaceCallsJoin checks that every interface call in shop has a dispatch row starting at the method it
// calls, which is what step 6 follows.
func TestIfaceCallsJoin(t *testing.T) {
	res := loadAll(t, "../../testdata/shop")
	_, uses := symbolsOf(res)
	rows, _ := Implements(res.Packages, res.InModule())
	from := map[model.SymbolID]bool{}
	for _, r := range rows {
		if r.Rel == model.RelDispatch {
			from[r.From] = true
		}
	}
	n := 0
	for _, u := range uses {
		if u.How == model.HowIfaceCall {
			n++
			if !from[u.To] {
				t.Errorf("iface_call %s → %s at %s:%d has no dispatch row", u.From, u.To, u.File, u.Line)
			}
		}
	}
	if n == 0 {
		t.Error("shop has no iface_call uses; the test checks nothing")
	}
}

// TestBrokenCode runs the pass over code that does not compile: no panic, and nothing from the broken parts.
func TestBrokenCode(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.23\n",
		"m.go": `package m

type I interface{ M() }

type T struct{}

func (T) M() {}

func (T) M() {} // declared twice

type Bad Undefined // underlying type does not resolve

func (x *Renamed) M() {} // receiver type undefined

type J interface{ N(MissingA) }

type U struct{}

func (U) N(MissingB) {} // matches J only because both types are undefined

type Node[T any] struct{ *Node[[]T] } // method sets of this never finish expanding

type Layer = struct{ *Node[int] }

type Outer struct{ Layer } // reaches Node through an alias to an unnamed struct

type K interface{ P(int) }

type V struct{ Missing }

func (V) P(string) {} // types.Implements accepts V for K only because V embeds an undefined type

type L interface{ J } // J's undefined type, inherited

type Ring[T any] struct{ *Ring[T] } // embeds itself: finite, kept

func (Ring[T]) Len() int { return 0 }

type Lener interface{ Len() int }
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	res := loadAll(t, dir)
	var rows []model.Implements
	var external int
	done := make(chan struct{})
	go func() {
		defer close(done)
		rows, external = Implements(res.Packages, res.InModule())
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("Implements did not return: a method set is expanding forever")
	}
	want := "dispatches_to example.com/m#I.M → example.com/m#T.M\n" +
		"dispatches_to example.com/m#Lener.Len → example.com/m#Ring.Len\n" +
		"implements    example.com/m#Ring → example.com/m#Lener\n" +
		"implements    example.com/m#T → example.com/m#I\n" +
		"0 rows outside the module dropped\n"
	// Bad, Renamed, U, V, L, Node and Outer give nothing; T.M is found once; Ring is kept.
	if got := render(rows, external); got != want {
		t.Errorf("rows:\n%s\nwant:\n%s", got, want)
	}
	broken := loadAll(t, "../../testdata/broken")
	Implements(broken.Packages, broken.InModule()) // must not panic
}

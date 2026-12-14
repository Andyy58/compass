package extract

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andyy58/compass/internal/load"
	"github.com/andyy58/compass/internal/model"
)

// extractAll loads the module at dir and extracts every package, in package order.
func extractAll(t *testing.T, dir string) []model.PackageFacts {
	t.Helper()
	res, err := load.Load(context.Background(), dir, []string{"./..."})
	if err != nil {
		t.Fatalf("Load %s: %v", dir, err)
	}
	var out []model.PackageFacts
	for _, p := range res.Packages {
		if p.Status != load.StatusOK {
			t.Fatalf("%s: status %s, errors %v; fixtures must load cleanly", p.Path, p.Status, p.Errors)
		}
		out = append(out, Package(p, res.InModule()))
	}
	return out
}

// render writes facts as text: one block per symbol, with its uses, then each package's count of uses
// outside the module.
func render(facts []model.PackageFacts) string {
	var b strings.Builder
	for _, pf := range facts {
		usesFrom := map[model.SymbolID][]model.Use{}
		for _, u := range pf.Uses {
			usesFrom[u.From] = append(usesFrom[u.From], u) // keeps their sorted order
		}
		for _, s := range pf.Symbols {
			fmt.Fprintf(&b, "%s\n", s.ID)
			fmt.Fprintf(&b, "  kind %s", s.Kind)
			if s.Parent != "" {
				fmt.Fprintf(&b, "  parent %s", s.Parent)
			}
			fmt.Fprintf(&b, "\n  at   %s:%d-%d\n", s.File, s.StartLine, s.EndLine)
			fmt.Fprintf(&b, "  sig  %s\n", s.Signature)
			if s.Doc != "" {
				fmt.Fprintf(&b, "  doc  %s\n", strings.ReplaceAll(s.Doc, "\n", "\n       "))
			}
			fmt.Fprintf(&b, "  hash %s\n", s.Hash)
			for _, u := range usesFrom[s.ID] {
				fmt.Fprintf(&b, "  use  → %s  %s:%d  %s\n", u.To, u.File, u.Line, u.How)
			}
			if s.BodyWords != "" {
				fmt.Fprintf(&b, "  body %s\n", s.BodyWords)
			}
			b.WriteString("\n")
		}
		if pf.ExternalUses > 0 {
			fmt.Fprintf(&b, "%s: %d uses outside the module dropped\n\n", pf.Package, pf.ExternalUses)
		}
	}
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
	if got == string(want) {
		return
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

func TestShopGolden(t *testing.T) {
	checkGolden(t, "shop.facts.golden", render(extractAll(t, "../../testdata/shop")))
}

func TestKindsGolden(t *testing.T) {
	checkGolden(t, "kinds.facts.golden", render(extractAll(t, "../../testdata/kinds")))
}

// TestShopHas20Symbols is the step's check (docs/design.md § Step 2).
func TestShopHas20Symbols(t *testing.T) {
	n := 0
	for _, pf := range extractAll(t, "../../testdata/shop") {
		n += len(pf.Symbols)
	}
	if n != 20 {
		t.Errorf("shop has %d symbols, want 20", n)
	}
}

// TestParentsExist checks that every method's, field's and interface method's parent is itself a row.
func TestParentsExist(t *testing.T) {
	for _, dir := range []string{"../../testdata/shop", "../../testdata/kinds"} {
		facts := extractAll(t, dir)
		ids := map[model.SymbolID]bool{}
		for _, pf := range facts {
			for _, s := range pf.Symbols {
				ids[s.ID] = true
			}
		}
		for _, pf := range facts {
			for _, s := range pf.Symbols {
				if s.Parent != "" && !ids[s.Parent] {
					t.Errorf("%s: parent %s has no row", s.ID, s.Parent)
				}
			}
		}
	}
}

// TestHashTracksSource checks that a function's hash changes with its body and only with its own source.
func TestHashTracksSource(t *testing.T) {
	const src = `package m

// A is first.
func A() int { return 1 }

// B is second.
func B() int { return 2 }
`
	hashes := func(code string) map[string]string {
		dir := t.TempDir()
		write := func(name, text string) {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		write("go.mod", "module example.com/m\n\ngo 1.23\n")
		write("m.go", code)
		out := map[string]string{}
		for _, pf := range extractAll(t, dir) {
			for _, s := range pf.Symbols {
				out[s.Name] = s.Hash
			}
		}
		if len(out) != 2 {
			t.Fatalf("got symbols %v, want A and B", out)
		}
		return out
	}
	before, again := hashes(src), hashes(src)
	if before["A"] != again["A"] || before["B"] != again["B"] {
		t.Errorf("unchanged source, different hashes: %v then %v", before, again)
	}
	after := hashes(strings.Replace(src, "return 1", "return 10", 1))
	if after["A"] == before["A"] {
		t.Errorf("A's body changed but its hash did not: %s", after["A"])
	}
	if after["B"] != before["B"] {
		t.Errorf("only A changed but B's hash did: %s then %s", before["B"], after["B"])
	}
}

// TestBrokenCode extracts code a user may be in the middle of editing, and testdata/broken: no panic, every
// ID unique, every use naming both ends.
func TestBrokenCode(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.23\n",
		"m.go": `package m

type T struct{}

func (T) M() {}

func (T) M() {} // declared twice

func (x *Renamed) Do() {} // receiver type undefined

func f() int { return 0 }
func g() int { return 0 }

var A, B, C = f(), g() // more names than values

const Max = 1
const D, E = Max // one single value for two names

func pair() (int, int) { return 0, 0 }

var P, Q, R = pair() // two values for three names
`,
		"gen.go": `package m

//line gen.y:100
func G() {}
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rows := map[model.SymbolID]model.Symbol{}
	uses := map[string]bool{}
	for _, d := range []string{dir, "../../testdata/broken"} {
		res, err := load.Load(context.Background(), d, []string{"./..."})
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range res.Packages {
			facts := Package(p, res.InModule())
			for _, u := range facts.Uses {
				uses[string(u.From)+" → "+string(u.To)] = true
				if u.From == "" || u.To == "" {
					t.Errorf("%s: use with an empty end: %+v", p.Path, u)
				}
			}
			for _, s := range facts.Symbols {
				if _, dup := rows[s.ID]; dup {
					t.Errorf("%s: two rows with ID %s", p.Path, s.ID)
				}
				rows[s.ID] = s
			}
		}
	}
	if _, ok := rows["example.com/m#T.M"]; !ok {
		t.Error("T.M is missing")
	}
	// Unresolved names still give body words, so a search finds code that does not compile yet.
	if got := rows["example.com/broken/typeerr#Run"].BodyWords; got != "prase raw" {
		t.Errorf("typeerr.Run body words %q, want %q", got, "prase raw")
	}
	// A value still goes to its name when the counts don't match.
	for _, want := range []string{"example.com/m#A → example.com/m#f", "example.com/m#B → example.com/m#g",
		"example.com/m#D → example.com/m#Max"} {
		if !uses[want] {
			t.Errorf("missing use %s", want)
		}
	}
	for _, bad := range []string{"example.com/m#E → example.com/m#Max", "example.com/m#R → example.com/m#pair"} {
		if uses[bad] {
			t.Errorf("use %s, but that name has no value", bad)
		}
	}
	if !uses["example.com/m#Q → example.com/m#pair"] {
		t.Error("missing use example.com/m#Q → example.com/m#pair")
	}
	// A //line directive must not move the row's lines out of its own file.
	if g := rows["example.com/m#G"]; g.File != "gen.go" || g.StartLine != 4 {
		t.Errorf("G at %s:%d, want gen.go:4", g.File, g.StartLine)
	}
}

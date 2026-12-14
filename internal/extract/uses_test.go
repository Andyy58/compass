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

// TestHandleLoginUses is the step's check (docs/design.md § Step 3).
func TestHandleLoginUses(t *testing.T) {
	const from = "example.com/shop/api#Server.HandleLogin"
	var got []string
	for _, pf := range extractAll(t, "../../testdata/shop") {
		for _, u := range pf.Uses {
			if u.From == from {
				got = append(got, fmt.Sprintf("→ %s %s:%d %s", strings.TrimPrefix(string(u.To), "example.com/shop/"),
					strings.TrimPrefix(u.File, "api/"), u.Line, u.How))
			}
		}
	}
	want := []string{
		"→ auth#Parse handler.go:16 call",
		"→ auth#Token.Valid handler.go:20 call",
		"→ auth#ErrMalformed handler.go:21 other",
		"→ api#Server.Store handler.go:23 other",
		"→ auth#Store.Get handler.go:23 iface_call",
		"→ auth#Token.UserID handler.go:23 other",
		"→ auth#Token.UserID handler.go:27 other",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("HandleLogin uses:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestUseTargetsExist checks that every use's ends are symbol rows of the module, so the uses walk and the
// symbols walk build the same IDs.
func TestUseTargetsExist(t *testing.T) {
	for _, dir := range []string{"../../testdata/shop", "../../testdata/kinds"} {
		facts := extractAll(t, dir)
		ids := map[model.SymbolID]bool{}
		for _, pf := range facts {
			for _, s := range pf.Symbols {
				ids[s.ID] = true
			}
		}
		for _, pf := range facts {
			for _, u := range pf.Uses {
				if !ids[u.From] || !ids[u.To] {
					t.Errorf("%s: use %s → %s at %s:%d has an end with no row", pf.Package, u.From, u.To, u.File, u.Line)
				}
			}
		}
	}
}

// TestNestedModuleIsExternal checks that a module nested under the indexed one, which shares its path prefix
// but has its own go.mod, is treated as a dependency: its symbols are counted, not kept as uses.
func TestNestedModuleIsExternal(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.23\n\nrequire example.com/m/sub v0.0.0\n\n" +
			"replace example.com/m/sub => ./sub\n",
		"m.go":       "package m\n\nimport \"example.com/m/sub\"\n\nfunc Run() { sub.Run() }\n",
		"sub/go.mod": "module example.com/m/sub\n\ngo 1.23\n",
		"sub/sub.go": "package sub\n\nfunc Run() {}\n",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	res, err := load.Load(context.Background(), dir, []string{"./..."})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Packages) != 1 {
		t.Fatalf("loaded %d packages, want only example.com/m", len(res.Packages))
	}
	facts := Package(res.Packages[0], res.InModule())
	if len(facts.Uses) != 0 || facts.ExternalUses != 1 {
		t.Errorf("uses %v, %d external; want none kept and sub.Run counted", facts.Uses, facts.ExternalUses)
	}
}

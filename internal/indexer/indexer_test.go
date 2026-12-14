package indexer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andyy58/compass/internal/store"
)

// dumpOf indexes the module at dir into a temp file and returns store.Dump of it.
func dumpOf(t *testing.T, dir string) string {
	t.Helper()
	res, err := Index(context.Background(), Options{Dir: dir, IndexPath: filepath.Join(t.TempDir(), "index.db")})
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.Dump(res.IndexPath)
	if err != nil {
		t.Fatal(err)
	}
	return got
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

// TestShopGolden and TestKindsGolden check the whole index of each fixture (ARCHITECTURE.md § Testing).
func TestShopGolden(t *testing.T) {
	checkGolden(t, "shop.index.golden", dumpOf(t, "../../testdata/shop"))
}

func TestKindsGolden(t *testing.T) {
	checkGolden(t, "kinds.index.golden", dumpOf(t, "../../testdata/kinds"))
}

// TestShopUsesOfParse is the step's check (docs/design.md § Step 5), on the dump: the one use of auth.Parse.
func TestShopUsesOfParse(t *testing.T) {
	var got []string
	for _, line := range strings.Split(dumpOf(t, "../../testdata/shop"), "\n") {
		if f := strings.Split(line, " | "); len(f) == 6 && f[1] == "example.com/shop/auth#Parse" {
			got = append(got, f[0]+" | "+f[3]+" | "+f[4])
		}
	}
	if want := "example.com/shop/api#Server.HandleLogin | 16 | call"; strings.Join(got, "\n") != want {
		t.Errorf("uses of auth#Parse:\n%s\nwant:\n%s", strings.Join(got, "\n"), want)
	}
}

func TestIndexShop(t *testing.T) {
	res, err := Index(context.Background(), Options{Dir: "../../testdata/shop", IndexPath: filepath.Join(t.TempDir(), "index.db")})
	if err != nil {
		t.Fatal(err)
	}
	if got := len(res.Load.Packages); got != 4 {
		t.Errorf("got %d packages, want 4", got)
	}
	if len(res.Facts) != len(res.Load.Packages) {
		t.Fatalf("got %d facts for %d packages", len(res.Facts), len(res.Load.Packages))
	}
	for i, f := range res.Facts {
		if f.Package != res.Load.Packages[i].Path {
			t.Errorf("facts[%d] is %s, want %s", i, f.Package, res.Load.Packages[i].Path)
		}
	}
	if got := res.Symbols(); got != 20 {
		t.Errorf("got %d symbols, want 20 (docs/design.md § Step 2)", got)
	}
	if kept, external := res.Uses(); kept != 32 || external != 7 {
		t.Errorf("got %d uses (%d external dropped), want 32 (7)", kept, external)
	}
	if impl, disp := res.Links(); impl != 2 || disp != 2 || res.ExternalLinks != 0 {
		t.Errorf("got %d implements, %d dispatches (%d external), want 2, 2 (0) (docs/design.md § Step 4)",
			impl, disp, res.ExternalLinks)
	}
	if res.Elapsed <= 0 {
		t.Errorf("Elapsed = %v, want > 0", res.Elapsed)
	}
}

func TestIndexNotAModule(t *testing.T) {
	dir := t.TempDir()
	if _, err := Index(context.Background(), Options{Dir: dir, IndexPath: filepath.Join(dir, "index.db")}); err == nil {
		t.Error("Index on a folder without go.mod: got nil error")
	}
}

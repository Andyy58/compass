package indexer

import (
	"context"
	"testing"
)

func TestIndexShop(t *testing.T) {
	res, err := Index(context.Background(), Options{Dir: "../../testdata/shop"})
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
	if _, err := Index(context.Background(), Options{Dir: t.TempDir()}); err == nil {
		t.Error("Index on a folder without go.mod: got nil error")
	}
}

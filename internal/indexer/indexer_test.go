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
	if res.Elapsed <= 0 {
		t.Errorf("Elapsed = %v, want > 0", res.Elapsed)
	}
}

func TestIndexNotAModule(t *testing.T) {
	if _, err := Index(context.Background(), Options{Dir: t.TempDir()}); err == nil {
		t.Error("Index on a folder without go.mod: got nil error")
	}
}

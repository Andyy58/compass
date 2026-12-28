package query

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/andyy58/compass/internal/graph"
)

func exploreShop(t *testing.T, s *graph.Snapshot, text string, opts ExploreOptions) Explored {
	t.Helper()
	got, err := Explore(s, text, opts)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestExplore(t *testing.T) {
	s := load(t, fixture("shop"))
	got := exploreShop(t, s, "expired token", ExploreOptions{})
	if len(got.Hits) < 4 || got.Hits[0].Symbol.ID != "example.com/shop/auth#Token.Valid" {
		t.Fatalf("expired token: %+v", got.Hits)
	}
	t.Logf("expired token: %s first (%.3f), then %s (%.3f)", got.Hits[0].Symbol.ID, got.Hits[0].Score,
		got.Hits[1].Symbol.ID, got.Hits[1].Score)
	want := []string{"func (t *Token) Valid(now int64) bool {", "\treturn now < t.Expires", "}"}
	if !slices.Equal(got.Hits[0].Source, want) {
		t.Errorf("Token.Valid source: %q", got.Hits[0].Source)
	}
	for i, hit := range got.Hits {
		if hit.Stale || (hit.Source != nil) != (i < 3) {
			t.Errorf("hit %d: %+v", i, hit)
		}
	}

	got = exploreShop(t, s, "Login fails when the token is expired", ExploreOptions{Limit: 1})
	if !slices.Equal(got.Terms, []string{"login", "fails", "token", "expired"}) ||
		len(got.Hits) != 1 || got.Hits[0].Symbol.ID != "example.com/shop/auth#Token" {
		t.Errorf("stopwords and limit: %+v", got)
	}
	for _, text := range []string{"zzzzzz", "?!", ""} {
		if hits := exploreShop(t, s, text, ExploreOptions{}).Hits; len(hits) != 0 {
			t.Errorf("%q matched %+v", text, hits)
		}
	}
}

func TestExploreFreshness(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	if err := os.CopyFS(dir, os.DirFS(fixture("shop"))); err != nil {
		t.Fatal(err)
	}
	s := load(t, dir)
	const file = "auth/token.go"
	path := filepath.Join(dir, file)
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	opts := ExploreOptions{SourceLimit: 1}
	before := exploreShop(t, s, "expired token", opts)
	checkFile := func(stale bool) {
		t.Helper()
		got := exploreShop(t, s, "expired token", opts)
		if len(got.Hits) != len(before.Hits) || len(got.Hits) == 0 {
			t.Fatalf("hits: %+v", got.Hits)
		}
		// The first fresh hit gets source even if several stale hits rank above it.
		shown := false
		for i, h := range got.Hits {
			wantStale := stale && h.Symbol.File == file
			wantSource := !wantStale && !shown
			if h.Symbol != before.Hits[i].Symbol || h.Stale != wantStale || (h.Source != nil) != wantSource {
				t.Errorf("hit %d: want stale=%t source=%t, got %+v", i, wantStale, wantSource, h)
			}
			shown = shown || wantSource
		}
		if !shown {
			t.Error("expected a fresh hit outside auth/token.go")
		}
		info, err := Symbol(s, "example.com/shop/auth#Token.Valid")
		if err != nil || info.Stale != stale || (info.Source == nil) != stale ||
			(info.Note != "") != stale || info.Symbol != before.Hits[0].Symbol {
			t.Errorf("Symbol: want stale=%t, got %+v, %v", stale, info, err)
		}
	}

	touched := time.Unix(100, 0)
	if err := os.Chtimes(path, touched, touched); err != nil {
		t.Fatal(err)
	}
	checkFile(false)
	// Same size, different contents above the method. The timestamp forces a hash check.
	edited := slices.Clone(original)
	edited[2] = '!'
	if err := os.WriteFile(path, edited, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, touched, touched); err != nil {
		t.Fatal(err)
	}
	checkFile(true)
	// Move the declaration without changing a byte of the method itself.
	if err := os.WriteFile(path, append([]byte("\n"), original...), 0o644); err != nil {
		t.Fatal(err)
	}
	checkFile(true)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	checkFile(true)
}

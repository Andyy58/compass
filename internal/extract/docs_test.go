package extract

import (
	"testing"

	"github.com/andyy58/compass/internal/model"
)

// TestShopDocs checks that 14 of shop's 20 symbols get a document (not the 5 fields nor Store.Get), and the
// columns of the documents the step's check depends on.
func TestShopDocs(t *testing.T) {
	docs := map[model.SymbolID]model.SearchDoc{}
	for _, pf := range extractAll(t, "../../testdata/shop") {
		for i, d := range pf.Docs {
			if i > 0 && pf.Docs[i-1].ID >= d.ID {
				t.Errorf("%s: documents not sorted by ID at %s", pf.Package, d.ID)
			}
			docs[d.ID] = d
		}
	}
	if len(docs) != 14 {
		t.Errorf("shop has %d documents, want 14", len(docs))
	}
	for _, want := range []model.SearchDoc{
		{
			ID:        "example.com/shop/auth#Token.Valid",
			NameWords: "token valid",
			PathWords: "auth token",
			Signature: "func t token valid now int64 bool",
			Doc:       "valid reports whether the token has not expired",
			BodyWords: "now expires",
		},
		{ // a struct: its fields' signatures and comments, in ID order, after its own doc
			ID:        "example.com/shop/auth#Token",
			NameWords: "token",
			PathWords: "auth token",
			Signature: "type token struct",
			Doc:       "token is a parsed login token expires int64 unix seconds user id string",
		},
		{ // an interface: its methods' signatures
			ID:        "example.com/shop/auth#Store",
			NameWords: "store",
			PathWords: "auth store",
			Signature: "type store interface",
			Doc:       "store looks up tokens by user id get id string token error",
		},
		{ // a var: the initializer's words
			ID:        "example.com/shop/auth#ErrNotFound",
			NameWords: "err not found",
			PathWords: "auth token",
			Signature: "var err not found error",
			Doc:       "err not found is returned when a token is not stored",
			BodyWords: "errors new token not found",
		},
	} {
		if got := docs[want.ID]; got != want {
			t.Errorf("document of %s:\n got %+v\nwant %+v", want.ID, got, want)
		}
	}
}

func TestPathWords(t *testing.T) {
	for _, tc := range []struct{ dir, file, want string }{
		{"auth", "auth/token.go", "auth token"},
		{".", "main.go", "main"},
		{"internal/httpServer", "internal/httpServer/tls_config.go", "internal http server tls config"},
	} {
		if got := pathWords(tc.dir, tc.file); got != tc.want {
			t.Errorf("pathWords(%q, %q) = %q, want %q", tc.dir, tc.file, got, tc.want)
		}
	}
}

// TestWhichSymbolsGetDocs checks, on both fixtures (kinds has every kind, type included), that every symbol
// but fields and interface methods has exactly one document, and no document lacks a symbol.
func TestWhichSymbolsGetDocs(t *testing.T) {
	for _, dir := range []string{"../../testdata/shop", "../../testdata/kinds"} {
		for _, pf := range extractAll(t, dir) {
			docs := map[model.SymbolID]int{}
			for _, d := range pf.Docs {
				docs[d.ID]++
			}
			for _, s := range pf.Symbols {
				member := s.Kind == model.KindField || s.Kind == model.KindIfaceMethod
				if want := map[bool]int{false: 1, true: 0}[member]; docs[s.ID] != want {
					t.Errorf("%s (%s): %d documents, want %d", s.ID, s.Kind, docs[s.ID], want)
				}
				delete(docs, s.ID)
			}
			for id := range docs {
				t.Errorf("document %s has no symbol", id)
			}
		}
	}
}

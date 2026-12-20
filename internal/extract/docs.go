package extract

import (
	"path"
	"strings"

	"github.com/andyy58/compass/internal/model"
	"github.com/andyy58/compass/internal/words"
)

// searchDocs builds the search documents of one package's symbols (docs/design.md § Search documents). rows
// must be sorted by ID; the documents are too. dir is the package's directory relative to the repo root ("."
// for the root package), so path words leave out the module path.
//
// Fields and interface methods get no document: their signatures (name and type) and comments are added to
// their parent's Doc, in ID order. A parent is always in the same package, so a document depends on its own package only.
func searchDocs(dir string, rows []model.Symbol) []model.SearchDoc {
	members := map[model.SymbolID][]model.Symbol{}
	for _, r := range rows {
		if r.Kind == model.KindField || r.Kind == model.KindIfaceMethod {
			members[r.Parent] = append(members[r.Parent], r)
		}
	}
	var docs []model.SearchDoc
	for _, r := range rows {
		if r.Kind == model.KindField || r.Kind == model.KindIfaceMethod {
			continue
		}
		doc := r.Doc
		for _, m := range members[r.ID] {
			doc += " " + m.Signature + " " + m.Doc
		}
		docs = append(docs, model.SearchDoc{
			ID:        r.ID,
			NameWords: words.Join(parentName(r.Parent) + " " + r.Name),
			PathWords: pathWords(dir, r.File),
			Signature: words.Join(r.Signature),
			Doc:       words.Join(doc),
			BodyWords: r.BodyWords,
		})
	}
	return docs
}

// parentName returns the type name of a parent ID (pkg#Token → Token), or "" for no parent.
func parentName(parent model.SymbolID) string {
	_, name, _ := strings.Cut(string(parent), "#")
	return name
}

// pathWords returns the words of a package directory and a file's base name: "auth", "auth/token.go" →
// "auth token". The root package's directory, ".", has no letters and so adds none.
func pathWords(dir, file string) string {
	return words.Join(dir + " " + strings.TrimSuffix(path.Base(file), ".go"))
}

package query

import (
	"strings"

	"github.com/andyy58/compass/internal/graph"
	"github.com/andyy58/compass/internal/model"
	"github.com/andyy58/compass/internal/store"
	"github.com/andyy58/compass/internal/words"
)

// ExploreOptions bounds the ranked results and how many fresh hits include source.
type ExploreOptions struct {
	Limit       int // 0 or less means 20
	SourceLimit int // 0 or less means 3
}

// Explored keeps hits in rank order, including those whose files have changed.
type Explored struct {
	Terms []string // words.Query terms in order of first appearance
	Hits  []ExploreHit
}

// ExploreHit is a matching declaration with its indexed metadata.
type ExploreHit struct {
	Symbol model.Symbol
	Score  float64  // BM25, lower is better
	Stale  bool     // indexed line numbers cannot be trusted
	Source []string // nil for stale hits, unreadable source or hits beyond SourceLimit
}

// Explore finds declarations matching any of the search terms, best first, breaking ties by ID.
// Text without terms returns no hits and no error. Only fresh hits count toward SourceLimit.
func Explore(s *graph.Snapshot, text string, opts ExploreOptions) (Explored, error) {
	out := Explored{Terms: words.Query(text)}
	if len(out.Terms) == 0 {
		return out, nil
	}
	if opts.Limit <= 0 {
		opts.Limit = 20
	}
	if opts.SourceLimit <= 0 {
		opts.SourceLimit = 3
	}

	// Terms contain only letters and digits. Quote each so words like OR stay literal.
	match := `"` + strings.Join(out.Terms, `" OR "`) + `"`
	weights := [5]float64{5, 1, 2, 3, 1} // name, path, signature, doc, body
	r, err := store.OpenReader(s.IndexPath)
	if err != nil {
		return Explored{}, err
	}
	hits, err := r.Search(match, weights, opts.Limit)
	if err != nil {
		r.Close()
		return Explored{}, err
	}
	seen := make(map[string]bool)
	var paths []string
	for _, h := range hits {
		name := h.Symbol.File
		if !seen[name] {
			paths = append(paths, name)
			seen[name] = true
		}
	}
	files, err := r.ReadFiles(paths)
	r.Close()
	if err != nil {
		return Explored{}, err
	}
	checked := make(map[string]checkedFile)
	for _, h := range hits {
		row := h.Symbol
		f, ok := checked[row.File]
		if !ok {
			f = checkFile(s.Root, files[row.File], opts.SourceLimit > 0)
			checked[row.File] = f
		}
		hit := ExploreHit{Symbol: row, Score: h.Score, Stale: f.note != ""}
		if !hit.Stale && opts.SourceLimit > 0 {
			hit.Source, _ = source(f.data, row.StartLine, row.EndLine)
			opts.SourceLimit--
		}
		out.Hits = append(out.Hits, hit)
	}
	return out, nil
}

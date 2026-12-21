package store

import (
	"database/sql"

	"github.com/andyy58/compass/internal/model"
)

// Hit is one search result: the full symbol row and its BM25 score (lower is better; FTS5 scores are negative).
type Hit struct {
	Symbol model.Symbol // BodyWords is not stored and stays ""
	Score  float64
}

// Search runs one full-text query on the index at path and returns up to limit hits, best first, ties broken
// by symbol ID. match is an FTS5 MATCH expression (the caller quotes the words); weights are bm25's column
// weights, in symbols_fts's declared order: name_words, path_words, signature, doc, body_words. It reads inside
// one read transaction, after the schema version check (OpenReader).
func Search(path, match string, weights [5]float64, limit int) ([]Hit, error) {
	r, err := OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var hits []Hit
	err = r.each("symbols_fts", `SELECT s.id, s.kind, s.name, s.parent, s.pkg, s.file, s.start_line, s.end_line,
		s.signature, s.doc, s.hash, bm25(symbols_fts, ?, ?, ?, ?, ?) AS score
		FROM symbols_fts JOIN symbols s ON s.num = symbols_fts.rowid
		WHERE symbols_fts MATCH ?
		ORDER BY score, s.id
		LIMIT ?`, func(rows *sql.Rows) error {
		var h Hit
		s := &h.Symbol
		if err := rows.Scan(&s.ID, &s.Kind, &s.Name, &s.Parent, &s.Pkg, &s.File, &s.StartLine, &s.EndLine,
			&s.Signature, &s.Doc, &s.Hash, &h.Score); err != nil {
			return err
		}
		hits = append(hits, h)
		return nil
	}, weights[0], weights[1], weights[2], weights[3], weights[4], match, limit)
	if err != nil {
		return nil, err
	}
	return hits, nil
}

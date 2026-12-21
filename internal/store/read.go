package store

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"

	"github.com/andyy58/compass/internal/model"
)

// Reader reads one version of the index, row by row, for building the in-memory graph: it streams each table to
// a callback in a fixed order and never returns a whole table, so its caller can build as rows arrive without
// holding them all (decisions.md, 2026-12-14). Everything it reads comes from one read transaction, so a write
// running meanwhile is seen whole or not at all. Close it promptly: a checkpoint cannot pass an open reader.
type Reader struct {
	path string
	db   *sql.DB
	tx   *sql.Tx
}

// Meta is what the meta table says about the index.
type Meta struct {
	Module string // module path from go.mod
	Root   string // absolute repo root the stored paths are relative to
}

// OpenReader opens the index at path for reading. A missing file and an index written with another schema
// version are refused with a message saying to run compass index; a SQLite file that is not an index is refused.
func OpenReader(path string) (*Reader, error) {
	db, err := openReadOnly(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("store: no index at %s: run compass index", path)
	}
	if err != nil {
		return nil, err
	}
	tx, err := db.Begin()
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("store: read %s: %w", path, err)
	}
	r := &Reader{path: path, db: db, tx: tx}
	if err := checkVersion(tx, path); err != nil {
		r.Close()
		return nil, err
	}
	return r, nil
}

// Close ends the read transaction and closes the database.
func (r *Reader) Close() error {
	r.tx.Rollback() // read only: nothing to commit
	return r.db.Close()
}

// Meta returns the module path and the repo root.
func (r *Reader) Meta() (Meta, error) {
	var m Meta
	err := r.tx.QueryRow(`SELECT
		(SELECT value FROM meta WHERE key = 'module'),
		(SELECT value FROM meta WHERE key = 'root')`).Scan(&m.Module, &m.Root)
	if err != nil {
		return Meta{}, fmt.Errorf("store: read meta of %s: %w", r.path, err)
	}
	return m, nil
}

// Files calls fn with every file row, sorted by path.
func (r *Reader) Files(fn func(model.File) error) error {
	return r.each("files", `SELECT path, pkg, hash, size, mtime FROM files ORDER BY path`,
		func(rows *sql.Rows) error {
			var f model.File
			if err := rows.Scan(&f.Path, &f.Pkg, &f.Hash, &f.Size, &f.MTime); err != nil {
				return err
			}
			return fn(f)
		})
}

// Packages calls fn with every package row, sorted by path, without its errors.
func (r *Reader) Packages(fn func(model.Package) error) error {
	return r.each("packages", `SELECT path, name, dir, status FROM packages ORDER BY path`,
		func(rows *sql.Rows) error {
			var p model.Package
			if err := rows.Scan(&p.Path, &p.Name, &p.Dir, &p.Status); err != nil {
				return err
			}
			return fn(p)
		})
}

// Symbols calls fn with every symbol, sorted by ID, without its signature, doc and hash: those are read for
// one symbol at a time, by the query that shows them, and are most of a row's bytes.
func (r *Reader) Symbols(fn func(model.Symbol) error) error {
	return r.each("symbols", `SELECT id, kind, name, parent, pkg, file, start_line, end_line
		FROM symbols ORDER BY id`,
		func(rows *sql.Rows) error {
			var s model.Symbol
			if err := rows.Scan(&s.ID, &s.Kind, &s.Name, &s.Parent, &s.Pkg, &s.File, &s.StartLine,
				&s.EndLine); err != nil {
				return err
			}
			return fn(s)
		})
}

// Uses calls fn with every use, sorted by from_id, then to_id, file, line and how: a symbol's outgoing uses
// arrive together, in a fixed order.
func (r *Reader) Uses(fn func(model.Use) error) error {
	return r.each("uses", `SELECT from_id, to_id, file, line, how FROM uses
		ORDER BY from_id, to_id, file, line, how`,
		func(rows *sql.Rows) error {
			var u model.Use
			if err := rows.Scan(&u.From, &u.To, &u.File, &u.Line, &u.How); err != nil {
				return err
			}
			return fn(u)
		})
}

// Implements calls fn with every implements and dispatches_to row, sorted by rel, from_id, to_id.
func (r *Reader) Implements(fn func(model.Implements) error) error {
	return r.each("implements", `SELECT rel, from_id, to_id FROM implements ORDER BY rel, from_id, to_id`,
		func(rows *sql.Rows) error {
			var im model.Implements
			if err := rows.Scan(&im.Rel, &im.From, &im.To); err != nil {
				return err
			}
			return fn(im)
		})
}

// each runs query with args and calls scan once per row. An error from scan, and so from the caller's callback, stops the
// scan and is returned with the table named.
func (r *Reader) each(table, query string, scan func(*sql.Rows) error, args ...any) error {
	rows, err := r.tx.Query(query, args...)
	if err != nil {
		return fmt.Errorf("store: read %s of %s: %w", table, r.path, err)
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return fmt.Errorf("store: read %s of %s: %w", table, r.path, err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: read %s of %s: %w", table, r.path, err)
	}
	return nil
}

// ReadSymbol returns the full row of the symbol id (signature, doc and hash included), and false if there is
// none. It is for showing one symbol, not for walking: the Snapshot leaves these columns in SQLite.
func ReadSymbol(path string, id model.SymbolID) (model.Symbol, bool, error) {
	db, err := openReadOnly(path)
	if err != nil {
		return model.Symbol{}, false, err
	}
	defer db.Close()
	s := model.Symbol{ID: id}
	err = db.QueryRow(`SELECT kind, name, parent, pkg, file, start_line, end_line, signature, doc, hash
		FROM symbols WHERE id = ?`, string(id)).Scan(&s.Kind, &s.Name, &s.Parent, &s.Pkg, &s.File, &s.StartLine,
		&s.EndLine, &s.Signature, &s.Doc, &s.Hash)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Symbol{}, false, nil
	}
	if err != nil {
		return model.Symbol{}, false, fmt.Errorf("store: read symbol %s of %s: %w", id, path, err)
	}
	return s, true, nil
}

// ReadFiles returns the stored rows of the given files (paths relative to the repo root), keyed by path. A
// path with no row is left out. It is for checking whether results are stale; it reads inside one read
// transaction, after the schema version check (OpenReader).
func ReadFiles(path string, files []string) (map[string]model.File, error) {
	out := map[string]model.File{}
	if len(files) == 0 {
		return out, nil
	}
	r, err := OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	args := make([]any, len(files))
	for i, f := range files {
		args[i] = f
	}
	err = r.each("files", `SELECT path, pkg, hash, size, mtime FROM files WHERE path IN (?`+
		strings.Repeat(", ?", len(files)-1)+`)`, func(rows *sql.Rows) error {
		var f model.File
		if err := rows.Scan(&f.Path, &f.Pkg, &f.Hash, &f.Size, &f.MTime); err != nil {
			return err
		}
		out[f.Path] = f
		return nil
	}, args...)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// checkVersion refuses a database that is not an index, and an index written with another schema version with
// a message saying to run compass index. It runs inside the read transaction the reads that follow use.
func checkVersion(tx *sql.Tx, path string) error {
	var version string
	if err := tx.QueryRow(`SELECT value FROM meta WHERE key = 'schema_version'`).Scan(&version); err != nil {
		return fmt.Errorf("store: %s is not a compass index: %w", path, err)
	}
	if version != strconv.Itoa(SchemaVersion) {
		return fmt.Errorf("store: %s has schema version %s, this compass reads %d: run compass index",
			path, version, SchemaVersion)
	}
	return nil
}

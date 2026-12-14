package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver

	"github.com/andyy58/compass/internal/model"
)

// DefaultPath returns where the index of the repo at root lives: the user's cache folder (on macOS
// ~/Library/Caches), then compass, then the first 16 hex characters of the SHA-256 of root's absolute path.
// It is outside the repo so it never shows in git status or M4's file watcher (ARCHITECTURE.md § Data on disk).
func DefaultPath(root string) (string, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(abs))
	return filepath.Join(cache, "compass", hex.EncodeToString(sum[:])[:16], "index.db"), nil
}

// Write writes idx as a new index at path, replacing any index there in one step: readers see the old file or
// the new one, never half of either. The rows go to a uniquely named temp file beside path in one transaction,
// which is then renamed over path; on any error the temp file is removed and path is left as it was.
//
// The journal is SQLite's default rollback journal, never WAL: journal and WAL files are found by the database's
// name, so renaming over a database that readers have open in WAL mode can corrupt it (docs/decisions.md,
// 2026-12-14). Nothing writes path in place, so its readers can open it immutable.
func Write(path string, idx model.Index) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "index-*.db.tmp")
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	name := tmp.Name()
	tmp.Close()
	defer func() {
		if err != nil {
			os.Remove(name)
			os.Remove(name + "-journal")
		}
	}()
	uri, err := fileURI(name, "")
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return fmt.Errorf("store: open %s: %w", name, err)
	}
	db.SetMaxOpenConns(1) // one connection, so the pragma below holds for every statement
	if err := fill(db, idx); err != nil {
		db.Close()
		return fmt.Errorf("store: write %s: %w", path, err)
	}
	if err := db.Close(); err != nil {
		return fmt.Errorf("store: close %s: %w", name, err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

// fill creates the tables, inserts every row in one transaction, then builds the indexes.
func fill(db *sql.DB, idx model.Index) error {
	if _, err := db.Exec(`PRAGMA journal_mode = DELETE`); err != nil {
		return err
	}
	if _, err := db.Exec(tables); err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	if err := insertAll(tx, idx); err != nil {
		tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	_, err = db.Exec(createIndexes)
	return err
}

// insertAll inserts idx's rows into the tables, one prepared statement per table.
func insertAll(tx *sql.Tx, idx model.Index) error {
	meta, err := tx.Prepare(`INSERT INTO meta VALUES (?, ?)`)
	if err != nil {
		return err
	}
	defer meta.Close()
	for _, kv := range [][2]string{
		{"schema_version", strconv.Itoa(SchemaVersion)},
		{"module", idx.Module},
		{"root", idx.Root},
		{"indexed_at", idx.IndexedAt.UTC().Format(time.RFC3339Nano)},
	} {
		if _, err := meta.Exec(kv[0], kv[1]); err != nil {
			return err
		}
	}
	pkgs, err := tx.Prepare(`INSERT INTO packages VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer pkgs.Close()
	for _, p := range idx.Packages {
		errs, err := json.Marshal(append([]string{}, p.Errors...)) // [] rather than null when there are none
		if err != nil {
			return err
		}
		if _, err := pkgs.Exec(p.Path, p.Name, p.Dir, p.Status, string(errs)); err != nil {
			return fmt.Errorf("package %s: %w", p.Path, err)
		}
	}
	files, err := tx.Prepare(`INSERT INTO files VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer files.Close()
	for _, f := range idx.Files {
		if _, err := files.Exec(f.Path, f.Pkg, f.Hash, f.Size, f.MTime); err != nil {
			return fmt.Errorf("file %s: %w", f.Path, err)
		}
	}
	syms, err := tx.Prepare(`INSERT INTO symbols VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer syms.Close()
	uses, err := tx.Prepare(`INSERT INTO uses VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer uses.Close()
	for _, pf := range idx.Facts {
		for _, s := range pf.Symbols {
			if _, err := syms.Exec(s.ID, s.Kind, s.Name, s.Parent, s.Pkg, s.File, s.StartLine, s.EndLine,
				s.Signature, s.Doc, s.Hash); err != nil {
				return fmt.Errorf("symbol %s: %w", s.ID, err)
			}
		}
		for _, u := range pf.Uses {
			if _, err := uses.Exec(u.From, u.To, u.File, u.Line, u.How, pf.Package); err != nil {
				return fmt.Errorf("use %s -> %s: %w", u.From, u.To, err)
			}
		}
	}
	impls, err := tx.Prepare(`INSERT INTO implements VALUES (?, ?, ?)`)
	if err != nil {
		return err
	}
	defer impls.Close()
	for _, r := range idx.Implements {
		if _, err := impls.Exec(r.Rel, r.From, r.To); err != nil {
			return fmt.Errorf("implements %s -> %s: %w", r.From, r.To, err)
		}
	}
	return nil
}

// fileURI returns path as an absolute "file:" URI. Only this form reaches SQLite intact: the driver cuts a plain
// name at its first '?', so a folder named "a?b" would open "a" (Driver.Open), and it drops SQLite's own URI
// parameters (mode, immutable) from a plain name.
func fileURI(path, query string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs), RawQuery: query}
	return u.String(), nil
}

// openReadOnly opens the index at path for reading only. immutable=1 tells SQLite the file never changes while
// open, which holds because Write only ever renames a new file over it: no locks, no journal check, no side
// files.
func openReadOnly(path string) (*sql.DB, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("store: %w", err) // mode=ro would fail later with a vaguer message
	}
	uri, err := fileURI(path, "mode=ro&immutable=1")
	if err != nil {
		return nil, err
	}
	return sql.Open("sqlite", uri)
}

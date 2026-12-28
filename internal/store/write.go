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
	"strings"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver

	"github.com/andyy58/compass/internal/model"
)

// DefaultPath returns where the index of the repo at root lives: the user's cache folder (on macOS
// ~/Library/Caches), then compass, then the first 16 hex characters of the SHA-256 of root's absolute path with
// symlinks resolved.
// It is outside the repo so it never shows in git status or M4's file watcher (ARCHITECTURE.md § Data on disk).
func DefaultPath(root string) (string, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real // one repo reached by two spellings (a symlinked folder, /tmp on macOS) gets one index
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(abs))
	return filepath.Join(cache, "compass", hex.EncodeToString(sum[:])[:16], "index.db"), nil
}

// writerParams open the index for writing: WAL, so readers keep reading while a write runs; the write lock
// taken when a transaction begins (immediate), so two writers queue rather than fail on a lock upgrade; and a
// second writer waits up to 5 s for the first.
const writerParams = "_busy_timeout=5000&_journal_mode=WAL&_txlock=immediate"

// Write makes the index at path hold idx, updating the file in place in one transaction: readers see the
// previous index or this one, never a mix, and a failure rolls back to the previous index. The file is never
// deleted or renamed, since readers may hold it open (docs/decisions.md, 2026-12-14). A missing file is created;
// an existing index of any schema version is rebuilt; any other SQLite file with tables is refused.
func Write(path string, idx model.Index) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	uri, err := fileURI(path, writerParams)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return fmt.Errorf("store: open %s: %w", path, err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("store: write %s: %w", path, err)
	}
	if err := writeAll(tx, idx); err != nil {
		tx.Rollback()
		return fmt.Errorf("store: write %s: %w", path, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: write %s: %w", path, err)
	}
	return db.Close()
}

// writeAll replaces everything in the index with idx. A full write throws every row away, so it drops the
// tables and recreates them, inserts, and builds the indexes last, which on x/tools is about twice as fast as
// replacing package by package with the indexes in place. It is all one transaction, so readers still see old
// or new, and a schema version mismatch needs nothing more.
func writeAll(tx *sql.Tx, idx model.Index) error {
	if err := dropTables(tx); err != nil {
		return err
	}
	if _, err := tx.Exec(tables); err != nil {
		return err
	}
	for _, pf := range idx.Facts {
		if err := insertPackage(tx, pf); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(indexes); err != nil {
		return err
	}
	return insertGlobal(tx, idx)
}

// dropTables drops every table of an existing index. A file with tables but no meta.schema_version is not an
// index, and is refused rather than emptied: --index may name any file.
func dropTables(tx *sql.Tx) error {
	rows, err := tx.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		return err
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		names = append(names, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(names) == 0 {
		return nil
	}
	var version string
	if err := tx.QueryRow(`SELECT value FROM meta WHERE key = 'schema_version'`).Scan(&version); err != nil {
		return fmt.Errorf("not a compass index (no meta.schema_version), not overwriting it: %w", err)
	}
	for _, name := range names {
		// IF EXISTS: dropping an FTS5 table also drops its shadow tables, which are listed too.
		if _, err := tx.Exec(`DROP TABLE IF EXISTS "` + strings.ReplaceAll(name, `"`, `""`) + `"`); err != nil {
			return err
		}
	}
	return nil
}

// replacePackage replaces one package's rows with pf's: its search documents (by its symbols' num), its symbols
// (by pkg) and its uses (by owner_pkg). It is the update M3 runs, in one transaction, for each package that
// changed; the indexes on pkg and owner_pkg keep it from scanning the tables.
func replacePackage(tx *sql.Tx, pf model.PackageFacts) error {
	if _, err := tx.Exec(`DELETE FROM symbols_fts WHERE rowid IN (SELECT num FROM symbols WHERE pkg = ?)`,
		pf.Package); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM symbols WHERE pkg = ?`, pf.Package); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM uses WHERE owner_pkg = ?`, pf.Package); err != nil {
		return err
	}
	return insertPackage(tx, pf)
}

// insertPackage inserts pf's symbols, their search documents and pf's uses. A document's rowid is the num its
// symbol was given; a document whose symbol is not in pf is an error.
func insertPackage(tx *sql.Tx, pf model.PackageFacts) error {
	nums := make(map[model.SymbolID]int64, len(pf.Symbols))
	if len(pf.Symbols) > 0 {
		syms, err := tx.Prepare(`INSERT INTO symbols (id, kind, name, parent, pkg, file, start_line, end_line,
			signature, doc, hash) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer syms.Close()
		for _, s := range pf.Symbols {
			res, err := syms.Exec(s.ID, s.Kind, s.Name, s.Parent, s.Pkg, s.File, s.StartLine, s.EndLine,
				s.Signature, s.Doc, s.Hash)
			if err != nil {
				return fmt.Errorf("symbol %s: %w", s.ID, err)
			}
			if nums[s.ID], err = res.LastInsertId(); err != nil {
				return fmt.Errorf("symbol %s: %w", s.ID, err)
			}
		}
	}
	if len(pf.Docs) > 0 {
		docs, err := tx.Prepare(`INSERT INTO symbols_fts (rowid, name_words, path_words, signature, doc,
			body_words) VALUES (?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer docs.Close()
		for _, d := range pf.Docs {
			num, ok := nums[d.ID]
			if !ok {
				return fmt.Errorf("search document %s: no symbol of that ID in package %s", d.ID, pf.Package)
			}
			if _, err := docs.Exec(num, d.NameWords, d.PathWords, d.Signature, d.Doc, d.BodyWords); err != nil {
				return fmt.Errorf("search document %s: %w", d.ID, err)
			}
		}
	}
	if len(pf.Uses) > 0 {
		uses, err := tx.Prepare(`INSERT INTO uses VALUES (?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer uses.Close()
		for _, u := range pf.Uses {
			if _, err := uses.Exec(u.From, u.To, u.File, u.Line, u.How, pf.Package); err != nil {
				return fmt.Errorf("use %s -> %s: %w", u.From, u.To, err)
			}
		}
	}
	return nil
}

// insertGlobal inserts the whole-index rows: meta, packages, files and implements.
func insertGlobal(tx *sql.Tx, idx model.Index) error {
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

// openReadOnly opens the index at path for reading only. Writes happen in place, so a reader sees a consistent
// version only inside one read transaction: run each query (or Dump's set of queries) in one, and keep it short,
// since a checkpoint cannot pass an open reader and the WAL grows meanwhile. A reader may wait up to 5 s for a
// lock while a writer finishes a checkpoint.
func openReadOnly(path string) (*sql.DB, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("store: %w", err) // mode=ro would fail later with a vaguer message
	}
	uri, err := fileURI(path, "mode=ro&_busy_timeout=5000")
	if err != nil {
		return nil, err
	}
	return sql.Open("sqlite", uri)
}

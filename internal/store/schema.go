package store

// SchemaVersion is written to meta.schema_version. Write rebuilds an index whatever version it finds, dropping
// and recreating the tables in place (never the file); a reader that finds another number must ask for a rebuild.
// There are no migrations, because the index is a cache. Bump it with any change to the tables or indexes.
const SchemaVersion = 3

// tables creates every table; indexes adds their indexes once the rows are in. There are no foreign keys: an
// edge may point at an ID that has no row (docs/design.md § Design rules). Text columns hold empty strings
// rather than NULL. uses has no key: identical rows are allowed, one per occurrence.
//
// symbols.num exists only for symbols_fts to link to: a search document's rowid is its symbol's num. It is an
// INTEGER PRIMARY KEY because VACUUM may renumber the implicit rowid of a table without one (decisions.md,
// 2026-12-16). It is assigned on insert, never leaves store, and is not dumped. symbols_fts is contentless: it
// holds the inverted index of each document's words (model.SearchDoc), not the text.
const tables = `
CREATE TABLE meta (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TABLE packages (
	path   TEXT PRIMARY KEY,
	name   TEXT NOT NULL,
	dir    TEXT NOT NULL,
	status TEXT NOT NULL,
	errors TEXT NOT NULL -- JSON array of strings
);
CREATE TABLE files (
	path  TEXT PRIMARY KEY,
	pkg   TEXT NOT NULL,
	hash  TEXT NOT NULL,
	size  INTEGER NOT NULL,
	mtime INTEGER NOT NULL -- Unix nanoseconds
);
CREATE TABLE symbols (
	num        INTEGER PRIMARY KEY,
	id         TEXT NOT NULL UNIQUE,
	kind       TEXT NOT NULL,
	name       TEXT NOT NULL,
	parent     TEXT NOT NULL,
	pkg        TEXT NOT NULL,
	file       TEXT NOT NULL,
	start_line INTEGER NOT NULL,
	end_line   INTEGER NOT NULL,
	signature  TEXT NOT NULL,
	doc        TEXT NOT NULL,
	hash       TEXT NOT NULL
);
CREATE TABLE uses (
	from_id   TEXT NOT NULL,
	to_id     TEXT NOT NULL,
	file      TEXT NOT NULL,
	line      INTEGER NOT NULL,
	how       TEXT NOT NULL,
	owner_pkg TEXT NOT NULL
);
CREATE TABLE implements (
	rel     TEXT NOT NULL,
	from_id TEXT NOT NULL,
	to_id   TEXT NOT NULL
);
CREATE VIRTUAL TABLE symbols_fts USING fts5(
	name_words, path_words, signature, doc, body_words,
	tokenize = 'porter unicode61', content = '', contentless_delete = 1
);
`

// Edges are indexed both ways, so one row answers "what does A use" and "who uses B"; symbols.pkg and
// uses.owner_pkg are indexed so replacePackage finds a package's rows without scanning the tables.
const indexes = `
CREATE INDEX symbols_pkg ON symbols (pkg);
CREATE INDEX uses_owner ON uses (owner_pkg);
CREATE INDEX uses_from ON uses (from_id);
CREATE INDEX uses_to ON uses (to_id);
CREATE INDEX implements_from ON implements (from_id);
CREATE INDEX implements_to ON implements (to_id);
`

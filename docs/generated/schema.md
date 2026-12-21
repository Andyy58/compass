# Index schema

Generated from [internal/store/schema.go](../../internal/store/schema.go) by `make golden`; do not edit.
A test fails when this file and schema.go disagree. What the tables mean is in
[docs/design.md](../design.md) § Step 5 and § The data.

Schema version: **3**

## Tables

```sql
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
```

## Indexes

Created after the rows are inserted.

```sql
CREATE INDEX symbols_pkg ON symbols (pkg);
CREATE INDEX uses_owner ON uses (owner_pkg);
CREATE INDEX uses_from ON uses (from_id);
CREATE INDEX uses_to ON uses (to_id);
CREATE INDEX implements_from ON implements (from_id);
CREATE INDEX implements_to ON implements (to_id);
```

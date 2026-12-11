package store

import (
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

// TestFTS5 checks that the SQLite driver supports what explore's search needs: FTS5, the porter
// tokenizer, and bm25() with column weights. If it fails, the storage choice in docs/decisions.md needs
// revisiting before anything is built on it.
func TestFTS5(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1) // each connection to ":memory:" is its own database

	_, err = db.Exec(`CREATE VIRTUAL TABLE fts USING fts5(id UNINDEXED, name_words, doc, tokenize = 'porter unicode61')`)
	if err != nil {
		t.Fatalf("FTS5 is not compiled into modernc.org/sqlite; the storage choice in docs/decisions.md needs revisiting: %v", err)
	}
	for _, r := range [][3]string{
		{"auth#Token.Valid", "token valid", "Valid reports whether the token has not expired."},
		{"auth#Parse", "parse", "Parse turns user:expiry into a Token for login."},
		{"api#Server.HandleLogin", "server handle login", "HandleLogin checks a raw token and returns the stored user ID."},
	} {
		if _, err := db.Exec(`INSERT INTO fts (id, name_words, doc) VALUES (?, ?, ?)`, r[0], r[1], r[2]); err != nil {
			t.Fatalf("inserting into an FTS5 table failed: %v", err)
		}
	}

	// first returns the id of the best-ranked row for match, ordered by the given bm25 expression.
	first := func(rank, match string) string {
		t.Helper()
		var id string
		err := db.QueryRow(`SELECT id FROM fts WHERE fts MATCH ? ORDER BY `+rank+` LIMIT 1`, match).Scan(&id)
		if err != nil {
			t.Fatalf("MATCH %q ORDER BY %s failed: %v", match, rank, err)
		}
		return id
	}

	if got := first("bm25(fts)", "expired OR token"); got != "auth#Token.Valid" {
		t.Errorf("OR query ranked by bm25 put %q first, want auth#Token.Valid (the only row with the rare word); explore's ranking cannot rely on bm25", got)
	}
	if got := first("bm25(fts)", "expires"); got != "auth#Token.Valid" {
		t.Errorf("MATCH expires found %q, want auth#Token.Valid (doc says \"expired\"); the porter tokenizer is not stemming", got)
	}

	// bm25 takes one weight per declared column, UNINDEXED ones included: (id, name_words, doc).
	// "login" is in HandleLogin's name_words and only in Parse's doc, so the weights decide the order.
	if got := first("bm25(fts, 0.0, 5.0, 1.0)", "login"); got != "api#Server.HandleLogin" {
		t.Errorf("with name_words weighted 5x, %q ranked first, want api#Server.HandleLogin (name hit); bm25 column weights do not work", got)
	}
	if got := first("bm25(fts, 0.0, 1.0, 5.0)", "login"); got != "auth#Parse" {
		t.Errorf("with doc weighted 5x, %q ranked first, want auth#Parse (doc hit); bm25 column weights do not work", got)
	}
}

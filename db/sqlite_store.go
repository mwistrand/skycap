package db

import "database/sql"

// SQLiteStore implements Store on top of a database/sql connection
// pool. It works with any driver that speaks SQLite's SQL dialect, so it
// is shared by both the sqlite (modernc.org/sqlite) and sqlcipher
// (mutecomm/go-sqlcipher) adapters — the drivers differ but the schema
// and queries are identical.
type SQLiteStore struct {
	db *sql.DB
}

// NewSQLiteStore creates a new SQLiteStore. The caller should have already
// opened a *sql.DB via OpenSQLite or OpenSQLCipher and called Migrate on it.
// Prefer db.New for production code paths.
func NewSQLiteStore(db *sql.DB) *SQLiteStore {
	return &SQLiteStore{db: db}
}

// compile-time check
var _ Store = (*SQLiteStore)(nil)

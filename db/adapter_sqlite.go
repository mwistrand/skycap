package db

import (
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite"
)

// OpenSQLite opens an unencrypted SQLite database at the given DSN (file
// path or ":memory:"), enables WAL mode and foreign key enforcement. Uses
// the pure-Go modernc.org/sqlite driver, so no CGO is required.
//
// The pool is pinned to a single connection. PRAGMA foreign_keys is
// connection-scoped: in a multi-conn pool only the conn that ran the
// pragma below would enforce FKs, and `database/sql` opens additional
// conns lazily on contention. SQLite serialises writes anyway and the
// Store contract is documented as single-goroutine, so the practical
// cost is modest; the alternative (driver-specific DSN pragmas, or
// re-issuing the pragma on every checkout) is far more error-prone.
func OpenSQLite(dsn string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db.SetMaxOpenConns(1)

	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		db.Close()
		return nil, fmt.Errorf("enable WAL mode: %w", err)
	}

	if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
		db.Close()
		return nil, fmt.Errorf("enable foreign keys: %w", err)
	}

	// Match the SQLCipher DSN's _pragma_busy_timeout=5000. Without it,
	// cross-process contention (a second skycap instance, an external
	// sqlite3 CLI session) surfaces as SQLITE_BUSY immediately rather
	// than a brief stall.
	if _, err := db.Exec("PRAGMA busy_timeout=5000"); err != nil {
		db.Close()
		return nil, fmt.Errorf("set busy_timeout: %w", err)
	}

	return db, nil
}

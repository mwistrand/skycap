//go:build sqlcipher

package db

import (
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"

	_ "github.com/mutecomm/go-sqlcipher/v4"
)

// SQLCipherEnabled reports whether this build includes SQLCipher support.
const SQLCipherEnabled = true

// OpenSQLCipher opens an encrypted SQLite database at the given path using
// the supplied hex-encoded key (64 hex chars = 256 bits).
//
// The key is passed in the DSN via `_pragma_key` so the driver applies it
// during connection setup, before reading the database header. (Setting
// PRAGMA key after sql.Open fails because the driver inspects the file
// header on first connection, and encrypted bytes look like "file is not
// a database".) After open, a probe query forces decryption of page 1 so
// a wrong key surfaces immediately rather than on the first user query.
//
// Errors returned by this function are scrubbed of the key material in
// case the underlying driver embeds the DSN in its error strings.
func OpenSQLCipher(path, hexKey string) (*sql.DB, error) {
	filename, err := databaseURI(path)
	if err != nil {
		return nil, err
	}

	if err := validateHexKey(hexKey); err != nil {
		return nil, err
	}

	keyParam := url.QueryEscape(fmt.Sprintf("x'%s'", hexKey))
	dsn := fmt.Sprintf("%s?_pragma_key=%s&_pragma_cipher_page_size=4096&_pragma_busy_timeout=5000", filename, keyParam)

	scrub := func(err error) error {
		if err == nil {
			return nil
		}
		msg := err.Error()
		msg = strings.ReplaceAll(msg, hexKey, "[redacted]")
		msg = strings.ReplaceAll(msg, keyParam, "[redacted]")
		return errors.New(msg)
	}

	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, fmt.Errorf("open encrypted database: %w", scrub(err))
	}
	// Pin to one connection so the PRAGMA foreign_keys statement below
	// (which is connection-scoped) actually applies to every query, not
	// just whichever conn the pool happened to open first. See OpenSQLite
	// for the longer rationale. The SQLCipher key, page size, and busy
	// timeout don't need this guard — they ride along in the DSN and the
	// driver applies them on every new connection.
	db.SetMaxOpenConns(1)

	if _, err := db.Exec("SELECT count(*) FROM sqlite_master"); err != nil {
		db.Close()
		return nil, fmt.Errorf("verify encryption key (database may be unencrypted, corrupt, or key is wrong): %w", scrub(err))
	}

	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		db.Close()
		return nil, fmt.Errorf("enable WAL mode: %w", scrub(err))
	}

	if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
		db.Close()
		return nil, fmt.Errorf("enable foreign keys: %w", scrub(err))
	}

	return db, nil
}

// validateHexKey enforces SQLCipher's 256-bit raw key format: 64 hex
// characters. A short or non-hex key is silently zero-padded by SQLCipher
// (weakening the cipher) so we refuse it up front instead.
func validateHexKey(hexKey string) error {
	if len(hexKey) != 64 {
		return fmt.Errorf("encryption key must be 64 hex characters, got %d", len(hexKey))
	}
	if _, err := hex.DecodeString(hexKey); err != nil {
		return errors.New("encryption key must be valid hex")
	}
	return nil
}

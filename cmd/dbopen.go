package cmd

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/mwistrand/skycap/config"
	"github.com/mwistrand/skycap/db"
)

// sqliteHeader is the 16-byte magic prefix of every unencrypted SQLite
// database file. SQLCipher overwrites this region with ciphertext, so
// its presence is a reliable signal that we have a plaintext file.
const sqliteHeader = "SQLite format 3\x00"

// openStore opens the storage backend selected by the global config and
// returns the underlying *sql.DB (caller must Close) and a Store.
//
// For the sqlcipher backend this also: (a) refuses early when the build
// lacks SQLCipher support, (b) refuses to mis-open an existing plaintext
// database as encrypted (which would otherwise look like a "wrong key"
// error to the user), and only then (c) provisions the encryption key
// from the OS keychain. The keychain prompt on macOS pops a system
// dialog on first run, so we avoid triggering it on builds that cannot
// use the key anyway.
func openStore(cfg *config.GlobalConfig) (*sql.DB, db.Store, error) {
	path, err := dbPath()
	if err != nil {
		return nil, nil, err
	}

	backend := db.Backend(cfg.ResolveStorageBackend())
	storeCfg := db.Config{Backend: backend, Path: path}

	if backend == db.BackendSQLCipher {
		if !db.SQLCipherEnabled {
			return nil, nil, errors.New(`storage backend "sqlcipher" is selected but this skycap build does not include SQLCipher support; set [storage] backend = "sqlite" in your config (or SKYCAP_STORAGE_BACKEND=sqlite), or use a build that enables SQLCipher`)
		}
		if err := refuseIfPlaintextDB(path); err != nil {
			return nil, nil, err
		}
		key, err := db.EnsureEncryptionKey()
		if err != nil {
			return nil, nil, fmt.Errorf("encryption key: %w", err)
		}
		storeCfg.Key = key
	}

	return db.New(storeCfg)
}

// refuseIfPlaintextDB returns an actionable error when the file at path
// is an unencrypted SQLite database. Without this check, the sqlcipher
// adapter would attempt to decrypt the plaintext header and return
// "verify encryption key (database may be unencrypted, corrupt, or key
// is wrong)" — accurate but unhelpful to a user upgrading from a
// previous version where the default was plain sqlite.
func refuseIfPlaintextDB(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect database file: %w", err)
	}
	defer f.Close()

	var header [16]byte
	if _, err := io.ReadFull(f, header[:]); err != nil {
		// Truncated or empty file — let the encrypted open path report it.
		return nil
	}
	if string(header[:]) == sqliteHeader {
		return fmt.Errorf(`existing database at %s is plaintext SQLite, but the sqlcipher backend is configured.
Either keep using it unencrypted (set [storage] backend = "sqlite" in your config), or
back up and remove the file to start fresh with encryption enabled`, path)
	}
	return nil
}

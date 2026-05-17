package db

import (
	"database/sql"
	"errors"
	"fmt"
)

// Backend identifies which database driver the factory should open.
type Backend string

const (
	// BackendSQLite opens an unencrypted SQLite database. Pure-Go, no CGO.
	BackendSQLite Backend = "sqlite"
	// BackendSQLCipher opens an encrypted SQLCipher database. Requires
	// the `sqlcipher` build tag and CGO.
	BackendSQLCipher Backend = "sqlcipher"
)

// Config selects and configures the storage backend.
type Config struct {
	// Backend selects the driver. Required.
	Backend Backend
	// Path is the on-disk database file. Required for both backends.
	Path string
	// Key is the hex-encoded encryption key. Required for BackendSQLCipher.
	Key string
}

// New opens the database with the configured backend, runs migrations,
// and returns the underlying *sql.DB and a Store. Callers must Close the
// returned *sql.DB when done.
func New(cfg Config) (*sql.DB, Store, error) {
	if cfg.Path == "" {
		return nil, nil, errors.New("db: Path is required")
	}

	var (
		d   *sql.DB
		err error
	)
	switch cfg.Backend {
	case BackendSQLite:
		d, err = OpenSQLite(cfg.Path)
	case BackendSQLCipher:
		if cfg.Key == "" {
			return nil, nil, errors.New("db: sqlcipher backend requires an encryption key")
		}
		d, err = OpenSQLCipher(cfg.Path, cfg.Key)
	default:
		return nil, nil, fmt.Errorf("db: unknown backend %q (use %q or %q)", cfg.Backend, BackendSQLite, BackendSQLCipher)
	}
	if err != nil {
		return nil, nil, err
	}

	if err := Migrate(d); err != nil {
		d.Close()
		return nil, nil, fmt.Errorf("migrate: %w", err)
	}

	return d, NewSQLiteStore(d), nil
}

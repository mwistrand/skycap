package db

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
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
//
// Before applying any pending migration to an existing database, a
// consistent snapshot is written to <dir>/backups/skycap.db.v<N>.bak
// (where N is the pre-migration version). This gives users a recovery
// path if a future migration corrupts data or if they need to roll back
// to an older skycap.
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
		var filename string
		filename, err = databaseURI(cfg.Path)
		if err != nil {
			return nil, nil, err
		}
		d, err = OpenSQLite(filename)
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

	if err := backupBeforeMigrate(d, cfg.Path); err != nil {
		d.Close()
		return nil, nil, fmt.Errorf("pre-migration backup: %w", err)
	}

	if err := Migrate(d); err != nil {
		d.Close()
		return nil, nil, fmt.Errorf("migrate: %w", err)
	}

	return d, NewSQLiteStore(d), nil
}

// databaseURI keeps filename punctuation out of SQLite and driver option parsing.
func databaseURI(path string) (string, error) {
	if path == ":memory:" {
		return path, nil
	}
	if strings.IndexByte(path, 0) >= 0 {
		return "", errors.New("invalid database filename")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	name := filepath.ToSlash(abs)
	if !strings.HasPrefix(name, "/") {
		name = "/" + name
	}
	return (&url.URL{Scheme: "file", Path: name}).String(), nil
}

// backupBeforeMigrate snapshots the database before pending migrations
// mutate it, writing to <dir>/backups/skycap.db.v<N>.bak where N is the
// pre-migration version.
//
// It backs up only when Migrate will actually apply a step: a populated
// database whose version is within the supported range and behind the
// target. Fresh installs (user_version == 0), databases already at or
// beyond the target, and below-baseline databases (which Migrate rejects
// without touching) are skipped, as is :memory:.
//
// The snapshot is taken with VACUUM INTO, which reads a transactionally
// consistent image of the live database into a single self-contained
// file — no WAL/SHM sidecars to reconcile. For SQLCipher the image is
// encrypted with the same key and readable with it. An existing backup
// at the target path is left untouched, so a crash-and-retry never
// overwrites the pristine pre-migration copy.
func backupBeforeMigrate(d *sql.DB, path string) error {
	if path == "" || path == ":memory:" {
		return nil
	}

	current, err := readUserVersion(d)
	if err != nil {
		return err
	}
	if current < migrations[0].Version || current >= schemaVersion() {
		return nil
	}

	backupDir := filepath.Join(filepath.Dir(path), "backups")
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return fmt.Errorf("create backup dir: %w", err)
	}
	backupPath := filepath.Join(backupDir, fmt.Sprintf("skycap.db.v%d.bak", current))

	if _, err := os.Stat(backupPath); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("stat backup: %w", err)
	}

	if _, err := d.Exec("VACUUM INTO ?", backupPath); err != nil {
		return fmt.Errorf("snapshot to %s: %w", backupPath, err)
	}
	// VACUUM INTO writes with whatever umask the process started under
	// (typically 0o644 → world-readable). The directory is locked down at
	// 0o700, but on a multi-user box the backup itself could still leak —
	// a plain-SQLite snapshot is a verbatim copy of every product the
	// user has ever talked about. Explicit chmod tightens that to
	// owner-only and matches the directory's intent.
	if err := os.Chmod(backupPath, 0o600); err != nil {
		return fmt.Errorf("chmod backup %s: %w", backupPath, err)
	}
	return nil
}

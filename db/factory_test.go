package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNew_RequiresPath(t *testing.T) {
	_, _, err := New(Config{Backend: BackendSQLite})
	if err == nil {
		t.Fatal("expected error for missing path, got nil")
	}
	if !strings.Contains(err.Error(), "Path") {
		t.Errorf("error should mention Path, got: %v", err)
	}
}

func TestNew_SQLCipherRequiresKey(t *testing.T) {
	_, _, err := New(Config{Backend: BackendSQLCipher, Path: ":memory:"})
	if err == nil {
		t.Fatal("expected error for missing key, got nil")
	}
	if !strings.Contains(err.Error(), "encryption key") {
		t.Errorf("error should mention encryption key, got: %v", err)
	}
}

func TestNew_RejectsUnknownBackend(t *testing.T) {
	_, _, err := New(Config{Backend: "redis", Path: ":memory:"})
	if err == nil {
		t.Fatal("expected error for unknown backend, got nil")
	}
	if !strings.Contains(err.Error(), "unknown backend") {
		t.Errorf("error should mention unknown backend, got: %v", err)
	}
}

func TestNew_SQLiteHappyPath(t *testing.T) {
	d, store, err := New(Config{Backend: BackendSQLite, Path: ":memory:"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer d.Close()

	if store == nil {
		t.Fatal("expected non-nil store")
	}
	assertTablesExist(t, d)
	assertUserVersion(t, d, schemaVersion())
}

// TestNew_BackupOnPendingMigration verifies that an existing database
// with pending migrations gets a snapshot under
// <dir>/backups/skycap.db.v<N>.bak before any schema change runs, that
// the snapshot is a usable pre-migration database, and that user data
// survives the migration.
func TestNew_BackupOnPendingMigration(t *testing.T) {
	dir := t.TempDir()
	dbFile := filepath.Join(dir, "skycap.db")

	// Seed: a baseline-v2 database with one row of real data.
	seed, _, err := New(Config{Backend: BackendSQLite, Path: dbFile})
	if err != nil {
		t.Fatalf("seed New: %v", err)
	}
	if _, err := seed.Exec(
		"INSERT INTO products (id, slug, name) VALUES (?, ?, ?)",
		"p1", "preserve-me", "Preserve",
	); err != nil {
		t.Fatalf("seed insert: %v", err)
	}
	preVersion := schemaVersion()
	if err := seed.Close(); err != nil {
		t.Fatalf("close seed: %v", err)
	}

	// Add a synthetic forward migration so the next New() has pending
	// work to do. schemaVersion() now reports preVersion+1.
	orig := migrations
	migrations = append([]Migration{}, migrations...)
	migrations = append(migrations, Migration{
		Version: preVersion + 1,
		Up: func(tx *sql.Tx) error {
			_, err := tx.Exec("ALTER TABLE products ADD COLUMN notes TEXT")
			return err
		},
	})
	t.Cleanup(func() { migrations = orig })

	d, _, err := New(Config{Backend: BackendSQLite, Path: dbFile})
	if err != nil {
		t.Fatalf("New (with pending migration): %v", err)
	}
	defer d.Close()

	// Backup file is labelled with the pre-migration version.
	backupPath := filepath.Join(dir, "backups", fmt.Sprintf("skycap.db.v%d.bak", preVersion))
	info, err := os.Stat(backupPath)
	if err != nil {
		t.Fatalf("backup file at %s missing: %v", backupPath, err)
	}
	if info.Size() == 0 {
		t.Errorf("backup file is empty")
	}

	// The backup is a usable rollback target, not just a file that
	// exists: reopen it and confirm it holds the pre-migration schema and
	// data.
	backup, err := OpenSQLite(backupPath)
	if err != nil {
		t.Fatalf("reopen backup: %v", err)
	}
	defer backup.Close()
	assertUserVersion(t, backup, preVersion)
	var backupName string
	if err := backup.QueryRow("SELECT name FROM products WHERE id = 'p1'").Scan(&backupName); err != nil {
		t.Fatalf("read product from backup: %v", err)
	}
	if backupName != "Preserve" {
		t.Errorf("backup product name = %q, want %q", backupName, "Preserve")
	}
	// The snapshot predates the migration, so its column must be absent.
	if _, err := backup.Exec("UPDATE products SET notes = 'x'"); err == nil {
		t.Error("backup should predate the 'notes' column added by the migration")
	}

	// User data survived the migration.
	var name string
	if err := d.QueryRow("SELECT name FROM products WHERE id = 'p1'").Scan(&name); err != nil {
		t.Fatalf("read preserved product: %v", err)
	}
	if name != "Preserve" {
		t.Errorf("product name = %q, want %q", name, "Preserve")
	}

	// New column from the synthetic migration is usable.
	if _, err := d.Exec("UPDATE products SET notes = 'after' WHERE id = 'p1'"); err != nil {
		t.Errorf("write new column: %v", err)
	}

	assertUserVersion(t, d, schemaVersion())
}

// TestNew_BackupFileIsOwnerOnly guards S7. VACUUM INTO writes through
// the process umask, which is 0o022 on most Unix boxes — so without an
// explicit chmod the snapshot would land world-readable. A plain-SQLite
// backup of a Skycap database is a verbatim copy of every product,
// feature, and conversation the user has ever recorded; it must inherit
// the same owner-only access the dir already enforces.
func TestNew_BackupFileIsOwnerOnly(t *testing.T) {
	dir := t.TempDir()
	dbFile := filepath.Join(dir, "skycap.db")

	// Same seed pattern as TestNew_BackupOnPendingMigration: open once,
	// then append a synthetic migration so the second open snapshots.
	seed, _, err := New(Config{Backend: BackendSQLite, Path: dbFile})
	if err != nil {
		t.Fatalf("seed New: %v", err)
	}
	preVersion := schemaVersion()
	if err := seed.Close(); err != nil {
		t.Fatalf("close seed: %v", err)
	}

	orig := migrations
	migrations = append([]Migration{}, migrations...)
	migrations = append(migrations, Migration{
		Version: preVersion + 1,
		Up: func(tx *sql.Tx) error {
			_, err := tx.Exec("ALTER TABLE products ADD COLUMN notes TEXT")
			return err
		},
	})
	t.Cleanup(func() { migrations = orig })

	d, _, err := New(Config{Backend: BackendSQLite, Path: dbFile})
	if err != nil {
		t.Fatalf("New (with pending migration): %v", err)
	}
	defer d.Close()

	backupPath := filepath.Join(dir, "backups", fmt.Sprintf("skycap.db.v%d.bak", preVersion))
	info, err := os.Stat(backupPath)
	if err != nil {
		t.Fatalf("backup file at %s missing: %v", backupPath, err)
	}
	// Mask off type bits and assert owner-only. Anything wider than 0o600
	// means the snapshot is readable by group/others on a multi-user box.
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("backup file mode = %#o, want %#o — VACUUM INTO inherits the umask; chmod is the fix", mode, 0o600)
	}
}

// TestNew_NoBackupOnFreshInstall verifies the factory does not create
// a backup file when there is no prior data to lose.
func TestNew_NoBackupOnFreshInstall(t *testing.T) {
	dir := t.TempDir()
	dbFile := filepath.Join(dir, "skycap.db")

	d, _, err := New(Config{Backend: BackendSQLite, Path: dbFile})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer d.Close()

	backupDir := filepath.Join(dir, "backups")
	if _, err := os.Stat(backupDir); !os.IsNotExist(err) {
		t.Errorf("backups dir should not exist on fresh install, got err=%v", err)
	}
}

// TestNew_NoBackupWhenAlreadyAtTarget verifies the factory does not
// create a backup when the database is already at schemaVersion (no
// migration will run, so there is no risk to mitigate).
func TestNew_NoBackupWhenAlreadyAtTarget(t *testing.T) {
	dir := t.TempDir()
	dbFile := filepath.Join(dir, "skycap.db")

	d1, _, err := New(Config{Backend: BackendSQLite, Path: dbFile})
	if err != nil {
		t.Fatalf("first New: %v", err)
	}
	if err := d1.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// Second open with no schema changes pending.
	d2, _, err := New(Config{Backend: BackendSQLite, Path: dbFile})
	if err != nil {
		t.Fatalf("second New: %v", err)
	}
	defer d2.Close()

	backupDir := filepath.Join(dir, "backups")
	if _, err := os.Stat(backupDir); !os.IsNotExist(err) {
		t.Errorf("backups dir should not exist when DB is already at target version, got err=%v", err)
	}
}

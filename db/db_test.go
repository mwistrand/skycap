package db

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
)

func TestOpenSQLite(t *testing.T) {
	db, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite(:memory:) failed: %v", err)
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		t.Fatalf("Ping failed: %v", err)
	}
}

func TestMigrate(t *testing.T) {
	db, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite failed: %v", err)
	}
	defer db.Close()

	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	// Calling Migrate again is a no-op.
	if err := Migrate(db); err != nil {
		t.Fatalf("Second Migrate failed: %v", err)
	}

	assertTablesExist(t, db)
	assertUserVersion(t, db, schemaVersion())
}

// TestMigrate_RefusesLegacyBelowBaseline guards against silently
// rebuilding a database produced by a pre-baseline skycap. The new
// migration path is non-destructive; a legacy file must be handled
// by the user (back up + remove), not wiped.
func TestMigrate_RefusesLegacyBelowBaseline(t *testing.T) {
	if migrations[0].Version <= 1 {
		t.Skip("no pre-baseline version exists to simulate")
	}

	db, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite failed: %v", err)
	}
	defer db.Close()

	if _, err := db.Exec("PRAGMA user_version = 1"); err != nil {
		t.Fatalf("seed user_version: %v", err)
	}

	err = Migrate(db)
	if err == nil {
		t.Fatal("expected error for pre-baseline schema, got nil")
	}
	if !strings.Contains(err.Error(), "back up") {
		t.Errorf("error should guide user to back up and remove the file, got: %v", err)
	}
}

// TestMigrate_RefusesFutureVersion guards against an older skycap
// silently downgrading or corrupting a database written by a newer
// binary.
func TestMigrate_RefusesFutureVersion(t *testing.T) {
	db, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite failed: %v", err)
	}
	defer db.Close()

	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", schemaVersion()+1)); err != nil {
		t.Fatalf("seed user_version: %v", err)
	}

	err = Migrate(db)
	if err == nil {
		t.Fatal("expected error for newer schema, got nil")
	}
	if !strings.Contains(err.Error(), "upgrade skycap") {
		t.Errorf("error should suggest upgrading skycap, got: %v", err)
	}
}

// TestMigrate_PreservesDataAcrossSteps swaps in a synthetic extra
// migration to verify the framework applies pending steps in order
// while preserving previously stored rows. This is the regression test
// for the old destructive path, where Migrate dropped and recreated
// every table on any version mismatch.
func TestMigrate_PreservesDataAcrossSteps(t *testing.T) {
	db, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite failed: %v", err)
	}
	defer db.Close()

	if err := Migrate(db); err != nil {
		t.Fatalf("baseline Migrate failed: %v", err)
	}

	if _, err := db.Exec(
		"INSERT INTO products (id, slug, name) VALUES (?, ?, ?)",
		"p1", "test", "Test",
	); err != nil {
		t.Fatalf("seed product: %v", err)
	}

	// Append a synthetic migration that adds a nullable column. This is
	// the canonical shape of a forward-only, non-destructive change.
	syntheticVersion := schemaVersion() + 1
	orig := migrations
	migrations = append([]Migration{}, migrations...)
	migrations = append(migrations, Migration{
		Version: syntheticVersion,
		Up: func(tx *sql.Tx) error {
			_, err := tx.Exec("ALTER TABLE products ADD COLUMN notes TEXT")
			return err
		},
	})
	t.Cleanup(func() { migrations = orig })

	// Re-run with the new migration appended. schemaVersion() now
	// reports the synthetic version, so Migrate applies the new step.
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate with synthetic step failed: %v", err)
	}

	// Data survived.
	var name string
	if err := db.QueryRow("SELECT name FROM products WHERE id = 'p1'").Scan(&name); err != nil {
		t.Fatalf("read seeded product: %v", err)
	}
	if name != "Test" {
		t.Errorf("product name = %q, want %q", name, "Test")
	}

	// New column is usable.
	if _, err := db.Exec("UPDATE products SET notes = 'after-migration' WHERE id = 'p1'"); err != nil {
		t.Errorf("write new column: %v", err)
	}

	assertUserVersion(t, db, syntheticVersion)
}

// TestMigrate_FailingUpRollsBack verifies the atomicity guarantee: when
// a pending step's Up fails, earlier steps stay committed, the failing
// step leaves no partial schema change, and user_version reflects the
// last step that succeeded.
func TestMigrate_FailingUpRollsBack(t *testing.T) {
	db, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite failed: %v", err)
	}
	defer db.Close()

	if err := Migrate(db); err != nil {
		t.Fatalf("baseline Migrate failed: %v", err)
	}

	base := schemaVersion()
	orig := migrations
	migrations = append([]Migration{}, migrations...)
	// First synthetic step succeeds.
	migrations = append(migrations, Migration{
		Version: base + 1,
		Up: func(tx *sql.Tx) error {
			_, err := tx.Exec("ALTER TABLE products ADD COLUMN step_one TEXT")
			return err
		},
	})
	// Second step makes a schema change then fails; the change must not
	// survive the rollback.
	migrations = append(migrations, Migration{
		Version: base + 2,
		Up: func(tx *sql.Tx) error {
			if _, err := tx.Exec("ALTER TABLE products ADD COLUMN step_two TEXT"); err != nil {
				return err
			}
			return fmt.Errorf("synthetic failure")
		},
	})
	t.Cleanup(func() { migrations = orig })

	err = Migrate(db)
	if err == nil {
		t.Fatal("expected Migrate to fail on the second step, got nil")
	}
	if !strings.Contains(err.Error(), "synthetic failure") {
		t.Errorf("error should wrap the Up failure, got: %v", err)
	}

	// First step committed: its column and version are present.
	if _, err := db.Exec("UPDATE products SET step_one = 'ok'"); err != nil {
		t.Errorf("first step's column should exist after commit: %v", err)
	}
	assertUserVersion(t, db, base+1)

	// Failing step rolled back: its column is absent.
	if _, err := db.Exec("UPDATE products SET step_two = 'no'"); err == nil {
		t.Error("second step's column should not exist after rollback")
	}
}

// TestCascadeDeleteThroughFKs verifies schema-level cascade: deleting a
// product must cascade through features, sessions, checkpoints, artifacts, and
// jira_issues at the schema level, not just via the curated Go helpers
// in db/delete.go. A future direct-SQL caller would otherwise silently
// leave orphans.
func TestCascadeDeleteThroughFKs(t *testing.T) {
	d, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer d.Close()
	if err := Migrate(d); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	// Seed a full hierarchy.
	if _, err := d.Exec("INSERT INTO products (id, slug, name) VALUES ('p1', 'p', 'P')"); err != nil {
		t.Fatalf("seed product: %v", err)
	}
	if _, err := d.Exec("INSERT INTO features (id, product_id, slug, name) VALUES ('f1', 'p1', 'f', 'F')"); err != nil {
		t.Fatalf("seed feature: %v", err)
	}
	if _, err := d.Exec("INSERT INTO sessions (id, product_id, feature_id) VALUES ('s1', 'p1', 'f1')"); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	if _, err := d.Exec("INSERT INTO checkpoints (id, session_id, messages) VALUES ('c1', 's1', '[]')"); err != nil {
		t.Fatalf("seed checkpoint: %v", err)
	}
	if _, err := d.Exec("INSERT INTO artifacts (id, product_id, feature_id, type, title, file_path) VALUES ('a1', 'p1', 'f1', 'spec', 'T', '/tmp/x')"); err != nil {
		t.Fatalf("seed artifact: %v", err)
	}
	if _, err := d.Exec("INSERT INTO jira_issues (id, artifact_id, story_index, jira_issue_key, jira_issue_id) VALUES ('j1', 'a1', 0, 'PROJ-1', '1')"); err != nil {
		t.Fatalf("seed jira: %v", err)
	}

	if _, err := d.Exec("DELETE FROM products WHERE id = 'p1'"); err != nil {
		t.Fatalf("delete product: %v", err)
	}

	for _, table := range []string{"features", "sessions", "checkpoints", "artifacts", "jira_issues"} {
		var count int
		if err := d.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if count != 0 {
			t.Errorf("%s has %d orphan rows after CASCADE delete of products", table, count)
		}
	}
}

func TestForeignKeysEnabled(t *testing.T) {
	db, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite failed: %v", err)
	}
	defer db.Close()

	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	_, err = db.Exec(
		"INSERT INTO features (id, product_id, slug, name) VALUES (?, ?, ?, ?)",
		"f1", "nonexistent", "test", "Test",
	)
	if err == nil {
		t.Fatal("expected foreign key error, got nil")
	}
}

func assertTablesExist(t *testing.T, db *sql.DB) {
	t.Helper()

	expected := map[string]bool{
		"products":              false,
		"features":              false,
		"sessions":              false,
		"checkpoints":           false,
		"artifacts":             false,
		"jira_issues":           false,
		"evidence_sources":      false,
		"evidence_passages":     false,
		"evidence_findings":     false,
		"evidence_links":        false,
		"decision_briefs":       false,
		"decision_alternatives": false,
		"roadmap_context":       false,
		"roadmap_items":         false,
		"launch_reviews":        false,
		"launch_checks":         false,
	}

	rows, err := db.Query("SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'")
	if err != nil {
		t.Fatalf("query sqlite_master: %v", err)
	}
	defer rows.Close()

	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan table name: %v", err)
		}
		if _, ok := expected[name]; ok {
			expected[name] = true
		}
	}

	for table, found := range expected {
		if !found {
			t.Errorf("table %q not found after migration", table)
		}
	}
}

func assertUserVersion(t *testing.T, db *sql.DB, want int) {
	t.Helper()

	var got int
	if err := db.QueryRow("PRAGMA user_version").Scan(&got); err != nil {
		t.Fatalf("read user_version: %v", err)
	}
	if got != want {
		t.Errorf("user_version = %d, want %d", got, want)
	}
}

// TestOpenSQLite_PoolPinnedToSingleConnection guards the design
// invariant the FK enforcement strategy relies on. PRAGMA foreign_keys
// is connection-scoped — if `database/sql` ever opens a second pool
// connection without re-issuing the pragma, FK cascades silently turn
// into orphan rows. Removing SetMaxOpenConns(1) from OpenSQLite is
// therefore a load-bearing change; this test makes that explicit.
func TestOpenSQLite_PoolPinnedToSingleConnection(t *testing.T) {
	d, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer d.Close()

	if got := d.Stats().MaxOpenConnections; got != 1 {
		t.Errorf("MaxOpenConnections = %d, want 1; PRAGMA foreign_keys is per-conn and a multi-conn pool drops the enforcement guarantee", got)
	}
}

// TestOpenSQLite_ForeignKeysEnforced verifies that the single connection
// the pool hands out actually has foreign_keys=ON applied — both via the
// pragma readback and via a failing INSERT against a missing parent row.
// This is the end-to-end consequence of TestOpenSQLite_PoolPinnedToSingleConnection.
func TestOpenSQLite_ForeignKeysEnforced(t *testing.T) {
	d, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer d.Close()

	if err := Migrate(d); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	var fk int
	if err := d.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil {
		t.Fatalf("read PRAGMA foreign_keys: %v", err)
	}
	if fk != 1 {
		t.Errorf("PRAGMA foreign_keys = %d, want 1", fk)
	}

	// End-to-end: with FK enforcement on, an INSERT into features with a
	// non-existent product_id must fail. Without FK enforcement (the
	// pre-fix multi-conn case), it would silently succeed.
	_, err = d.Exec(
		`INSERT INTO features (id, product_id, slug, name) VALUES (?, ?, ?, ?)`,
		"f-1", "no-such-product", "slug", "name",
	)
	if err == nil {
		t.Fatal("expected FK violation on insert with bad product_id, got nil")
	}
	if !strings.Contains(strings.ToUpper(err.Error()), "FOREIGN KEY") {
		t.Errorf("expected FK error, got: %v", err)
	}
}

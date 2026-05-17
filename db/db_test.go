package db

import (
	"database/sql"
	"fmt"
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
	assertUserVersion(t, db, schemaVersion)
}

func TestMigrateDropsStaleSchema(t *testing.T) {
	db, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite failed: %v", err)
	}
	defer db.Close()

	// Simulate a stale database: create a products table without the slug
	// column, as if from an older schema revision.
	if _, err := db.Exec("CREATE TABLE products (id TEXT PRIMARY KEY, name TEXT NOT NULL)"); err != nil {
		t.Fatalf("setup stale table: %v", err)
	}
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", schemaVersion-1)); err != nil {
		t.Fatalf("set old version: %v", err)
	}

	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate over stale schema failed: %v", err)
	}

	assertTablesExist(t, db)
	assertUserVersion(t, db, schemaVersion)

	// Verify the recreated products table has the slug column.
	_, err = db.Exec("INSERT INTO products (id, slug, name) VALUES ('p1', 'test', 'Test')")
	if err != nil {
		t.Fatalf("insert into recreated products table failed: %v", err)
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
		"products":    false,
		"features":    false,
		"sessions":    false,
		"checkpoints": false,
		"artifacts":   false,
		"jira_issues": false,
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

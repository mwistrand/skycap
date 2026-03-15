package db

import (
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite"
)

// schemaVersion is incremented whenever the table definitions change.
// Migrate compares this against the database's stored version and
// recreates all tables when they differ.
const schemaVersion = 1

// Open opens a SQLite database at the given DSN (file path or ":memory:"),
// enables WAL mode and foreign key enforcement.
func Open(dsn string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		db.Close()
		return nil, fmt.Errorf("enable WAL mode: %w", err)
	}

	if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
		db.Close()
		return nil, fmt.Errorf("enable foreign keys: %w", err)
	}

	return db, nil
}

// Migrate ensures the database schema matches the current schemaVersion.
// If the stored version is behind, all application tables are dropped and
// recreated. Safe to call on every startup.
func Migrate(db *sql.DB) error {
	var current int
	if err := db.QueryRow("PRAGMA user_version").Scan(&current); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}

	if current == schemaVersion {
		return nil
	}

	// Schema is outdated or uninitialized. Drop any existing tables to
	// avoid conflicts with a changed schema, then recreate everything.
	if err := dropAll(db); err != nil {
		return err
	}

	for _, stmt := range createStatements {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("migration failed: %w\nstatement: %s", err, stmt)
		}
	}

	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
		return fmt.Errorf("set schema version: %w", err)
	}
	return nil
}

// dropAll removes every application table so they can be recreated.
// Tables are dropped in reverse order to respect foreign key dependencies.
func dropAll(db *sql.DB) error {
	tables := []string{
		"jira_issues",
		"artifacts",
		"checkpoints",
		"sessions",
		"features",
		"products",
	}
	for _, t := range tables {
		if _, err := db.Exec("DROP TABLE IF EXISTS " + t); err != nil {
			return fmt.Errorf("drop table %s: %w", t, err)
		}
	}
	return nil
}

var createStatements = []string{
	`CREATE TABLE IF NOT EXISTS products (
		id              TEXT PRIMARY KEY,
		slug            TEXT NOT NULL UNIQUE,
		name            TEXT NOT NULL,
		description     TEXT,
		intake_data     TEXT,
		intake_complete BOOLEAN NOT NULL DEFAULT 0,
		created_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at      DATETIME DEFAULT CURRENT_TIMESTAMP
	)`,

	`CREATE TABLE IF NOT EXISTS features (
		id              TEXT PRIMARY KEY,
		product_id      TEXT NOT NULL REFERENCES products(id),
		slug            TEXT NOT NULL,
		name            TEXT NOT NULL,
		description     TEXT,
		intake_data     TEXT,
		intake_complete BOOLEAN NOT NULL DEFAULT 0,
		created_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
		UNIQUE(product_id, slug)
	)`,

	`CREATE TABLE IF NOT EXISTS sessions (
		id          TEXT PRIMARY KEY,
		product_id  TEXT NOT NULL REFERENCES products(id),
		feature_id  TEXT REFERENCES features(id),
		purpose     TEXT NOT NULL DEFAULT 'intake',
		started_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
		last_active DATETIME DEFAULT CURRENT_TIMESTAMP
	)`,

	`CREATE TABLE IF NOT EXISTS checkpoints (
		id          TEXT PRIMARY KEY,
		session_id  TEXT NOT NULL REFERENCES sessions(id),
		note        TEXT,
		messages    TEXT NOT NULL,
		created_at  DATETIME DEFAULT CURRENT_TIMESTAMP
	)`,

	`CREATE TABLE IF NOT EXISTS artifacts (
		id           TEXT PRIMARY KEY,
		product_id   TEXT NOT NULL REFERENCES products(id),
		feature_id   TEXT REFERENCES features(id),
		type         TEXT NOT NULL,
		title        TEXT NOT NULL,
		file_path    TEXT NOT NULL,
		generated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at   DATETIME DEFAULT CURRENT_TIMESTAMP
	)`,

	`CREATE TABLE IF NOT EXISTS jira_issues (
		id             TEXT PRIMARY KEY,
		artifact_id    TEXT NOT NULL REFERENCES artifacts(id),
		story_index    INTEGER NOT NULL,
		jira_issue_key TEXT NOT NULL,
		jira_issue_id  TEXT NOT NULL,
		pushed_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
		last_synced    DATETIME
	)`,
}

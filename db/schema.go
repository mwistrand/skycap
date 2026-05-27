package db

import (
	"database/sql"
	"fmt"
)

// Migration is a single forward step that brings the database from
// Version-1 to Version. Up runs inside a transaction; the surrounding
// machinery commits the transaction and sets PRAGMA user_version=Version
// atomically with the schema change.
//
// Migrations must be append-only: never edit a published migration's Up
// body, because users in the wild will already have run it. Add a new
// migration with a higher Version instead.
type Migration struct {
	// Version is this step's target schema version. Versions must be
	// unique and strictly greater than every earlier entry's.
	Version int
	// Up applies the schema change. It runs inside a transaction owned by
	// the framework and must not commit or roll back that transaction
	// itself.
	Up func(tx *sql.Tx) error
}

// migrations lists every schema migration in version order. The lowest
// version here is the minimum schema this binary can speak; databases
// older than that (the only path that produced one was an unreleased
// pre-baseline build) are rejected with an actionable error rather than
// silently rebuilt.
var migrations = []Migration{
	{
		Version: 2,
		Up:      applyBaselineSchema,
	},
}

// init enforces the invariant Migrate relies on: migrations are in
// strictly ascending version order. Iterating the slice in order then
// applies steps in version order, and schemaVersion() (the last entry)
// is the maximum. A duplicate or out-of-order entry would silently skip
// a real migration, so fail loudly at startup instead of trusting review.
func init() {
	for i := 1; i < len(migrations); i++ {
		if migrations[i].Version <= migrations[i-1].Version {
			panic(fmt.Sprintf(
				"db: migrations must be in strictly ascending version order; "+
					"entry %d (v%d) does not exceed previous (v%d)",
				i, migrations[i].Version, migrations[i-1].Version,
			))
		}
	}
}

// schemaVersion returns the schema version this binary targets — the
// Version of the last entry in migrations. Derived rather than declared
// so that there is only ever one source of truth (and so tests can
// append migrations without remembering to bump a second constant).
func schemaVersion() int {
	return migrations[len(migrations)-1].Version
}

// Migrate brings the database up to schemaVersion by applying any
// pending migrations in version order. Each migration runs in its own
// transaction so a failure rolls back cleanly and the stored
// user_version reflects the last successfully applied step. If one of
// several pending steps fails, earlier steps stay committed and the
// database is left at that intermediate version; New's pre-migration
// backup is the rollback target. Returns nil if the database is already
// current. Safe to call on every startup.
//
// Migrate refuses to mutate a database whose user_version is below the
// oldest known migration (the legacy pre-baseline schema) or above
// schemaVersion (a database produced by a newer skycap), since either
// case requires human judgement about data loss.
func Migrate(db *sql.DB) error {
	current, err := readUserVersion(db)
	if err != nil {
		return err
	}

	target := schemaVersion()
	if current > target {
		return fmt.Errorf(
			"database is at schema version %d but this skycap supports up to %d; "+
				"upgrade skycap or restore an older database from backup",
			current, target,
		)
	}

	baseline := migrations[0].Version
	if current != 0 && current < baseline {
		return fmt.Errorf(
			"database is at schema version %d, which predates the supported "+
				"migration path (minimum %d); back up the file and remove it to start fresh",
			current, baseline,
		)
	}

	for _, m := range migrations {
		if m.Version <= current {
			continue
		}
		if err := applyMigration(db, m); err != nil {
			return fmt.Errorf("apply migration v%d: %w", m.Version, err)
		}
	}
	return nil
}

func readUserVersion(db *sql.DB) (int, error) {
	var v int
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return v, nil
}

func applyMigration(db *sql.DB, m Migration) (err error) {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	if err = m.Up(tx); err != nil {
		return err
	}
	// PRAGMA user_version is recorded in the database header and is part
	// of the surrounding transaction, so the version bump is atomic with
	// the schema change.
	if _, err = tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", m.Version)); err != nil {
		return fmt.Errorf("set schema version: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

func applyBaselineSchema(tx *sql.Tx) error {
	for _, stmt := range baselineStatements {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("create baseline table: %w\nstatement: %s", err, stmt)
		}
	}
	return nil
}

// baselineStatements is the v2 schema applied to a fresh database. Do
// not edit these statements after release — future schema changes belong
// in a new Migration appended to migrations.
var baselineStatements = []string{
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
		summary     TEXT,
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

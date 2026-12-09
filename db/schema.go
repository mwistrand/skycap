package db

import (
	"context"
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
	// DisableForeignKeys runs Up with PRAGMA foreign_keys = OFF set
	// before BEGIN and restored after COMMIT. SQLite has no ALTER TABLE
	// to change FK constraints, so the standard idiom — create new,
	// copy, drop old, rename — would trip FK checks on intermediate
	// dangling references unless enforcement is disabled. The pragma
	// must be toggled outside any transaction (see SQLite docs §4.2),
	// which is why this is a framework-level flag rather than something
	// Up can do itself.
	DisableForeignKeys bool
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
	{
		Version:            3,
		Up:                 applyCascadeForeignKeys,
		DisableForeignKeys: true,
	},
	{
		Version: 4,
		Up:      applyListFilterIndexes,
	},
	{
		Version: 5,
		Up:      applyEvidenceSchema,
	},
	{
		Version: 6,
		Up:      applyResearchSchema,
	},
	{
		Version: 7,
		Up:      applyDecisionSchema,
	},
	{
		Version: 8,
		Up:      applyArtifactDraftSchema,
	},
	{
		Version: 9,
		Up:      applyOutcomeAndNextActionSchema,
	},
	{
		Version: 10,
		Up:      applyRoadmapAndLaunchSchema,
	},
	{
		Version: 11,
		Up:      applyArtifactReviewSchema,
	},
	{
		Version: 12,
		Up:      applyArtifactStakeholderUpdateSchema,
	},
	{
		Version: 13,
		Up:      applyArtifactOwnershipSchema,
	},
	{
		Version: 14,
		Up: func(tx *sql.Tx) error {
			if _, err := tx.Exec("ALTER TABLE artifacts ADD COLUMN project_dir TEXT NOT NULL DEFAULT ''"); err != nil {
				return err
			}
			_, err := tx.Exec("ALTER TABLE artifacts ADD COLUMN docs_dir TEXT NOT NULL DEFAULT ''")
			return err
		},
	},
	{
		Version: 15,
		Up: func(tx *sql.Tx) error {
			_, err := tx.Exec("ALTER TABLE artifacts ADD COLUMN file_identity TEXT NOT NULL DEFAULT ''")
			return err
		},
	},
	{Version: 16, Up: applyDocumentSchema},
	{
		Version: 17,
		Up: func(tx *sql.Tx) error {
			_, err := tx.Exec(`CREATE TABLE input_history (id INTEGER PRIMARY KEY, text TEXT NOT NULL)`)
			return err
		},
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
	// PRAGMA foreign_keys is connection-scoped and a no-op inside a
	// transaction, so the OFF/ON toggle must run on the same connection
	// that owns the transaction. Pin one connection for the whole
	// migration rather than trusting the pool to hand db.Begin the same
	// connection that db.Exec("PRAGMA ...") just used.
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire connection: %w", err)
	}
	defer conn.Close()

	if m.DisableForeignKeys {
		if _, e := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); e != nil {
			return fmt.Errorf("disable foreign keys: %w", e)
		}
		defer func() {
			if _, e := conn.ExecContext(ctx, "PRAGMA foreign_keys = ON"); e != nil && err == nil {
				err = fmt.Errorf("re-enable foreign keys: %w", e)
			}
		}()
	}

	tx, err := conn.BeginTx(ctx, nil)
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

// applyCascadeForeignKeys recreates every table whose FK declarations
// need ON DELETE CASCADE so that `DELETE FROM products` (or features,
// sessions, etc.) propagates by schema rather than by Go code in
// db/delete.go. Defence in depth: today every delete path goes through
// the curated helpers, but a future direct-SQL caller (e.g. an import
// pathway that drops orphans) would silently violate the no-orphans
// invariant without the schema-level guard.
//
// Runs with the framework's DisableForeignKeys flag so dropping a
// referenced table mid-transaction doesn't trip FK checks on rows in
// dependent tables that are about to be re-anchored by the rename.
func applyCascadeForeignKeys(tx *sql.Tx) error {
	for _, stmt := range cascadeFKStatements {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("recreate table with CASCADE: %w\nstatement: %s", err, stmt)
		}
	}
	return nil
}

// cascadeFKStatements: for each table that holds a FK column, create a
// _new shadow with ON DELETE CASCADE, copy rows, drop the old, rename.
// `products` has no outgoing FKs so it stays put. Order: parents before
// children so that mid-transaction the column lists referenced by later
// recreations are already the new ones — though defer/disable also
// covers us if order were wrong.
var cascadeFKStatements = []string{
	// features → products
	`CREATE TABLE features_new (
		id              TEXT PRIMARY KEY,
		product_id      TEXT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
		slug            TEXT NOT NULL,
		name            TEXT NOT NULL,
		description     TEXT,
		intake_data     TEXT,
		intake_complete BOOLEAN NOT NULL DEFAULT 0,
		created_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
		UNIQUE(product_id, slug)
	)`,
	`INSERT INTO features_new SELECT * FROM features`,
	`DROP TABLE features`,
	`ALTER TABLE features_new RENAME TO features`,

	// sessions → products, features
	`CREATE TABLE sessions_new (
		id          TEXT PRIMARY KEY,
		product_id  TEXT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
		feature_id  TEXT REFERENCES features(id) ON DELETE CASCADE,
		purpose     TEXT NOT NULL DEFAULT 'intake',
		started_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
		last_active DATETIME DEFAULT CURRENT_TIMESTAMP
	)`,
	`INSERT INTO sessions_new SELECT * FROM sessions`,
	`DROP TABLE sessions`,
	`ALTER TABLE sessions_new RENAME TO sessions`,

	// checkpoints → sessions
	`CREATE TABLE checkpoints_new (
		id          TEXT PRIMARY KEY,
		session_id  TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
		note        TEXT,
		messages    TEXT NOT NULL,
		summary     TEXT,
		created_at  DATETIME DEFAULT CURRENT_TIMESTAMP
	)`,
	`INSERT INTO checkpoints_new SELECT * FROM checkpoints`,
	`DROP TABLE checkpoints`,
	`ALTER TABLE checkpoints_new RENAME TO checkpoints`,

	// artifacts → products, features
	`CREATE TABLE artifacts_new (
		id           TEXT PRIMARY KEY,
		product_id   TEXT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
		feature_id   TEXT REFERENCES features(id) ON DELETE CASCADE,
		type         TEXT NOT NULL,
		title        TEXT NOT NULL,
		file_path    TEXT NOT NULL,
		generated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at   DATETIME DEFAULT CURRENT_TIMESTAMP
	)`,
	`INSERT INTO artifacts_new SELECT * FROM artifacts`,
	`DROP TABLE artifacts`,
	`ALTER TABLE artifacts_new RENAME TO artifacts`,

	// jira_issues → artifacts
	`CREATE TABLE jira_issues_new (
		id             TEXT PRIMARY KEY,
		artifact_id    TEXT NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE,
		story_index    INTEGER NOT NULL,
		jira_issue_key TEXT NOT NULL,
		jira_issue_id  TEXT NOT NULL,
		pushed_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
		last_synced    DATETIME
	)`,
	`INSERT INTO jira_issues_new SELECT * FROM jira_issues`,
	`DROP TABLE jira_issues`,
	`ALTER TABLE jira_issues_new RENAME TO jira_issues`,
}

// applyListFilterIndexes adds covering indexes for every WHERE clause
// the store issues against a non-primary-key column. Without them
// ListSessions/ListArtifacts/GetLatestCheckpoint/GetJiraIssues full-scan
// the table — trivial today (single user, small dataset) but the first
// thing to hurt as artifacts and checkpoints accumulate.
func applyListFilterIndexes(tx *sql.Tx) error {
	for _, stmt := range listFilterIndexStatements {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("create index: %w\nstatement: %s", err, stmt)
		}
	}
	return nil
}

var listFilterIndexStatements = []string{
	// (product_id, last_active) so ListSessionsWithSummary's
	// `WHERE product_id = ? ORDER BY last_active DESC` is served
	// without a temp b-tree sort. features needs no index here: its
	// UNIQUE(product_id, slug) already covers WHERE product_id = ?.
	`CREATE INDEX IF NOT EXISTS idx_sessions_product_id ON sessions(product_id, last_active)`,
	`CREATE INDEX IF NOT EXISTS idx_sessions_feature_id ON sessions(feature_id)`,
	`CREATE INDEX IF NOT EXISTS idx_checkpoints_session_id ON checkpoints(session_id, created_at)`,
	`CREATE INDEX IF NOT EXISTS idx_artifacts_product_id ON artifacts(product_id, type)`,
	`CREATE INDEX IF NOT EXISTS idx_artifacts_feature_id ON artifacts(feature_id, type)`,
	`CREATE INDEX IF NOT EXISTS idx_jira_issues_artifact_id ON jira_issues(artifact_id)`,
}

func applyEvidenceSchema(tx *sql.Tx) error {
	statements := []string{
		`CREATE TABLE evidence_sources (
			id           TEXT PRIMARY KEY,
			product_id   TEXT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
			feature_id   TEXT REFERENCES features(id) ON DELETE CASCADE,
			reference    TEXT NOT NULL,
			source_date  DATETIME,
			user_segment TEXT,
			created_at   DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE evidence_passages (
			id         TEXT PRIMARY KEY,
			source_id  TEXT NOT NULL REFERENCES evidence_sources(id) ON DELETE CASCADE,
			text       TEXT NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE evidence_findings (
			id            TEXT PRIMARY KEY,
			source_id     TEXT NOT NULL REFERENCES evidence_sources(id) ON DELETE CASCADE,
			passage_id    TEXT REFERENCES evidence_passages(id) ON DELETE SET NULL,
			kind          TEXT NOT NULL CHECK (kind IN ('quotation', 'observation', 'inference')),
			text          TEXT NOT NULL,
			original_text TEXT NOT NULL,
			accepted      BOOLEAN NOT NULL DEFAULT 0,
			created_at    DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at    DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE evidence_links (
			id          TEXT PRIMARY KEY,
			finding_id  TEXT NOT NULL REFERENCES evidence_findings(id) ON DELETE CASCADE,
			target_type TEXT NOT NULL CHECK (target_type IN ('assumption', 'decision')),
			target_id   TEXT NOT NULL,
			relation    TEXT NOT NULL CHECK (relation IN ('supports', 'contradicts', 'informs')),
			created_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(finding_id, target_type, target_id, relation)
		)`,
		`CREATE INDEX idx_evidence_sources_product_id ON evidence_sources(product_id, feature_id, created_at)`,
		`CREATE INDEX idx_evidence_sources_feature_id ON evidence_sources(feature_id, created_at)`,
		`CREATE INDEX idx_evidence_passages_source_id ON evidence_passages(source_id, created_at)`,
		`CREATE INDEX idx_evidence_findings_source_id ON evidence_findings(source_id, created_at)`,
		`CREATE INDEX idx_evidence_findings_passage_id ON evidence_findings(passage_id)`,
		`CREATE INDEX idx_evidence_links_finding_id ON evidence_links(finding_id)`,
	}
	for _, stmt := range statements {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("create evidence schema: %w\nstatement: %s", err, stmt)
		}
	}
	return nil
}

func applyResearchSchema(tx *sql.Tx) error {
	statements := []string{
		`CREATE TABLE research_plans (
			id                    TEXT PRIMARY KEY,
			product_id            TEXT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
			feature_id            TEXT NOT NULL REFERENCES features(id) ON DELETE CASCADE,
			decision              TEXT NOT NULL,
			hypothesis            TEXT NOT NULL,
			method                TEXT NOT NULL CHECK (method IN ('interview', 'existing-data', 'prototype-task', 'concierge-trial')),
			participant_fit       TEXT NOT NULL,
			procedure             TEXT NOT NULL,
			observable_prediction TEXT NOT NULL,
			decision_rule         TEXT NOT NULL,
			status                TEXT NOT NULL DEFAULT 'planned' CHECK (status IN ('planned', 'running', 'supports', 'does-not-support', 'inconclusive')),
			review_summary        TEXT,
			follow_up_at          DATETIME,
			created_at            DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at            DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE research_observations (
			id          TEXT PRIMARY KEY,
			plan_id     TEXT NOT NULL REFERENCES research_plans(id) ON DELETE CASCADE,
			text        TEXT NOT NULL,
			source      TEXT,
			observed_at DATETIME NOT NULL,
			created_at  DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX idx_research_plans_feature_id ON research_plans(feature_id, created_at)`,
		`CREATE INDEX idx_research_observations_plan_id ON research_observations(plan_id, observed_at)`,
	}
	for _, stmt := range statements {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("create research schema: %w\nstatement: %s", err, stmt)
		}
	}
	return nil
}

func applyDecisionSchema(tx *sql.Tx) error {
	statements := []string{
		`CREATE TABLE decision_briefs (
			id              TEXT PRIMARY KEY,
			product_id      TEXT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
			feature_id      TEXT NOT NULL REFERENCES features(id) ON DELETE CASCADE,
			desired_outcome TEXT NOT NULL,
			user_problem    TEXT NOT NULL,
			decision_owner  TEXT NOT NULL,
			status          TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'build', 'revise', 'defer', 'stop')),
			chosen_option   TEXT,
			rationale       TEXT,
			scope_in        TEXT,
			scope_out       TEXT,
			change_condition TEXT,
			review_at       DATETIME,
			created_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at      DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE decision_alternatives (
			id            TEXT PRIMARY KEY,
			decision_id   TEXT NOT NULL REFERENCES decision_briefs(id) ON DELETE CASCADE,
			name          TEXT NOT NULL,
			user_benefit  TEXT NOT NULL,
			strategic_fit TEXT NOT NULL,
			uncertainty   TEXT NOT NULL,
			effort        TEXT NOT NULL,
			dependencies  TEXT NOT NULL,
			maintenance   TEXT NOT NULL,
			selected      BOOLEAN NOT NULL DEFAULT 0,
			created_at    DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX idx_decision_briefs_feature_id ON decision_briefs(feature_id, created_at)`,
		`CREATE INDEX idx_decision_alternatives_decision_id ON decision_alternatives(decision_id, created_at)`,
	}
	for _, stmt := range statements {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("create decision schema: %w\nstatement: %s", err, stmt)
		}
	}
	return nil
}

func applyArtifactDraftSchema(tx *sql.Tx) error {
	if _, err := tx.Exec(`ALTER TABLE artifacts ADD COLUMN draft BOOLEAN NOT NULL DEFAULT 0`); err != nil {
		return fmt.Errorf("add artifact draft flag: %w", err)
	}
	return nil
}

func applyOutcomeAndNextActionSchema(tx *sql.Tx) error {
	statements := []string{
		`CREATE TABLE outcome_measures (
			id                  TEXT PRIMARY KEY,
			product_id          TEXT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
			feature_id          TEXT NOT NULL UNIQUE REFERENCES features(id) ON DELETE CASCADE,
			definition          TEXT NOT NULL,
			user_segment        TEXT NOT NULL,
			baseline            TEXT NOT NULL,
			target              TEXT NOT NULL,
			observation_period  TEXT NOT NULL,
			source              TEXT NOT NULL,
			owner               TEXT NOT NULL,
			guardrail           TEXT NOT NULL,
			review_at           DATETIME NOT NULL,
			status              TEXT NOT NULL DEFAULT 'planned' CHECK (status IN ('planned', 'continue', 'change', 'stop', 'inconclusive')),
			review_summary      TEXT,
			reviewed_at         DATETIME,
			created_at          DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at          DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE outcome_observations (
			id               TEXT PRIMARY KEY,
			measure_id       TEXT NOT NULL REFERENCES outcome_measures(id) ON DELETE CASCADE,
			value            TEXT NOT NULL,
			guardrail_value  TEXT NOT NULL,
			source           TEXT,
			observed_at      DATETIME NOT NULL,
			created_at       DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE next_actions (
			id          TEXT PRIMARY KEY,
			product_id  TEXT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
			feature_id  TEXT NOT NULL UNIQUE REFERENCES features(id) ON DELETE CASCADE,
			action      TEXT NOT NULL,
			owner       TEXT NOT NULL,
			review_at   DATETIME NOT NULL,
			reason      TEXT,
			created_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX idx_outcome_observations_measure_id ON outcome_observations(measure_id, observed_at)`,
	}
	for _, stmt := range statements {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("create outcome schema: %w\nstatement: %s", err, stmt)
		}
	}
	return nil
}

func applyRoadmapAndLaunchSchema(tx *sql.Tx) error {
	statements := []string{
		`CREATE TABLE roadmap_context (
			id                TEXT PRIMARY KEY,
			product_id        TEXT NOT NULL UNIQUE REFERENCES products(id) ON DELETE CASCADE,
			vision            TEXT NOT NULL,
			target_segment    TEXT NOT NULL,
			customer_outcomes TEXT NOT NULL,
			business_outcomes TEXT NOT NULL,
			strategic_bets    TEXT NOT NULL,
			constraints       TEXT NOT NULL,
			tradeoffs         TEXT NOT NULL,
			created_at        DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at        DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE roadmap_items (
			id            TEXT PRIMARY KEY,
			product_id    TEXT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
			stage         TEXT NOT NULL CHECK (stage IN ('now', 'next', 'later')),
			initiative    TEXT NOT NULL,
			outcome       TEXT NOT NULL,
			rationale     TEXT NOT NULL,
			uncertainty   TEXT NOT NULL,
			dependencies  TEXT NOT NULL,
			effort        TEXT NOT NULL,
			created_at    DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at    DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE launch_reviews (
			id               TEXT PRIMARY KEY,
			product_id       TEXT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
			feature_id       TEXT NOT NULL REFERENCES features(id) ON DELETE CASCADE,
			audience         TEXT NOT NULL,
			risk             TEXT NOT NULL,
			benefit          TEXT NOT NULL,
			discovery        TEXT NOT NULL,
			onboarding       TEXT NOT NULL,
			positioning      TEXT NOT NULL DEFAULT '',
			release_notes    TEXT NOT NULL DEFAULT '',
			support_guidance TEXT NOT NULL DEFAULT '',
			follow_up_at     DATETIME NOT NULL,
			status           TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'ready', 'launched', 'reviewed')),
			summary          TEXT,
			created_at       DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at       DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE launch_checks (
			id         TEXT PRIMARY KEY,
			review_id  TEXT NOT NULL REFERENCES launch_reviews(id) ON DELETE CASCADE,
			category   TEXT NOT NULL,
			item       TEXT NOT NULL,
			owner      TEXT NOT NULL,
			evidence   TEXT,
			status     TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'done', 'blocked', 'na')),
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX idx_roadmap_items_product_id ON roadmap_items(product_id, stage, created_at)`,
		`CREATE INDEX idx_launch_reviews_feature_id ON launch_reviews(feature_id, created_at)`,
		`CREATE INDEX idx_launch_checks_review_id ON launch_checks(review_id, created_at)`,
	}
	for _, stmt := range statements {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("create roadmap and launch schema: %w\nstatement: %s", err, stmt)
		}
	}
	return nil
}

func applyArtifactReviewSchema(tx *sql.Tx) error {
	statements := []string{
		`ALTER TABLE artifacts ADD COLUMN source_of_truth BOOLEAN NOT NULL DEFAULT 0`,
		`ALTER TABLE artifacts ADD COLUMN review_status TEXT NOT NULL DEFAULT 'current' CHECK (review_status IN ('current', 'needs-review'))`,
		`ALTER TABLE artifacts ADD COLUMN review_reason TEXT`,
		`ALTER TABLE artifacts ADD COLUMN proposed_revision TEXT`,
	}
	for _, stmt := range statements {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("add artifact review fields: %w\nstatement: %s", err, stmt)
		}
	}
	return nil
}

func applyArtifactStakeholderUpdateSchema(tx *sql.Tx) error {
	if _, err := tx.Exec(`ALTER TABLE artifacts ADD COLUMN stakeholder_update TEXT`); err != nil {
		return fmt.Errorf("add artifact stakeholder update: %w", err)
	}
	return nil
}

func applyArtifactOwnershipSchema(tx *sql.Tx) error {
	if _, err := tx.Exec(`ALTER TABLE artifacts ADD COLUMN file_owned BOOLEAN NOT NULL DEFAULT 1`); err != nil {
		return fmt.Errorf("add artifact ownership: %w", err)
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

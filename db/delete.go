package db

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/mwistrand/skycap/artifactfs"
)

// DeleteProduct removes a product and all related data.
func (s *SQLiteStore) DeleteProduct(ctx context.Context, slug string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()

	var productID string
	err = tx.QueryRowContext(ctx, "SELECT id FROM products WHERE slug = ?", slug).Scan(&productID)
	if err != nil {
		return fmt.Errorf("find product %q: %w", slug, err)
	}

	// Delete in reverse FK order.
	deletes := []struct {
		label string
		query string
	}{
		{"launch checks", `DELETE FROM launch_checks WHERE review_id IN (SELECT id FROM launch_reviews WHERE feature_id IN (SELECT id FROM features WHERE product_id = ?))`},
		{"launch reviews", `DELETE FROM launch_reviews WHERE feature_id IN (SELECT id FROM features WHERE product_id = ?)`},
		{"roadmap items", `DELETE FROM roadmap_items WHERE product_id = ?`},
		{"roadmap context", `DELETE FROM roadmap_context WHERE product_id = ?`},
		{"decision evidence links", `DELETE FROM evidence_links WHERE target_type = 'decision' AND target_id IN (SELECT id FROM decision_briefs WHERE feature_id IN (SELECT id FROM features WHERE product_id = ?))`},
		{"decision alternatives", `DELETE FROM decision_alternatives WHERE decision_id IN (SELECT id FROM decision_briefs WHERE feature_id IN (SELECT id FROM features WHERE product_id = ?))`},
		{"decision briefs", `DELETE FROM decision_briefs WHERE feature_id IN (SELECT id FROM features WHERE product_id = ?)`},
		{"outcome observations", `DELETE FROM outcome_observations WHERE measure_id IN (SELECT id FROM outcome_measures WHERE feature_id IN (SELECT id FROM features WHERE product_id = ?))`},
		{"outcome measures", `DELETE FROM outcome_measures WHERE feature_id IN (SELECT id FROM features WHERE product_id = ?)`},
		{"next actions", `DELETE FROM next_actions WHERE feature_id IN (SELECT id FROM features WHERE product_id = ?)`},
		{"research observations", `DELETE FROM research_observations WHERE plan_id IN (SELECT id FROM research_plans WHERE feature_id IN (SELECT id FROM features WHERE product_id = ?))`},
		{"research plans", `DELETE FROM research_plans WHERE feature_id IN (SELECT id FROM features WHERE product_id = ?)`},
		{"evidence links", `DELETE FROM evidence_links WHERE finding_id IN (SELECT id FROM evidence_findings WHERE source_id IN (SELECT id FROM evidence_sources WHERE product_id = ?))`},
		{"evidence findings", `DELETE FROM evidence_findings WHERE source_id IN (SELECT id FROM evidence_sources WHERE product_id = ?)`},
		{"evidence passages", `DELETE FROM evidence_passages WHERE source_id IN (SELECT id FROM evidence_sources WHERE product_id = ?)`},
		{"evidence sources", `DELETE FROM evidence_sources WHERE product_id = ?`},
		{"jira issues", `DELETE FROM jira_issues WHERE artifact_id IN (SELECT id FROM artifacts WHERE product_id = ?)`},
		{"artifacts", `DELETE FROM artifacts WHERE product_id = ?`},
		{"checkpoints", `DELETE FROM checkpoints WHERE session_id IN (SELECT id FROM sessions WHERE product_id = ?)`},
		{"sessions", `DELETE FROM sessions WHERE product_id = ?`},
		{"features", `DELETE FROM features WHERE product_id = ?`},
		{"product", `DELETE FROM products WHERE id = ?`},
	}

	for _, d := range deletes {
		if _, err := tx.ExecContext(ctx, d.query, productID); err != nil {
			return fmt.Errorf("delete %s: %w", d.label, err)
		}
	}

	return tx.Commit()
}

// DeleteFeature removes a feature and all related data.
func (s *SQLiteStore) DeleteFeature(ctx context.Context, productID, slug string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()

	var featureID string
	err = tx.QueryRowContext(ctx,
		"SELECT id FROM features WHERE product_id = ? AND slug = ?",
		productID, slug,
	).Scan(&featureID)
	if err != nil {
		return fmt.Errorf("find feature %q: %w", slug, err)
	}

	deletes := []struct {
		label string
		query string
	}{
		{"launch checks", `DELETE FROM launch_checks WHERE review_id IN (SELECT id FROM launch_reviews WHERE feature_id = ?)`},
		{"launch reviews", `DELETE FROM launch_reviews WHERE feature_id = ?`},
		{"decision evidence links", `DELETE FROM evidence_links WHERE target_type = 'decision' AND target_id IN (SELECT id FROM decision_briefs WHERE feature_id = ?)`},
		{"decision alternatives", `DELETE FROM decision_alternatives WHERE decision_id IN (SELECT id FROM decision_briefs WHERE feature_id = ?)`},
		{"decision briefs", `DELETE FROM decision_briefs WHERE feature_id = ?`},
		{"outcome observations", `DELETE FROM outcome_observations WHERE measure_id IN (SELECT id FROM outcome_measures WHERE feature_id = ?)`},
		{"outcome measures", `DELETE FROM outcome_measures WHERE feature_id = ?`},
		{"next action", `DELETE FROM next_actions WHERE feature_id = ?`},
		{"research observations", `DELETE FROM research_observations WHERE plan_id IN (SELECT id FROM research_plans WHERE feature_id = ?)`},
		{"research plans", `DELETE FROM research_plans WHERE feature_id = ?`},
		{"evidence links", `DELETE FROM evidence_links WHERE finding_id IN (SELECT id FROM evidence_findings WHERE source_id IN (SELECT id FROM evidence_sources WHERE feature_id = ?))`},
		{"evidence findings", `DELETE FROM evidence_findings WHERE source_id IN (SELECT id FROM evidence_sources WHERE feature_id = ?)`},
		{"evidence passages", `DELETE FROM evidence_passages WHERE source_id IN (SELECT id FROM evidence_sources WHERE feature_id = ?)`},
		{"evidence sources", `DELETE FROM evidence_sources WHERE feature_id = ?`},
		{"jira issues", `DELETE FROM jira_issues WHERE artifact_id IN (SELECT id FROM artifacts WHERE feature_id = ?)`},
		{"artifacts", `DELETE FROM artifacts WHERE feature_id = ?`},
		{"checkpoints", `DELETE FROM checkpoints WHERE session_id IN (SELECT id FROM sessions WHERE feature_id = ?)`},
		{"sessions", `DELETE FROM sessions WHERE feature_id = ?`},
		{"feature", `DELETE FROM features WHERE id = ?`},
	}

	for _, d := range deletes {
		if _, err := tx.ExecContext(ctx, d.query, featureID); err != nil {
			return fmt.Errorf("delete %s: %w", d.label, err)
		}
	}

	return tx.Commit()
}

// DeleteAll removes all data from the database.
func (s *SQLiteStore) DeleteAll(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()

	tables := []string{
		"input_history",
		"launch_checks",
		"launch_reviews",
		"roadmap_items",
		"roadmap_context",
		"decision_alternatives",
		"decision_briefs",
		"outcome_observations",
		"outcome_measures",
		"next_actions",
		"research_observations",
		"research_plans",
		"evidence_links",
		"evidence_findings",
		"evidence_passages",
		"evidence_sources",
		"jira_issues",
		"artifacts",
		"checkpoints",
		"sessions",
		"features",
		"products",
	}
	for _, t := range tables {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+t); err != nil {
			return fmt.Errorf("delete from %s: %w", t, err)
		}
	}

	return tx.Commit()
}

// ListProductArtifactFiles returns file paths for Skycap-owned artifacts under a product.
func (s *SQLiteStore) ListProductArtifactFiles(ctx context.Context, productID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT file_path FROM artifacts WHERE product_id = ? AND file_owned = 1", productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanPaths(rows)
}

// ListFeatureArtifactFiles returns file paths for Skycap-owned artifacts under a feature.
func (s *SQLiteStore) ListFeatureArtifactFiles(ctx context.Context, featureID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT file_path FROM artifacts WHERE feature_id = ? AND file_owned = 1", featureID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanPaths(rows)
}

// ListAllArtifactFiles returns file paths for Skycap-owned artifacts in the database.
func (s *SQLiteStore) ListAllArtifactFiles(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT file_path FROM artifacts WHERE file_owned = 1")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanPaths(rows)
}

func scanPaths(rows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
}) ([]string, error) {
	var paths []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		paths = append(paths, p)
	}
	return paths, rows.Err()
}

// ListGeneratedFiles excludes locations still referenced outside the reset scope.
// Compare current file identities too, since multiple paths can refer to one file.
func (s *SQLiteStore) ListGeneratedFiles(ctx context.Context, productID, featureID string) ([]artifactfs.File, error) {
	return s.listGeneratedFiles(ctx, productID, featureID, "")
}

func (s *SQLiteStore) listGeneratedFiles(ctx context.Context, productID, featureID, artifactID string) ([]artifactfs.File, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT project_dir, docs_dir, file_path, file_identity,
		(? = '' OR product_id = ?) AND (? = '' OR feature_id IS ?) AND (? = '' OR id = ?) AS in_scope
		FROM artifacts WHERE file_owned = 1 AND project_dir != ''`, productID, productID, featureID, featureID, artifactID, artifactID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	currentIDs := make(map[string]string)
	protected := make(map[string]bool)
	candidates := make(map[string]artifactfs.File)
	for rows.Next() {
		var file artifactfs.File
		var inScope bool
		if err := rows.Scan(&file.Project, &file.Docs, &file.Path, &file.Identity, &inScope); err != nil {
			return nil, err
		}
		if inScope && file.Identity == "" {
			continue
		}
		path := filepath.Join(file.Directory.BasePath(), file.Path)
		id, ok := currentIDs[path]
		if !ok {
			id = file.CurrentIdentity()
			currentIDs[path] = id
		}
		if !inScope {
			protected[id] = true
			protected[file.Identity] = true
		} else if id == file.Identity {
			candidates[path] = file
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var files []artifactfs.File
	for _, file := range candidates {
		if !protected[file.Identity] {
			files = append(files, file)
		}
	}
	return files, nil
}

// DeleteArtifact follows reset's database-first cleanup, preserving shared or replaced files.
func (s *SQLiteStore) DeleteArtifact(ctx context.Context, productID, artifactID string) ([]artifactfs.File, error) {
	files, err := s.listGeneratedFiles(ctx, productID, "", artifactID)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var sessionID string
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(w.session_id,'') FROM artifacts a
		LEFT JOIN document_work w ON w.artifact_id=a.id WHERE a.id=? AND a.product_id=?`, artifactID, productID).Scan(&sessionID); err != nil {
		return nil, fmt.Errorf("find artifact %q: %w", artifactID, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE artifacts SET review_status='needs-review', review_reason=?
		WHERE id IN (SELECT artifact_id FROM document_inputs WHERE source_id=?
		AND target_revision=(SELECT MAX(number) FROM document_revisions WHERE artifact_id=document_inputs.artifact_id))`,
		fmt.Sprintf("Referenced document %s was deleted", artifactID), artifactID); err != nil {
		return nil, err
	}
	// Pending inputs are JSON, so foreign-key cascades cannot invalidate them.
	rows, err := tx.QueryContext(ctx, `SELECT artifact_id, inputs FROM document_work`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var dependents []string
	for rows.Next() {
		var id, data string
		if err := rows.Scan(&id, &data); err != nil {
			return nil, err
		}
		var inputs []DocumentInput
		if err := json.Unmarshal([]byte(data), &inputs); err != nil {
			return nil, fmt.Errorf("read document %s inputs: %w", id, err)
		}
		for _, input := range inputs {
			if input.SourceID == artifactID {
				dependents = append(dependents, id)
				break
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for _, id := range dependents {
		if _, err := tx.ExecContext(ctx, `UPDATE document_work SET proposal='', inputs='[]' WHERE artifact_id=?`, id); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE artifacts SET review_status='needs-review', review_reason=? WHERE id=?`,
			fmt.Sprintf("Referenced document %s was deleted; pending proposal discarded. Use /artifact revise to prepare a new proposal.", artifactID), id); err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM artifacts WHERE id=? AND product_id=?`, artifactID, productID); err != nil {
		return nil, err
	}
	if sessionID != "" {
		if _, err := tx.ExecContext(ctx, `DELETE FROM checkpoints WHERE session_id=? AND NOT EXISTS
			(SELECT 1 FROM document_work WHERE session_id=?)`, sessionID, sessionID); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE id=? AND NOT EXISTS
			(SELECT 1 FROM document_work WHERE session_id=?)`, sessionID, sessionID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return files, nil
}

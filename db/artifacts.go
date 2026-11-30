package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/mwistrand/skycap/artifactfs"
)

// RecordArtifact records a generated artifact for a product, optionally scoped to a feature.
// The optional draft flag marks an artifact as non-final.
func (s *SQLiteStore) RecordArtifact(ctx context.Context, productID string, featureID *string, artifactType, title, filePath string, draft ...bool) (*Artifact, error) {
	return s.recordArtifact(ctx, productID, featureID, artifactType, title, artifactfs.File{Path: filePath}, true, draft...)
}

func (s *SQLiteStore) RecordGeneratedArtifact(ctx context.Context, productID string, featureID *string, artifactType, title string, file artifactfs.File, draft bool) (*Artifact, error) {
	return s.recordArtifact(ctx, productID, featureID, artifactType, title, file, true, draft)
}

// RecordExternalArtifact registers a document that Skycap may reference but
// must never delete or copy as one of its generated artifacts.
func (s *SQLiteStore) RecordExternalArtifact(ctx context.Context, productID string, featureID *string, artifactType, title, filePath string) (*Artifact, error) {
	return s.recordArtifact(ctx, productID, featureID, artifactType, title, artifactfs.File{Path: filePath}, false)
}

func (s *SQLiteStore) recordArtifact(ctx context.Context, productID string, featureID *string, artifactType, title string, file artifactfs.File, fileOwned bool, draft ...bool) (*Artifact, error) {
	id := uuid.New().String()
	now := time.Now().UTC()
	isDraft := len(draft) > 0 && draft[0]

	var fid sql.NullString
	if featureID != nil {
		fid = sql.NullString{String: *featureID, Valid: true}
	}

	_, err := s.db.ExecContext(ctx,
		`INSERT INTO artifacts (id, product_id, feature_id, type, title, file_path, draft, file_owned, project_dir, docs_dir, file_identity, generated_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, productID, fid, artifactType, title, file.Path, isDraft, fileOwned, file.Project, file.Docs, file.Identity, now, now,
	)
	if err != nil {
		return nil, fmt.Errorf("record artifact: %w", err)
	}

	return &Artifact{
		ID:           id,
		ProductID:    productID,
		FeatureID:    fid,
		Type:         artifactType,
		Title:        title,
		FilePath:     file.Path,
		FileIdentity: file.Identity,
		Directory:    file.Directory,
		Draft:        isDraft,
		FileOwned:    fileOwned,
		ReviewStatus: "current",
		GeneratedAt:  now,
		UpdatedAt:    now,
	}, nil
}

// ListArtifacts returns artifacts for a product, optionally filtered by feature.
func (s *SQLiteStore) ListArtifacts(ctx context.Context, productID string, featureID *string) ([]Artifact, error) {
	var rows *sql.Rows
	var err error

	if featureID != nil {
		rows, err = s.db.QueryContext(ctx,
			`SELECT id, product_id, feature_id, type, title, file_path, file_identity, draft, file_owned, project_dir, docs_dir, source_of_truth, review_status, review_reason, proposed_revision, stakeholder_update, generated_at, updated_at
			 FROM artifacts WHERE product_id = ? AND feature_id = ? ORDER BY generated_at, rowid`, productID, *featureID,
		)
	} else {
		rows, err = s.db.QueryContext(ctx,
			`SELECT id, product_id, feature_id, type, title, file_path, file_identity, draft, file_owned, project_dir, docs_dir, source_of_truth, review_status, review_reason, proposed_revision, stakeholder_update, generated_at, updated_at
			 FROM artifacts WHERE product_id = ? AND feature_id IS NULL ORDER BY generated_at, rowid`, productID,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("list artifacts: %w", err)
	}
	defer rows.Close()

	var artifacts []Artifact
	for rows.Next() {
		var a Artifact
		if err := rows.Scan(&a.ID, &a.ProductID, &a.FeatureID, &a.Type, &a.Title, &a.FilePath, &a.FileIdentity, &a.Draft, &a.FileOwned, &a.Directory.Project, &a.Directory.Docs, &a.SourceOfTruth, &a.ReviewStatus, &a.ReviewReason, &a.ProposedRevision, &a.StakeholderUpdate, &a.GeneratedAt, &a.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan artifact: %w", err)
		}
		artifacts = append(artifacts, a)
	}
	return artifacts, rows.Err()
}

func (s *SQLiteStore) SetArtifactSourceOfTruth(ctx context.Context, productID, artifactID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("set artifact source of truth: begin: %w", err)
	}
	defer tx.Rollback()

	var featureID sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT feature_id FROM artifacts WHERE id = ? AND product_id = ?`, artifactID, productID).Scan(&featureID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("set artifact source of truth: artifact %q not found", artifactID)
		}
		return fmt.Errorf("set artifact source of truth: find artifact: %w", err)
	}
	if featureID.Valid {
		if _, err := tx.ExecContext(ctx, `UPDATE artifacts SET source_of_truth = 0 WHERE product_id = ? AND feature_id = ?`, productID, featureID.String); err != nil {
			return fmt.Errorf("set artifact source of truth: clear feature source: %w", err)
		}
	} else if _, err := tx.ExecContext(ctx, `UPDATE artifacts SET source_of_truth = 0 WHERE product_id = ? AND feature_id IS NULL`, productID); err != nil {
		return fmt.Errorf("set artifact source of truth: clear product source: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE artifacts SET source_of_truth = 1, updated_at = ? WHERE id = ? AND product_id = ?`, time.Now().UTC(), artifactID, productID); err != nil {
		return fmt.Errorf("set artifact source of truth: mark artifact: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("set artifact source of truth: commit: %w", err)
	}
	return nil
}

func (s *SQLiteStore) SetArtifactReview(ctx context.Context, productID, artifactID, proposal string) error {
	if strings.TrimSpace(proposal) == "" {
		return errors.New("set artifact review: proposed revision is required")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE artifacts SET review_status = 'needs-review', proposed_revision = ?, updated_at = ? WHERE id = ? AND product_id = ?`, proposal, time.Now().UTC(), artifactID, productID)
	if err != nil {
		return fmt.Errorf("set artifact review: %w", err)
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return fmt.Errorf("set artifact review: artifact %q not found", artifactID)
	}
	return nil
}

func (s *SQLiteStore) ResolveArtifactReview(ctx context.Context, productID, artifactID string) error {
	result, err := s.db.ExecContext(ctx, `UPDATE artifacts SET review_status = 'current', updated_at = ? WHERE id = ? AND product_id = ?`, time.Now().UTC(), artifactID, productID)
	if err != nil {
		return fmt.Errorf("resolve artifact review: %w", err)
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return fmt.Errorf("resolve artifact review: artifact %q not found", artifactID)
	}
	return nil
}

func (s *SQLiteStore) SetArtifactStakeholderUpdate(ctx context.Context, productID, artifactID, update string) error {
	if strings.TrimSpace(update) == "" {
		return errors.New("set artifact stakeholder update: update is required")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE artifacts SET stakeholder_update = ?, updated_at = ? WHERE id = ? AND product_id = ?`, update, time.Now().UTC(), artifactID, productID)
	if err != nil {
		return fmt.Errorf("set artifact stakeholder update: %w", err)
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return fmt.Errorf("set artifact stakeholder update: artifact %q not found", artifactID)
	}
	return nil
}

func (s *SQLiteStore) flagArtifactsForScope(ctx context.Context, productID string, featureID *string, reason, proposal string) error {
	query := `UPDATE artifacts SET review_status = 'needs-review', review_reason = ?, proposed_revision = CASE WHEN review_status = 'current' OR proposed_revision IS NULL OR proposed_revision = '' THEN ? ELSE proposed_revision END, updated_at = ? WHERE product_id = ? AND feature_id IS NULL`
	args := []any{reason, proposal, time.Now().UTC(), productID}
	if featureID != nil {
		query = `UPDATE artifacts SET review_status = 'needs-review', review_reason = ?, proposed_revision = CASE WHEN review_status = 'current' OR proposed_revision IS NULL OR proposed_revision = '' THEN ? ELSE proposed_revision END, updated_at = ? WHERE product_id = ? AND feature_id = ?`
		args = append(args, *featureID)
	}
	if _, err := s.db.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("flag artifacts for review: %w", err)
	}
	return nil
}

package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// RecordArtifact records a generated artifact for a product, optionally scoped to a feature.
// The optional draft flag marks an artifact as non-final.
func (s *SQLiteStore) RecordArtifact(ctx context.Context, productID string, featureID *string, artifactType, title, filePath string, draft ...bool) (*Artifact, error) {
	id := uuid.New().String()
	now := time.Now().UTC()
	isDraft := len(draft) > 0 && draft[0]

	var fid sql.NullString
	if featureID != nil {
		fid = sql.NullString{String: *featureID, Valid: true}
	}

	_, err := s.db.ExecContext(ctx,
		`INSERT INTO artifacts (id, product_id, feature_id, type, title, file_path, draft, generated_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, productID, fid, artifactType, title, filePath, isDraft, now, now,
	)
	if err != nil {
		return nil, fmt.Errorf("record artifact: %w", err)
	}

	return &Artifact{
		ID:          id,
		ProductID:   productID,
		FeatureID:   fid,
		Type:        artifactType,
		Title:       title,
		FilePath:    filePath,
		Draft:       isDraft,
		GeneratedAt: now,
		UpdatedAt:   now,
	}, nil
}

// ListArtifacts returns artifacts for a product, optionally filtered by feature.
func (s *SQLiteStore) ListArtifacts(ctx context.Context, productID string, featureID *string) ([]Artifact, error) {
	var rows *sql.Rows
	var err error

	if featureID != nil {
		rows, err = s.db.QueryContext(ctx,
			`SELECT id, product_id, feature_id, type, title, file_path, draft, generated_at, updated_at
			 FROM artifacts WHERE product_id = ? AND feature_id = ? ORDER BY generated_at`, productID, *featureID,
		)
	} else {
		rows, err = s.db.QueryContext(ctx,
			`SELECT id, product_id, feature_id, type, title, file_path, draft, generated_at, updated_at
			 FROM artifacts WHERE product_id = ? AND feature_id IS NULL ORDER BY generated_at`, productID,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("list artifacts: %w", err)
	}
	defer rows.Close()

	var artifacts []Artifact
	for rows.Next() {
		var a Artifact
		if err := rows.Scan(&a.ID, &a.ProductID, &a.FeatureID, &a.Type, &a.Title, &a.FilePath, &a.Draft, &a.GeneratedAt, &a.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan artifact: %w", err)
		}
		artifacts = append(artifacts, a)
	}
	return artifacts, rows.Err()
}

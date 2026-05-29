package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// CreateFeature inserts a new feature under the given product.
func (s *SQLiteStore) CreateFeature(ctx context.Context, productID, slug, name, description string) (*Feature, error) {
	id := uuid.New().String()
	now := time.Now().UTC()

	var desc sql.NullString
	if description != "" {
		desc = sql.NullString{String: description, Valid: true}
	}

	_, err := s.db.ExecContext(ctx,
		`INSERT INTO features (id, product_id, slug, name, description, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, productID, slug, name, desc, now, now,
	)
	if err != nil {
		return nil, fmt.Errorf("create feature: %w", err)
	}

	return &Feature{
		ID:        id,
		ProductID: productID,
		Slug:      slug,
		Name:      name,
		Description: desc,
		CreatedAt: now,
		UpdatedAt: now,
	}, nil
}

// GetFeature returns the feature matching productID and slug, or (nil, nil) if not found.
func (s *SQLiteStore) GetFeature(ctx context.Context, productID, slug string) (*Feature, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, product_id, slug, name, description, intake_data, intake_complete, created_at, updated_at
		 FROM features WHERE product_id = ? AND slug = ?`, productID, slug,
	)

	f, err := scanFeature(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get feature: %w", err)
	}
	return f, nil
}

// ListFeatures returns all features for a product ordered by creation time.
func (s *SQLiteStore) ListFeatures(ctx context.Context, productID string) ([]Feature, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, product_id, slug, name, description, intake_data, intake_complete, created_at, updated_at
		 FROM features WHERE product_id = ? ORDER BY created_at`, productID,
	)
	if err != nil {
		return nil, fmt.Errorf("list features: %w", err)
	}
	defer rows.Close()

	var features []Feature
	for rows.Next() {
		f, err := scanFeatureRows(rows)
		if err != nil {
			return nil, fmt.Errorf("scan feature: %w", err)
		}
		features = append(features, *f)
	}
	return features, rows.Err()
}

// UpdateFeatureIntake sets the intake data and completion status for a feature.
func (s *SQLiteStore) UpdateFeatureIntake(ctx context.Context, id string, data json.RawMessage, complete bool) error {
	if err := validateIntakeJSON(data); err != nil {
		return fmt.Errorf("update feature intake: %w", err)
	}
	result, err := s.db.ExecContext(ctx,
		`UPDATE features SET intake_data = ?, intake_complete = ?, updated_at = ?
		 WHERE id = ?`,
		string(data), complete, time.Now().UTC(), id,
	)
	if err != nil {
		return fmt.Errorf("update feature intake: %w", err)
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return fmt.Errorf("update feature intake: feature %q not found", id)
	}
	return nil
}

func scanFeature(row *sql.Row) (*Feature, error) {
	var f Feature
	var intakeData sql.NullString
	err := row.Scan(
		&f.ID, &f.ProductID, &f.Slug, &f.Name, &f.Description,
		&intakeData, &f.IntakeComplete,
		&f.CreatedAt, &f.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if intakeData.Valid {
		f.IntakeData = json.RawMessage(intakeData.String)
	}
	return &f, nil
}

func scanFeatureRows(rows *sql.Rows) (*Feature, error) {
	var f Feature
	var intakeData sql.NullString
	err := rows.Scan(
		&f.ID, &f.ProductID, &f.Slug, &f.Name, &f.Description,
		&intakeData, &f.IntakeComplete,
		&f.CreatedAt, &f.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if intakeData.Valid {
		f.IntakeData = json.RawMessage(intakeData.String)
	}
	return &f, nil
}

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

// CreateProduct inserts a new product with the given slug, name, and description.
func (s *SQLiteStore) CreateProduct(ctx context.Context, slug, name, description string) (*Product, error) {
	id := uuid.New().String()
	now := time.Now().UTC()

	var desc sql.NullString
	if description != "" {
		desc = sql.NullString{String: description, Valid: true}
	}

	_, err := s.db.ExecContext(ctx,
		`INSERT INTO products (id, slug, name, description, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		id, slug, name, desc, now, now,
	)
	if err != nil {
		return nil, fmt.Errorf("create product: %w", err)
	}

	return &Product{
		ID:          id,
		Slug:        slug,
		Name:        name,
		Description: desc,
		CreatedAt:   now,
		UpdatedAt:   now,
	}, nil
}

// GetProduct returns the product with the given slug, or (nil, nil) if not found.
func (s *SQLiteStore) GetProduct(ctx context.Context, slug string) (*Product, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, slug, name, description, intake_data, intake_complete, created_at, updated_at
		 FROM products WHERE slug = ?`, slug,
	)

	p, err := scanProduct(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get product: %w", err)
	}
	return p, nil
}

// ListProducts returns all products ordered by creation time.
func (s *SQLiteStore) ListProducts(ctx context.Context) ([]Product, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, slug, name, description, intake_data, intake_complete, created_at, updated_at
		 FROM products ORDER BY created_at`,
	)
	if err != nil {
		return nil, fmt.Errorf("list products: %w", err)
	}
	defer rows.Close()

	var products []Product
	for rows.Next() {
		p, err := scanProductRows(rows)
		if err != nil {
			return nil, fmt.Errorf("scan product: %w", err)
		}
		products = append(products, *p)
	}
	return products, rows.Err()
}

// UpdateProductIntake sets the intake data and completion status for a product.
func (s *SQLiteStore) UpdateProductIntake(ctx context.Context, slug string, data json.RawMessage, complete bool) error {
	result, err := s.db.ExecContext(ctx,
		`UPDATE products SET intake_data = ?, intake_complete = ?, updated_at = ?
		 WHERE slug = ?`,
		string(data), complete, time.Now().UTC(), slug,
	)
	if err != nil {
		return fmt.Errorf("update product intake: %w", err)
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return fmt.Errorf("update product intake: product %q not found", slug)
	}
	return nil
}

// scanProduct scans a single row into a Product.
func scanProduct(row *sql.Row) (*Product, error) {
	var p Product
	var intakeData sql.NullString
	err := row.Scan(
		&p.ID, &p.Slug, &p.Name, &p.Description,
		&intakeData, &p.IntakeComplete,
		&p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if intakeData.Valid {
		p.IntakeData = json.RawMessage(intakeData.String)
	}
	return &p, nil
}

// scanProductRows scans the current row from *sql.Rows into a Product.
func scanProductRows(rows *sql.Rows) (*Product, error) {
	var p Product
	var intakeData sql.NullString
	err := rows.Scan(
		&p.ID, &p.Slug, &p.Name, &p.Description,
		&intakeData, &p.IntakeComplete,
		&p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if intakeData.Valid {
		p.IntakeData = json.RawMessage(intakeData.String)
	}
	return &p, nil
}

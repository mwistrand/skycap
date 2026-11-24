package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// SetNextAction replaces the current action so returning users see one clear priority.
func (s *SQLiteStore) SetNextAction(ctx context.Context, productID, featureID, action, owner string, reviewAt time.Time, reason string) (*NextAction, error) {
	if strings.TrimSpace(action) == "" || strings.TrimSpace(owner) == "" {
		return nil, errors.New("set next action: action and owner are required")
	}
	if reviewAt.IsZero() {
		return nil, errors.New("set next action: review date is required")
	}
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM features WHERE id = ? AND product_id = ?`, featureID, productID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("set next action: feature %q does not belong to product %q", featureID, productID)
		}
		return nil, fmt.Errorf("set next action: check feature: %w", err)
	}

	id := uuid.NewString()
	now := time.Now().UTC()
	reviewAt = reviewAt.UTC()
	var reasonValue sql.NullString
	if strings.TrimSpace(reason) != "" {
		reasonValue = sql.NullString{String: reason, Valid: true}
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO next_actions (id, product_id, feature_id, action, owner, review_at, reason, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(feature_id) DO UPDATE SET action = excluded.action, owner = excluded.owner, review_at = excluded.review_at, reason = excluded.reason, updated_at = excluded.updated_at`,
		id, productID, featureID, action, owner, reviewAt, reasonValue, now, now); err != nil {
		return nil, fmt.Errorf("set next action: %w", err)
	}
	return s.GetNextAction(ctx, featureID)
}

func (s *SQLiteStore) GetNextAction(ctx context.Context, featureID string) (*NextAction, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, product_id, feature_id, action, owner, review_at, reason, created_at, updated_at FROM next_actions WHERE feature_id = ?`, featureID)
	var action NextAction
	if err := row.Scan(&action.ID, &action.ProductID, &action.FeatureID, &action.Action, &action.Owner, &action.ReviewAt, &action.Reason, &action.CreatedAt, &action.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("get next action: %w", err)
	}
	return &action, nil
}

func (s *SQLiteStore) ClearNextAction(ctx context.Context, featureID string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM next_actions WHERE feature_id = ?`, featureID); err != nil {
		return fmt.Errorf("clear next action: %w", err)
	}
	return nil
}

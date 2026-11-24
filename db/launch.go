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

var launchStatuses = map[string]bool{"draft": true, "ready": true, "launched": true, "reviewed": true}
var launchCheckStatuses = map[string]bool{"pending": true, "done": true, "blocked": true, "na": true}

func (s *SQLiteStore) CreateLaunchReview(ctx context.Context, productID, featureID, audience, risk, benefit, discovery, onboarding string, followUpAt time.Time) (*LaunchReview, error) {
	for _, value := range []string{audience, risk, benefit, discovery, onboarding} {
		if strings.TrimSpace(value) == "" {
			return nil, errors.New("create launch review: all adoption fields are required")
		}
	}
	if followUpAt.IsZero() {
		return nil, errors.New("create launch review: follow-up date is required")
	}
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM features WHERE id = ? AND product_id = ?`, featureID, productID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("create launch review: feature %q does not belong to product %q", featureID, productID)
		}
		return nil, fmt.Errorf("create launch review: check feature: %w", err)
	}
	var open int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM launch_reviews WHERE feature_id = ? AND status IN ('draft', 'ready', 'launched')`, featureID).Scan(&open); err != nil {
		return nil, fmt.Errorf("create launch review: check open review: %w", err)
	}
	if open > 0 {
		return nil, errors.New("create launch review: feature already has an open review")
	}
	id := uuid.NewString()
	now := time.Now().UTC()
	followUpAt = followUpAt.UTC()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO launch_reviews
		(id, product_id, feature_id, audience, risk, benefit, discovery, onboarding, follow_up_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, productID, featureID, audience, risk, benefit, discovery, onboarding, followUpAt, now, now); err != nil {
		return nil, fmt.Errorf("create launch review: %w", err)
	}
	return &LaunchReview{ID: id, ProductID: productID, FeatureID: featureID, Audience: audience, Risk: risk, Benefit: benefit, Discovery: discovery, Onboarding: onboarding, FollowUpAt: followUpAt, Status: "draft", CreatedAt: now, UpdatedAt: now}, nil
}

const launchReviewColumns = `id, product_id, feature_id, audience, risk, benefit, discovery, onboarding, positioning, release_notes, support_guidance, follow_up_at, status, summary, created_at, updated_at`

func (s *SQLiteStore) GetLatestLaunchReview(ctx context.Context, featureID string) (*LaunchReview, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+launchReviewColumns+` FROM launch_reviews WHERE feature_id = ? ORDER BY created_at DESC, id DESC LIMIT 1`, featureID)
	var review LaunchReview
	if err := row.Scan(&review.ID, &review.ProductID, &review.FeatureID, &review.Audience, &review.Risk, &review.Benefit, &review.Discovery, &review.Onboarding, &review.Positioning, &review.ReleaseNotes, &review.SupportGuidance, &review.FollowUpAt, &review.Status, &review.Summary, &review.CreatedAt, &review.UpdatedAt); errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("get launch review: %w", err)
	}
	return &review, nil
}

func (s *SQLiteStore) UpdateLaunchDraft(ctx context.Context, reviewID, positioning, releaseNotes, supportGuidance string) error {
	for _, value := range []string{positioning, releaseNotes, supportGuidance} {
		if strings.TrimSpace(value) == "" {
			return errors.New("update launch draft: positioning, release notes, and support guidance are required")
		}
	}
	result, err := s.db.ExecContext(ctx, `UPDATE launch_reviews SET positioning = ?, release_notes = ?, support_guidance = ?, updated_at = ? WHERE id = ?`, positioning, releaseNotes, supportGuidance, time.Now().UTC(), reviewID)
	if err != nil {
		return fmt.Errorf("update launch draft: %w", err)
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return fmt.Errorf("update launch draft: review %q not found", reviewID)
	}
	return nil
}

var launchCheckCategories = map[string]bool{
	"beta-feedback": true, "journey": true, "defects": true, "security": true,
	"infrastructure": true, "instrumentation": true, "rollout": true,
	"rollback": true, "support": true, "communication": true,
}

func (s *SQLiteStore) AddLaunchCheck(ctx context.Context, reviewID, category, item, owner, evidence string) (*LaunchCheck, error) {
	if !launchCheckCategories[category] {
		return nil, fmt.Errorf("add launch check: invalid category %q", category)
	}
	if strings.TrimSpace(item) == "" || strings.TrimSpace(owner) == "" {
		return nil, errors.New("add launch check: item and owner are required")
	}
	id := uuid.NewString()
	now := time.Now().UTC()
	var evidenceValue sql.NullString
	if strings.TrimSpace(evidence) != "" {
		evidenceValue = sql.NullString{String: evidence, Valid: true}
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO launch_checks (id, review_id, category, item, owner, evidence, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, id, reviewID, category, item, owner, evidenceValue, now, now); err != nil {
		return nil, fmt.Errorf("add launch check: %w", err)
	}
	return &LaunchCheck{ID: id, ReviewID: reviewID, Category: category, Item: item, Owner: owner, Evidence: evidenceValue, Status: "pending", CreatedAt: now, UpdatedAt: now}, nil
}

func (s *SQLiteStore) ListLaunchChecks(ctx context.Context, reviewID string) ([]LaunchCheck, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, review_id, category, item, owner, evidence, status, created_at, updated_at FROM launch_checks WHERE review_id = ? ORDER BY created_at, id`, reviewID)
	if err != nil {
		return nil, fmt.Errorf("list launch checks: %w", err)
	}
	defer rows.Close()
	var checks []LaunchCheck
	for rows.Next() {
		var check LaunchCheck
		if err := rows.Scan(&check.ID, &check.ReviewID, &check.Category, &check.Item, &check.Owner, &check.Evidence, &check.Status, &check.CreatedAt, &check.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan launch check: %w", err)
		}
		checks = append(checks, check)
	}
	return checks, rows.Err()
}

func (s *SQLiteStore) UpdateLaunchCheck(ctx context.Context, reviewID, checkID, status string, evidence *string) error {
	if !launchCheckStatuses[status] {
		return fmt.Errorf("update launch check: invalid status %q", status)
	}
	var (
		result sql.Result
		err    error
	)
	if evidence == nil {
		result, err = s.db.ExecContext(ctx, `UPDATE launch_checks SET status = ?, updated_at = ? WHERE review_id = ? AND id = ?`, status, time.Now().UTC(), reviewID, checkID)
	} else {
		var evidenceValue sql.NullString
		if strings.TrimSpace(*evidence) != "" {
			evidenceValue = sql.NullString{String: *evidence, Valid: true}
		}
		result, err = s.db.ExecContext(ctx, `UPDATE launch_checks SET status = ?, evidence = ?, updated_at = ? WHERE review_id = ? AND id = ?`, status, evidenceValue, time.Now().UTC(), reviewID, checkID)
	}
	if err != nil {
		return fmt.Errorf("update launch check: %w", err)
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return fmt.Errorf("update launch check: check %q not found", checkID)
	}
	return nil
}

func (s *SQLiteStore) SetLaunchStatus(ctx context.Context, reviewID, status, summary string) error {
	if !launchStatuses[status] {
		return fmt.Errorf("set launch status: invalid status %q", status)
	}
	if strings.TrimSpace(summary) == "" {
		return errors.New("set launch status: summary is required")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE launch_reviews SET status = ?, summary = ?, updated_at = ? WHERE id = ?`, status, summary, time.Now().UTC(), reviewID)
	if err != nil {
		return fmt.Errorf("set launch status: %w", err)
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return fmt.Errorf("set launch status: review %q not found", reviewID)
	}
	return nil
}

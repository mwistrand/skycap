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

var outcomeStatuses = map[string]bool{
	"continue":     true,
	"change":       true,
	"stop":         true,
	"inconclusive": true,
}

// CreateOutcomeMeasure records the original prediction before implementation.
func (s *SQLiteStore) CreateOutcomeMeasure(ctx context.Context, productID, featureID, definition, userSegment, baseline, target, observationPeriod, source, owner, guardrail string, reviewAt time.Time) (*OutcomeMeasure, error) {
	for _, value := range []string{definition, userSegment, target, observationPeriod, source, owner, guardrail} {
		if strings.TrimSpace(value) == "" {
			return nil, errors.New("create outcome measure: all measure fields are required")
		}
	}
	if reviewAt.IsZero() {
		return nil, errors.New("create outcome measure: review date is required")
	}
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM features WHERE id = ? AND product_id = ?`, featureID, productID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("create outcome measure: feature %q does not belong to product %q", featureID, productID)
		}
		return nil, fmt.Errorf("create outcome measure: check feature: %w", err)
	}
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outcome_measures WHERE feature_id = ?`, featureID).Scan(&count); err != nil {
		return nil, fmt.Errorf("create outcome measure: check existing measure: %w", err)
	}
	if count > 0 {
		return nil, errors.New("create outcome measure: feature already has an outcome measure")
	}

	id := uuid.NewString()
	now := time.Now().UTC()
	reviewAt = reviewAt.UTC()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO outcome_measures
		(id, product_id, feature_id, definition, user_segment, baseline, target, observation_period, source, owner, guardrail, review_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, productID, featureID, definition, userSegment, baseline, target, observationPeriod, source, owner, guardrail, reviewAt, now, now); err != nil {
		return nil, fmt.Errorf("create outcome measure: %w", err)
	}
	return &OutcomeMeasure{ID: id, ProductID: productID, FeatureID: featureID, Definition: definition, UserSegment: userSegment, Baseline: baseline, Target: target, ObservationPeriod: observationPeriod, Source: source, Owner: owner, Guardrail: guardrail, ReviewAt: reviewAt, Status: "planned", CreatedAt: now, UpdatedAt: now}, nil
}

const outcomeMeasureColumns = `id, product_id, feature_id, definition, user_segment, baseline, target, observation_period, source, owner, guardrail, review_at, status, review_summary, reviewed_at, created_at, updated_at`

// GetOutcomeMeasure returns the feature's one active measure.
func (s *SQLiteStore) GetOutcomeMeasure(ctx context.Context, featureID string) (*OutcomeMeasure, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+outcomeMeasureColumns+` FROM outcome_measures WHERE feature_id = ?`, featureID)
	measure, err := scanOutcomeMeasure(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get outcome measure: %w", err)
	}
	return measure, nil
}

// SetOutcomeBaseline fills a baseline that was intentionally left unknown.
// The target and the original review result remain unchanged.
func (s *SQLiteStore) SetOutcomeBaseline(ctx context.Context, measureID, baseline string) error {
	if strings.TrimSpace(baseline) == "" {
		return errors.New("set outcome baseline: baseline is required")
	}
	var current string
	if err := s.db.QueryRowContext(ctx, `SELECT baseline FROM outcome_measures WHERE id = ?`, measureID).Scan(&current); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("set outcome baseline: measure %q not found", measureID)
		}
		return fmt.Errorf("set outcome baseline: find measure: %w", err)
	}
	if strings.TrimSpace(current) != "" {
		return errors.New("set outcome baseline: baseline is already recorded")
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE outcome_measures SET baseline = ?, updated_at = ? WHERE id = ?`, baseline, time.Now().UTC(), measureID); err != nil {
		return fmt.Errorf("set outcome baseline: %w", err)
	}
	return nil
}

func (s *SQLiteStore) ListOutcomeObservations(ctx context.Context, measureID string) ([]OutcomeObservation, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, measure_id, value, guardrail_value, source, observed_at, created_at FROM outcome_observations WHERE measure_id = ? ORDER BY observed_at, created_at`, measureID)
	if err != nil {
		return nil, fmt.Errorf("list outcome observations: %w", err)
	}
	defer rows.Close()
	var observations []OutcomeObservation
	for rows.Next() {
		var observation OutcomeObservation
		if err := rows.Scan(&observation.ID, &observation.MeasureID, &observation.Value, &observation.GuardrailValue, &observation.Source, &observation.ObservedAt, &observation.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan outcome observation: %w", err)
		}
		observations = append(observations, observation)
	}
	return observations, rows.Err()
}

func (s *SQLiteStore) RecordOutcomeObservation(ctx context.Context, measureID, value, guardrailValue, source string, observedAt time.Time) (*OutcomeObservation, error) {
	if strings.TrimSpace(value) == "" || strings.TrimSpace(guardrailValue) == "" {
		return nil, errors.New("record outcome observation: outcome and guardrail values are required")
	}
	var status string
	if err := s.db.QueryRowContext(ctx, `SELECT status FROM outcome_measures WHERE id = ?`, measureID).Scan(&status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("record outcome observation: measure %q not found", measureID)
		}
		return nil, fmt.Errorf("record outcome observation: find measure: %w", err)
	}
	if status != "planned" && status != "inconclusive" {
		return nil, errors.New("record outcome observation: measure has already been decided")
	}
	if observedAt.IsZero() {
		observedAt = time.Now().UTC()
	} else {
		observedAt = observedAt.UTC()
	}
	now := time.Now().UTC()
	id := uuid.NewString()
	var sourceValue sql.NullString
	if strings.TrimSpace(source) != "" {
		sourceValue = sql.NullString{String: source, Valid: true}
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO outcome_observations (id, measure_id, value, guardrail_value, source, observed_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`, id, measureID, value, guardrailValue, sourceValue, observedAt, now); err != nil {
		return nil, fmt.Errorf("record outcome observation: %w", err)
	}
	return &OutcomeObservation{ID: id, MeasureID: measureID, Value: value, GuardrailValue: guardrailValue, Source: sourceValue, ObservedAt: observedAt, CreatedAt: now}, nil
}

func (s *SQLiteStore) ReviewOutcome(ctx context.Context, measureID, status, summary string) error {
	if !outcomeStatuses[status] {
		return fmt.Errorf("review outcome: invalid result %q", status)
	}
	if strings.TrimSpace(summary) == "" {
		return errors.New("review outcome: summary is required")
	}
	var current string
	if err := s.db.QueryRowContext(ctx, `SELECT status FROM outcome_measures WHERE id = ?`, measureID).Scan(&current); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("review outcome: measure %q not found", measureID)
		}
		return fmt.Errorf("review outcome: find measure: %w", err)
	}
	if current != "planned" && current != "inconclusive" {
		return errors.New("review outcome: measure has already been decided")
	}
	var observations int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outcome_observations WHERE measure_id = ?`, measureID).Scan(&observations); err != nil {
		return fmt.Errorf("review outcome: count observations: %w", err)
	}
	if observations == 0 {
		return errors.New("review outcome: record at least one observation first")
	}
	now := time.Now().UTC()
	if _, err := s.db.ExecContext(ctx, `UPDATE outcome_measures SET status = ?, review_summary = ?, reviewed_at = ?, updated_at = ? WHERE id = ?`, status, summary, now, now, measureID); err != nil {
		return fmt.Errorf("review outcome: %w", err)
	}
	return nil
}

func scanOutcomeMeasure(row interface{ Scan(...any) error }) (*OutcomeMeasure, error) {
	var measure OutcomeMeasure
	err := row.Scan(&measure.ID, &measure.ProductID, &measure.FeatureID, &measure.Definition, &measure.UserSegment, &measure.Baseline, &measure.Target, &measure.ObservationPeriod, &measure.Source, &measure.Owner, &measure.Guardrail, &measure.ReviewAt, &measure.Status, &measure.ReviewSummary, &measure.ReviewedAt, &measure.CreatedAt, &measure.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &measure, nil
}

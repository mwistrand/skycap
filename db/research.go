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

var researchMethods = map[string]bool{
	"interview":       true,
	"existing-data":   true,
	"prototype-task":  true,
	"concierge-trial": true,
}

var researchStatuses = map[string]bool{
	"supports":         true,
	"does-not-support": true,
	"inconclusive":     true,
}

// CreateResearchPlan records the hypothesis and review rule before research runs.
func (s *SQLiteStore) CreateResearchPlan(ctx context.Context, productID, featureID, decision, hypothesis, method, participantFit, procedure, prediction, decisionRule string, followUpAt *time.Time) (*ResearchPlan, error) {
	if !researchMethods[method] {
		return nil, fmt.Errorf("create research plan: invalid method %q", method)
	}
	values := []string{decision, hypothesis, participantFit, procedure, prediction, decisionRule}
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			return nil, errors.New("create research plan: all plan fields are required")
		}
	}
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM features WHERE id = ? AND product_id = ?`, featureID, productID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("create research plan: feature %q does not belong to product %q", featureID, productID)
		}
		return nil, fmt.Errorf("create research plan: check feature: %w", err)
	}
	var active int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM research_plans WHERE feature_id = ? AND status IN ('planned', 'running')`, featureID).Scan(&active); err != nil {
		return nil, fmt.Errorf("create research plan: check active plan: %w", err)
	}
	if active > 0 {
		return nil, errors.New("create research plan: feature already has an open plan")
	}

	id := uuid.New().String()
	now := time.Now().UTC()
	var followUp sql.NullTime
	if followUpAt != nil {
		followUp = sql.NullTime{Time: followUpAt.UTC(), Valid: true}
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO research_plans
		(id, product_id, feature_id, decision, hypothesis, method, participant_fit, procedure, observable_prediction, decision_rule, status, follow_up_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'planned', ?, ?, ?)`,
		id, productID, featureID, decision, hypothesis, method, participantFit, procedure, prediction, decisionRule, followUp, now, now)
	if err != nil {
		return nil, fmt.Errorf("create research plan: %w", err)
	}
	return &ResearchPlan{ID: id, ProductID: productID, FeatureID: featureID, Decision: decision, Hypothesis: hypothesis, Method: method, ParticipantFit: participantFit, Procedure: procedure, ObservablePrediction: prediction, DecisionRule: decisionRule, Status: "planned", FollowUpAt: followUp, CreatedAt: now, UpdatedAt: now}, nil
}

// GetLatestResearchPlan returns the latest plan, including completed reviews.
func (s *SQLiteStore) GetLatestResearchPlan(ctx context.Context, featureID string) (*ResearchPlan, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, product_id, feature_id, decision, hypothesis, method, participant_fit, procedure, observable_prediction, decision_rule, status, review_summary, follow_up_at, created_at, updated_at FROM research_plans WHERE feature_id = ? ORDER BY created_at DESC LIMIT 1`, featureID)
	plan, err := scanResearchPlan(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get latest research plan: %w", err)
	}
	return plan, nil
}

// GetResearchPlan returns a plan by ID so earlier activities remain inspectable.
func (s *SQLiteStore) GetResearchPlan(ctx context.Context, planID string) (*ResearchPlan, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, product_id, feature_id, decision, hypothesis, method, participant_fit, procedure, observable_prediction, decision_rule, status, review_summary, follow_up_at, created_at, updated_at FROM research_plans WHERE id = ?`, planID)
	plan, err := scanResearchPlan(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get research plan: %w", err)
	}
	return plan, nil
}

// ListResearchPlans returns all plans for a feature, newest first.
func (s *SQLiteStore) ListResearchPlans(ctx context.Context, featureID string) ([]ResearchPlan, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, product_id, feature_id, decision, hypothesis, method, participant_fit, procedure, observable_prediction, decision_rule, status, review_summary, follow_up_at, created_at, updated_at FROM research_plans WHERE feature_id = ? ORDER BY created_at DESC, id DESC`, featureID)
	if err != nil {
		return nil, fmt.Errorf("list research plans: %w", err)
	}
	defer rows.Close()
	var plans []ResearchPlan
	for rows.Next() {
		var plan ResearchPlan
		if err := rows.Scan(&plan.ID, &plan.ProductID, &plan.FeatureID, &plan.Decision, &plan.Hypothesis, &plan.Method, &plan.ParticipantFit, &plan.Procedure, &plan.ObservablePrediction, &plan.DecisionRule, &plan.Status, &plan.ReviewSummary, &plan.FollowUpAt, &plan.CreatedAt, &plan.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan research plan: %w", err)
		}
		plans = append(plans, plan)
	}
	return plans, rows.Err()
}

func (s *SQLiteStore) ListResearchObservations(ctx context.Context, planID string) ([]ResearchObservation, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, plan_id, text, source, observed_at, created_at FROM research_observations WHERE plan_id = ? ORDER BY observed_at, created_at`, planID)
	if err != nil {
		return nil, fmt.Errorf("list research observations: %w", err)
	}
	defer rows.Close()
	var observations []ResearchObservation
	for rows.Next() {
		var observation ResearchObservation
		if err := rows.Scan(&observation.ID, &observation.PlanID, &observation.Text, &observation.Source, &observation.ObservedAt, &observation.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan research observation: %w", err)
		}
		observations = append(observations, observation)
	}
	return observations, rows.Err()
}

func (s *SQLiteStore) RecordResearchObservation(ctx context.Context, planID, text, source string, observedAt time.Time) (*ResearchObservation, error) {
	if strings.TrimSpace(text) == "" {
		return nil, errors.New("record research observation: text is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("record research observation: begin: %w", err)
	}
	defer tx.Rollback()
	var status string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM research_plans WHERE id = ?`, planID).Scan(&status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("record research observation: plan %q not found", planID)
		}
		return nil, fmt.Errorf("record research observation: find plan: %w", err)
	}
	if status == "supports" || status == "does-not-support" {
		return nil, errors.New("record research observation: plan has already been reviewed")
	}
	if observedAt.IsZero() {
		observedAt = time.Now().UTC()
	} else {
		observedAt = observedAt.UTC()
	}
	id := uuid.New().String()
	now := time.Now().UTC()
	var sourceValue sql.NullString
	if strings.TrimSpace(source) != "" {
		sourceValue = sql.NullString{String: source, Valid: true}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO research_observations (id, plan_id, text, source, observed_at, created_at) VALUES (?, ?, ?, ?, ?, ?)`, id, planID, text, sourceValue, observedAt, now); err != nil {
		return nil, fmt.Errorf("record research observation: %w", err)
	}
	if status == "planned" {
		if _, err := tx.ExecContext(ctx, `UPDATE research_plans SET status = 'running', updated_at = ? WHERE id = ?`, now, planID); err != nil {
			return nil, fmt.Errorf("record research observation: open plan: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("record research observation: commit: %w", err)
	}
	return &ResearchObservation{ID: id, PlanID: planID, Text: text, Source: sourceValue, ObservedAt: observedAt, CreatedAt: now}, nil
}

func (s *SQLiteStore) ReviewResearchPlan(ctx context.Context, planID, status, summary string) error {
	if !researchStatuses[status] {
		return fmt.Errorf("review research plan: invalid result %q", status)
	}
	if strings.TrimSpace(summary) == "" {
		return errors.New("review research plan: summary is required")
	}
	var current string
	if err := s.db.QueryRowContext(ctx, `SELECT status FROM research_plans WHERE id = ?`, planID).Scan(&current); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("review research plan: plan %q not found", planID)
		}
		return fmt.Errorf("review research plan: find plan: %w", err)
	}
	if current == "supports" || current == "does-not-support" {
		return errors.New("review research plan: plan has already been reviewed")
	}
	_, err := s.db.ExecContext(ctx, `UPDATE research_plans SET status = ?, review_summary = ?, updated_at = ? WHERE id = ?`, status, summary, time.Now().UTC(), planID)
	if err != nil {
		return fmt.Errorf("review research plan: %w", err)
	}
	return nil
}

func scanResearchPlan(row *sql.Row) (*ResearchPlan, error) {
	var plan ResearchPlan
	err := row.Scan(&plan.ID, &plan.ProductID, &plan.FeatureID, &plan.Decision, &plan.Hypothesis, &plan.Method, &plan.ParticipantFit, &plan.Procedure, &plan.ObservablePrediction, &plan.DecisionRule, &plan.Status, &plan.ReviewSummary, &plan.FollowUpAt, &plan.CreatedAt, &plan.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &plan, nil
}

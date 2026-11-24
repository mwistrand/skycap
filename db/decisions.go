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

var decisionStatuses = map[string]bool{
	"build": true, "revise": true, "defer": true, "stop": true,
}

func (s *SQLiteStore) CreateDecisionBrief(ctx context.Context, productID, featureID, desiredOutcome, userProblem, owner string, reviewAt *time.Time) (*DecisionBrief, error) {
	for _, value := range []string{desiredOutcome, userProblem, owner} {
		if strings.TrimSpace(value) == "" {
			return nil, errors.New("create decision brief: outcome, problem, and owner are required")
		}
	}
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM features WHERE id = ? AND product_id = ?`, featureID, productID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("create decision brief: feature %q does not belong to product %q", featureID, productID)
		}
		return nil, fmt.Errorf("create decision brief: check feature: %w", err)
	}
	var open int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM decision_briefs WHERE feature_id = ? AND status = 'draft'`, featureID).Scan(&open); err != nil {
		return nil, fmt.Errorf("create decision brief: check open brief: %w", err)
	}
	if open > 0 {
		return nil, errors.New("create decision brief: feature already has an open brief")
	}
	id := uuid.NewString()
	now := time.Now().UTC()
	var review sql.NullTime
	if reviewAt != nil {
		review = sql.NullTime{Time: reviewAt.UTC(), Valid: true}
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO decision_briefs
		(id, product_id, feature_id, desired_outcome, user_problem, decision_owner, review_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, productID, featureID, desiredOutcome, userProblem, owner, review, now, now); err != nil {
		return nil, fmt.Errorf("create decision brief: %w", err)
	}
	return &DecisionBrief{ID: id, ProductID: productID, FeatureID: featureID, DesiredOutcome: desiredOutcome, UserProblem: userProblem, DecisionOwner: owner, Status: "draft", ReviewAt: review, CreatedAt: now, UpdatedAt: now}, nil
}

const decisionBriefColumns = `id, product_id, feature_id, desired_outcome, user_problem, decision_owner, status, chosen_option, rationale, scope_in, scope_out, change_condition, review_at, created_at, updated_at`

func (s *SQLiteStore) GetLatestDecisionBrief(ctx context.Context, featureID string) (*DecisionBrief, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+decisionBriefColumns+` FROM decision_briefs WHERE feature_id = ? ORDER BY created_at DESC, id DESC LIMIT 1`, featureID)
	brief, err := scanDecisionBrief(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get latest decision brief: %w", err)
	}
	return brief, nil
}

func (s *SQLiteStore) GetDecisionBrief(ctx context.Context, decisionID string) (*DecisionBrief, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+decisionBriefColumns+` FROM decision_briefs WHERE id = ?`, decisionID)
	brief, err := scanDecisionBrief(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get decision brief: %w", err)
	}
	return brief, nil
}

func (s *SQLiteStore) ListDecisionBriefs(ctx context.Context, featureID string) ([]DecisionBrief, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+decisionBriefColumns+` FROM decision_briefs WHERE feature_id = ? ORDER BY created_at DESC, id DESC`, featureID)
	if err != nil {
		return nil, fmt.Errorf("list decision briefs: %w", err)
	}
	defer rows.Close()
	var briefs []DecisionBrief
	for rows.Next() {
		brief, err := scanDecisionBrief(rows)
		if err != nil {
			return nil, fmt.Errorf("scan decision brief: %w", err)
		}
		briefs = append(briefs, *brief)
	}
	return briefs, rows.Err()
}

func (s *SQLiteStore) AddDecisionAlternative(ctx context.Context, decisionID, name, userBenefit, strategicFit, uncertainty, effort, dependencies, maintenance string) (*DecisionAlternative, error) {
	for _, value := range []string{name, userBenefit, strategicFit, uncertainty, effort, dependencies, maintenance} {
		if strings.TrimSpace(value) == "" {
			return nil, errors.New("add decision alternative: all comparison fields are required")
		}
	}
	var status string
	if err := s.db.QueryRowContext(ctx, `SELECT status FROM decision_briefs WHERE id = ?`, decisionID).Scan(&status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("add decision alternative: decision %q not found", decisionID)
		}
		return nil, fmt.Errorf("add decision alternative: find decision: %w", err)
	}
	if status != "draft" {
		return nil, errors.New("add decision alternative: decision is already finalized")
	}
	id := uuid.NewString()
	now := time.Now().UTC()
	_, err := s.db.ExecContext(ctx, `INSERT INTO decision_alternatives
		(id, decision_id, name, user_benefit, strategic_fit, uncertainty, effort, dependencies, maintenance, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, decisionID, name, userBenefit, strategicFit, uncertainty, effort, dependencies, maintenance, now)
	if err != nil {
		return nil, fmt.Errorf("add decision alternative: %w", err)
	}
	return &DecisionAlternative{ID: id, DecisionID: decisionID, Name: name, UserBenefit: userBenefit, StrategicFit: strategicFit, Uncertainty: uncertainty, Effort: effort, Dependencies: dependencies, Maintenance: maintenance, CreatedAt: now}, nil
}

func (s *SQLiteStore) ListDecisionAlternatives(ctx context.Context, decisionID string) ([]DecisionAlternative, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, decision_id, name, user_benefit, strategic_fit, uncertainty, effort, dependencies, maintenance, selected, created_at FROM decision_alternatives WHERE decision_id = ? ORDER BY created_at, id`, decisionID)
	if err != nil {
		return nil, fmt.Errorf("list decision alternatives: %w", err)
	}
	defer rows.Close()
	var alternatives []DecisionAlternative
	for rows.Next() {
		var alternative DecisionAlternative
		if err := rows.Scan(&alternative.ID, &alternative.DecisionID, &alternative.Name, &alternative.UserBenefit, &alternative.StrategicFit, &alternative.Uncertainty, &alternative.Effort, &alternative.Dependencies, &alternative.Maintenance, &alternative.Selected, &alternative.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan decision alternative: %w", err)
		}
		alternatives = append(alternatives, alternative)
	}
	return alternatives, rows.Err()
}

func (s *SQLiteStore) FinalizeDecision(ctx context.Context, decisionID, alternativeID, status, rationale, scopeIn, scopeOut, changeCondition string) error {
	if !decisionStatuses[status] {
		return fmt.Errorf("finalize decision: invalid status %q", status)
	}
	for _, value := range []string{rationale, scopeIn, scopeOut, changeCondition} {
		if strings.TrimSpace(value) == "" {
			return errors.New("finalize decision: rationale, scope in, scope out, and change condition are required")
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("finalize decision: begin: %w", err)
	}
	defer tx.Rollback()
	var current, featureID, productID string
	if err := tx.QueryRowContext(ctx, `SELECT status, product_id, feature_id FROM decision_briefs WHERE id = ?`, decisionID).Scan(&current, &productID, &featureID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("finalize decision: decision %q not found", decisionID)
		}
		return fmt.Errorf("finalize decision: find decision: %w", err)
	}
	if current != "draft" {
		return errors.New("finalize decision: decision is already finalized")
	}
	var chosen string
	if err := tx.QueryRowContext(ctx, `SELECT name FROM decision_alternatives WHERE id = ? AND decision_id = ?`, alternativeID, decisionID).Scan(&chosen); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("finalize decision: alternative does not belong to decision")
		}
		return fmt.Errorf("finalize decision: find alternative: %w", err)
	}
	now := time.Now().UTC()
	if _, err := tx.ExecContext(ctx, `UPDATE decision_alternatives SET selected = CASE WHEN id = ? THEN 1 ELSE 0 END WHERE decision_id = ?`, alternativeID, decisionID); err != nil {
		return fmt.Errorf("finalize decision: select alternative: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE decision_briefs SET status = ?, chosen_option = ?, rationale = ?, scope_in = ?, scope_out = ?, change_condition = ?, updated_at = ? WHERE id = ?`, status, chosen, rationale, scopeIn, scopeOut, changeCondition, now, decisionID); err != nil {
		return fmt.Errorf("finalize decision: save decision: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE artifacts SET review_status = 'needs-review', review_reason = ?, proposed_revision = CASE WHEN review_status = 'current' OR proposed_revision IS NULL OR proposed_revision = '' THEN ? ELSE proposed_revision END, updated_at = ? WHERE product_id = ? AND feature_id = ?`, "Decision changed: "+decisionID, "Review this document against the selected option and scope.", now, productID, featureID); err != nil {
		return fmt.Errorf("finalize decision: flag artifacts: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finalize decision: commit: %w", err)
	}
	return nil
}

func (s *SQLiteStore) ListEvidenceLinksForTarget(ctx context.Context, targetType, targetID string) ([]EvidenceLink, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, finding_id, target_type, target_id, relation, created_at FROM evidence_links WHERE target_type = ? AND target_id = ? ORDER BY created_at`, targetType, targetID)
	if err != nil {
		return nil, fmt.Errorf("list evidence links for target: %w", err)
	}
	defer rows.Close()
	var links []EvidenceLink
	for rows.Next() {
		var link EvidenceLink
		if err := rows.Scan(&link.ID, &link.FindingID, &link.TargetType, &link.TargetID, &link.Relation, &link.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan evidence link: %w", err)
		}
		links = append(links, link)
	}
	return links, rows.Err()
}

type decisionBriefScanner interface{ Scan(...any) error }

func scanDecisionBrief(row decisionBriefScanner) (*DecisionBrief, error) {
	var brief DecisionBrief
	err := row.Scan(&brief.ID, &brief.ProductID, &brief.FeatureID, &brief.DesiredOutcome, &brief.UserProblem, &brief.DecisionOwner, &brief.Status, &brief.ChosenOption, &brief.Rationale, &brief.ScopeIn, &brief.ScopeOut, &brief.ChangeCondition, &brief.ReviewAt, &brief.CreatedAt, &brief.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &brief, nil
}

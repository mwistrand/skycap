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

var roadmapStages = map[string]bool{"now": true, "next": true, "later": true}

func (s *SQLiteStore) GetRoadmap(ctx context.Context, productID string) (*Roadmap, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, product_id, vision, target_segment, customer_outcomes, business_outcomes, strategic_bets, constraints, tradeoffs, created_at, updated_at FROM roadmap_context WHERE product_id = ?`, productID)
	var roadmap Roadmap
	if err := row.Scan(&roadmap.ID, &roadmap.ProductID, &roadmap.Vision, &roadmap.TargetSegment, &roadmap.CustomerOutcomes, &roadmap.BusinessOutcomes, &roadmap.StrategicBets, &roadmap.Constraints, &roadmap.Tradeoffs, &roadmap.CreatedAt, &roadmap.UpdatedAt); errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("get roadmap: %w", err)
	}
	return &roadmap, nil
}

func (s *SQLiteStore) SetRoadmapContext(ctx context.Context, productID, vision, targetSegment, customerOutcomes, businessOutcomes, strategicBets, constraints, tradeoffs string) (*Roadmap, error) {
	values := []string{vision, targetSegment, customerOutcomes, businessOutcomes, strategicBets, constraints, tradeoffs}
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			return nil, errors.New("set roadmap context: all context fields are required")
		}
	}
	now := time.Now().UTC()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO roadmap_context
		(id, product_id, vision, target_segment, customer_outcomes, business_outcomes, strategic_bets, constraints, tradeoffs, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(product_id) DO UPDATE SET vision = excluded.vision, target_segment = excluded.target_segment,
		customer_outcomes = excluded.customer_outcomes, business_outcomes = excluded.business_outcomes,
		strategic_bets = excluded.strategic_bets, constraints = excluded.constraints, tradeoffs = excluded.tradeoffs, updated_at = excluded.updated_at`,
		uuid.NewString(), productID, vision, targetSegment, customerOutcomes, businessOutcomes, strategicBets, constraints, tradeoffs, now, now); err != nil {
		return nil, fmt.Errorf("set roadmap context: %w", err)
	}
	return s.GetRoadmap(ctx, productID)
}

func (s *SQLiteStore) AddRoadmapItem(ctx context.Context, productID, stage, initiative, outcome, rationale, uncertainty, dependencies, effort string) (*RoadmapItem, error) {
	if !roadmapStages[stage] {
		return nil, fmt.Errorf("add roadmap item: invalid stage %q", stage)
	}
	for _, value := range []string{initiative, outcome, rationale, uncertainty, dependencies, effort} {
		if strings.TrimSpace(value) == "" {
			return nil, errors.New("add roadmap item: all item fields are required")
		}
	}
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO roadmap_items
		(id, product_id, stage, initiative, outcome, rationale, uncertainty, dependencies, effort, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, productID, stage, initiative, outcome, rationale, uncertainty, dependencies, effort, now, now); err != nil {
		return nil, fmt.Errorf("add roadmap item: %w", err)
	}
	return &RoadmapItem{ID: id, ProductID: productID, Stage: stage, Initiative: initiative, Outcome: outcome, Rationale: rationale, Uncertainty: uncertainty, Dependencies: dependencies, Effort: effort, CreatedAt: now, UpdatedAt: now}, nil
}

func (s *SQLiteStore) ListRoadmapItems(ctx context.Context, productID string) ([]RoadmapItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, product_id, stage, initiative, outcome, rationale, uncertainty, dependencies, effort, created_at, updated_at FROM roadmap_items WHERE product_id = ? ORDER BY CASE stage WHEN 'now' THEN 1 WHEN 'next' THEN 2 ELSE 3 END, created_at, id`, productID)
	if err != nil {
		return nil, fmt.Errorf("list roadmap items: %w", err)
	}
	defer rows.Close()
	var items []RoadmapItem
	for rows.Next() {
		var item RoadmapItem
		if err := rows.Scan(&item.ID, &item.ProductID, &item.Stage, &item.Initiative, &item.Outcome, &item.Rationale, &item.Uncertainty, &item.Dependencies, &item.Effort, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan roadmap item: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *SQLiteStore) UpdateRoadmapItemStage(ctx context.Context, productID, itemID, stage string) error {
	if !roadmapStages[stage] {
		return fmt.Errorf("move roadmap item: invalid stage %q", stage)
	}
	result, err := s.db.ExecContext(ctx, `UPDATE roadmap_items SET stage = ?, updated_at = ? WHERE product_id = ? AND id = ?`, stage, time.Now().UTC(), productID, itemID)
	if err != nil {
		return fmt.Errorf("move roadmap item: %w", err)
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return fmt.Errorf("move roadmap item: item %q not found", itemID)
	}
	return nil
}

func (s *SQLiteStore) DeleteRoadmapItem(ctx context.Context, productID, itemID string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM roadmap_items WHERE product_id = ? AND id = ?`, productID, itemID)
	if err != nil {
		return fmt.Errorf("delete roadmap item: %w", err)
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return fmt.Errorf("delete roadmap item: item %q not found", itemID)
	}
	return nil
}

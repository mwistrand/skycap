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

var evidenceKinds = map[string]bool{
	"quotation":   true,
	"observation": true,
	"inference":   true,
}

var evidenceTargetTypes = map[string]bool{
	"assumption": true,
	"decision":   true,
}

var evidenceRelations = map[string]bool{
	"supports":    true,
	"contradicts": true,
	"informs":     true,
}

// CreateEvidenceSource records a source at product or feature scope.
func (s *SQLiteStore) CreateEvidenceSource(ctx context.Context, productID string, featureID *string, reference string, sourceDate *time.Time, userSegment string) (*EvidenceSource, error) {
	if strings.TrimSpace(reference) == "" {
		return nil, errors.New("create evidence source: reference is required")
	}
	if featureID != nil {
		var exists int
		err := s.db.QueryRowContext(ctx,
			`SELECT 1 FROM features WHERE id = ? AND product_id = ?`, *featureID, productID,
		).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("create evidence source: feature %q does not belong to product %q", *featureID, productID)
		}
		if err != nil {
			return nil, fmt.Errorf("create evidence source: check feature ownership: %w", err)
		}
	}
	id := uuid.New().String()
	now := time.Now().UTC()
	var fid, segment sql.NullString
	if featureID != nil {
		fid = sql.NullString{String: *featureID, Valid: true}
	}
	if userSegment != "" {
		segment = sql.NullString{String: userSegment, Valid: true}
	}
	var date sql.NullTime
	if sourceDate != nil {
		date = sql.NullTime{Time: sourceDate.UTC(), Valid: true}
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO evidence_sources (id, product_id, feature_id, reference, source_date, user_segment, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, id, productID, fid, reference, date, segment, now)
	if err != nil {
		return nil, fmt.Errorf("create evidence source: %w", err)
	}
	return &EvidenceSource{
		ID: id, ProductID: productID, FeatureID: fid, Reference: reference,
		SourceDate: date, UserSegment: segment, CreatedAt: now,
	}, nil
}

// ListEvidenceSources returns product-level sources when featureID is nil,
// or sources attached to that feature otherwise.
func (s *SQLiteStore) ListEvidenceSources(ctx context.Context, productID string, featureID *string) ([]EvidenceSource, error) {
	query := `SELECT id, product_id, feature_id, reference, source_date, user_segment, created_at
		FROM evidence_sources WHERE product_id = ? AND feature_id IS NULL ORDER BY created_at`
	args := []any{productID}
	if featureID != nil {
		query = `SELECT id, product_id, feature_id, reference, source_date, user_segment, created_at
			FROM evidence_sources WHERE product_id = ? AND feature_id = ? ORDER BY created_at`
		args = append(args, *featureID)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list evidence sources: %w", err)
	}
	defer rows.Close()

	var sources []EvidenceSource
	for rows.Next() {
		var source EvidenceSource
		if err := rows.Scan(&source.ID, &source.ProductID, &source.FeatureID, &source.Reference, &source.SourceDate, &source.UserSegment, &source.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan evidence source: %w", err)
		}
		sources = append(sources, source)
	}
	return sources, rows.Err()
}

// RecordEvidencePassage stores the original source text. It is not updated
// when a finding extracted from it is corrected.
func (s *SQLiteStore) RecordEvidencePassage(ctx context.Context, sourceID, text string) (*EvidencePassage, error) {
	if strings.TrimSpace(text) == "" {
		return nil, errors.New("record evidence passage: text is required")
	}
	id := uuid.New().String()
	now := time.Now().UTC()
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO evidence_passages (id, source_id, text, created_at) VALUES (?, ?, ?, ?)`,
		id, sourceID, text, now); err != nil {
		return nil, fmt.Errorf("record evidence passage: %w", err)
	}
	return &EvidencePassage{ID: id, SourceID: sourceID, Text: text, CreatedAt: now}, nil
}

// ListEvidencePassages returns original passages in source order.
func (s *SQLiteStore) ListEvidencePassages(ctx context.Context, sourceID string) ([]EvidencePassage, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, source_id, text, created_at FROM evidence_passages
		WHERE source_id = ? ORDER BY created_at`, sourceID)
	if err != nil {
		return nil, fmt.Errorf("list evidence passages: %w", err)
	}
	defer rows.Close()

	var passages []EvidencePassage
	for rows.Next() {
		var passage EvidencePassage
		if err := rows.Scan(&passage.ID, &passage.SourceID, &passage.Text, &passage.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan evidence passage: %w", err)
		}
		passages = append(passages, passage)
	}
	return passages, rows.Err()
}

// RecordEvidenceFinding stores a finding and its immutable original text.
func (s *SQLiteStore) RecordEvidenceFinding(ctx context.Context, sourceID string, passageID *string, kind, text string, accepted bool) (*EvidenceFinding, error) {
	if !evidenceKinds[kind] {
		return nil, fmt.Errorf("record evidence finding: invalid kind %q", kind)
	}
	if strings.TrimSpace(text) == "" {
		return nil, errors.New("record evidence finding: text is required")
	}
	id := uuid.New().String()
	now := time.Now().UTC()
	var pid sql.NullString
	if passageID != nil {
		pid = sql.NullString{String: *passageID, Valid: true}
		var exists int
		err := s.db.QueryRowContext(ctx,
			`SELECT 1 FROM evidence_passages WHERE id = ? AND source_id = ?`, *passageID, sourceID,
		).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.New("record evidence finding: passage does not belong to source")
		}
		if err != nil {
			return nil, fmt.Errorf("record evidence finding: check passage: %w", err)
		}
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO evidence_findings
			(id, source_id, passage_id, kind, text, original_text, accepted, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, sourceID, pid, kind, text, text, accepted, now, now); err != nil {
		return nil, fmt.Errorf("record evidence finding: %w", err)
	}
	return &EvidenceFinding{
		ID: id, SourceID: sourceID, PassageID: pid, Kind: kind,
		Text: text, OriginalText: text, Accepted: accepted,
		CreatedAt: now, UpdatedAt: now,
	}, nil
}

// ListEvidenceFindings returns findings from sources at the requested scope.
func (s *SQLiteStore) ListEvidenceFindings(ctx context.Context, productID string, featureID *string) ([]EvidenceFinding, error) {
	query := `SELECT ef.id, ef.source_id, ef.passage_id, ef.kind, ef.text, ef.original_text,
			ef.accepted, ef.created_at, ef.updated_at
		FROM evidence_findings ef JOIN evidence_sources es ON es.id = ef.source_id
		WHERE es.product_id = ? AND es.feature_id IS NULL ORDER BY ef.created_at`
	args := []any{productID}
	if featureID != nil {
		query = `SELECT ef.id, ef.source_id, ef.passage_id, ef.kind, ef.text, ef.original_text,
			ef.accepted, ef.created_at, ef.updated_at
		FROM evidence_findings ef JOIN evidence_sources es ON es.id = ef.source_id
		WHERE es.product_id = ? AND es.feature_id = ? ORDER BY ef.created_at`
		args = append(args, *featureID)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list evidence findings: %w", err)
	}
	defer rows.Close()

	var findings []EvidenceFinding
	for rows.Next() {
		var finding EvidenceFinding
		if err := rows.Scan(&finding.ID, &finding.SourceID, &finding.PassageID, &finding.Kind, &finding.Text, &finding.OriginalText, &finding.Accepted, &finding.CreatedAt, &finding.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan evidence finding: %w", err)
		}
		findings = append(findings, finding)
	}
	return findings, rows.Err()
}

// UpdateEvidenceFinding corrects only the current finding text and acceptance.
func (s *SQLiteStore) UpdateEvidenceFinding(ctx context.Context, id, text string, accepted bool) error {
	if strings.TrimSpace(text) == "" {
		return errors.New("update evidence finding: text is required")
	}
	result, err := s.db.ExecContext(ctx, `
		UPDATE evidence_findings SET text = ?, accepted = ?, updated_at = ? WHERE id = ?`,
		text, accepted, time.Now().UTC(), id)
	if err != nil {
		return fmt.Errorf("update evidence finding: %w", err)
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return fmt.Errorf("update evidence finding: finding %q not found", id)
	}
	return s.flagArtifactsForFinding(ctx, id)
}

// DeleteEvidenceFinding discards a finding without deleting the source or
// passage it came from. Any links are removed by the FK cascade.
func (s *SQLiteStore) DeleteEvidenceFinding(ctx context.Context, id string) error {
	if err := s.flagArtifactsForFinding(ctx, id); err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, `DELETE FROM evidence_findings WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete evidence finding: %w", err)
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return fmt.Errorf("delete evidence finding: finding %q not found", id)
	}
	return nil
}

// LinkEvidenceFinding records how a finding bears on an assumption or decision.
func (s *SQLiteStore) LinkEvidenceFinding(ctx context.Context, findingID, targetType, targetID, relation string) (*EvidenceLink, error) {
	if !evidenceTargetTypes[targetType] {
		return nil, fmt.Errorf("link evidence finding: invalid target type %q", targetType)
	}
	if !evidenceRelations[relation] {
		return nil, fmt.Errorf("link evidence finding: invalid relation %q", relation)
	}
	if strings.TrimSpace(targetID) == "" {
		return nil, errors.New("link evidence finding: target ID is required")
	}
	id := uuid.New().String()
	now := time.Now().UTC()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO evidence_links (id, finding_id, target_type, target_id, relation, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, id, findingID, targetType, targetID, relation, now)
	if err != nil {
		return nil, fmt.Errorf("link evidence finding: %w", err)
	}
	if err := s.flagArtifactsForFinding(ctx, findingID); err != nil {
		return nil, err
	}
	return &EvidenceLink{ID: id, FindingID: findingID, TargetType: targetType, TargetID: targetID, Relation: relation, CreatedAt: now}, nil
}

// flagArtifactsForFinding invalidates documents in the source scope and in any
// decision scope linked to the finding. It never edits the document file.
func (s *SQLiteStore) flagArtifactsForFinding(ctx context.Context, findingID string) error {
	rows, err := s.db.QueryContext(ctx, `
		SELECT es.product_id, es.feature_id
		FROM evidence_findings ef JOIN evidence_sources es ON es.id = ef.source_id
		WHERE ef.id = ?
		UNION
		SELECT db.product_id, db.feature_id
		FROM evidence_links el JOIN decision_briefs db ON db.id = el.target_id
		WHERE el.finding_id = ? AND el.target_type = 'decision'`, findingID, findingID)
	if err != nil {
		return fmt.Errorf("flag artifacts for finding: find scopes: %w", err)
	}
	var scopes []struct {
		productID string
		featureID sql.NullString
	}

	for rows.Next() {
		var scope struct {
			productID string
			featureID sql.NullString
		}
		if err := rows.Scan(&scope.productID, &scope.featureID); err != nil {
			return fmt.Errorf("flag artifacts for finding: scan scope: %w", err)
		}
		scopes = append(scopes, scope)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("flag artifacts for finding: close scopes: %w", err)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	const proposal = "Review claims affected by this evidence and update the document if needed."
	for _, scope := range scopes {
		var feature *string
		if scope.featureID.Valid {
			feature = &scope.featureID.String
		}
		if err := s.flagArtifactsForScope(ctx, scope.productID, feature, "Evidence changed: "+findingID, proposal); err != nil {
			return err
		}
	}
	return nil
}

// ListEvidenceLinks returns links in creation order.
func (s *SQLiteStore) ListEvidenceLinks(ctx context.Context, findingID string) ([]EvidenceLink, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, finding_id, target_type, target_id, relation, created_at
		FROM evidence_links WHERE finding_id = ? ORDER BY created_at`, findingID)
	if err != nil {
		return nil, fmt.Errorf("list evidence links: %w", err)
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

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

// CreateSession starts a new session for a product, optionally scoped to a feature.
func (s *SQLiteStore) CreateSession(ctx context.Context, productID string, featureID *string, purpose string) (*Session, error) {
	id := uuid.New().String()
	now := time.Now().UTC()

	var fid sql.NullString
	if featureID != nil {
		fid = sql.NullString{String: *featureID, Valid: true}
	}

	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions (id, product_id, feature_id, purpose, started_at, last_active)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		id, productID, fid, purpose, now, now,
	)
	if err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}

	return &Session{
		ID:         id,
		ProductID:  productID,
		FeatureID:  fid,
		Purpose:    purpose,
		StartedAt:  now,
		LastActive: now,
	}, nil
}

// ListSessions returns sessions for a product, optionally filtered by feature.
func (s *SQLiteStore) ListSessions(ctx context.Context, productID string, featureID *string) ([]Session, error) {
	var rows *sql.Rows
	var err error

	if featureID != nil {
		rows, err = s.db.QueryContext(ctx,
			`SELECT id, product_id, feature_id, purpose, started_at, last_active
			 FROM sessions WHERE product_id = ? AND feature_id = ? ORDER BY started_at DESC`, productID, *featureID,
		)
	} else {
		rows, err = s.db.QueryContext(ctx,
			`SELECT id, product_id, feature_id, purpose, started_at, last_active
			 FROM sessions WHERE product_id = ? AND feature_id IS NULL ORDER BY started_at DESC`, productID,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer rows.Close()

	var sessions []Session
	for rows.Next() {
		var sess Session
		if err := rows.Scan(&sess.ID, &sess.ProductID, &sess.FeatureID, &sess.Purpose, &sess.StartedAt, &sess.LastActive); err != nil {
			return nil, fmt.Errorf("scan session: %w", err)
		}
		sessions = append(sessions, sess)
	}
	return sessions, rows.Err()
}

// SaveCheckpoint persists a conversation checkpoint within a session.
func (s *SQLiteStore) SaveCheckpoint(ctx context.Context, sessionID string, note string, messages json.RawMessage) (*Checkpoint, error) {
	id := uuid.New().String()
	now := time.Now().UTC()

	var n sql.NullString
	if note != "" {
		n = sql.NullString{String: note, Valid: true}
	}

	_, err := s.db.ExecContext(ctx,
		`INSERT INTO checkpoints (id, session_id, note, messages, created_at)
		 VALUES (?, ?, ?, ?, ?)`,
		id, sessionID, n, string(messages), now,
	)
	if err != nil {
		return nil, fmt.Errorf("save checkpoint: %w", err)
	}

	return &Checkpoint{
		ID:        id,
		SessionID: sessionID,
		Note:      n,
		Messages:  messages,
		CreatedAt: now,
	}, nil
}

// GetLatestCheckpoint returns the most recent checkpoint for a session, or (nil, nil) if none.
func (s *SQLiteStore) GetLatestCheckpoint(ctx context.Context, sessionID string) (*Checkpoint, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, session_id, note, messages, created_at
		 FROM checkpoints WHERE session_id = ? ORDER BY created_at DESC LIMIT 1`, sessionID,
	)

	var cp Checkpoint
	var msgs string
	err := row.Scan(&cp.ID, &cp.SessionID, &cp.Note, &msgs, &cp.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get latest checkpoint: %w", err)
	}
	cp.Messages = json.RawMessage(msgs)
	return &cp, nil
}

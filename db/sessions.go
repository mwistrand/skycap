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
// messages is validated as a JSON array at this boundary (see
// validateMessagesJSON) rather than trusting in-process callers.
func (s *SQLiteStore) SaveCheckpoint(ctx context.Context, sessionID string, note string, messages json.RawMessage) (*Checkpoint, error) {
	if err := validateMessagesJSON(messages); err != nil {
		return nil, fmt.Errorf("save checkpoint: %w", err)
	}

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
		`SELECT id, session_id, note, messages, summary, created_at
		 FROM checkpoints WHERE session_id = ? ORDER BY created_at DESC LIMIT 1`, sessionID,
	)

	var cp Checkpoint
	var msgs string
	err := row.Scan(&cp.ID, &cp.SessionID, &cp.Note, &msgs, &cp.Summary, &cp.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get latest checkpoint: %w", err)
	}
	cp.Messages = json.RawMessage(msgs)
	return &cp, nil
}

// UpdateCheckpointSummary sets the cached AI summary for a checkpoint.
// Returns a "not found"-shaped error when the checkpoint id is unknown
// so callers can distinguish "summary stored" from "row vanished
// between fetch and update" (the recap flow has a real gap there
// because the user could delete the session before the async summary
// lands). Matches the existing pattern in UpdateProductIntake /
// UpdateFeatureIntake.
func (s *SQLiteStore) UpdateCheckpointSummary(ctx context.Context, checkpointID, summary string) error {
	result, err := s.db.ExecContext(ctx,
		`UPDATE checkpoints SET summary = ? WHERE id = ?`, summary, checkpointID,
	)
	if err != nil {
		return fmt.Errorf("update checkpoint summary: %w", err)
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return fmt.Errorf("update checkpoint summary: checkpoint %q not found", checkpointID)
	}
	return nil
}

// validateMessagesJSON enforces that the messages payload is a JSON
// array — every Skycap conversation checkpoint is an ordered list of
// turns — so downstream readers (ListSessionsWithSummary's
// json_array_length, ConversationSession.UnmarshalMessages) can rely on
// the invariant.
func validateMessagesJSON(messages json.RawMessage) error {
	if len(messages) == 0 {
		return errors.New("messages JSON is empty")
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(messages, &arr); err != nil {
		return fmt.Errorf("messages must be a JSON array: %w", err)
	}
	// Unmarshalling the literal `null` into a slice is a no-op that
	// leaves arr nil without error, so reject it explicitly.
	if arr == nil {
		return errors.New("messages must be a JSON array, got null")
	}
	return nil
}

// ListSessionsWithSummary returns all sessions for a product (across all features)
// with the message count from the latest checkpoint and the feature name if scoped.
//
// msg_count gates json_array_length behind json_valid + json_type so a
// legacy row written before SaveCheckpoint's validation (or any future
// direct-SQL writer) shows as "0 messages" instead of erroring out the
// whole query.
func (s *SQLiteStore) ListSessionsWithSummary(ctx context.Context, productID string) ([]SessionSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT
			s.id, s.product_id, s.feature_id, s.purpose, s.started_at, s.last_active,
			COALESCE(f.name, '') AS feature_name,
			COALESCE(cp.msg_count, 0) AS message_count
		FROM sessions s
		LEFT JOIN features f ON s.feature_id = f.id
		LEFT JOIN (
			SELECT session_id,
			       CASE
			           WHEN json_valid(messages) AND json_type(messages) = 'array'
			           THEN json_array_length(messages)
			           ELSE 0
			       END AS msg_count,
			       ROW_NUMBER() OVER (PARTITION BY session_id ORDER BY created_at DESC) AS rn
			FROM checkpoints
		) cp ON cp.session_id = s.id AND cp.rn = 1
		WHERE s.product_id = ?
		ORDER BY s.last_active DESC`,
		productID,
	)
	if err != nil {
		return nil, fmt.Errorf("list sessions with summary: %w", err)
	}
	defer rows.Close()

	var summaries []SessionSummary
	for rows.Next() {
		var ss SessionSummary
		if err := rows.Scan(
			&ss.ID, &ss.ProductID, &ss.FeatureID, &ss.Purpose,
			&ss.StartedAt, &ss.LastActive,
			&ss.FeatureName, &ss.MessageCount,
		); err != nil {
			return nil, fmt.Errorf("scan session summary: %w", err)
		}
		summaries = append(summaries, ss)
	}
	return summaries, rows.Err()
}

// DeleteSession removes a session and all its checkpoints in a single transaction.
func (s *SQLiteStore) DeleteSession(ctx context.Context, sessionID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `DELETE FROM checkpoints WHERE session_id = ?`, sessionID); err != nil {
		return fmt.Errorf("delete checkpoints: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, sessionID); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}

	return tx.Commit()
}

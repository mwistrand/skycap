package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// InputHistoryLimit is the maximum number of commands and chats retained.
const InputHistoryLimit = 100

func (s *SQLiteStore) ListInputHistory(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT text FROM
		(SELECT id, text FROM input_history ORDER BY id DESC LIMIT ?) ORDER BY id`, InputHistoryLimit)
	if err != nil {
		return nil, fmt.Errorf("list input history: %w", err)
	}
	defer rows.Close()

	var entries []string
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			return nil, fmt.Errorf("scan input history: %w", err)
		}
		entries = append(entries, text)
	}
	return entries, rows.Err()
}

func (s *SQLiteStore) RecordInputHistory(ctx context.Context, text string) (err error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	acquireCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	conn, err := s.db.Conn(acquireCtx)
	cancel()
	if err != nil {
		return fmt.Errorf("acquire input history connection: %w", err)
	}
	defer conn.Close()

	// Optional history must not wait for another writer; isolate the timeout change to this connection.
	var busyTimeout int
	if err := conn.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		return fmt.Errorf("read input history busy timeout: %w", err)
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA busy_timeout=0"); err != nil {
		return fmt.Errorf("set input history busy timeout: %w", err)
	}
	defer func() {
		if _, restoreErr := conn.ExecContext(context.WithoutCancel(ctx), fmt.Sprintf("PRAGMA busy_timeout=%d", busyTimeout)); restoreErr != nil {
			err = errors.Join(err, fmt.Errorf("restore input history busy timeout: %w", restoreErr))
		}
	}()

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin input history: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO input_history (text) VALUES (?)`, text); err != nil {
		return fmt.Errorf("record input history: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM input_history WHERE id NOT IN
		(SELECT id FROM input_history ORDER BY id DESC LIMIT ?)`, InputHistoryLimit); err != nil {
		return fmt.Errorf("trim input history: %w", err)
	}
	return tx.Commit()
}

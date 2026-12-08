package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// DocumentRevision is an immutable accepted Markdown snapshot.
type DocumentRevision struct {
	Inputs    []DocumentInput
	Number    int
	Content   string
	Summary   string
	CreatedAt time.Time
}

// DocumentWork persists a proposal and conversation across restarts.
type DocumentWork struct {
	Base      int
	Proposal  string
	SessionID string
	Inputs    []DocumentInput
}

func applyDocumentSchema(tx *sql.Tx) error {
	for _, query := range []string{
		`CREATE TABLE document_revisions (artifact_id TEXT NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE, number INTEGER NOT NULL, content TEXT NOT NULL, summary TEXT NOT NULL, created_at DATETIME NOT NULL, PRIMARY KEY(artifact_id, number))`,
		`CREATE TABLE document_inputs (artifact_id TEXT NOT NULL, target_revision INTEGER NOT NULL, source_id TEXT NOT NULL, revision INTEGER NOT NULL, PRIMARY KEY(artifact_id,target_revision,source_id), FOREIGN KEY(artifact_id,target_revision) REFERENCES document_revisions(artifact_id,number) ON DELETE CASCADE, FOREIGN KEY(source_id,revision) REFERENCES document_revisions(artifact_id,number) ON DELETE CASCADE)`,
		`CREATE TABLE document_work (artifact_id TEXT PRIMARY KEY REFERENCES artifacts(id) ON DELETE CASCADE, base INTEGER NOT NULL, proposal TEXT NOT NULL DEFAULT '', inputs TEXT NOT NULL DEFAULT '[]', session_id TEXT REFERENCES sessions(id) ON DELETE SET NULL)`,
	} {
		if _, err := tx.Exec(query); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLiteStore) DocumentHistory(ctx context.Context, id string) ([]DocumentRevision, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT number, content, summary, created_at FROM document_revisions WHERE artifact_id = ? ORDER BY number`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var revisions []DocumentRevision
	for rows.Next() {
		var r DocumentRevision
		if err := rows.Scan(&r.Number, &r.Content, &r.Summary, &r.CreatedAt); err != nil {
			return nil, err
		}
		revisions = append(revisions, r)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	links, err := s.db.QueryContext(ctx, `SELECT target_revision,source_id,revision FROM document_inputs WHERE artifact_id=? ORDER BY target_revision,source_id`, id)
	if err != nil {
		return nil, err
	}
	defer links.Close()
	for links.Next() {
		var number int
		var input DocumentInput
		if err = links.Scan(&number, &input.SourceID, &input.Revision); err != nil {
			return nil, err
		}
		for i := range revisions {
			if revisions[i].Number == number {
				revisions[i].Inputs = append(revisions[i].Inputs, input)
				break
			}
		}
	}
	return revisions, links.Err()
}

func (s *SQLiteStore) DocumentWork(ctx context.Context, id string) (DocumentWork, error) {
	var w DocumentWork
	var inputs string
	err := s.db.QueryRowContext(ctx, `SELECT base, proposal, COALESCE(session_id,''), inputs FROM document_work WHERE artifact_id = ?`, id).Scan(&w.Base, &w.Proposal, &w.SessionID, &inputs)
	if err == sql.ErrNoRows {
		err = nil
	}
	if err == nil && inputs != "" {
		err = json.Unmarshal([]byte(inputs), &w.Inputs)
	}
	return w, err
}

func (s *SQLiteStore) SaveDocumentWork(ctx context.Context, id string, w DocumentWork) error {
	data, err := json.Marshal(w.Inputs)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO document_work(artifact_id,base,proposal,session_id,inputs) VALUES(?,?,?,NULLIF(?,''),?) ON CONFLICT(artifact_id) DO UPDATE SET base=excluded.base, proposal=excluded.proposal, session_id=excluded.session_id, inputs=excluded.inputs`, id, w.Base, w.Proposal, w.SessionID, string(data))
	return err
}

// SaveDocumentRevision uses the expected revision to reject stale edits.
func (s *SQLiteStore) SaveDocumentRevision(ctx context.Context, id string, base int, content, summary string, inputs ...DocumentInput) error {
	if strings.TrimSpace(content) == "" {
		return fmt.Errorf("document content is empty")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(number),0) FROM document_revisions WHERE artifact_id=?`, id).Scan(&current); err != nil {
		return err
	}
	if current != base {
		return fmt.Errorf("document changed from v%d to v%d; refresh the proposal", base, current)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO document_revisions VALUES(?,?,?,?,?)`, id, base+1, content, summary, time.Now().UTC()); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO document_inputs SELECT artifact_id,?,source_id,revision FROM document_inputs WHERE artifact_id=? AND target_revision=?`, base+1, id, base); err != nil {
		return err
	}
	for _, input := range inputs {
		if _, err = tx.ExecContext(ctx, `INSERT INTO document_inputs(artifact_id,target_revision,source_id,revision) VALUES(?,?,?,?) ON CONFLICT(artifact_id,target_revision,source_id) DO UPDATE SET revision=excluded.revision`, id, base+1, input.SourceID, input.Revision); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE document_work SET base=?, proposal='' WHERE artifact_id=?`, base+1, id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE artifacts SET review_status='needs-review', review_reason=? WHERE id IN (SELECT artifact_id FROM document_inputs WHERE source_id=? AND revision<? AND target_revision=(SELECT MAX(number) FROM document_revisions WHERE artifact_id=document_inputs.artifact_id))`, fmt.Sprintf("Referenced document %s changed to v%d", id, base+1), id, base+1); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLiteStore) UpdateDocumentFile(ctx context.Context, id, identity string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE artifacts SET file_identity=?, updated_at=? WHERE id=?`, identity, time.Now().UTC(), id)
	return err
}

// DocumentInput pins the exact source snapshot used to generate a document.
type DocumentInput struct {
	SourceID string
	Revision int
}

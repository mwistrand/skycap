package db

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestCreateSessionAndCheckpoints(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, _ := store.CreateProduct(ctx, "skycap", "Skycap", "")

	// Product-level session (no feature).
	sess, err := store.CreateSession(ctx, p.ID, nil, "intake")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if sess.ID == "" {
		t.Error("expected non-empty session ID")
	}
	if sess.FeatureID.Valid {
		t.Error("expected null feature_id for product-level session")
	}
	if sess.Purpose != "intake" {
		t.Errorf("Purpose = %q, want %q", sess.Purpose, "intake")
	}

	// Save two checkpoints.
	msgs1 := json.RawMessage(`[{"role":"user","content":"hello"}]`)
	cp1, err := store.SaveCheckpoint(ctx, sess.ID, "first", msgs1)
	if err != nil {
		t.Fatalf("SaveCheckpoint 1: %v", err)
	}

	msgs2 := json.RawMessage(`[{"role":"user","content":"hello"},{"role":"assistant","content":"hi"}]`)
	cp2, err := store.SaveCheckpoint(ctx, sess.ID, "second", msgs2)
	if err != nil {
		t.Fatalf("SaveCheckpoint 2: %v", err)
	}

	// GetLatestCheckpoint returns the second.
	latest, err := store.GetLatestCheckpoint(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetLatestCheckpoint: %v", err)
	}
	if latest == nil {
		t.Fatal("expected non-nil checkpoint")
	}
	if latest.ID != cp2.ID {
		t.Errorf("latest checkpoint ID = %q, want %q (not %q)", latest.ID, cp2.ID, cp1.ID)
	}
	if string(latest.Messages) != string(msgs2) {
		t.Errorf("Messages = %s, want %s", latest.Messages, msgs2)
	}
}

func TestGetLatestCheckpointNone(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, _ := store.CreateProduct(ctx, "skycap", "Skycap", "")
	sess, _ := store.CreateSession(ctx, p.ID, nil, "intake")

	cp, err := store.GetLatestCheckpoint(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetLatestCheckpoint: %v", err)
	}
	if cp != nil {
		t.Errorf("expected nil, got %+v", cp)
	}
}

func TestListSessions(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, _ := store.CreateProduct(ctx, "skycap", "Skycap", "")
	f, _ := store.CreateFeature(ctx, p.ID, "auth", "Auth", "")

	// Product-level sessions.
	store.CreateSession(ctx, p.ID, nil, "intake")
	store.CreateSession(ctx, p.ID, nil, "general")

	// Feature-level session.
	fid := f.ID
	store.CreateSession(ctx, p.ID, &fid, "intake")

	// List product-level only.
	sessions, err := store.ListSessions(ctx, p.ID, nil)
	if err != nil {
		t.Fatalf("ListSessions(product): %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("product sessions: len = %d, want 2", len(sessions))
	}

	// List feature-level only.
	sessions, err = store.ListSessions(ctx, p.ID, &fid)
	if err != nil {
		t.Fatalf("ListSessions(feature): %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("feature sessions: len = %d, want 1", len(sessions))
	}
}

func TestSessionWithFeature(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, _ := store.CreateProduct(ctx, "skycap", "Skycap", "")
	f, _ := store.CreateFeature(ctx, p.ID, "auth", "Auth", "")

	fid := f.ID
	sess, err := store.CreateSession(ctx, p.ID, &fid, "intake")
	if err != nil {
		t.Fatalf("CreateSession with feature: %v", err)
	}
	if !sess.FeatureID.Valid || sess.FeatureID.String != f.ID {
		t.Errorf("FeatureID = %v, want %q", sess.FeatureID, f.ID)
	}
}

func TestListSessionsWithSummary(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, _ := store.CreateProduct(ctx, "skycap", "Skycap", "")
	f, _ := store.CreateFeature(ctx, p.ID, "auth", "Auth", "")
	fid := f.ID

	// Product-level session with checkpoint.
	s1, _ := store.CreateSession(ctx, p.ID, nil, "intake")
	msgs := json.RawMessage(`[{"role":"user","content":"hello"},{"role":"assistant","content":"hi"}]`)
	store.SaveCheckpoint(ctx, s1.ID, "", msgs)

	// Feature-level session, no checkpoint.
	store.CreateSession(ctx, p.ID, &fid, "intake")

	summaries, err := store.ListSessionsWithSummary(ctx, p.ID)
	if err != nil {
		t.Fatalf("ListSessionsWithSummary: %v", err)
	}
	if len(summaries) != 2 {
		t.Fatalf("expected 2 summaries, got %d", len(summaries))
	}

	// Find the feature session — it should have FeatureName set.
	var featureSummary *SessionSummary
	var productSummary *SessionSummary
	for i := range summaries {
		if summaries[i].FeatureID.Valid {
			featureSummary = &summaries[i]
		} else {
			productSummary = &summaries[i]
		}
	}

	if featureSummary == nil || featureSummary.FeatureName != "Auth" {
		t.Errorf("expected feature summary with name 'Auth', got %+v", featureSummary)
	}
	if featureSummary.MessageCount != 0 {
		t.Errorf("expected 0 messages for feature session, got %d", featureSummary.MessageCount)
	}

	if productSummary == nil || productSummary.MessageCount != 2 {
		t.Errorf("expected 2 messages for product session, got %+v", productSummary)
	}
}

func TestDeleteSession(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, _ := store.CreateProduct(ctx, "skycap", "Skycap", "")
	sess, _ := store.CreateSession(ctx, p.ID, nil, "intake")
	msgs := json.RawMessage(`[{"role":"user","content":"hello"}]`)
	store.SaveCheckpoint(ctx, sess.ID, "", msgs)

	if err := store.DeleteSession(ctx, sess.ID); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}

	// Session should be gone.
	sessions, _ := store.ListSessions(ctx, p.ID, nil)
	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions, got %d", len(sessions))
	}

	// Checkpoint should be gone too.
	cp, _ := store.GetLatestCheckpoint(ctx, sess.ID)
	if cp != nil {
		t.Errorf("expected nil checkpoint, got %+v", cp)
	}
}

// TestSaveCheckpoint_RejectsNonArrayJSON guards the invariant that
// downstream readers (ListSessionsWithSummary's json_array_length,
// ConversationSession decoding) rely on.
func TestSaveCheckpoint_RejectsNonArrayJSON(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, _ := store.CreateProduct(ctx, "skycap", "Skycap", "")
	sess, _ := store.CreateSession(ctx, p.ID, nil, "intake")

	cases := []struct {
		name string
		body string
	}{
		{"object", `{"role":"user"}`},
		{"string", `"hello"`},
		{"number", `42`},
		{"null", `null`},
		{"empty", ``},
		{"invalid", `not json`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := store.SaveCheckpoint(ctx, sess.ID, "", json.RawMessage(tc.body))
			if err == nil {
				t.Errorf("expected SaveCheckpoint to reject %s, got nil", tc.name)
			}
		})
	}
}

// TestListSessionsWithSummary_TolerantOfMalformedRow proves a single
// corrupt checkpoint can't poison the session-list view. Newer code
// rejects bad JSON at insert (see SaveCheckpoint), but legacy rows or
// future direct-SQL writers could still land here.
func TestListSessionsWithSummary_TolerantOfMalformedRow(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, _ := store.CreateProduct(ctx, "skycap", "Skycap", "")
	good, _ := store.CreateSession(ctx, p.ID, nil, "intake")
	bad, _ := store.CreateSession(ctx, p.ID, nil, "intake")

	if _, err := store.SaveCheckpoint(ctx, good.ID, "", json.RawMessage(`[{"role":"user","content":"hi"}]`)); err != nil {
		t.Fatalf("seed good checkpoint: %v", err)
	}
	// Direct insert bypassing validation, simulating a legacy row.
	// The value is malformed JSON, which is the case that makes a bare
	// json_array_length() raise — exactly what the json_valid gate must
	// absorb so one bad row can't error out the whole query.
	if _, err := store.db.ExecContext(ctx,
		`INSERT INTO checkpoints (id, session_id, messages, created_at) VALUES (?, ?, ?, CURRENT_TIMESTAMP)`,
		"corrupt", bad.ID, `not json`,
	); err != nil {
		t.Fatalf("seed bad checkpoint: %v", err)
	}

	summaries, err := store.ListSessionsWithSummary(ctx, p.ID)
	if err != nil {
		t.Fatalf("ListSessionsWithSummary should tolerate malformed row, got: %v", err)
	}
	if len(summaries) != 2 {
		t.Fatalf("expected 2 summaries, got %d", len(summaries))
	}
}

// TestUpdateCheckpointSummary_NotFound is the M3 regression: a
// vanished checkpoint id must surface as an error, not silently no-op.
func TestUpdateCheckpointSummary_NotFound(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	err := store.UpdateCheckpointSummary(ctx, "does-not-exist", "summary")
	if err == nil {
		t.Fatal("expected error for missing checkpoint, got nil")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("error should be a not-found, got: %v", err)
	}
}

func TestUpdateCheckpointSummary(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, _ := store.CreateProduct(ctx, "skycap", "Skycap", "")
	sess, _ := store.CreateSession(ctx, p.ID, nil, "intake")
	msgs := json.RawMessage(`[{"role":"user","content":"hello"}]`)
	cp, _ := store.SaveCheckpoint(ctx, sess.ID, "", msgs)

	// Summary should be null initially.
	loaded, _ := store.GetLatestCheckpoint(ctx, sess.ID)
	if loaded.Summary.Valid {
		t.Errorf("expected null summary, got %q", loaded.Summary.String)
	}

	// Update summary.
	if err := store.UpdateCheckpointSummary(ctx, cp.ID, "This is a recap."); err != nil {
		t.Fatalf("UpdateCheckpointSummary: %v", err)
	}

	// Reload and verify.
	loaded, _ = store.GetLatestCheckpoint(ctx, sess.ID)
	if !loaded.Summary.Valid || loaded.Summary.String != "This is a recap." {
		t.Errorf("expected summary 'This is a recap.', got %v", loaded.Summary)
	}
}

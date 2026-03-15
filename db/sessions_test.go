package db

import (
	"context"
	"encoding/json"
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

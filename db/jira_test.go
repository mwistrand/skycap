package db

import (
	"context"
	"testing"
	"time"
)

func TestJiraIssueCRUD(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	// Setup: product → feature → artifact.
	p, _ := store.CreateProduct(ctx, "skycap", "Skycap", "")
	f, _ := store.CreateFeature(ctx, p.ID, "auth", "Auth", "")
	fid := f.ID
	a, _ := store.RecordArtifact(ctx, p.ID, &fid, "stories", "Stories", "features/auth/stories.md")

	// Record two Jira issues.
	if err := store.RecordJiraIssue(ctx, a.ID, 0, "SKY-1", "1001"); err != nil {
		t.Fatalf("RecordJiraIssue: %v", err)
	}
	if err := store.RecordJiraIssue(ctx, a.ID, 1, "SKY-2", "1002"); err != nil {
		t.Fatalf("RecordJiraIssue: %v", err)
	}

	// List issues.
	issues, err := store.GetJiraIssues(ctx, a.ID)
	if err != nil {
		t.Fatalf("GetJiraIssues: %v", err)
	}
	if len(issues) != 2 {
		t.Fatalf("len = %d, want 2", len(issues))
	}
	if issues[0].JiraIssueKey != "SKY-1" {
		t.Errorf("issue[0].Key = %q, want %q", issues[0].JiraIssueKey, "SKY-1")
	}
	if issues[1].StoryIndex != 1 {
		t.Errorf("issue[1].StoryIndex = %d, want 1", issues[1].StoryIndex)
	}

	// Update sync.
	if err := store.UpdateJiraSync(ctx, "1001"); err != nil {
		t.Fatalf("UpdateJiraSync: %v", err)
	}

	issues, _ = store.GetJiraIssues(ctx, a.ID)
	if !issues[0].LastSynced.Valid {
		t.Error("expected LastSynced to be set after sync")
	}
}

func TestGetArtifactByType(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, _ := store.CreateProduct(ctx, "skycap", "Skycap", "")
	f, _ := store.CreateFeature(ctx, p.ID, "auth", "Auth", "")
	fid := f.ID

	// Product-level artifact.
	store.RecordArtifact(ctx, p.ID, nil, "prd", "PRD", "product.prd.md")

	// Feature-level artifact.
	store.RecordArtifact(ctx, p.ID, &fid, "stories", "Stories", "features/auth/stories.md")

	// Get product artifact.
	a, err := store.GetArtifactByType(ctx, p.ID, nil, "prd")
	if err != nil {
		t.Fatalf("GetArtifactByType(prd): %v", err)
	}
	if a == nil {
		t.Fatal("expected prd artifact")
	}
	if a.Type != "prd" {
		t.Errorf("Type = %q, want %q", a.Type, "prd")
	}

	// Get feature artifact.
	a, err = store.GetArtifactByType(ctx, p.ID, &fid, "stories")
	if err != nil {
		t.Fatalf("GetArtifactByType(stories): %v", err)
	}
	if a == nil {
		t.Fatal("expected stories artifact")
	}

	// Get nonexistent type.
	a, err = store.GetArtifactByType(ctx, p.ID, nil, "nonexistent")
	if err != nil {
		t.Fatalf("GetArtifactByType(nonexistent): %v", err)
	}
	if a != nil {
		t.Error("expected nil for nonexistent type")
	}
}

func TestGetArtifactByTypeSkipsDrafts(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, _ := store.CreateProduct(ctx, "skycap", "Skycap", "")
	f, _ := store.CreateFeature(ctx, p.ID, "auth", "Auth", "")
	fid := f.ID
	final, err := store.RecordArtifact(ctx, p.ID, &fid, "stories", "Stories", "features/auth/stories.md")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Millisecond)
	draft, err := store.RecordArtifact(ctx, p.ID, &fid, "stories", "Draft Stories", "features/auth/stories.draft.md", true)
	if err != nil {
		t.Fatal(err)
	}
	if !draft.Draft {
		t.Fatal("expected draft artifact to be marked draft")
	}

	got, err := store.GetArtifactByType(ctx, p.ID, &fid, "stories")
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.ID != final.ID || got.Draft {
		t.Fatalf("GetArtifactByType returned %+v, want finalized artifact %s", got, final.ID)
	}
}

package db

import (
	"context"
	"testing"
	"time"
)

func TestRoadmapLifecycle(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	p, err := store.CreateProduct(ctx, "app", "App", "")
	if err != nil {
		t.Fatal(err)
	}

	roadmap, err := store.SetRoadmapContext(ctx, p.ID, "help teams ship useful work", "developer leads", "faster validated decisions", "retained teams", "evidence before code", "one team", "do not build a suite")
	if err != nil || roadmap == nil {
		t.Fatalf("SetRoadmapContext = %+v, err = %v", roadmap, err)
	}
	if _, err := store.SetRoadmapContext(ctx, p.ID, "updated vision", "same segment", "same outcomes", "same business", "same bets", "same constraints", "updated tradeoff"); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetRoadmap(ctx, p.ID)
	if err != nil || got.Vision != "updated vision" {
		t.Fatalf("GetRoadmap = %+v, err = %v", got, err)
	}

	first, err := store.AddRoadmapItem(ctx, p.ID, "next", "CSV export", "less manual work", "recurring workaround", "adoption", "existing exporter", "small")
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.AddRoadmapItem(ctx, p.ID, "now", "support cleanup", "fewer failures", "known pain", "scope", "support", "medium")
	if err != nil {
		t.Fatal(err)
	}
	items, err := store.ListRoadmapItems(ctx, p.ID)
	if err != nil || len(items) != 2 || items[0].ID != second.ID {
		t.Fatalf("ListRoadmapItems = %+v, err = %v", items, err)
	}
	if err := store.UpdateRoadmapItemStage(ctx, p.ID, first.ID, "now"); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteRoadmapItem(ctx, p.ID, second.ID); err != nil {
		t.Fatal(err)
	}
}

func TestLaunchReviewLifecycle(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	p, _ := store.CreateProduct(ctx, "app", "App", "")
	f, _ := store.CreateFeature(ctx, p.ID, "export", "Export", "")
	followUp := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	review, err := store.CreateLaunchReview(ctx, p.ID, f.ID, "weekly exporters", "medium", "avoid scripts", "team email", "help article", followUp)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateLaunchDraft(ctx, review.ID, "Export without a script", "CSV export is available", "Support can point to the export guide"); err != nil {
		t.Fatal(err)
	}
	check, err := store.AddLaunchCheck(ctx, review.ID, "instrumentation", "Export completion event is visible", "team lead", "dashboard link")
	if err != nil {
		t.Fatal(err)
	}
	savedEvidence := "verified in staging"
	if err := store.UpdateLaunchCheck(ctx, review.ID, check.ID, "done", &savedEvidence); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateLaunchCheck(ctx, review.ID, check.ID, "pending", nil); err != nil {
		t.Fatal(err)
	}
	checks, err := store.ListLaunchChecks(ctx, review.ID)
	if err != nil || len(checks) != 1 || !checks[0].Evidence.Valid || checks[0].Evidence.String != "verified in staging" {
		t.Fatalf("evidence after status-only update = %+v, err = %v", checks, err)
	}
	clearEvidence := ""
	if err := store.UpdateLaunchCheck(ctx, review.ID, check.ID, "pending", &clearEvidence); err != nil {
		t.Fatal(err)
	}
	checks, err = store.ListLaunchChecks(ctx, review.ID)
	if err != nil || len(checks) != 1 || checks[0].Evidence.Valid {
		t.Fatalf("evidence after explicit clear = %+v, err = %v", checks, err)
	}
	if err := store.SetLaunchStatus(ctx, review.ID, "ready", "No unresolved launch blockers"); err != nil {
		t.Fatal(err)
	}

	got, err := store.GetLatestLaunchReview(ctx, f.ID)
	if err != nil || got.Status != "ready" || got.Positioning != "Export without a script" {
		t.Fatalf("GetLatestLaunchReview = %+v, err = %v", got, err)
	}
	checks, err = store.ListLaunchChecks(ctx, review.ID)
	if err != nil || len(checks) != 1 || checks[0].Status != "pending" || checks[0].Evidence.Valid {
		t.Fatalf("ListLaunchChecks = %+v, err = %v", checks, err)
	}
	if err := store.SetLaunchStatus(ctx, review.ID, "launched", "Released to the pilot audience"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateLaunchReview(ctx, p.ID, f.ID, "users", "low", "benefit", "channel", "help", followUp); err == nil {
		t.Fatal("expected a launched review to prevent a duplicate")
	}
	if err := store.SetLaunchStatus(ctx, review.ID, "reviewed", "Follow-up completed"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateLaunchReview(ctx, p.ID, f.ID, "users", "low", "benefit", "channel", "help", followUp); err != nil {
		t.Fatalf("reviewed launch should allow a follow-up review: %v", err)
	}
}

func TestDeleteRemovesRoadmapAndLaunchData(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	p, _ := store.CreateProduct(ctx, "app", "App", "")
	f, _ := store.CreateFeature(ctx, p.ID, "export", "Export", "")
	_, err := store.SetRoadmapContext(ctx, p.ID, "vision", "users", "customer", "business", "bets", "constraints", "tradeoffs")
	if err != nil {
		t.Fatal(err)
	}
	review, err := store.CreateLaunchReview(ctx, p.ID, f.ID, "users", "low", "benefit", "channel", "help", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddLaunchCheck(ctx, review.ID, "support", "support is ready", "owner", "ticket"); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteProduct(ctx, "app"); err != nil {
		t.Fatal(err)
	}
	if got, err := store.GetRoadmap(ctx, p.ID); err != nil || got != nil {
		t.Fatalf("roadmap after delete = %+v, err = %v", got, err)
	}
	if got, err := store.GetLatestLaunchReview(ctx, f.ID); err != nil || got != nil {
		t.Fatalf("launch review after delete = %+v, err = %v", got, err)
	}
}

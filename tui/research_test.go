package tui

import (
	"strings"
	"testing"
)

func setupResearchFeature(t *testing.T, app *App) {
	t.Helper()
	p, err := app.store.CreateProduct(ctx(), "app", "App", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.CreateFeature(ctx(), p.ID, "export", "Export", ""); err != nil {
		t.Fatal(err)
	}
	app.ctx.ProductSlug = "app"
	app.ctx.FeatureSlug = "export"
}

func TestResearchCanStartBeforeIntakeAndReviewInconclusive(t *testing.T) {
	app := newTestApp(t)
	setupResearchFeature(t, app)

	result, _ := app.tryDispatchCommand(`/research plan interview "choose an export option" "weekly exporters need a faster path" "users who exported recently" "ask about the last export and workaround" "three of five describe a recent workaround" "build if three of five describe the workaround" 2026-12-01`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	if !strings.Contains(result.ChatMessages[0].Content, "Research plan [planned]") {
		t.Fatalf("plan output = %q", result.ChatMessages[0].Content)
	}

	result, _ = app.tryDispatchCommand(`/research observe "Participant described exporting last Friday and using a script" interview-1`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	result, _ = app.tryDispatchCommand(`/research review inconclusive "One participant had behavior evidence; sample is too small."`)
	if result.Err != nil || !strings.Contains(result.ChatMessages[0].Content, "remains unresolved") {
		t.Fatalf("review result = %+v", result)
	}
	p, _ := app.store.GetProduct(ctx(), "app")
	f, _ := app.store.GetFeature(ctx(), p.ID, "export")
	firstPlan, err := app.store.GetLatestResearchPlan(ctx(), f.ID)
	if err != nil || firstPlan == nil {
		t.Fatalf("first plan = %+v, err = %v", firstPlan, err)
	}

	result, _ = app.tryDispatchCommand(`/research plan prototype-task "choose an export option" "a prototype task reveals whether the workaround is usable" "recent exporters" "watch a user complete the export task" "the user completes the task without the script" "continue if three users complete it"`)
	if result.Err != nil {
		t.Fatal("inconclusive plan should allow follow-up activity:", result.Err)
	}
	result, _ = app.tryDispatchCommand(`/research history`)
	if result.Err != nil || !strings.Contains(result.ChatMessages[0].Content, firstPlan.ID) {
		t.Fatalf("history = %+v", result)
	}
	result, _ = app.tryDispatchCommand(`/research show ` + firstPlan.ID)
	if result.Err != nil || !strings.Contains(result.ChatMessages[0].Content, "[inconclusive]") || !strings.Contains(result.ChatMessages[0].Content, "last Friday") {
		t.Fatalf("old plan = %+v", result)
	}

	result, _ = app.tryDispatchCommand(`/research show`)
	if result.Err != nil || !strings.Contains(result.ChatMessages[0].Content, "prototype-task") {
		t.Fatalf("latest plan = %+v", result)
	}
}

func TestResearchRequiresFeatureAndGuidesInterviews(t *testing.T) {
	app := newTestApp(t)
	if _, err := app.store.CreateProduct(ctx(), "app", "App", ""); err != nil {
		t.Fatal(err)
	}
	app.ctx.ProductSlug = "app"
	result, _ := app.tryDispatchCommand(`/research plan interview decision hypothesis users procedure prediction rule`)
	if result.Err == nil {
		t.Fatal("expected missing feature error")
	}
	if !strings.Contains(result.Err.Error(), "requires an active feature") {
		t.Fatalf("missing feature error = %v", result.Err)
	}

	app = newTestApp(t)
	result, _ = app.tryDispatchCommand(`/research help`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	if !strings.Contains(result.ChatMessages[0].Content, "recent behavior") || !strings.Contains(result.ChatMessages[0].Content, "leading questions") {
		t.Fatalf("help = %q", result.ChatMessages[0].Content)
	}
}

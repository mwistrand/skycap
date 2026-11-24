package tui

import (
	"strings"
	"testing"

	"github.com/mwistrand/skycap/config"
)

func setupPlanningFeature(t *testing.T, app *App) {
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

func TestRoadmapCommandsKeepPrioritiesRevisable(t *testing.T) {
	app := newTestApp(t)
	setupPlanningFeature(t, app)

	result, _ := app.tryDispatchCommand(`/roadmap context "help teams ship" "developer leads" "validated decisions" "retained teams" "evidence first" "one team" "no suite"`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	result, _ = app.tryDispatchCommand(`/roadmap add next "CSV export" "less manual work" "recurring workaround" "adoption" "existing exporter" small`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	p, _ := app.store.GetProduct(ctx(), "app")
	items, _ := app.store.ListRoadmapItems(ctx(), p.ID)
	result, _ = app.tryDispatchCommand(`/roadmap move ` + items[0].ID + ` now`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	result, _ = app.tryDispatchCommand(`/roadmap show`)
	if result.Err != nil || !strings.Contains(result.ChatMessages[0].Content, "CSV export") || !strings.Contains(result.ChatMessages[0].Content, "[NOW]") {
		t.Fatalf("roadmap = %+v, err = %v", result.ChatMessages, result.Err)
	}
	result, _ = app.tryDispatchCommand(`/status`)
	if result.Err != nil || !strings.Contains(result.ChatMessages[0].Content, "Roadmap: saved") {
		t.Fatalf("status = %+v, err = %v", result.ChatMessages, result.Err)
	}
}

func TestLaunchCommandsShowIncompleteReadinessAndEvidence(t *testing.T) {
	app := newTestApp(t)
	setupPlanningFeature(t, app)

	result, _ := app.tryDispatchCommand(`/launch create "weekly exporters" medium "avoid scripts" "team email" "help article" 2026-12-20`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	result, _ = app.tryDispatchCommand(`/launch draft "Export without a script" "CSV export is available" "Use the export guide"`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	result, _ = app.tryDispatchCommand(`/launch check instrumentation "completion event" "team lead" dashboard`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	p, _ := app.store.GetProduct(ctx(), "app")
	feature, _ := app.store.GetFeature(ctx(), p.ID, "export")
	review, _ := app.store.GetLatestLaunchReview(ctx(), feature.ID)
	checks, _ := app.store.ListLaunchChecks(ctx(), review.ID)
	result, _ = app.tryDispatchCommand(`/launch update ` + checks[0].ID + ` done`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	result, _ = app.tryDispatchCommand(`/launch show`)
	if result.Err != nil || !strings.Contains(result.ChatMessages[0].Content, "dashboard") {
		t.Fatalf("launch show = %+v, err = %v", result.ChatMessages, result.Err)
	}
	if !strings.Contains(result.ChatMessages[0].Content, "Readiness summary: 1/1 complete") {
		t.Fatalf("launch readiness = %q", result.ChatMessages[0].Content)
	}
	result, _ = app.tryDispatchCommand(`/launch update ` + checks[0].ID + ` pending clear`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	result, _ = app.tryDispatchCommand(`/launch show`)
	if result.Err != nil || strings.Contains(result.ChatMessages[0].Content, "dashboard") {
		t.Fatalf("cleared launch evidence = %+v, err = %v", result.ChatMessages, result.Err)
	}
	result, _ = app.tryDispatchCommand(`/launch status ready "Approved with manual follow-up"`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	briefing := buildStartupBriefing(ctx(), app.store, &config.AppContext{ProductSlug: "app", FeatureSlug: "export"})
	if len(briefing) != 1 || !strings.Contains(briefing[0].Content, "Launch: ready") {
		t.Fatalf("briefing = %+v", briefing)
	}
	result, _ = app.tryDispatchCommand(`/launch status launched "Released to pilot users"`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	result, _ = app.tryDispatchCommand(`/launch create "weekly exporters" low "avoid scripts" "team email" "help article" 2026-12-30`)
	if result.Err == nil {
		t.Fatal("expected launched review to remain open until follow-up is reviewed")
	}
	result, _ = app.tryDispatchCommand(`/launch status reviewed "Follow-up completed"`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	result, _ = app.tryDispatchCommand(`/launch create "weekly exporters" low "avoid scripts" "team email" "help article" 2026-12-30`)
	if result.Err != nil {
		t.Fatalf("reviewed launch should allow a new review: %v", result.Err)
	}
}

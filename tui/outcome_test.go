package tui

import (
	"strings"
	"testing"

	"github.com/mwistrand/skycap/config"
)

func setupOutcomeFeature(t *testing.T, app *App) {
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

func TestOutcomeAndNextCommands(t *testing.T) {
	app := newTestApp(t)
	setupOutcomeFeature(t, app)

	result, _ := app.tryDispatchCommand(`/outcome plan "weekly export completion" "weekly exporters" "one script" "80 percent" "four weeks" "analytics" "team lead" "failed exports below 5 percent" 2026-12-15`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	result, _ = app.tryDispatchCommand(`/outcome observe "62 percent" "3 percent" analytics 2026-12-10`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	result, _ = app.tryDispatchCommand(`/outcome review inconclusive "The window is too short."`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	result, _ = app.tryDispatchCommand(`/next set "Run three more export tasks" "team lead" 2026-12-20 "Resolve the short window"`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	result, _ = app.tryDispatchCommand(`/status`)
	if result.Err != nil || !strings.Contains(result.ChatMessages[0].Content, "Outcome: inconclusive") || !strings.Contains(result.ChatMessages[0].Content, "Next action: Run three more export tasks") {
		t.Fatalf("status = %+v, err = %v", result.ChatMessages, result.Err)
	}
	result, _ = app.tryDispatchCommand(`/outcome show`)
	if result.Err != nil || !strings.Contains(result.ChatMessages[0].Content, "62 percent") || !strings.Contains(result.ChatMessages[0].Content, "analytics") {
		t.Fatalf("outcome = %+v, err = %v", result.ChatMessages, result.Err)
	}
	briefing := buildStartupBriefing(ctx(), app.store, &config.AppContext{ProductSlug: "app", FeatureSlug: "export"})
	if len(briefing) != 1 || !strings.Contains(briefing[0].Content, "Next action: Run three more export tasks") {
		t.Fatalf("startup briefing = %+v", briefing)
	}
}

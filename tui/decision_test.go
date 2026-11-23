package tui

import (
	"strings"
	"testing"
)

func setupDecisionFeature(t *testing.T, app *App) {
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

func TestDecisionCommandsRecordScopeAndEvidence(t *testing.T) {
	app := newTestApp(t)
	setupDecisionFeature(t, app)

	result, _ := app.tryDispatchCommand(`/decision create "reduce export effort" "Users rely on a script" "team lead" 2026-12-15`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	result, _ = app.tryDispatchCommand(`/decision option "CSV export" "faster downloads" "fits current workflow" "adoption unknown" medium "file permissions" "format maintenance"`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	result, _ = app.tryDispatchCommand(`/decision option "shareable summary" "easy collaboration" "broader job" "unclear need" low "sharing permissions" "link lifecycle"`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	p, _ := app.store.GetProduct(ctx(), "app")
	f, _ := app.store.GetFeature(ctx(), p.ID, "export")
	brief, _ := app.store.GetLatestDecisionBrief(ctx(), f.ID)
	options, _ := app.store.ListDecisionAlternatives(ctx(), brief.ID)
	result, _ = app.tryDispatchCommand(`/decision choose ` + options[0].ID + ` build "specific recurring workaround" "one CSV download" "scheduling and transforms" "stop if interviews disprove recurring use"`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	source, _ := app.store.CreateEvidenceSource(ctx(), p.ID, &f.ID, "interview.md", nil, "weekly exporters")
	passage, _ := app.store.RecordEvidencePassage(ctx(), source.ID, "A user runs a script every Friday.")
	finding, _ := app.store.RecordEvidenceFinding(ctx(), source.ID, &passage.ID, "observation", "A user runs a script every Friday.", true)
	result, _ = app.tryDispatchCommand(`/decision link ` + finding.ID + ` supports`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	result, _ = app.tryDispatchCommand(`/decision show`)
	if result.Err != nil || !strings.Contains(result.ChatMessages[0].Content, options[0].ID) || !strings.Contains(result.ChatMessages[0].Content, "CSV export") || !strings.Contains(result.ChatMessages[0].Content, "Linked evidence") || !strings.Contains(result.ChatMessages[0].Content, "2026-12-15") {
		t.Fatalf("show = %+v, err = %v", result.ChatMessages, result.Err)
	}
	result, _ = app.tryDispatchCommand(`/status`)
	if result.Err != nil || !strings.Contains(result.ChatMessages[0].Content, "Decision review date: 2026-12-15") {
		t.Fatalf("status = %+v, err = %v", result.ChatMessages, result.Err)
	}
}

func TestDecisionRequiresFeature(t *testing.T) {
	app := newTestApp(t)
	if _, err := app.store.CreateProduct(ctx(), "app", "App", ""); err != nil {
		t.Fatal(err)
	}
	app.ctx.ProductSlug = "app"
	result, _ := app.tryDispatchCommand(`/decision create outcome problem owner`)
	if result.Err == nil || !strings.Contains(result.Err.Error(), "requires an active feature") {
		t.Fatalf("result = %+v, want active feature error", result)
	}
}

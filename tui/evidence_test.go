package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupEvidenceProduct(t *testing.T, app *App) {
	t.Helper()
	if _, err := app.store.CreateProduct(ctx(), "skycap", "Skycap", ""); err != nil {
		t.Fatal(err)
	}
	app.ctx.ProductSlug = "skycap"
}

func TestEvidencePastePreviewsWithoutSending(t *testing.T) {
	app := newTestApp(t)
	setupEvidenceProduct(t, app)

	result, _ := app.tryDispatchCommand(`/evidence paste "Customers export CSV every Friday."`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	if !strings.Contains(result.ChatMessages[0].Content, "Customers export CSV every Friday.") {
		t.Fatalf("preview = %q", result.ChatMessages[0].Content)
	}
	if app.pendingEvidence == nil {
		t.Fatal("expected evidence to be staged")
	}
}

func TestEvidenceFileAndURLCommands(t *testing.T) {
	app := newTestApp(t)
	setupEvidenceProduct(t, app)

	path := filepath.Join(t.TempDir(), "interview.md")
	if err := os.WriteFile(path, []byte("A user exports CSV weekly."), 0o600); err != nil {
		t.Fatal(err)
	}
	result, _ := app.tryDispatchCommand("/evidence file " + path)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	if app.pendingEvidence == nil || app.pendingEvidence.Content != "A user exports CSV weekly." {
		t.Fatalf("pending evidence = %+v", app.pendingEvidence)
	}

	result, _ = app.tryDispatchCommand("/evidence url https://example.com/research")
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	p, err := app.store.GetProduct(ctx(), "skycap")
	if err != nil {
		t.Fatal(err)
	}
	sources, err := app.store.ListEvidenceSources(ctx(), p.ID, nil)
	if err != nil || len(sources) != 1 || sources[0].Reference != "https://example.com/research" {
		t.Fatalf("sources = %+v, err=%v", sources, err)
	}
}

func TestEvidenceExtractPersistsUnacceptedFindings(t *testing.T) {
	app := newTestApp(t)
	setupEvidenceProduct(t, app)
	app.aiClient = stubProvider{}
	app.activeModel = "test-model"

	app.tryDispatchCommand(`/evidence paste "Customers export CSV every Friday."`)
	result, _ := app.tryDispatchCommand("/evidence extract")
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	if result.StreamRequest == nil || result.EvidenceExtraction == nil {
		t.Fatalf("result = %+v, want extraction request", result)
	}
	if !strings.Contains(result.StreamRequest.System, "Customers export CSV every Friday.") {
		t.Error("provider request omitted selected material")
	}

	msg := app.completeEvidenceExtractionCmd(`{"findings":[{"kind":"observation","text":"Customers export CSV weekly."},{"kind":"inference","text":"CSV export is recurring work."}]}`, result.EvidenceExtraction)()
	completed, ok := msg.(evidenceExtractionCompletedMsg)
	if !ok || completed.err != nil {
		t.Fatalf("completion = %#v", msg)
	}
	app.Update(completed)
	p, _ := app.store.GetProduct(ctx(), "skycap")
	findings, err := app.store.ListEvidenceFindings(ctx(), p.ID, nil)
	if err != nil || len(findings) != 2 {
		t.Fatalf("findings = %+v, err=%v", findings, err)
	}
	if findings[0].Accepted || findings[1].Accepted {
		t.Fatal("extracted findings must require explicit acceptance")
	}
}

func TestEvidenceReviewCommands(t *testing.T) {
	app := newTestApp(t)
	setupEvidenceProduct(t, app)
	p, _ := app.store.GetProduct(ctx(), "skycap")
	source, _ := app.store.CreateEvidenceSource(ctx(), p.ID, nil, "notes.md", nil, "")
	passage, _ := app.store.RecordEvidencePassage(ctx(), source.ID, "Original")
	finding, _ := app.store.RecordEvidenceFinding(ctx(), source.ID, &passage.ID, "observation", "Needs correction", false)

	result, _ := app.tryDispatchCommand("/evidence correct " + finding.ID + " Corrected observation")
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	result, _ = app.tryDispatchCommand("/evidence list")
	if result.Err != nil || !strings.Contains(result.ChatMessages[0].Content, "accepted") {
		t.Fatalf("list = %+v, err=%v", result.ChatMessages, result.Err)
	}

	result, _ = app.tryDispatchCommand("/evidence discard " + finding.ID)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	findings, err := app.store.ListEvidenceFindings(ctx(), p.ID, nil)
	if err != nil || len(findings) != 0 {
		t.Fatalf("findings after discard = %+v, err=%v", findings, err)
	}
}

package tui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/mwistrand/skycap/config"
)

func TestArtifactReviewCommandsPreserveFileMetadata(t *testing.T) {
	app := newTestApp(t)
	p, _ := app.store.CreateProduct(ctx(), "app", "App", "")
	f, _ := app.store.CreateFeature(ctx(), p.ID, "export", "Export", "")
	app.ctx.ProductSlug = "app"
	app.ctx.FeatureSlug = "export"
	fid := f.ID
	a, err := app.store.RecordArtifact(ctx(), p.ID, &fid, "spec", "Export spec", "features/export/spec.md")
	if err != nil {
		t.Fatal(err)
	}

	result, _ := app.tryDispatchCommand("/artifact source " + a.ID)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	result, _ = app.tryDispatchCommand(`/artifact review ` + a.ID + ` "Use the edited export flow."`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	result, _ = app.tryDispatchCommand(`/artifact update ` + a.ID + ` "Tell the team the export flow changed."`)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	result, _ = app.tryDispatchCommand("/artifact show")
	if result.Err != nil || !strings.Contains(result.ChatMessages[0].Content, "Source of truth: yes") || !strings.Contains(result.ChatMessages[0].Content, "Use the edited export flow.") || !strings.Contains(result.ChatMessages[0].Content, "Tell the team the export flow changed.") {
		t.Fatalf("show = %+v, err = %v", result.ChatMessages, result.Err)
	}
	result, _ = app.tryDispatchCommand("/artifact resolve " + a.ID)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	artifact, _ := app.store.ListArtifacts(ctx(), p.ID, &fid)
	if len(artifact) != 1 || artifact[0].ReviewStatus != "current" || artifact[0].FilePath != "features/export/spec.md" {
		t.Fatalf("artifact = %+v", artifact)
	}
}

func TestArtifactRegistrationUsesExternalNormalizedReference(t *testing.T) {
	app := newTestApp(t)
	p, _ := app.store.CreateProduct(ctx(), "app", "App", "")
	f, _ := app.store.CreateFeature(ctx(), p.ID, "export", "Export", "")
	app.ctx.ProductSlug = "app"
	app.ctx.FeatureSlug = "export"
	docs := t.TempDir()
	app.projectCfg = &config.ProjectConfig{Product: "app", Directory: docs, Output: config.ProjectOutputConfig{Docs: docs}}
	path := filepath.Join(docs, "features", "export", "design.md")

	result, _ := app.tryDispatchCommand(`/artifact register design "Export design" ` + path)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	artifacts, err := app.store.ListArtifacts(ctx(), p.ID, &f.ID)
	if err != nil || len(artifacts) != 1 {
		t.Fatalf("artifacts = %+v, err = %v", artifacts, err)
	}
	if artifacts[0].FileOwned || artifacts[0].FilePath != filepath.Join("features", "export", "design.md") {
		t.Fatalf("registered artifact = %+v", artifacts[0])
	}
	result, _ = app.tryDispatchCommand("/export markdown " + filepath.Join(t.TempDir(), "export"))
	if result.Err != nil || !strings.Contains(result.ChatMessages[0].Content, "Skipped 1 external reference") || strings.Contains(result.ChatMessages[0].Content, "failed") {
		t.Fatalf("external export = %+v, err = %v", result.ChatMessages, result.Err)
	}
}

func TestStartupBriefingIncludesProductArtifactReviewsForFeature(t *testing.T) {
	app := newTestApp(t)
	p, _ := app.store.CreateProduct(ctx(), "app", "App", "")
	f, _ := app.store.CreateFeature(ctx(), p.ID, "export", "Export", "")
	if _, err := app.store.RecordArtifact(ctx(), p.ID, nil, "prd", "Product PRD", "product.prd.md"); err != nil {
		t.Fatal(err)
	}
	productArtifacts, _ := app.store.ListArtifacts(ctx(), p.ID, nil)
	if err := app.store.SetArtifactReview(ctx(), p.ID, productArtifacts[0].ID, "Update the product context."); err != nil {
		t.Fatal(err)
	}
	briefing := buildStartupBriefing(ctx(), app.store, &config.AppContext{ProductSlug: p.Slug, FeatureSlug: f.Slug})
	if len(briefing) != 1 || !strings.Contains(briefing[0].Content, "Documents needing review: Product PRD") {
		t.Fatalf("briefing = %+v", briefing)
	}
}

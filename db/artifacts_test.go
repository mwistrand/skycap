package db

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mwistrand/skycap/artifactfs"
)

func TestRecordAndListArtifacts(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, _ := store.CreateProduct(ctx, "skycap", "Skycap", "")

	// Product-level artifact.
	a, err := store.RecordArtifact(ctx, p.ID, nil, "prd", "Product Requirements", "product.prd.md")
	if err != nil {
		t.Fatalf("RecordArtifact: %v", err)
	}
	if a.ID == "" {
		t.Error("expected non-empty artifact ID")
	}
	if a.Type != "prd" {
		t.Errorf("Type = %q, want %q", a.Type, "prd")
	}

	// List product-level artifacts.
	artifacts, err := store.ListArtifacts(ctx, p.ID, nil)
	if err != nil {
		t.Fatalf("ListArtifacts: %v", err)
	}
	if len(artifacts) != 1 {
		t.Fatalf("len = %d, want 1", len(artifacts))
	}
	if artifacts[0].ID != a.ID {
		t.Errorf("artifact ID = %q, want %q", artifacts[0].ID, a.ID)
	}
}

func TestArtifactsFilterByFeature(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, _ := store.CreateProduct(ctx, "skycap", "Skycap", "")
	f, _ := store.CreateFeature(ctx, p.ID, "auth", "Auth", "")

	// Product-level artifact.
	store.RecordArtifact(ctx, p.ID, nil, "prd", "PRD", "product.prd.md")
	store.RecordArtifact(ctx, p.ID, nil, "glossary", "Glossary", "product.glossary.md")

	// Feature-level artifact.
	fid := f.ID
	store.RecordArtifact(ctx, p.ID, &fid, "spec", "Auth Spec", "features/auth/spec.md")

	// List product-level only → 2 artifacts.
	productArtifacts, err := store.ListArtifacts(ctx, p.ID, nil)
	if err != nil {
		t.Fatalf("ListArtifacts(product): %v", err)
	}
	if len(productArtifacts) != 2 {
		t.Fatalf("product artifacts: len = %d, want 2", len(productArtifacts))
	}

	// List feature-level only → 1 artifact.
	featureArtifacts, err := store.ListArtifacts(ctx, p.ID, &fid)
	if err != nil {
		t.Fatalf("ListArtifacts(feature): %v", err)
	}
	if len(featureArtifacts) != 1 {
		t.Fatalf("feature artifacts: len = %d, want 1", len(featureArtifacts))
	}
	if featureArtifacts[0].Type != "spec" {
		t.Errorf("Type = %q, want %q", featureArtifacts[0].Type, "spec")
	}
}

func TestArtifactAuthorityAndReviewTracking(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	p, _ := store.CreateProduct(ctx, "app", "App", "")
	f, _ := store.CreateFeature(ctx, p.ID, "export", "Export", "")
	fid := f.ID
	a, err := store.RecordArtifact(ctx, p.ID, &fid, "spec", "Export spec", "features/export/spec.md")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetArtifactSourceOfTruth(ctx, p.ID, a.ID); err != nil {
		t.Fatal(err)
	}

	source, _ := store.CreateEvidenceSource(ctx, p.ID, &fid, "interview.md", nil, "exporters")
	passage, _ := store.RecordEvidencePassage(ctx, source.ID, "A user exports every Friday.")
	finding, _ := store.RecordEvidenceFinding(ctx, source.ID, &passage.ID, "observation", "A user exports every Friday.", true)
	if err := store.UpdateEvidenceFinding(ctx, finding.ID, "A user exports and edits the file every Friday.", true); err != nil {
		t.Fatal(err)
	}

	artifacts, err := store.ListArtifacts(ctx, p.ID, &fid)
	if err != nil {
		t.Fatal(err)
	}
	if len(artifacts) != 1 || !artifacts[0].SourceOfTruth || artifacts[0].ReviewStatus != "needs-review" {
		t.Fatalf("artifact review = %+v", artifacts)
	}
	if !artifacts[0].ReviewReason.Valid || !strings.Contains(artifacts[0].ReviewReason.String, "Evidence changed") {
		t.Fatalf("review reason = %+v", artifacts[0].ReviewReason)
	}

	if err := store.SetArtifactReview(ctx, p.ID, a.ID, "Update the workflow example with the editing step."); err != nil {
		t.Fatal(err)
	}
	if err := store.ResolveArtifactReview(ctx, p.ID, a.ID); err != nil {
		t.Fatal(err)
	}
	artifacts, _ = store.ListArtifacts(ctx, p.ID, &fid)
	if artifacts[0].ReviewStatus != "current" || !artifacts[0].ProposedRevision.Valid {
		t.Fatalf("resolved artifact = %+v", artifacts[0])
	}
	if err := store.UpdateEvidenceFinding(ctx, finding.ID, "A user exports and edits the file monthly.", true); err != nil {
		t.Fatal(err)
	}
	artifacts, _ = store.ListArtifacts(ctx, p.ID, &fid)
	if artifacts[0].ProposedRevision.String == "Update the workflow example with the editing step." {
		t.Fatal("resolved proposal was reused after the review reopened")
	}
}

func TestExternalArtifactsAreNotOwnedOrCleaned(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	p, _ := store.CreateProduct(ctx, "app", "App", "")
	if _, err := store.RecordArtifact(ctx, p.ID, nil, "prd", "Generated PRD", "product.prd.md"); err != nil {
		t.Fatal(err)
	}
	external, err := store.RecordExternalArtifact(ctx, p.ID, nil, "implementation", "Implementation", "/work/src/main.go")
	if err != nil {
		t.Fatal(err)
	}
	if external.FileOwned {
		t.Fatal("external artifact was marked as owned")
	}
	files, err := store.ListProductArtifactFiles(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0] != "product.prd.md" {
		t.Fatalf("owned files = %v", files)
	}
}

func TestResetSelectsOnlyExclusivelyOwnedFilesWithLocations(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	p, err := s.CreateProduct(ctx, "one", "One", "")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.CreateProduct(ctx, "two", "Two", "")
	if err != nil {
		t.Fatal(err)
	}
	project, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file := artifactfs.File{Directory: artifactfs.Directory{Project: project, Docs: "module/docs"}, Path: "product.prd.md"}
	root, err := file.Directory.Open(true)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	file.Identity, err = artifactfs.WriteGenerated(root, file.Path, "shared")
	if err != nil {
		t.Fatal(err)
	}
	if file.Identity == "" {
		t.Skip("filesystem does not supply a durable identity")
	}
	if _, err := s.RecordGeneratedArtifact(ctx, p.ID, nil, "prd", "PRD", file, false); err != nil {
		t.Fatal(err)
	}
	shared := file
	shared.Project = filepath.Join(project, "module")
	shared.Docs = "docs"
	shared.Identity = "" // schema 14 still protects its current location
	if _, err := os.Stat(filepath.Join(shared.Project, "DOCS")); err == nil {
		shared.Docs = "DOCS" // an alias on a case-insensitive volume
	}
	if _, err := s.RecordGeneratedArtifact(ctx, other.ID, nil, "prd", "PRD", shared, false); err != nil {
		t.Fatal(err)
	}
	global := file
	global.Project = t.TempDir()
	global.Docs = file.Directory.BasePath()
	if _, err := s.RecordGeneratedArtifact(ctx, other.ID, nil, "prd", "Global PRD", global, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordArtifact(ctx, p.ID, nil, "legacy", "Legacy", "old.md"); err != nil {
		t.Fatal(err)
	}
	if files, err := s.ListGeneratedFiles(ctx, p.ID, ""); err != nil || len(files) != 0 {
		t.Fatalf("single-product reset: %v, %v", files, err)
	}
	if files, err := s.ListGeneratedFiles(ctx, "", ""); err != nil || len(files) != 1 || files[0].Directory.BasePath() != file.Directory.BasePath() || files[0].Path != file.Path || files[0].Identity != file.Identity {
		t.Fatalf("global reset: %v, %v", files, err)
	}
}

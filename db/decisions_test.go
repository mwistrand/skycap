package db

import "testing"

func TestDecisionBriefLifecycle(t *testing.T) {
	store := newTestStore(t)
	p, err := store.CreateProduct(t.Context(), "app", "App", "")
	if err != nil {
		t.Fatal(err)
	}
	f, err := store.CreateFeature(t.Context(), p.ID, "export", "Export", "")
	if err != nil {
		t.Fatal(err)
	}
	brief, err := store.CreateDecisionBrief(t.Context(), p.ID, f.ID, "reduce weekly export effort", "Users rely on a script to get CSV data", "team lead", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateDecisionBrief(t.Context(), p.ID, f.ID, "another", "another", "owner", nil); err == nil {
		t.Fatal("expected one open decision brief per feature")
	}
	fid := f.ID
	artifact, err := store.RecordArtifact(t.Context(), p.ID, &fid, "spec", "Export spec", "features/export/spec.md")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetArtifactReview(t.Context(), p.ID, artifact.ID, "old proposal"); err != nil {
		t.Fatal(err)
	}
	if err := store.ResolveArtifactReview(t.Context(), p.ID, artifact.ID); err != nil {
		t.Fatal(err)
	}
	option, err := store.AddDecisionAlternative(t.Context(), brief.ID, "CSV export", "fast recurring downloads", "fits the current workflow", "unknown adoption", "medium", "file permissions", "format maintenance")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddDecisionAlternative(t.Context(), brief.ID, "shareable summary", "easy collaboration", "could serve more jobs", "unclear export need", "low", "sharing permissions", "link lifecycle"); err != nil {
		t.Fatal(err)
	}
	if err := store.FinalizeDecision(t.Context(), brief.ID, option.ID, "build", "The recurring workaround is specific and costly.", "One CSV download for the primary report", "Scheduling, custom transforms, and team sharing", "Defer if interviews show the script is only used for one-off migration"); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetLatestDecisionBrief(t.Context(), f.ID)
	if err != nil || got == nil || got.Status != "build" || got.ChosenOption.String != "CSV export" {
		t.Fatalf("decision = %+v, err = %v", got, err)
	}
	artifacts, err := store.ListArtifacts(t.Context(), p.ID, &fid)
	if err != nil || len(artifacts) != 1 || artifacts[0].ReviewStatus != "needs-review" {
		t.Fatalf("artifacts after decision = %+v, err = %v", artifacts, err)
	}
	if artifacts[0].ProposedRevision.String == "old proposal" {
		t.Fatal("resolved decision proposal was reused after invalidation")
	}
	options, err := store.ListDecisionAlternatives(t.Context(), brief.ID)
	if err != nil || len(options) != 2 || !options[0].Selected {
		t.Fatalf("options = %+v, err = %v", options, err)
	}
}

func TestDecisionEvidenceLinkAndDelete(t *testing.T) {
	store := newTestStore(t)
	p, _ := store.CreateProduct(t.Context(), "app", "App", "")
	f, _ := store.CreateFeature(t.Context(), p.ID, "export", "Export", "")
	brief, _ := store.CreateDecisionBrief(t.Context(), p.ID, f.ID, "outcome", "problem", "owner", nil)
	source, _ := store.CreateEvidenceSource(t.Context(), p.ID, &f.ID, "notes.md", nil, "weekly exporters")
	passage, _ := store.RecordEvidencePassage(t.Context(), source.ID, "A user runs a script every Friday.")
	finding, _ := store.RecordEvidenceFinding(t.Context(), source.ID, &passage.ID, "observation", "A user runs a script every Friday.", true)
	if _, err := store.LinkEvidenceFinding(t.Context(), finding.ID, "decision", brief.ID, "supports"); err != nil {
		t.Fatal(err)
	}
	links, err := store.ListEvidenceLinksForTarget(t.Context(), "decision", brief.ID)
	if err != nil || len(links) != 1 || links[0].Relation != "supports" {
		t.Fatalf("links = %+v, err = %v", links, err)
	}
	if err := store.DeleteFeature(t.Context(), p.ID, f.Slug); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := store.db.QueryRow("SELECT COUNT(*) FROM decision_briefs").Scan(&count); err != nil || count != 0 {
		t.Fatalf("decision briefs after delete = %d, err = %v", count, err)
	}
}

func TestDeleteFeatureRemovesLinksTargetingItsDecision(t *testing.T) {
	store := newTestStore(t)
	p, _ := store.CreateProduct(t.Context(), "app", "App", "")
	f, _ := store.CreateFeature(t.Context(), p.ID, "export", "Export", "")
	brief, _ := store.CreateDecisionBrief(t.Context(), p.ID, f.ID, "outcome", "problem", "owner", nil)
	source, _ := store.CreateEvidenceSource(t.Context(), p.ID, nil, "product-notes.md", nil, "users")
	passage, _ := store.RecordEvidencePassage(t.Context(), source.ID, "Product-level evidence")
	finding, _ := store.RecordEvidenceFinding(t.Context(), source.ID, &passage.ID, "observation", "Product-level observation", true)
	if _, err := store.LinkEvidenceFinding(t.Context(), finding.ID, "decision", brief.ID, "informs"); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteFeature(t.Context(), p.ID, f.Slug); err != nil {
		t.Fatal(err)
	}
	links, err := store.ListEvidenceLinksForTarget(t.Context(), "decision", brief.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 0 {
		t.Fatalf("orphaned decision links = %+v", links)
	}
}

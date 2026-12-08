package db

import (
	"context"
	"testing"
)

func TestDocumentRevisionsRejectStaleEditsAndCascade(t *testing.T) {
	s := newTestStore(t)
	c := context.Background()
	p, err := s.CreateProduct(c, "app", "App", "")
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.RecordArtifact(c, p.ID, nil, "prd", "PRD", "product.prd.md")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SaveDocumentRevision(c, d.ID, 0, "# Initial", "Generated"); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveDocumentWork(c, d.ID, DocumentWork{Base: 1, Proposal: "# Revised"}); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveDocumentRevision(c, d.ID, 1, "# Revised", "Accepted"); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveDocumentRevision(c, d.ID, 1, "# Stale", "Stale"); err == nil {
		t.Fatal("stale revision accepted")
	}
	if err = s.SaveDocumentRevision(c, d.ID, 2, " \n", "Empty"); err == nil {
		t.Fatal("empty revision accepted")
	}
	h, err := s.DocumentHistory(c, d.ID)
	if err != nil || len(h) != 2 || h[0].Content != "# Initial" || h[1].Content != "# Revised" {
		t.Fatalf("history=%+v err=%v", h, err)
	}
	w, err := s.DocumentWork(c, d.ID)
	if err != nil || w.Base != 2 || w.Proposal != "" {
		t.Fatalf("work=%+v err=%v", w, err)
	}
	if err = s.DeleteProduct(c, p.Slug); err != nil {
		t.Fatal(err)
	}
	h, err = s.DocumentHistory(c, d.ID)
	if err != nil || len(h) != 0 {
		t.Fatalf("orphaned revisions=%+v err=%v", h, err)
	}
}

func TestDocumentInputsFlagDependentArtifacts(t *testing.T) {
	s := newTestStore(t)
	c := context.Background()
	p, err := s.CreateProduct(c, "app", "App", "")
	if err != nil {
		t.Fatal(err)
	}
	source, err := s.RecordArtifact(c, p.ID, nil, "prd", "PRD", "prd.md")
	if err != nil {
		t.Fatal(err)
	}
	target, err := s.RecordArtifact(c, p.ID, nil, "spec", "Spec", "spec.md")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SaveDocumentRevision(c, source.ID, 0, "# First", "Initial"); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveDocumentRevision(c, target.ID, 0, "# Spec", "Initial", DocumentInput{SourceID: source.ID, Revision: 1}); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveDocumentRevision(c, source.ID, 1, "# Changed", "Changed scope"); err != nil {
		t.Fatal(err)
	}
	artifacts, err := s.ListArtifacts(c, p.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range artifacts {
		if a.ID == target.ID && (a.ReviewStatus != "needs-review" || !a.ReviewReason.Valid) {
			t.Fatalf("dependent artifact=%+v", a)
		}
	}
}

func TestDocumentMigrationPreservesExistingArtifacts(t *testing.T) {
	s := newTestStore(t)
	c := context.Background()
	p, err := s.CreateProduct(c, "old", "Old", "")
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.RecordArtifact(c, p.ID, nil, "prd", "Legacy PRD", "prd.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"DROP TABLE document_inputs", "DROP TABLE document_work", "DROP TABLE document_revisions", "PRAGMA user_version=15"} {
		if _, err = s.db.ExecContext(c, query); err != nil {
			t.Fatal(err)
		}
	}
	if err = Migrate(s.db); err != nil {
		t.Fatal(err)
	}
	existing, err := s.GetArtifactByType(c, p.ID, nil, "prd")
	if err != nil || existing == nil || existing.ID != d.ID {
		t.Fatalf("existing=%+v err=%v", existing, err)
	}
	if err = s.SaveDocumentRevision(c, d.ID, 0, "# Legacy content", "Imported"); err != nil {
		t.Fatal(err)
	}
	if err = Migrate(s.db); err != nil {
		t.Fatal(err)
	}
}

func TestDocumentRevisionRetainsHistoricalInputs(t *testing.T) {
	s := newTestStore(t)
	c := context.Background()
	p, err := s.CreateProduct(c, "app", "App", "")
	if err != nil {
		t.Fatal(err)
	}
	source, err := s.RecordArtifact(c, p.ID, nil, "prd", "PRD", "prd.md")
	if err != nil {
		t.Fatal(err)
	}
	target, err := s.RecordArtifact(c, p.ID, nil, "spec", "Spec", "spec.md")
	if err != nil {
		t.Fatal(err)
	}
	for i, content := range []string{"# First", "# Second"} {
		if err = s.SaveDocumentRevision(c, source.ID, i, content, "PRD"); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 2 {
		if err = s.SaveDocumentRevision(c, target.ID, i, "# Spec", "Spec", DocumentInput{SourceID: source.ID, Revision: i + 1}); err != nil {
			t.Fatal(err)
		}
	}
	h, err := s.DocumentHistory(c, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != 2 || len(h[0].Inputs) != 1 || h[0].Inputs[0].Revision != 1 || len(h[1].Inputs) != 1 || h[1].Inputs[0].Revision != 2 {
		t.Fatalf("lost provenance=%+v", h)
	}
	if err = s.SaveDocumentRevision(c, target.ID, 2, "# Invalid", "Bad input", DocumentInput{SourceID: source.ID, Revision: 99}); err == nil {
		t.Fatal("invalid source revision accepted")
	}
	h, err = s.DocumentHistory(c, target.ID)
	if err != nil || len(h) != 2 {
		t.Fatalf("failed save was not atomic: %+v %v", h, err)
	}
}

func TestUpdateDocumentFilePreservesReviews(t *testing.T) {
	for _, kind := range []string{"manual", "evidence", "decision"} {
		t.Run(kind, func(t *testing.T) {
			s := newTestStore(t)
			c := context.Background()
			p, err := s.CreateProduct(c, "app", "App", "")
			if err != nil {
				t.Fatal(err)
			}
			d, err := s.RecordArtifact(c, p.ID, nil, "prd", "PRD", "prd.md")
			if err != nil {
				t.Fatal(err)
			}
			if kind == "manual" {
				err = s.SetArtifactReview(c, p.ID, d.ID, "Outstanding manual review")
			} else {
				err = s.flagArtifactsForScope(c, p.ID, nil, kind+" changed", "Outstanding proposal")
			}
			if err != nil {
				t.Fatal(err)
			}
			before, err := s.GetArtifactByType(c, p.ID, nil, "prd")
			if err != nil {
				t.Fatal(err)
			}
			if err = s.UpdateDocumentFile(c, d.ID, "new file identity"); err != nil {
				t.Fatal(err)
			}
			after, err := s.GetArtifactByType(c, p.ID, nil, "prd")
			if err != nil {
				t.Fatal(err)
			}
			if after.FileIdentity != "new file identity" || after.ReviewStatus != before.ReviewStatus || after.ReviewReason != before.ReviewReason || after.ProposedRevision != before.ProposedRevision {
				t.Fatalf("review changed during sync: before=%+v after=%+v", before, after)
			}
		})
	}
}

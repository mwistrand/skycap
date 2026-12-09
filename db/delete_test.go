package db

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestDeleteArtifactCleansDocumentAndFlagsDependents(t *testing.T) {
	s := newTestStore(t)
	c := t.Context()
	p, err := s.CreateProduct(c, "app", "App", "")
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.RecordArtifact(c, p.ID, nil, "prd", "PRD", "prd.md")
	if err != nil {
		t.Fatal(err)
	}
	target, err := s.RecordArtifact(c, p.ID, nil, "spec", "Spec", "spec.md")
	if err != nil {
		t.Fatal(err)
	}
	session, err := s.CreateSession(c, p.ID, nil, "conversation")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveCheckpoint(c, session.ID, "discussion", []byte(`[]`)); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveDocumentRevision(c, d.ID, 0, "# PRD", "Generated"); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveDocumentRevision(c, target.ID, 0, "# Spec", "Generated", DocumentInput{SourceID: d.ID, Revision: 1}); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveDocumentWork(c, d.ID, DocumentWork{Base: 1, Proposal: "# Proposal", SessionID: session.ID}); err != nil {
		t.Fatal(err)
	}
	if err = s.RecordJiraIssue(c, d.ID, 0, "APP-1", "1"); err != nil {
		t.Fatal(err)
	}
	for _, ids := range [][2]string{{"other-product", d.ID}, {p.ID, "missing"}} {
		if _, err = s.DeleteArtifact(c, ids[0], ids[1]); err == nil {
			t.Fatal("deleted an artifact outside the product or a missing artifact")
		}
	}
	// A failed delete must roll back the dependent review flag as well.
	if _, err = s.db.ExecContext(c, `CREATE TRIGGER block_delete BEFORE DELETE ON artifacts BEGIN SELECT RAISE(ABORT, 'blocked'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DeleteArtifact(c, p.ID, d.ID); err == nil {
		t.Fatal("expected deletion failure")
	}
	before, err := s.GetArtifactByType(c, p.ID, nil, "spec")
	if err != nil || before.ReviewStatus != "current" {
		t.Fatalf("failed deletion changed dependent: %+v %v", before, err)
	}
	if _, err = s.db.ExecContext(c, `DROP TRIGGER block_delete`); err != nil {
		t.Fatal(err)
	}
	files, err := s.DeleteArtifact(c, p.ID, d.ID)
	if err != nil || len(files) != 0 {
		t.Fatalf("delete legacy document: files=%v err=%v", files, err)
	}
	for _, table := range []string{"document_revisions", "document_work", "document_inputs", "jira_issues", "sessions", "checkpoints"} {
		var count int
		if err := s.db.QueryRowContext(c, "SELECT COUNT(*) FROM "+table).Scan(&count); err != nil {
			t.Fatal(err)
		}
		want := 0
		if table == "document_revisions" {
			want = 1 // The dependent document retains its content.
		}
		if count != want {
			t.Errorf("%s: got %d rows, want %d", table, count, want)
		}
	}
	artifacts, err := s.ListArtifacts(c, p.ID, nil)
	if err != nil || len(artifacts) != 1 || artifacts[0].ID != target.ID || artifacts[0].ReviewStatus != "needs-review" || !strings.Contains(artifacts[0].ReviewReason.String, d.ID) {
		t.Fatalf("remaining artifacts=%+v err=%v", artifacts, err)
	}
}

func TestDeleteArtifactInvalidatesDependentProposals(t *testing.T) {
	for _, acceptedDependency := range []bool{false, true} {
		t.Run(fmt.Sprint(acceptedDependency), func(t *testing.T) {
			s := newTestStore(t)
			c := t.Context()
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
			if err = s.SaveDocumentRevision(c, source.ID, 0, "# PRD", "Generated"); err != nil {
				t.Fatal(err)
			}
			input := DocumentInput{SourceID: source.ID, Revision: 1}
			var accepted []DocumentInput
			if acceptedDependency {
				accepted = append(accepted, input)
			}
			if err = s.SaveDocumentRevision(c, target.ID, 0, "# Spec", "Generated", accepted...); err != nil {
				t.Fatal(err)
			}
			session, err := s.CreateSession(c, p.ID, nil, "conversation")
			if err != nil {
				t.Fatal(err)
			}
			work := DocumentWork{Base: 1, Proposal: "# Proposed spec", SessionID: session.ID, Inputs: []DocumentInput{input}}
			if err = s.SaveDocumentWork(c, target.ID, work); err != nil {
				t.Fatal(err)
			}
			unrelated := DocumentWork{Base: 1, Proposal: "# Unrelated proposal", Inputs: []DocumentInput{{SourceID: target.ID, Revision: 1}}}
			other, err := s.RecordArtifact(c, p.ID, nil, "glossary", "Glossary", "glossary.md")
			if err != nil {
				t.Fatal(err)
			}
			if err = s.SaveDocumentWork(c, other.ID, unrelated); err != nil {
				t.Fatal(err)
			}
			if _, err = s.db.ExecContext(c, `CREATE TRIGGER block_delete BEFORE DELETE ON artifacts BEGIN SELECT RAISE(ABORT, 'blocked'); END`); err != nil {
				t.Fatal(err)
			}
			if _, err = s.DeleteArtifact(c, p.ID, source.ID); err == nil {
				t.Fatal("expected deletion failure")
			}
			got, err := s.DocumentWork(c, target.ID)
			if err != nil || !reflect.DeepEqual(got, work) {
				t.Fatalf("failed deletion changed work: %+v %v", got, err)
			}
			if _, err = s.db.ExecContext(c, `DROP TRIGGER block_delete`); err != nil {
				t.Fatal(err)
			}
			if _, err = s.DeleteArtifact(c, p.ID, source.ID); err != nil {
				t.Fatal(err)
			}
			got, err = s.DocumentWork(c, target.ID)
			if err != nil || got.Proposal != "" || len(got.Inputs) != 0 || got.Base != work.Base || got.SessionID != session.ID {
				t.Fatalf("dependent work not invalidated safely: %+v %v", got, err)
			}
			d, err := s.GetArtifactByType(c, p.ID, nil, "spec")
			if err != nil || d == nil || d.ReviewStatus != "needs-review" || !strings.Contains(d.ReviewReason.String, source.ID) || !strings.Contains(d.ReviewReason.String, "/artifact revise") {
				t.Fatalf("missing dependent guidance: %+v %v", d, err)
			}
			got, err = s.DocumentWork(c, other.ID)
			if err != nil || !reflect.DeepEqual(got, unrelated) {
				t.Fatalf("unrelated work changed: %+v %v", got, err)
			}
			h, err := s.DocumentHistory(c, target.ID)
			if err != nil || len(h) != 1 || h[0].Content != "# Spec" {
				t.Fatalf("accepted document changed: %+v %v", h, err)
			}
		})
	}
}

func TestDeleteProduct(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, _ := store.CreateProduct(ctx, "app", "App", "")
	store.CreateFeature(ctx, p.ID, "auth", "Auth", "")
	sess, _ := store.CreateSession(ctx, p.ID, nil, "intake")
	store.SaveCheckpoint(ctx, sess.ID, "cp1", []byte(`[]`))
	store.RecordArtifact(ctx, p.ID, nil, "prd", "PRD", "/tmp/prd.md")

	if err := store.DeleteProduct(ctx, "app"); err != nil {
		t.Fatalf("DeleteProduct: %v", err)
	}

	// Product should be gone.
	got, _ := store.GetProduct(ctx, "app")
	if got != nil {
		t.Error("expected product to be deleted")
	}

	// Features should be gone.
	features, _ := store.ListFeatures(ctx, p.ID)
	if len(features) != 0 {
		t.Errorf("features = %d, want 0", len(features))
	}

	// Sessions should be gone.
	sessions, _ := store.ListSessions(ctx, p.ID, nil)
	if len(sessions) != 0 {
		t.Errorf("sessions = %d, want 0", len(sessions))
	}
}

func TestDeleteProductNotFound(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	err := store.DeleteProduct(ctx, "nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent product")
	}
}

func TestDeleteFeature(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, _ := store.CreateProduct(ctx, "app", "App", "")
	f, _ := store.CreateFeature(ctx, p.ID, "auth", "Auth", "")

	fid := f.ID
	sess, _ := store.CreateSession(ctx, p.ID, &fid, "intake")
	store.SaveCheckpoint(ctx, sess.ID, "cp1", []byte(`[]`))
	store.RecordArtifact(ctx, p.ID, &fid, "spec", "Spec", "/tmp/spec.md")

	if err := store.DeleteFeature(ctx, p.ID, "auth"); err != nil {
		t.Fatalf("DeleteFeature: %v", err)
	}

	// Feature should be gone.
	got, _ := store.GetFeature(ctx, p.ID, "auth")
	if got != nil {
		t.Error("expected feature to be deleted")
	}

	// Product should still exist.
	prod, _ := store.GetProduct(ctx, "app")
	if prod == nil {
		t.Error("expected product to still exist")
	}
}

func TestDeleteFeatureNotFound(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, _ := store.CreateProduct(ctx, "app", "App", "")
	err := store.DeleteFeature(ctx, p.ID, "nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent feature")
	}
}

func TestDeleteAll(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, _ := store.CreateProduct(ctx, "app", "App", "")
	store.CreateFeature(ctx, p.ID, "auth", "Auth", "")
	store.CreateProduct(ctx, "other", "Other", "")
	if err := store.RecordInputHistory(ctx, "chat to clear"); err != nil {
		t.Fatal(err)
	}

	if err := store.DeleteAll(ctx); err != nil {
		t.Fatalf("DeleteAll: %v", err)
	}

	products, _ := store.ListProducts(ctx)
	if len(products) != 0 {
		t.Errorf("products = %d, want 0", len(products))
	}
	if history, err := store.ListInputHistory(ctx); err != nil || len(history) != 0 {
		t.Fatalf("history after reset = %q, %v", history, err)
	}
}

func TestDeleteProductPreservesOtherProducts(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	store.CreateProduct(ctx, "app1", "App 1", "")
	store.CreateProduct(ctx, "app2", "App 2", "")

	if err := store.DeleteProduct(ctx, "app1"); err != nil {
		t.Fatalf("DeleteProduct: %v", err)
	}

	products, _ := store.ListProducts(ctx)
	if len(products) != 1 {
		t.Fatalf("products = %d, want 1", len(products))
	}
	if products[0].Slug != "app2" {
		t.Errorf("remaining product = %q, want %q", products[0].Slug, "app2")
	}
}

func TestListProductArtifactFiles(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, _ := store.CreateProduct(ctx, "app", "App", "")
	store.RecordArtifact(ctx, p.ID, nil, "prd", "PRD", "/docs/prd.md")
	store.RecordArtifact(ctx, p.ID, nil, "glossary", "Glossary", "/docs/glossary.md")

	files, err := store.ListProductArtifactFiles(ctx, p.ID)
	if err != nil {
		t.Fatalf("ListProductArtifactFiles: %v", err)
	}
	if len(files) != 2 {
		t.Errorf("files = %d, want 2", len(files))
	}
}

func TestListFeatureArtifactFiles(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, _ := store.CreateProduct(ctx, "app", "App", "")
	f, _ := store.CreateFeature(ctx, p.ID, "auth", "Auth", "")
	fid := f.ID
	store.RecordArtifact(ctx, p.ID, &fid, "spec", "Spec", "/docs/spec.md")

	files, err := store.ListFeatureArtifactFiles(ctx, fid)
	if err != nil {
		t.Fatalf("ListFeatureArtifactFiles: %v", err)
	}
	if len(files) != 1 {
		t.Errorf("files = %d, want 1", len(files))
	}
}

func TestListAllArtifactFiles(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p1, _ := store.CreateProduct(ctx, "app1", "App 1", "")
	p2, _ := store.CreateProduct(ctx, "app2", "App 2", "")
	store.RecordArtifact(ctx, p1.ID, nil, "prd", "PRD", "/docs/prd1.md")
	store.RecordArtifact(ctx, p2.ID, nil, "prd", "PRD", "/docs/prd2.md")

	files, err := store.ListAllArtifactFiles(ctx)
	if err != nil {
		t.Fatalf("ListAllArtifactFiles: %v", err)
	}
	if len(files) != 2 {
		t.Errorf("files = %d, want 2", len(files))
	}
}

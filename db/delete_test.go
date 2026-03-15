package db

import (
	"context"
	"testing"
)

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

	if err := store.DeleteAll(ctx); err != nil {
		t.Fatalf("DeleteAll: %v", err)
	}

	products, _ := store.ListProducts(ctx)
	if len(products) != 0 {
		t.Errorf("products = %d, want 0", len(products))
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

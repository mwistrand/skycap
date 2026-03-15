package db

import (
	"context"
	"testing"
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

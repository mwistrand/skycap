package db

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestCreateAndGetProduct(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, err := store.CreateProduct(ctx, "skycap", "Skycap", "A product management tool")
	if err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}

	if p.ID == "" {
		t.Error("expected non-empty ID")
	}
	if p.Slug != "skycap" {
		t.Errorf("slug = %q, want %q", p.Slug, "skycap")
	}
	if p.Name != "Skycap" {
		t.Errorf("name = %q, want %q", p.Name, "Skycap")
	}
	if !p.Description.Valid || p.Description.String != "A product management tool" {
		t.Errorf("description = %v, want %q", p.Description, "A product management tool")
	}
	if p.IntakeComplete {
		t.Error("expected IntakeComplete = false")
	}

	// Get by slug.
	got, err := store.GetProduct(ctx, "skycap")
	if err != nil {
		t.Fatalf("GetProduct: %v", err)
	}
	if got == nil {
		t.Fatal("GetProduct returned nil")
	}
	if got.ID != p.ID {
		t.Errorf("ID = %q, want %q", got.ID, p.ID)
	}
}

func TestGetProductNotFound(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	got, err := store.GetProduct(ctx, "nonexistent")
	if err != nil {
		t.Fatalf("GetProduct: %v", err)
	}
	if got != nil {
		t.Errorf("expected nil, got %+v", got)
	}
}

func TestCreateProductDuplicateSlug(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	_, err := store.CreateProduct(ctx, "skycap", "Skycap", "")
	if err != nil {
		t.Fatalf("first CreateProduct: %v", err)
	}

	_, err = store.CreateProduct(ctx, "skycap", "Skycap 2", "")
	if err == nil {
		t.Fatal("expected UNIQUE constraint error, got nil")
	}
}

func TestListProducts(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	_, _ = store.CreateProduct(ctx, "alpha", "Alpha", "")
	_, _ = store.CreateProduct(ctx, "beta", "Beta", "")
	_, _ = store.CreateProduct(ctx, "gamma", "Gamma", "")

	products, err := store.ListProducts(ctx)
	if err != nil {
		t.Fatalf("ListProducts: %v", err)
	}
	if len(products) != 3 {
		t.Fatalf("len = %d, want 3", len(products))
	}
	// Ordered by created_at.
	if products[0].Slug != "alpha" {
		t.Errorf("first product slug = %q, want %q", products[0].Slug, "alpha")
	}
}

func TestUpdateProductIntake(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	_, err := store.CreateProduct(ctx, "skycap", "Skycap", "")
	if err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}

	data := json.RawMessage(`{"problem_statement":"Developers skip product thinking"}`)
	if err := store.UpdateProductIntake(ctx, "skycap", data, true); err != nil {
		t.Fatalf("UpdateProductIntake: %v", err)
	}

	got, err := store.GetProduct(ctx, "skycap")
	if err != nil {
		t.Fatalf("GetProduct: %v", err)
	}
	if !got.IntakeComplete {
		t.Error("expected IntakeComplete = true")
	}
	if string(got.IntakeData) != string(data) {
		t.Errorf("IntakeData = %s, want %s", got.IntakeData, data)
	}
}

// TestUpdateProductIntake_RejectsInvalidPayloads guards S5. AI tool
// calls are the upstream source of intake data, and the Store is the
// last boundary before bytes hit disk. Without validation here, a
// malformed or oversized payload (whether from an AI hallucination or a
// future caller that bypasses MergeIntakeData) would land on disk and
// later trip every gate check with "corrupt product intake data".
func TestUpdateProductIntake_RejectsInvalidPayloads(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	if _, err := store.CreateProduct(ctx, "skycap", "Skycap", ""); err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}

	cases := []struct {
		name string
		data json.RawMessage
	}{
		{"empty", json.RawMessage(``)},
		{"null", json.RawMessage(`null`)},
		{"array", json.RawMessage(`[{"problem_statement":"x"}]`)},
		{"plain string", json.RawMessage(`"oops"`)},
		{"not json", json.RawMessage(`not even close`)},
		{"oversized", json.RawMessage(`{"problem_statement":"` + strings.Repeat("a", maxIntakeJSONSize) + `"}`)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := store.UpdateProductIntake(ctx, "skycap", tc.data, false); err == nil {
				t.Errorf("UpdateProductIntake accepted %s payload; expected rejection at the DB-write boundary", tc.name)
			}
		})
	}
}

func TestUpdateProductIntakeNotFound(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	err := store.UpdateProductIntake(ctx, "ghost", json.RawMessage(`{}`), false)
	if err == nil {
		t.Fatal("expected error for nonexistent product")
	}
}

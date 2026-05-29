package db

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestCreateAndGetFeature(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, err := store.CreateProduct(ctx, "skycap", "Skycap", "")
	if err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}

	f, err := store.CreateFeature(ctx, p.ID, "jira-export", "Jira Export", "Push stories to Jira")
	if err != nil {
		t.Fatalf("CreateFeature: %v", err)
	}

	if f.ID == "" {
		t.Error("expected non-empty ID")
	}
	if f.ProductID != p.ID {
		t.Errorf("ProductID = %q, want %q", f.ProductID, p.ID)
	}

	got, err := store.GetFeature(ctx, p.ID, "jira-export")
	if err != nil {
		t.Fatalf("GetFeature: %v", err)
	}
	if got == nil {
		t.Fatal("GetFeature returned nil")
	}
	if got.ID != f.ID {
		t.Errorf("ID = %q, want %q", got.ID, f.ID)
	}
	if got.Name != "Jira Export" {
		t.Errorf("Name = %q, want %q", got.Name, "Jira Export")
	}
}

func TestGetFeatureNotFound(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	got, err := store.GetFeature(ctx, "nonexistent-product", "nonexistent")
	if err != nil {
		t.Fatalf("GetFeature: %v", err)
	}
	if got != nil {
		t.Errorf("expected nil, got %+v", got)
	}
}

func TestListFeaturesFiltersByProduct(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p1, _ := store.CreateProduct(ctx, "alpha", "Alpha", "")
	p2, _ := store.CreateProduct(ctx, "beta", "Beta", "")

	store.CreateFeature(ctx, p1.ID, "feat-a", "Feature A", "")
	store.CreateFeature(ctx, p1.ID, "feat-b", "Feature B", "")
	store.CreateFeature(ctx, p2.ID, "feat-c", "Feature C", "")

	features, err := store.ListFeatures(ctx, p1.ID)
	if err != nil {
		t.Fatalf("ListFeatures: %v", err)
	}
	if len(features) != 2 {
		t.Fatalf("len = %d, want 2", len(features))
	}

	features2, err := store.ListFeatures(ctx, p2.ID)
	if err != nil {
		t.Fatalf("ListFeatures p2: %v", err)
	}
	if len(features2) != 1 {
		t.Fatalf("len = %d, want 1", len(features2))
	}
}

func TestCreateFeatureDuplicateSlug(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, _ := store.CreateProduct(ctx, "skycap", "Skycap", "")

	_, err := store.CreateFeature(ctx, p.ID, "auth", "Auth", "")
	if err != nil {
		t.Fatalf("first CreateFeature: %v", err)
	}

	_, err = store.CreateFeature(ctx, p.ID, "auth", "Auth v2", "")
	if err == nil {
		t.Fatal("expected UNIQUE constraint error, got nil")
	}
}

func TestCreateFeatureSameSlugDifferentProduct(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p1, _ := store.CreateProduct(ctx, "alpha", "Alpha", "")
	p2, _ := store.CreateProduct(ctx, "beta", "Beta", "")

	_, err := store.CreateFeature(ctx, p1.ID, "auth", "Auth for Alpha", "")
	if err != nil {
		t.Fatalf("CreateFeature p1: %v", err)
	}

	// Same slug, different product — should succeed.
	_, err = store.CreateFeature(ctx, p2.ID, "auth", "Auth for Beta", "")
	if err != nil {
		t.Fatalf("CreateFeature p2: %v (same slug, different product should be allowed)", err)
	}
}

func TestCreateFeatureForeignKeyViolation(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	_, err := store.CreateFeature(ctx, "nonexistent-product-id", "auth", "Auth", "")
	if err == nil {
		t.Fatal("expected foreign key error, got nil")
	}
}

func TestUpdateFeatureIntake(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	p, _ := store.CreateProduct(ctx, "skycap", "Skycap", "")
	f, _ := store.CreateFeature(ctx, p.ID, "auth", "Auth", "")

	data := json.RawMessage(`{"motivating_scenario":"User needs SSO"}`)
	if err := store.UpdateFeatureIntake(ctx, f.ID, data, true); err != nil {
		t.Fatalf("UpdateFeatureIntake: %v", err)
	}

	got, err := store.GetFeature(ctx, p.ID, "auth")
	if err != nil {
		t.Fatalf("GetFeature: %v", err)
	}
	if !got.IntakeComplete {
		t.Error("expected IntakeComplete = true")
	}
	if string(got.IntakeData) != string(data) {
		t.Errorf("IntakeData = %s, want %s", got.IntakeData, data)
	}
}

// TestUpdateFeatureIntake_RejectsInvalidPayloads is the S5 symmetry
// guard for features. UpdateFeatureIntake must apply the same DB-write
// boundary checks as UpdateProductIntake — otherwise a future refactor
// that bypasses the product path could still corrupt feature rows.
func TestUpdateFeatureIntake_RejectsInvalidPayloads(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	p, err := store.CreateProduct(ctx, "skycap", "Skycap", "")
	if err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}
	f, err := store.CreateFeature(ctx, p.ID, "auth", "Auth", "")
	if err != nil {
		t.Fatalf("CreateFeature: %v", err)
	}

	cases := []struct {
		name string
		data json.RawMessage
	}{
		{"empty", json.RawMessage(``)},
		{"null", json.RawMessage(`null`)},
		{"array", json.RawMessage(`[]`)},
		{"oversized", json.RawMessage(`{"acceptance_criteria":"` + strings.Repeat("a", maxIntakeJSONSize) + `"}`)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := store.UpdateFeatureIntake(ctx, f.ID, tc.data, false); err == nil {
				t.Errorf("UpdateFeatureIntake accepted %s payload; expected rejection", tc.name)
			}
		})
	}
}

func TestUpdateFeatureIntakeNotFound(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	err := store.UpdateFeatureIntake(ctx, "nonexistent-id", json.RawMessage(`{}`), false)
	if err == nil {
		t.Fatal("expected error for nonexistent feature")
	}
}

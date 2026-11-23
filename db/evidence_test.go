package db

import (
	"context"
	"testing"
	"time"
)

func TestEvidenceRoundTripPreservesProvenance(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	p, err := store.CreateProduct(ctx, "app", "App", "")
	if err != nil {
		t.Fatal(err)
	}
	f, err := store.CreateFeature(ctx, p.ID, "export", "Export", "")
	if err != nil {
		t.Fatal(err)
	}
	date := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	source, err := store.CreateEvidenceSource(ctx, p.ID, &f.ID, "interview-1.md", &date, "trial teams")
	if err != nil {
		t.Fatal(err)
	}
	passage, err := store.RecordEvidencePassage(ctx, source.ID, "We export CSV every Friday and edit it by hand.")
	if err != nil {
		t.Fatal(err)
	}
	finding, err := store.RecordEvidenceFinding(ctx, source.ID, &passage.ID, "observation", "Users export CSV weekly.", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateEvidenceFinding(ctx, finding.ID, "Users export CSV weekly and edit it by hand.", true); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LinkEvidenceFinding(ctx, finding.ID, "assumption", "assumption-csv-frequency", "supports"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LinkEvidenceFinding(ctx, finding.ID, "decision", "decision-export", "contradicts"); err != nil {
		t.Fatal(err)
	}

	findings, err := store.ListEvidenceFindings(ctx, p.ID, &f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want 1", len(findings))
	}
	got := findings[0]
	if got.Text == got.OriginalText || got.OriginalText != "Users export CSV weekly." {
		t.Errorf("correction did not preserve original text: current=%q original=%q", got.Text, got.OriginalText)
	}
	if !got.Accepted {
		t.Error("expected corrected finding to be accepted")
	}
	links, err := store.ListEvidenceLinks(ctx, finding.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 2 || links[1].Relation != "contradicts" {
		t.Errorf("links = %+v, want support and contradiction", links)
	}
	passages, err := store.ListEvidencePassages(ctx, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(passages) != 1 || passages[0].Text != "We export CSV every Friday and edit it by hand." {
		t.Errorf("passages = %+v, want original passage", passages)
	}
}

func TestEvidenceScopeAndFeatureDelete(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	p, _ := store.CreateProduct(ctx, "app", "App", "")
	f, _ := store.CreateFeature(ctx, p.ID, "export", "Export", "")

	productSource, err := store.CreateEvidenceSource(ctx, p.ID, nil, "brief.md", nil, "all users")
	if err != nil {
		t.Fatal(err)
	}
	featureSource, err := store.CreateEvidenceSource(ctx, p.ID, &f.ID, "interview.md", nil, "trial teams")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordEvidencePassage(ctx, productSource.ID, "Product-level passage"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordEvidencePassage(ctx, featureSource.ID, "Feature-level passage"); err != nil {
		t.Fatal(err)
	}

	productSources, err := store.ListEvidenceSources(ctx, p.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(productSources) != 1 || productSources[0].ID != productSource.ID {
		t.Errorf("product sources = %+v", productSources)
	}
	featureSources, err := store.ListEvidenceSources(ctx, p.ID, &f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(featureSources) != 1 || featureSources[0].ID != featureSource.ID {
		t.Errorf("feature sources = %+v", featureSources)
	}

	if err := store.DeleteFeature(ctx, p.ID, f.Slug); err != nil {
		t.Fatal(err)
	}
	remaining, err := store.ListEvidenceSources(ctx, p.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 1 || remaining[0].ID != productSource.ID {
		t.Errorf("product-level source was not preserved: %+v", remaining)
	}
	if _, err := store.ListEvidencePassages(ctx, featureSource.ID); err != nil {
		t.Fatal(err)
	}
}

func TestEvidenceSourceRejectsMismatchedFeatureProduct(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	productA, _ := store.CreateProduct(ctx, "app-a", "App A", "")
	productB, _ := store.CreateProduct(ctx, "app-b", "App B", "")
	featureB, _ := store.CreateFeature(ctx, productB.ID, "export", "Export", "")

	_, err := store.CreateEvidenceSource(ctx, productA.ID, &featureB.ID, "interview.md", nil, "trial teams")
	if err == nil {
		t.Fatal("expected mismatched product/feature ownership to be rejected")
	}

	sourcesA, err := store.ListEvidenceSources(ctx, productA.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(sourcesA) != 0 {
		t.Fatalf("product A sources = %d, want 0 after rejected insert", len(sourcesA))
	}
	sourcesB, err := store.ListEvidenceSources(ctx, productB.ID, &featureB.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(sourcesB) != 0 {
		t.Fatalf("feature B sources = %d, want 0 after rejected insert", len(sourcesB))
	}
}

func TestEvidenceValidation(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	p, _ := store.CreateProduct(ctx, "app", "App", "")
	source, err := store.CreateEvidenceSource(ctx, p.ID, nil, "notes.md", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		call func() error
	}{
		{"empty passage", func() error {
			_, err := store.RecordEvidencePassage(ctx, source.ID, " ")
			return err
		}},
		{"bad finding kind", func() error {
			_, err := store.RecordEvidenceFinding(ctx, source.ID, nil, "guess", "text", false)
			return err
		}},
		{"passage from another source", func() error {
			other, err := store.CreateEvidenceSource(ctx, p.ID, nil, "other.md", nil, "")
			if err != nil {
				return err
			}
			passage, err := store.RecordEvidencePassage(ctx, other.ID, "other passage")
			if err != nil {
				return err
			}
			_, err = store.RecordEvidenceFinding(ctx, source.ID, &passage.ID, "observation", "text", false)
			return err
		}},
		{"bad target type", func() error {
			_, err := store.LinkEvidenceFinding(ctx, "missing", "claim", "id", "supports")
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestDeleteEvidenceFindingPreservesPassage(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	p, err := store.CreateProduct(ctx, "app", "App", "")
	if err != nil {
		t.Fatal(err)
	}
	source, err := store.CreateEvidenceSource(ctx, p.ID, nil, "notes.md", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	passage, err := store.RecordEvidencePassage(ctx, source.ID, "The original passage")
	if err != nil {
		t.Fatal(err)
	}
	finding, err := store.RecordEvidenceFinding(ctx, source.ID, &passage.ID, "inference", "A hypothesis", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteEvidenceFinding(ctx, finding.ID); err != nil {
		t.Fatal(err)
	}
	findings, err := store.ListEvidenceFindings(ctx, p.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("findings = %d, want 0", len(findings))
	}
	passages, err := store.ListEvidencePassages(ctx, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(passages) != 1 || passages[0].Text != "The original passage" {
		t.Fatalf("passages = %+v, want original passage", passages)
	}
}

func TestEvidenceMigrationFromV4(t *testing.T) {
	d, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	original := migrations
	t.Cleanup(func() { migrations = original })
	migrations = original[:3]
	if err := Migrate(d); err != nil {
		t.Fatal(err)
	}
	store := NewSQLiteStore(d)
	p, err := store.CreateProduct(context.Background(), "legacy", "Legacy", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO artifacts (id, product_id, type, title, file_path) VALUES (?, ?, ?, ?, ?)`, "legacy-artifact", p.ID, "prd", "PRD", "prd.md"); err != nil {
		t.Fatal(err)
	}
	migrations = original

	if err := Migrate(d); err != nil {
		t.Fatal(err)
	}
	assertUserVersion(t, d, schemaVersion())
	got, err := store.GetProduct(context.Background(), "legacy")
	if err != nil || got == nil {
		t.Fatalf("legacy product = %+v, err=%v", got, err)
	}
	var tables int
	if err := d.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name LIKE 'evidence_%'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 4 {
		t.Errorf("evidence tables = %d, want 4", tables)
	}
}

package config

import (
	"testing"
)

func TestResolveContextFromSkycaprc(t *testing.T) {
	dir := t.TempDir()
	globalDir := t.TempDir()

	// Write .skycaprc
	WriteProjectConfig(dir, &ProjectConfig{Product: "from-rc"})

	ctx, err := resolveContextFrom(dir, globalDir)
	if err != nil {
		t.Fatalf("resolveContextFrom: %v", err)
	}
	if ctx.ProductSlug != "from-rc" {
		t.Errorf("ProductSlug = %q, want %q", ctx.ProductSlug, "from-rc")
	}
}

func TestResolveContextFromJSON(t *testing.T) {
	startDir := t.TempDir() // no .skycaprc here
	globalDir := t.TempDir()

	// Write context.json
	saveContextTo(&AppContext{
		ProductSlug: "from-json",
		FeatureSlug: "auth",
		SessionID:   "sess-123",
	}, globalDir)

	ctx, err := resolveContextFrom(startDir, globalDir)
	if err != nil {
		t.Fatalf("resolveContextFrom: %v", err)
	}
	if ctx.ProductSlug != "from-json" {
		t.Errorf("ProductSlug = %q, want %q", ctx.ProductSlug, "from-json")
	}
	if ctx.FeatureSlug != "auth" {
		t.Errorf("FeatureSlug = %q, want %q", ctx.FeatureSlug, "auth")
	}
	if ctx.SessionID != "sess-123" {
		t.Errorf("SessionID = %q, want %q", ctx.SessionID, "sess-123")
	}
}

func TestResolveContextSavedSelectionTakesPrecedence(t *testing.T) {
	dir := t.TempDir()
	globalDir := t.TempDir()

	// .skycaprc says "from-rc"
	WriteProjectConfig(dir, &ProjectConfig{Product: "from-rc"})

	// context.json says "from-json" for product, but also has feature/session
	saveContextTo(&AppContext{
		ProductSlug: "from-json",
		FeatureSlug: "auth",
		SessionID:   "sess-123",
	}, globalDir)

	ctx, err := resolveContextFrom(dir, globalDir)
	if err != nil {
		t.Fatalf("resolveContextFrom: %v", err)
	}
	// The last selected product survives restarting in an initialized directory.
	if ctx.ProductSlug != "from-json" {
		t.Errorf("ProductSlug = %q, want %q", ctx.ProductSlug, "from-json")
	}
	// Feature and session still come from context.json
	if ctx.FeatureSlug != "auth" {
		t.Errorf("FeatureSlug = %q, want %q", ctx.FeatureSlug, "auth")
	}
	if ctx.SessionID != "sess-123" {
		t.Errorf("SessionID = %q, want %q", ctx.SessionID, "sess-123")
	}
}

func TestResolveContextEmptySavedSelectionFallsBackToSkycaprc(t *testing.T) {
	dir := t.TempDir()
	globalDir := t.TempDir()
	if err := WriteProjectConfig(dir, &ProjectConfig{Product: "from-rc"}); err != nil {
		t.Fatal(err)
	}
	if err := saveContextTo(&AppContext{}, globalDir); err != nil {
		t.Fatal(err)
	}

	ctx, err := resolveContextFrom(dir, globalDir)
	if err != nil {
		t.Fatal(err)
	}
	if ctx.ProductSlug != "from-rc" {
		t.Errorf("ProductSlug = %q, want from-rc", ctx.ProductSlug)
	}
}

func TestResolveContextEmpty(t *testing.T) {
	startDir := t.TempDir()
	globalDir := t.TempDir()

	ctx, err := resolveContextFrom(startDir, globalDir)
	if err != nil {
		t.Fatalf("resolveContextFrom: %v", err)
	}
	if ctx.ProductSlug != "" {
		t.Errorf("ProductSlug = %q, want empty", ctx.ProductSlug)
	}
	if ctx.FeatureSlug != "" {
		t.Errorf("FeatureSlug = %q, want empty", ctx.FeatureSlug)
	}
	if ctx.SessionID != "" {
		t.Errorf("SessionID = %q, want empty", ctx.SessionID)
	}
}

func TestSaveAndLoadContext(t *testing.T) {
	globalDir := t.TempDir()

	original := &AppContext{
		ProductSlug: "skycap",
		FeatureSlug: "jira-export",
		SessionID:   "abc-123",
	}

	if err := saveContextTo(original, globalDir); err != nil {
		t.Fatalf("saveContextTo: %v", err)
	}

	loaded, err := loadContextJSON(globalDir)
	if err != nil {
		t.Fatalf("loadContextJSON: %v", err)
	}
	if loaded == nil {
		t.Fatal("loadContextJSON returned nil")
	}
	if loaded.ProductSlug != original.ProductSlug {
		t.Errorf("ProductSlug = %q, want %q", loaded.ProductSlug, original.ProductSlug)
	}
	if loaded.FeatureSlug != original.FeatureSlug {
		t.Errorf("FeatureSlug = %q, want %q", loaded.FeatureSlug, original.FeatureSlug)
	}
	if loaded.SessionID != original.SessionID {
		t.Errorf("SessionID = %q, want %q", loaded.SessionID, original.SessionID)
	}
}

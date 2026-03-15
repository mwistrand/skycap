package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteAndFindProjectConfig(t *testing.T) {
	dir := t.TempDir()

	cfg := &ProjectConfig{
		Product: "skycap",
		Output: ProjectOutputConfig{
			Docs:    "./docs/skycap",
			Stories: "./docs/skycap/stories",
		},
		Integrations: ProjectIntegrations{
			JiraProjectKey: "SKY",
		},
	}

	if err := WriteProjectConfig(dir, cfg); err != nil {
		t.Fatalf("WriteProjectConfig: %v", err)
	}

	// Verify file exists.
	if _, err := os.Stat(filepath.Join(dir, ".skycaprc")); err != nil {
		t.Fatalf(".skycaprc not found: %v", err)
	}

	// Find from same directory.
	found, foundDir, err := FindProjectConfig(dir)
	if err != nil {
		t.Fatalf("FindProjectConfig: %v", err)
	}
	if found == nil {
		t.Fatal("FindProjectConfig returned nil")
	}
	if foundDir != dir {
		t.Errorf("found dir = %q, want %q", foundDir, dir)
	}
	if found.Product != "skycap" {
		t.Errorf("Product = %q, want %q", found.Product, "skycap")
	}
	if found.Output.Docs != "./docs/skycap" {
		t.Errorf("Output.Docs = %q, want %q", found.Output.Docs, "./docs/skycap")
	}
	if found.Integrations.JiraProjectKey != "SKY" {
		t.Errorf("JiraProjectKey = %q, want %q", found.Integrations.JiraProjectKey, "SKY")
	}
}

func TestFindProjectConfigFromSubdirectory(t *testing.T) {
	dir := t.TempDir()

	cfg := &ProjectConfig{Product: "skycap"}
	if err := WriteProjectConfig(dir, cfg); err != nil {
		t.Fatalf("WriteProjectConfig: %v", err)
	}

	// Create a subdirectory.
	subdir := filepath.Join(dir, "src", "deep", "nested")
	if err := os.MkdirAll(subdir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	// Find from subdirectory should walk up.
	found, foundDir, err := FindProjectConfig(subdir)
	if err != nil {
		t.Fatalf("FindProjectConfig: %v", err)
	}
	if found == nil {
		t.Fatal("expected to find config by walking up")
	}
	if foundDir != dir {
		t.Errorf("found dir = %q, want %q", foundDir, dir)
	}
}

func TestFindProjectConfigNotFound(t *testing.T) {
	dir := t.TempDir()

	found, _, err := FindProjectConfig(dir)
	if err != nil {
		t.Fatalf("FindProjectConfig: %v", err)
	}
	if found != nil {
		t.Errorf("expected nil, got %+v", found)
	}
}

func TestProjectConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()

	original := &ProjectConfig{
		Product: "my-app",
		Output: ProjectOutputConfig{
			Docs:    "./output/docs",
			Stories: "./output/stories",
		},
	}

	if err := WriteProjectConfig(dir, original); err != nil {
		t.Fatalf("WriteProjectConfig: %v", err)
	}

	loaded, _, err := FindProjectConfig(dir)
	if err != nil {
		t.Fatalf("FindProjectConfig: %v", err)
	}
	if loaded.Product != original.Product {
		t.Errorf("Product = %q, want %q", loaded.Product, original.Product)
	}
	if loaded.Output.Docs != original.Output.Docs {
		t.Errorf("Docs = %q, want %q", loaded.Output.Docs, original.Output.Docs)
	}
	if loaded.Output.Stories != original.Output.Stories {
		t.Errorf("Stories = %q, want %q", loaded.Output.Stories, original.Output.Stories)
	}
}

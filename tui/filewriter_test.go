package tui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mwistrand/skycap/config"
)

func TestResolveArtifactPath(t *testing.T) {
	cfg := &config.ProjectConfig{Output: config.ProjectOutputConfig{Docs: "./docs/myapp"}}

	tests := []struct {
		artifactType string
		featureSlug  string
		topic        string
		want         string
	}{
		{"prd", "", "", "product.prd.md"},
		{"competitive", "", "", "product.competitive.md"},
		{"glossary", "", "", "product.glossary.md"},
		{"deep-dive", "", "oauth", "product.deep-dive.oauth.md"},
		{"spec", "auth", "", "features/auth/spec.md"},
		{"stories", "auth", "", "features/auth/stories.md"},
		{"research-brief", "auth", "", "features/auth/research-brief.md"},
		{"deep-dive", "auth", "tokens", "features/auth/deep-dive.tokens.md"},
	}

	for _, tt := range tests {
		got := ResolveArtifactPath(cfg, tt.artifactType, tt.featureSlug, tt.topic)
		if got != tt.want {
			t.Errorf("ResolveArtifactPath(%q, %q, %q) = %q, want %q",
				tt.artifactType, tt.featureSlug, tt.topic, got, tt.want)
		}
	}
}

func TestResolveArtifactPathSanitizesTopic(t *testing.T) {
	cfg := &config.ProjectConfig{}
	got := ResolveArtifactPath(cfg, "deep-dive", "", "../etc/passwd")
	if got != "product.deep-dive.etcpasswd.md" {
		t.Errorf("expected sanitized topic, got %q", got)
	}

	got = ResolveArtifactPath(cfg, "deep-dive", "", "OAuth 2.0 Tokens")
	if got != "product.deep-dive.oauth-20-tokens.md" {
		t.Errorf("expected slugified topic, got %q", got)
	}
}

func TestResolveArtifactBasePath(t *testing.T) {
	cfg := &config.ProjectConfig{Output: config.ProjectOutputConfig{Docs: "./docs/myapp"}}
	if got := ResolveArtifactBasePath(cfg, "myapp"); got != "./docs/myapp" {
		t.Errorf("got %q, want %q", got, "./docs/myapp")
	}

	if got := ResolveArtifactBasePath(nil, "myapp"); got != "./docs/myapp" {
		t.Errorf("got %q, want %q", got, "./docs/myapp")
	}

	emptyCfg := &config.ProjectConfig{}
	if got := ResolveArtifactBasePath(emptyCfg, "myapp"); got != "./docs/myapp" {
		t.Errorf("empty Docs: got %q, want %q", got, "./docs/myapp")
	}
}

func TestWriteArtifact(t *testing.T) {
	dir := t.TempDir()
	content := "Hello world this is a test of writing artifacts."

	wc, err := WriteArtifact(dir, "product.prd.md", content)
	if err != nil {
		t.Fatalf("WriteArtifact: %v", err)
	}
	if wc != 9 {
		t.Errorf("word count = %d, want 9", wc)
	}

	// File should exist.
	data, err := os.ReadFile(filepath.Join(dir, "product.prd.md"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(data) != content {
		t.Errorf("content = %q, want %q", string(data), content)
	}
}

func TestWriteArtifactCreatesDirectories(t *testing.T) {
	dir := t.TempDir()

	_, err := WriteArtifact(dir, "features/auth/spec.md", "spec content")
	if err != nil {
		t.Fatalf("WriteArtifact: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "features", "auth", "spec.md")); err != nil {
		t.Fatalf("file not found: %v", err)
	}
}

func TestWriteArtifactOverwrite(t *testing.T) {
	dir := t.TempDir()

	WriteArtifact(dir, "product.prd.md", "version 1")
	_, err := WriteArtifact(dir, "product.prd.md", "version 2")
	if err != nil {
		t.Fatalf("overwrite: %v", err)
	}

	data, _ := os.ReadFile(filepath.Join(dir, "product.prd.md"))
	if string(data) != "version 2" {
		t.Errorf("content = %q, want %q", string(data), "version 2")
	}
}

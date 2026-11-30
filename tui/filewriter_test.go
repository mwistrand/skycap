package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mwistrand/skycap/artifactfs"
	"github.com/mwistrand/skycap/config"
	"github.com/mwistrand/skycap/db"
)

func testOutput(t *testing.T, path string) artifactfs.Directory {
	t.Helper()
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := projectOutput(&config.ProjectConfig{Directory: canonical}, ".")
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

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

	if got := ResolveArtifactPath(cfg, "spec", "auth", "", true); got != "features/auth/spec.draft.md" {
		t.Errorf("draft spec path = %q, want %q", got, "features/auth/spec.draft.md")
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

// TestWriteArtifact_RejectsTraversal is the M10 guard: even though
// callers within Skycap always pass Slugify'd paths today, an import
// path or remote sync could land an artifact row with .. segments or
// an absolute path. The writer refuses to escape the base.
func TestWriteArtifact_RejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	cases := []string{
		"../escape.md",
		"a/../../escape.md",
		"/etc/passwd",
	}
	for _, rel := range cases {
		t.Run(rel, func(t *testing.T) {
			_, err := WriteArtifact(dir, rel, "x")
			if err == nil {
				t.Errorf("expected WriteArtifact to reject %q, got nil", rel)
			}
			if _, statErr := os.Stat(filepath.Join(dir, rel)); statErr == nil {
				t.Errorf("traversal write succeeded for %q", rel)
			}
		})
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

func TestProjectOutputContainment(t *testing.T) {
	project, outside := t.TempDir(), t.TempDir()
	cfg := &config.ProjectConfig{Directory: testOutput(t, project).Project}
	for _, base := range []string{outside, "../elsewhere"} {
		if _, err := projectOutput(cfg, base); err == nil {
			t.Fatalf("accepted outside output %q", base)
		}
	}
	if err := os.Symlink(outside, filepath.Join(project, "linked")); err != nil {
		t.Skip(err)
	}
	dir, err := projectOutput(cfg, "linked/docs")
	if err != nil {
		t.Fatal(err)
	}
	if root, err := dir.Open(true); err == nil {
		root.Close()
		t.Fatal("opened output via outside link")
	}
	if _, err := os.Stat(filepath.Join(outside, "docs")); !os.IsNotExist(err) {
		t.Fatal("outside directory was modified")
	}
}

func TestArtifactLinkCannotRedirectReadOrOverwrite(t *testing.T) {
	app, _ := setupExportApp(t)
	outside := filepath.Join(t.TempDir(), "original")
	if err := os.WriteFile(outside, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	name := "product.prd.md"
	base := app.projectCfg.Output.Docs
	if err := os.Symlink(outside, filepath.Join(base, name)); err != nil {
		t.Skip(err)
	}
	if f, err := openArtifact(&db.Artifact{Directory: testOutput(t, base), FilePath: name}); err == nil {
		f.Close()
		t.Fatal("read outside output")
	}
	if _, err := WriteArtifact(base, name, "generated"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(outside)
	if err != nil || string(got) != "original" {
		t.Fatalf("outside file changed: %v", err)
	}
}

func TestResetUsesRecordedOutput(t *testing.T) {
	project, cwd := t.TempDir(), t.TempDir()
	t.Chdir(cwd)
	app := newTestApp(t)
	setupCompleteProduct(t, app)
	app.projectCfg = &config.ProjectConfig{Product: "skycap", Directory: testOutput(t, project).Project, Output: config.ProjectOutputConfig{Docs: "docs"}}
	result, _ := app.tryDispatchCommand("/generate prd")
	if result.Err != nil || result.Generation == nil {
		t.Fatalf("generate: %+v", result)
	}
	app.generation = result.Generation
	msg := app.completeGenerationCmd("generated text")().(generationCompletedMsg)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	wantPath := filepath.Join(app.projectCfg.Directory, "docs", result.Generation.RelativePath)
	if !strings.Contains(result.ChatMessages[0].Content, wantPath) || msg.path != wantPath {
		t.Fatalf("generated path: progress %q, completion %q, want %q", result.ChatMessages[0].Content, msg.path, wantPath)
	}
	name := result.Generation.RelativePath
	if err := os.WriteFile(name, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	result, _ = app.tryDispatchCommand("/reset skycap confirm")
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	if _, err := os.Stat(filepath.Join(project, "docs", name)); !os.IsNotExist(err) {
		t.Fatal("generated file survived reset")
	}
	if got, err := os.ReadFile(name); err != nil || string(got) != "other" {
		t.Fatal("reset changed launch directory file")
	}
}

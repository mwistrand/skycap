package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mwistrand/skycap/ai"
	"github.com/mwistrand/skycap/artifactfs"
	"github.com/mwistrand/skycap/config"
)

func setupExportApp(t *testing.T) (*App, string) {
	t.Helper()
	app := newTestApp(t)
	app.globalCfg = &config.GlobalConfig{}

	// Create product with complete intake.
	p, _ := app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	data, _ := json.Marshal(ai.IntakeData{
		ProblemStatement: "X", TargetUser: "Y", CoreJobs: "Z",
		OutOfScope: "W", SuccessMetrics: "V",
	})
	app.store.UpdateProductIntake(ctx(), "skycap", data, true)

	// Create feature.
	f, _ := app.store.CreateFeature(ctx(), p.ID, "auth", "Auth", "")
	featureData, _ := json.Marshal(ai.IntakeData{MotivatingScenario: "A", AcceptanceCriteria: "B"})
	app.store.UpdateFeatureIntake(ctx(), f.ID, featureData, true)

	app.ctx.ProductSlug = "skycap"
	app.ctx.FeatureSlug = "auth"

	// Write a stories file.
	dir := testOutput(t, t.TempDir()).Project
	docs := artifactfs.Directory{Project: dir, Docs: filepath.Join("docs", "skycap")}
	docsDir := filepath.Join(dir, docs.Docs)

	storiesContent := `## Story: As a user, I want login

**Acceptance Criteria:**
- Given valid creds, when I login, then I see the dashboard

**Story Points:** 3
**Priority:** High
---

## Story: As a user, I want logout

**Acceptance Criteria:**
- Given I am logged in, when I click logout, then session ends

**Story Points:** 1
**Priority:** Medium
---`

	file := artifactfs.File{Directory: docs, Path: "features/auth/stories.md"}
	root, err := docs.Open(true)
	if err != nil {
		t.Fatal(err)
	}
	file.Identity, err = artifactfs.WriteGenerated(root, file.Path, storiesContent)
	root.Close()
	if err != nil {
		t.Fatal(err)
	}

	// Record the artifact in DB.
	fid := f.ID
	if _, err := app.store.RecordGeneratedArtifact(ctx(), p.ID, &fid, "stories", "Stories", file, false); err != nil {
		t.Fatal(err)
	}

	// Set up project config pointing to the docs dir.
	app.projectCfg = &config.ProjectConfig{
		Directory: dir,
		Product:   "skycap",
		Output:    config.ProjectOutputConfig{Docs: docsDir},
		Integrations: config.ProjectIntegrations{
			JiraProjectKey: "SKY",
		},
	}

	return app, dir
}

func TestExportJiraSuccess(t *testing.T) {
	app, _ := setupExportApp(t)

	var createCount atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := createCount.Add(1)
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]string{
			"key": "SKY-" + strings.Repeat("0", 0) + string(rune('0'+n)),
			"id":  "1000" + string(rune('0'+n)),
		})
	}))
	defer server.Close()

	app.globalCfg.Integrations = config.IntegrationsConfig{
		Jira: config.JiraConfig{
			BaseURL:  server.URL,
			Email:    "test@test.com",
			APIToken: "token",
		},
	}

	result, _ := app.tryDispatchCommand("/export jira")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	// The dispatcher now returns immediately with an "Exporting…" status
	// and a Cmd that runs the HTTP loop. Drive the Cmd here so the test
	// still exercises the actual Jira round-trip.
	if got := result.ChatMessages[0].Content; !strings.Contains(got, "Exporting") {
		t.Errorf("expected initial status to mention 'Exporting', got: %q", got)
	}
	if result.Cmd == nil {
		t.Fatal("expected a Cmd to run the Jira HTTP loop")
	}
	exported, ok := result.Cmd().(jiraExportCompletedMsg)
	if !ok {
		t.Fatalf("expected jiraExportCompletedMsg, got %T", result.Cmd())
	}
	if !strings.Contains(exported.summary, "Created") {
		t.Errorf("expected 'Created' in summary: %q", exported.summary)
	}
}

func TestExportJiraNoFeature(t *testing.T) {
	app := newTestApp(t)
	app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	app.ctx.ProductSlug = "skycap"
	// No feature set.

	result, _ := app.tryDispatchCommand("/export jira")
	if result.Err == nil {
		t.Fatal("expected error when no feature active")
	}
}

func TestExportJiraNoConfig(t *testing.T) {
	app := newTestApp(t)
	app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	app.ctx.ProductSlug = "skycap"
	app.ctx.FeatureSlug = "auth"

	result, _ := app.tryDispatchCommand("/export jira")
	if result.Err == nil {
		t.Fatal("expected error when Jira not configured")
	}
}

func TestExportJiraNoStories(t *testing.T) {
	app := newTestApp(t)
	app.globalCfg = &config.GlobalConfig{}
	p, _ := app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	app.store.CreateFeature(ctx(), p.ID, "auth", "Auth", "")
	app.ctx.ProductSlug = "skycap"
	app.ctx.FeatureSlug = "auth"
	app.globalCfg.Integrations = config.IntegrationsConfig{
		Jira: config.JiraConfig{BaseURL: "http://localhost", Email: "a@b.c", APIToken: "t"},
	}
	app.projectCfg = &config.ProjectConfig{
		Product:      "skycap",
		Integrations: config.ProjectIntegrations{JiraProjectKey: "SKY"},
	}

	result, _ := app.tryDispatchCommand("/export jira")
	if result.Err == nil {
		t.Fatal("expected error when no stories artifact")
	}
	if !strings.Contains(result.Err.Error(), "stories") {
		t.Errorf("error = %q, expected mention of stories", result.Err.Error())
	}
}

func TestExportMarkdown(t *testing.T) {
	app, dir := setupExportApp(t)

	// Also add a product-level artifact.
	p, _ := app.store.GetProduct(ctx(), "skycap")
	docsDir := app.projectCfg.Output.Docs
	WriteArtifact(docsDir, "product.prd.md", "# PRD content")
	if _, err := app.store.RecordGeneratedArtifact(ctx(), p.ID, nil, "prd", "PRD", artifactfs.File{Directory: artifactfs.Directory{Project: dir, Docs: "docs/skycap"}, Path: "product.prd.md"}, false); err != nil {
		t.Fatal(err)
	}

	targetDir := filepath.Join(dir, "export")

	result, _ := app.tryDispatchCommand("/export markdown " + targetDir)
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	msg := result.ChatMessages[0].Content
	if !strings.Contains(msg, "Exported") {
		t.Errorf("expected 'Exported' in output: %q", msg)
	}

	// Check files exist.
	if _, err := os.Stat(filepath.Join(targetDir, "product.prd.md")); err != nil {
		t.Errorf("PRD not exported: %v", err)
	}
}

func TestExportMarkdownNoArtifacts(t *testing.T) {
	app := newTestApp(t)
	app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	app.ctx.ProductSlug = "skycap"

	result, _ := app.tryDispatchCommand("/export markdown /tmp/test")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if !strings.Contains(result.ChatMessages[0].Content, "No artifacts") {
		t.Errorf("expected 'No artifacts': %q", result.ChatMessages[0].Content)
	}
}

func TestExportNoArgs(t *testing.T) {
	app := newTestApp(t)
	app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	app.ctx.ProductSlug = "skycap"

	result, _ := app.tryDispatchCommand("/export")
	if result.Err == nil {
		t.Fatal("expected error for /export without args")
	}
}

func TestJiraExportRequiresMatchingProject(t *testing.T) {
	app, _ := setupExportApp(t)
	app.projectCfg.Product = "different"
	app.globalCfg.Integrations.Jira = config.JiraConfig{BaseURL: "https://jira.example.test", Email: "test@example.test", APIToken: "example"}
	result, _ := app.tryDispatchCommand("/export jira")
	if result.Err == nil || result.Cmd != nil {
		t.Fatal("scheduled Jira export using a different project")
	}
}

func TestJiraUsesStoriesFromCheckoutSupplyingProjectKey(t *testing.T) {
	app, _ := setupExportApp(t)
	app.globalCfg.Integrations.Jira = config.JiraConfig{BaseURL: "https://jira.example.test", Email: "test@example.test", APIToken: "example"}
	p, _ := app.store.GetProduct(ctx(), app.ctx.ProductSlug)
	f, _ := app.store.GetFeature(ctx(), p.ID, app.ctx.FeatureSlug)
	other := artifactfs.File{Directory: testOutput(t, t.TempDir()), Path: "other-stories.md"}
	if _, err := WriteArtifact(other.Project, other.Path, "## Story: From the other checkout"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.RecordGeneratedArtifact(ctx(), p.ID, &f.ID, "stories", "Other stories", other, false); err != nil {
		t.Fatal(err)
	}

	result, _ := app.tryDispatchCommand("/export jira")
	if result.Err != nil || result.Cmd == nil || !strings.Contains(result.ChatMessages[0].Content, "Exporting 2 story") {
		t.Fatalf("expected both local stories, got %+v", result)
	}
	app.projectCfg.Directory = testOutput(t, t.TempDir()).Project
	result, _ = app.tryDispatchCommand("/export jira")
	if result.Err == nil || result.Cmd != nil {
		t.Fatal("scheduled an export from a checkout with no recorded stories")
	}
}

func TestJiraRejectsStoriesReplacedByAnotherCheckout(t *testing.T) {
	app, _ := setupExportApp(t)
	app.globalCfg.Defaults.OutputDir = testOutput(t, t.TempDir()).Project
	app.globalCfg.Integrations.Jira = config.JiraConfig{BaseURL: "https://jira.example.test", Email: "test@example.test", APIToken: "example"}
	app.projectCfg.Output = config.ProjectOutputConfig{}
	checkoutA := app.projectCfg.Directory
	checkoutB := testOutput(t, t.TempDir()).Project
	p, err := app.store.GetProduct(ctx(), app.ctx.ProductSlug)
	if err != nil {
		t.Fatal(err)
	}
	f, err := app.store.GetFeature(ctx(), p.ID, app.ctx.FeatureSlug)
	if err != nil {
		t.Fatal(err)
	}
	generate := func(checkout, content string) {
		t.Helper()
		app.projectCfg.Directory = checkout
		output, err := app.artifactOutput()
		if err != nil {
			t.Fatal(err)
		}
		app.generation = &GenerationMeta{
			ArtifactType: "stories", Directory: output,
			RelativePath: "features/auth/stories.md", Title: "Stories",
			ProductID: p.ID, FeatureID: &f.ID,
		}
		msg := app.completeGenerationCmd(content)().(generationCompletedMsg)
		if msg.err != nil {
			t.Fatal(msg.err)
		}
	}
	generate(checkoutA, "## Story: Checkout A\n")
	a, err := app.store.GetCheckoutStories(ctx(), p.ID, f.ID, checkoutA)
	if err != nil || a == nil {
		t.Fatalf("checkout A stories = %+v, %v", a, err)
	}
	if err := app.store.RecordJiraIssue(ctx(), a.ID, 0, "A-1", "1001"); err != nil {
		t.Fatal(err)
	}
	// Export snapshots A's stories before B replaces the shared path.
	before, _ := app.tryDispatchCommand("/export jira")
	if before.Err != nil || before.Cmd == nil || !strings.Contains(before.ChatMessages[0].Content, "Exporting 1 story") {
		t.Fatalf("checkout A initial export: %+v", before)
	}
	generate(checkoutB, "## Story: Checkout B first\n---\n## Story: Checkout B second\n")
	current, _ := app.tryDispatchCommand("/export jira")
	if current.Err != nil || current.Cmd == nil || !strings.Contains(current.ChatMessages[0].Content, "Exporting 2 story") {
		t.Fatalf("checkout B current export: %+v", current)
	}
	app.projectCfg.Directory = checkoutA
	stale, _ := app.tryDispatchCommand("/export jira")
	if stale.Err == nil || stale.Cmd != nil || !strings.Contains(stale.Err.Error(), "regenerate") {
		t.Fatalf("scheduled stale checkout A export: %+v", stale)
	}
	// Regenerating in A restores its ability to export without B's stories.
	generate(checkoutA, "## Story: Checkout A regenerated\n")
	restored, _ := app.tryDispatchCommand("/export jira")
	if restored.Err != nil || restored.Cmd == nil || !strings.Contains(restored.ChatMessages[0].Content, "Exporting 1 story") {
		t.Fatalf("checkout A regenerated export: %+v", restored)
	}
}

func TestJiraRejectsStoriesWithoutRecordedIdentity(t *testing.T) {
	app, _ := setupExportApp(t)
	app.globalCfg.Integrations.Jira = config.JiraConfig{BaseURL: "https://jira.example.test", Email: "test@example.test", APIToken: "example"}
	p, err := app.store.GetProduct(ctx(), app.ctx.ProductSlug)
	if err != nil {
		t.Fatal(err)
	}
	f, err := app.store.GetFeature(ctx(), p.ID, app.ctx.FeatureSlug)
	if err != nil {
		t.Fatal(err)
	}
	artifact, err := app.store.GetCheckoutStories(ctx(), p.ID, f.ID, app.projectCfg.Directory)
	if err != nil || artifact == nil {
		t.Fatalf("stories = %+v, %v", artifact, err)
	}
	legacy := artifactfs.File{Directory: artifact.Directory, Path: artifact.FilePath}
	if _, err := app.store.RecordGeneratedArtifact(ctx(), p.ID, &f.ID, "stories", "Legacy stories", legacy, false); err != nil {
		t.Fatal(err)
	}
	result, _ := app.tryDispatchCommand("/export jira")
	if result.Err == nil || result.Cmd != nil || !strings.Contains(result.Err.Error(), "regenerate") {
		t.Fatalf("scheduled export without provenance: %+v", result)
	}
}

func TestMarkdownExportUsesNewestSourceForEachDestination(t *testing.T) {
	app, dir := setupExportApp(t)
	app.ctx.FeatureSlug = ""
	p, _ := app.store.GetProduct(ctx(), app.ctx.ProductSlug)
	file := artifactfs.File{Directory: artifactfs.Directory{Project: dir}, Path: "product.prd.md"}
	for _, docs := range []string{"docs-old", "docs-new"} {
		file.Docs = docs
		if _, err := WriteArtifact(filepath.Join(dir, docs), file.Path, docs); err != nil {
			t.Fatal(err)
		}
		if _, err := app.store.RecordGeneratedArtifact(ctx(), p.ID, nil, "prd", "PRD", file, false); err != nil {
			t.Fatal(err)
		}
	}

	id := file.CurrentIdentity()
	for _, target := range []string{"docs-new", "export"} {
		dest := filepath.Join(dir, target)
		result, _ := app.tryDispatchCommand("/export markdown " + dest)
		if result.Err != nil || !strings.Contains(result.ChatMessages[0].Content, "Exported 1 artifact") {
			t.Fatalf("export: %+v", result)
		}
		data, err := os.ReadFile(filepath.Join(dest, file.Path))
		if err != nil || string(data) != "docs-new" {
			t.Fatalf("export to %s: %q, %v", target, data, err)
		}
	}
	if file.CurrentIdentity() != id {
		t.Fatal("export onto the source replaced the generated file")
	}
}

func TestMarkdownExportRequiresLocationForLegacyRows(t *testing.T) {
	app, project := setupExportApp(t)
	app.ctx.FeatureSlug = ""
	subdir := filepath.Join(project, "module")
	if err := os.Mkdir(subdir, 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(subdir)
	p, _ := app.store.GetProduct(ctx(), app.ctx.ProductSlug)
	app.projectCfg.Output.Docs = "docs"
	const name = "product.prd.md"
	for _, base := range []string{project, subdir} {
		if _, err := WriteArtifact(filepath.Join(base, "docs"), name, base); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := app.store.RecordArtifact(ctx(), p.ID, nil, "prd", "Legacy", name); err != nil {
		t.Fatal(err)
	}

	result, _ := app.tryDispatchCommand("/export markdown export")
	if result.Err != nil || !strings.Contains(result.ChatMessages[0].Content, "regenerate") {
		t.Fatalf("legacy export: %+v", result)
	}
	if _, err := os.Stat(filepath.Join("export", name)); !os.IsNotExist(err) {
		t.Fatalf("copied an unverified source: %v", err)
	}
}

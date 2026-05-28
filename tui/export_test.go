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
	dir := t.TempDir()
	docsDir := filepath.Join(dir, "docs", "skycap")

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

	WriteArtifact(docsDir, "features/auth/stories.md", storiesContent)

	// Record the artifact in DB.
	fid := f.ID
	app.store.RecordArtifact(ctx(), p.ID, &fid, "stories", "Stories", "features/auth/stories.md")

	// Set up project config pointing to the docs dir.
	app.projectCfg = &config.ProjectConfig{
		Product: "skycap",
		Output:  config.ProjectOutputConfig{Docs: docsDir},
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
	app.store.RecordArtifact(ctx(), p.ID, nil, "prd", "PRD", "product.prd.md")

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

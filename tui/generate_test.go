package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mwistrand/skycap/ai"
	"github.com/mwistrand/skycap/config"
)

func setupCompleteProduct(t *testing.T, app *App) {
	t.Helper()

	_, err := app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	if err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}

	data, _ := json.Marshal(ai.IntakeData{
		ProblemStatement: "Devs skip product thinking",
		TargetUser:       "Indie developers",
		CoreJobs:         "Go from idea to PRD",
		OutOfScope:       "Code generation",
		SuccessMetrics:   "50% of users generate a PRD within 1 week",
	})
	if err := app.store.UpdateProductIntake(ctx(), "skycap", data, true); err != nil {
		t.Fatalf("UpdateProductIntake: %v", err)
	}

	app.ctx.ProductSlug = "skycap"
}

func TestGenerateRequiresProduct(t *testing.T) {
	app := newTestApp(t)

	result, _ := app.tryDispatchCommand("/generate prd")
	if result.Err == nil {
		t.Fatal("expected error when no product active")
	}
}

func TestGenerateIncompleteIntake(t *testing.T) {
	app := newTestApp(t)

	app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	app.ctx.ProductSlug = "skycap"

	result, _ := app.tryDispatchCommand("/generate prd")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	// Should have a gate message, not a StreamRequest.
	if result.StreamRequest != nil {
		t.Error("expected no StreamRequest for incomplete intake")
	}
	if len(result.ChatMessages) == 0 {
		t.Fatal("expected gate error message")
	}
	msg := result.ChatMessages[0].Content
	if !strings.Contains(msg, "Not ready") {
		t.Errorf("expected gate message, got: %q", msg)
	}
}

func TestGeneratePRDWithCompleteIntake(t *testing.T) {
	app := newTestApp(t)
	setupCompleteProduct(t, app)

	result, _ := app.tryDispatchCommand("/generate prd")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if result.StreamRequest == nil {
		t.Fatal("expected StreamRequest")
	}
	if result.Generation == nil {
		t.Fatal("expected Generation metadata")
	}
	if result.Generation.ArtifactType != "prd" {
		t.Errorf("ArtifactType = %q, want %q", result.Generation.ArtifactType, "prd")
	}
	if result.Generation.RelativePath != "product.prd.md" {
		t.Errorf("RelativePath = %q, want %q", result.Generation.RelativePath, "product.prd.md")
	}
	// Check that "Writing to..." message exists.
	if len(result.ChatMessages) == 0 || !strings.Contains(result.ChatMessages[0].Content, "/generate prd") {
		t.Error("expected 'Writing to' command message")
	}
}

func TestGenerateDeepDiveRequiresTopic(t *testing.T) {
	app := newTestApp(t)
	setupCompleteProduct(t, app)

	result, _ := app.tryDispatchCommand("/generate deep-dive")
	if result.Err == nil {
		t.Fatal("expected error for deep-dive without topic")
	}
}

func TestGenerateDeepDiveWithTopic(t *testing.T) {
	app := newTestApp(t)
	setupCompleteProduct(t, app)

	result, _ := app.tryDispatchCommand("/generate deep-dive authentication")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if result.StreamRequest == nil {
		t.Fatal("expected StreamRequest")
	}
	if !strings.Contains(result.StreamRequest.System, "authentication") {
		t.Error("expected topic in generation prompt")
	}
	if result.Generation.RelativePath != "product.deep-dive.authentication.md" {
		t.Errorf("RelativePath = %q", result.Generation.RelativePath)
	}
}

func TestGenerateSpecRequiresFeature(t *testing.T) {
	app := newTestApp(t)
	setupCompleteProduct(t, app)

	result, _ := app.tryDispatchCommand("/generate spec")
	if result.Err == nil {
		t.Fatal("expected error for spec without active feature")
	}
}

func TestGenerateScopedSpecUsesDecisionContext(t *testing.T) {
	app := newTestApp(t)
	setupCompleteProduct(t, app)
	p, _ := app.store.GetProduct(ctx(), "skycap")
	f, err := app.store.CreateFeature(ctx(), p.ID, "export", "Export", "")
	if err != nil {
		t.Fatal(err)
	}
	featureData, _ := json.Marshal(ai.IntakeData{MotivatingScenario: "A user exports every Friday", AcceptanceCriteria: "The file downloads"})
	if err := app.store.UpdateFeatureIntake(ctx(), f.ID, featureData, true); err != nil {
		t.Fatal(err)
	}
	app.ctx.FeatureSlug = f.Slug

	brief, err := app.store.CreateDecisionBrief(ctx(), p.ID, f.ID, "reduce export effort", "Users rely on a script", "team lead", nil)
	if err != nil {
		t.Fatal(err)
	}
	alternative, err := app.store.AddDecisionAlternative(ctx(), brief.ID, "CSV export", "faster downloads", "fits workflow", "adoption", "medium", "permissions", "formatting")
	if err != nil {
		t.Fatal(err)
	}
	if err := app.store.FinalizeDecision(ctx(), brief.ID, alternative.ID, "build", "Recurring workaround", "one complete download", "scheduling", "interviews disprove recurrence"); err != nil {
		t.Fatal(err)
	}
	source, _ := app.store.CreateEvidenceSource(ctx(), p.ID, &f.ID, "interview.md", nil, "weekly exporters")
	passage, _ := app.store.RecordEvidencePassage(ctx(), source.ID, "A user runs a script every Friday.")
	finding, _ := app.store.RecordEvidenceFinding(ctx(), source.ID, &passage.ID, "observation", "A user runs a script every Friday.", true)
	if _, err := app.store.LinkEvidenceFinding(ctx(), finding.ID, "decision", brief.ID, "supports"); err != nil {
		t.Fatal(err)
	}

	result, _ := app.tryDispatchCommand("/generate spec")
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	if result.StreamRequest == nil {
		t.Fatal("expected scoped generation request")
	}
	for _, want := range []string{"CSV export", "one complete download", "scheduling", "interview.md", "A user runs a script every Friday."} {
		if !strings.Contains(result.StreamRequest.System, want) {
			t.Errorf("scoped request missing %q", want)
		}
	}
}

func TestGenerateExplicitDraftAllowsIncompleteFeature(t *testing.T) {
	app := newTestApp(t)
	p, err := app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.CreateFeature(ctx(), p.ID, "export", "Export", ""); err != nil {
		t.Fatal(err)
	}
	app.ctx.ProductSlug = p.Slug
	app.ctx.FeatureSlug = "export"

	result, _ := app.tryDispatchCommand("/generate spec --draft")
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	if result.StreamRequest == nil || !strings.Contains(result.StreamRequest.System, "explicit draft") || !strings.Contains(result.StreamRequest.System, "No decision brief") {
		t.Fatalf("expected explicit draft request, got: %+v", result.StreamRequest)
	}
	if result.Generation.RelativePath != "features/export/spec.draft.md" {
		t.Errorf("draft path = %q, want %q", result.Generation.RelativePath, "features/export/spec.draft.md")
	}
}

func TestGenerateNoArgs(t *testing.T) {
	app := newTestApp(t)
	setupCompleteProduct(t, app)

	result, _ := app.tryDispatchCommand("/generate")
	if result.Err == nil {
		t.Fatal("expected error for /generate without arguments")
	}
}

func TestGenerateUnknownType(t *testing.T) {
	app := newTestApp(t)
	setupCompleteProduct(t, app)

	result, _ := app.tryDispatchCommand("/generate foobar")
	if result.Err == nil {
		t.Fatal("expected error for unknown artifact type")
	}
	if !strings.Contains(result.Err.Error(), "unknown artifact type") {
		t.Errorf("expected 'unknown artifact type' in error, got: %q", result.Err.Error())
	}
}

func TestStatusIncludesIntakeStatus(t *testing.T) {
	app := newTestApp(t)
	setupCompleteProduct(t, app)

	result, _ := app.tryDispatchCommand("/status")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	msg := result.ChatMessages[0].Content
	if !strings.Contains(msg, "Artifacts") {
		t.Error("expected Artifacts in status output")
	}
	// Should show all artifact types as unchecked since none generated yet.
	if !strings.Contains(msg, "✗ Prd") {
		t.Errorf("expected ✗ Prd in status: %q", msg)
	}
}

func TestGenerationUsesSelectedProductInDifferentCheckout(t *testing.T) {
	for _, ready := range []bool{false, true} {
		t.Run(map[bool]string{false: "incomplete", true: "ready"}[ready], func(t *testing.T) {
			t.Chdir(t.TempDir())
			app := newTestApp(t)
			setupCompleteProduct(t, app)
			p, err := app.store.GetProduct(ctx(), app.ctx.ProductSlug)
			if err != nil {
				t.Fatal(err)
			}
			if !ready {
				if err := app.store.UpdateProductIntake(ctx(), p.Slug, json.RawMessage(`{}`), false); err != nil {
					t.Fatal(err)
				}
			}
			checkout := testOutput(t, t.TempDir()).Project
			app.projectCfg = &config.ProjectConfig{
				Directory: checkout,
				Product:   "other", // This checkout's product does not exist in the database.
				Output:    config.ProjectOutputConfig{Docs: "private_/other"},
			}
			result, _ := app.tryDispatchCommand("/generate prd")
			if result.Err != nil {
				t.Fatal(result.Err)
			}
			if !ready {
				if result.StreamRequest != nil || result.Generation != nil || len(result.ChatMessages) == 0 || !strings.Contains(result.ChatMessages[0].Content, "Not ready") {
					t.Fatalf("expected intake gate for selected product: %+v", result)
				}
				return
			}
			if result.StreamRequest == nil || !strings.Contains(result.StreamRequest.System, p.Name) || result.Generation == nil || result.Generation.ProductID != p.ID {
				t.Fatalf("expected generation scoped to selected product: %+v", result)
			}
			cwd, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			cwd, err = filepath.EvalSymlinks(cwd)
			if err != nil {
				t.Fatal(err)
			}
			wantPath := filepath.Join(cwd, "docs", p.Slug, "product.prd.md")
			app.generation = result.Generation
			msg := app.completeGenerationCmd("selected product PRD")().(generationCompletedMsg)
			if msg.err != nil || msg.path != wantPath {
				t.Fatalf("generation: %+v, want path %s", msg, wantPath)
			}
			artifacts, err := app.store.ListArtifacts(ctx(), p.ID, nil)
			if err != nil || len(artifacts) != 1 || artifacts[0].FilePath != "product.prd.md" {
				t.Fatalf("selected product artifacts: %+v, %v", artifacts, err)
			}
			if _, err := os.Stat(filepath.Join(checkout, "private_")); !os.IsNotExist(err) {
				t.Fatalf("another product's output was touched: %v", err)
			}
		})
	}
}

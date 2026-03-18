package tui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mwistrand/skycap/db"
)

func TestFormatIntakeProgress_Empty(t *testing.T) {
	got := formatIntakeProgress(nil, false)
	for _, want := range []string{"✗ Problem statement", "✗ Target user", "✗ Core jobs", "✗ Out of scope", "✗ Success metrics"} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q in output, got:\n%s", want, got)
		}
	}
	// Feature-only fields should not appear for product.
	if strings.Contains(got, "Motivating scenario") {
		t.Error("product progress should not include motivating scenario")
	}
}

func TestFormatIntakeProgress_PartialProduct(t *testing.T) {
	data := json.RawMessage(`{"problem_statement":"something","target_user":"devs"}`)
	got := formatIntakeProgress(data, false)
	if !strings.Contains(got, "✓ Problem statement") {
		t.Errorf("expected ✓ Problem statement, got:\n%s", got)
	}
	if !strings.Contains(got, "✓ Target user") {
		t.Errorf("expected ✓ Target user, got:\n%s", got)
	}
	if !strings.Contains(got, "✗ Core jobs") {
		t.Errorf("expected ✗ Core jobs, got:\n%s", got)
	}
}

func TestFormatIntakeProgress_Feature(t *testing.T) {
	data := json.RawMessage(`{"problem_statement":"x","target_user":"y","core_jobs":"z","out_of_scope":"a","success_metrics":"b","motivating_scenario":"c"}`)
	got := formatIntakeProgress(data, true)
	if !strings.Contains(got, "✓ Motivating scenario") {
		t.Errorf("expected ✓ Motivating scenario, got:\n%s", got)
	}
	if !strings.Contains(got, "✗ Acceptance criteria") {
		t.Errorf("expected ✗ Acceptance criteria, got:\n%s", got)
	}
}

func TestSuggestNextStep(t *testing.T) {
	tests := []struct {
		name             string
		product          *db.Product
		feature          *db.Feature
		productArtifacts []db.Artifact
		featureArtifacts []db.Artifact
		want             string
	}{
		{
			name:    "product intake incomplete",
			product: &db.Product{IntakeComplete: false},
			want:    "Resume product intake → /session resume",
		},
		{
			name:    "product intake complete no artifacts",
			product: &db.Product{IntakeComplete: true},
			want:    "Generate product artifacts → /generate prd",
		},
		{
			name:             "product intake complete with artifacts",
			product:          &db.Product{IntakeComplete: true},
			productArtifacts: []db.Artifact{{Type: "prd"}},
			want:             "",
		},
		{
			name:    "feature intake incomplete",
			product: &db.Product{IntakeComplete: true},
			feature: &db.Feature{IntakeComplete: false},
			want:    "Resume feature intake → /session resume",
		},
		{
			name:    "feature intake complete no artifacts",
			product: &db.Product{IntakeComplete: true},
			feature: &db.Feature{IntakeComplete: true},
			want:    "Generate feature artifacts → /generate research-brief",
		},
		{
			name:             "feature intake complete with artifacts",
			product:          &db.Product{IntakeComplete: true},
			feature:          &db.Feature{IntakeComplete: true},
			featureArtifacts: []db.Artifact{{Type: "research-brief"}},
			want:             "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := suggestNextStep(tt.product, tt.feature, tt.productArtifacts, tt.featureArtifacts)
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestIntakeStatusTag(t *testing.T) {
	tests := []struct {
		name           string
		intakeData     json.RawMessage
		intakeComplete bool
		isFeature      bool
		artifactCount  int
		want           string
	}{
		{
			name: "empty product",
			want: "intake 0/5",
		},
		{
			name:       "partial product",
			intakeData: json.RawMessage(`{"problem_statement":"x","target_user":"y"}`),
			want:       "intake 2/5",
		},
		{
			name:           "complete product no artifacts",
			intakeComplete: true,
			want:           "ready to generate",
		},
		{
			name:           "complete product with 1 artifact",
			intakeComplete: true,
			artifactCount:  1,
			want:           "1 artifact",
		},
		{
			name:           "complete product with multiple artifacts",
			intakeComplete: true,
			artifactCount:  3,
			want:           "3 artifacts",
		},
		{
			name:      "empty feature",
			isFeature: true,
			want:      "intake 0/7",
		},
		{
			name:       "partial feature",
			intakeData: json.RawMessage(`{"problem_statement":"x","target_user":"y","core_jobs":"z","motivating_scenario":"s"}`),
			isFeature:  true,
			want:       "intake 4/7",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := intakeStatusTag(tt.intakeData, tt.intakeComplete, tt.isFeature, tt.artifactCount)
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

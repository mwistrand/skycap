package tui

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mwistrand/skycap/ai"
	"github.com/mwistrand/skycap/db"
)

// formatIntakeProgress renders a checklist grid for intake fields.
// For products, it shows the 5 core fields. For features, it adds
// motivating scenario and acceptance criteria.
func formatIntakeProgress(intakeData json.RawMessage, isFeature bool) string {
	var data ai.IntakeData
	if len(intakeData) > 0 {
		_ = json.Unmarshal(intakeData, &data)
	}

	type field struct {
		label string
		done  bool
	}

	fields := []field{
		{"Problem statement", data.ProblemStatement != ""},
		{"Target user", data.TargetUser != ""},
		{"Core jobs", data.CoreJobs != ""},
		{"Out of scope", data.OutOfScope != ""},
		{"Success metrics", data.SuccessMetrics != ""},
	}
	if isFeature {
		fields = append(fields,
			field{"Motivating scenario", data.MotivatingScenario != ""},
			field{"Acceptance criteria", data.AcceptanceCriteria != ""},
		)
	}

	// Render as rows of up to 3 columns, each column padded to align.
	const cols = 3
	var sb strings.Builder
	for i, f := range fields {
		if i%cols == 0 && i > 0 {
			sb.WriteString("\n")
		}
		mark := "✗"
		if f.done {
			mark = "✓"
		}
		entry := mark + " " + f.label
		// Pad to fixed width for column alignment.
		const colWidth = 24
		if pad := colWidth - len([]rune(entry)); pad > 0 {
			entry += strings.Repeat(" ", pad)
		}
		if i%cols == 0 {
			sb.WriteString("  ")
		}
		sb.WriteString(entry)
	}
	return sb.String()
}

// intakeStatusTag returns a compact tag for the context bar, e.g. "intake 3/5",
// "ready to generate", or "2 artifacts".
func intakeStatusTag(intakeData json.RawMessage, intakeComplete bool, isFeature bool, artifactCount int) string {
	if intakeComplete {
		if artifactCount == 0 {
			return "ready to generate"
		}
		noun := "artifact"
		if artifactCount != 1 {
			noun = "artifacts"
		}
		return fmt.Sprintf("%d %s", artifactCount, noun)
	}

	var data ai.IntakeData
	if len(intakeData) > 0 {
		_ = json.Unmarshal(intakeData, &data)
	}

	total := 5
	if isFeature {
		total = 7
	}
	missing := len(data.MissingFields(isFeature))
	resolved := total - missing
	return fmt.Sprintf("intake %d/%d", resolved, total)
}

// suggestNextStep returns a one-line suggestion based on the current state
// of intake and artifacts for the active product/feature.
func suggestNextStep(product *db.Product, feature *db.Feature, productArtifacts, featureArtifacts []db.Artifact) string {
	// If a feature is active, prioritize feature-level suggestions.
	if feature != nil {
		if !feature.IntakeComplete {
			return "Resume feature intake → /session resume"
		}
		if len(featureArtifacts) == 0 {
			return "Generate feature artifacts → /generate research-brief"
		}
		return ""
	}

	// Product-level suggestions.
	if product == nil || !product.IntakeComplete {
		return "Resume product intake → /session resume"
	}
	if len(productArtifacts) == 0 {
		return "Generate product artifacts → /generate prd"
	}
	return ""
}

func hasArtifact(artifacts []db.Artifact, artifactType string) bool {
	for _, artifact := range artifacts {
		if artifact.Type == artifactType {
			return true
		}
	}
	return false
}

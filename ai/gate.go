package ai

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mwistrand/skycap/db"
)

// ProductArtifactTypes is the set of artifact types that can be generated at the product level.
var ProductArtifactTypes = map[string]bool{
	"prd":         true,
	"competitive": true,
	"glossary":    true,
	"deep-dive":   true,
}

// FeatureArtifactTypes is the set of artifact types that can be generated at the feature level.
var FeatureArtifactTypes = map[string]bool{
	"research-brief": true,
	"decision-brief": true,
	"spec":           true,
	"stories":        true,
	"deep-dive":      true, // deep-dive works at both levels
}

// GateResult describes whether an artifact can be generated.
type GateResult struct {
	Ready         bool
	MissingFields []string
	Error         string
}

// CheckIntakeGate determines if intake is sufficiently complete to generate
// the requested artifact type. The optional draft flag permits an explicit,
// clearly-labelled spec or story draft with unresolved intake fields.
func CheckIntakeGate(product *db.Product, feature *db.Feature, artifactType string, draft ...bool) GateResult {
	if product == nil {
		return GateResult{Error: "no active product"}
	}
	explicitDraft := len(draft) > 0 && draft[0]

	isFeatureArtifact := FeatureArtifactTypes[artifactType] && feature != nil

	var data IntakeData
	if len(product.IntakeData) > 0 {
		if err := json.Unmarshal(product.IntakeData, &data); err != nil {
			return GateResult{Error: fmt.Sprintf("corrupt product intake data: %v", err)}
		}
	}

	if explicitDraft {
		if artifactType != "spec" && artifactType != "stories" {
			return GateResult{Error: "draft mode is only supported for spec and stories"}
		}
		if feature == nil {
			return GateResult{Error: "an active feature is required for a draft"}
		}
		if len(feature.IntakeData) > 0 {
			var featureData IntakeData
			if err := json.Unmarshal(feature.IntakeData, &featureData); err != nil {
				return GateResult{Error: fmt.Sprintf("corrupt feature intake data: %v", err)}
			}
		}
		return GateResult{Ready: true}
	}

	// Product intake must always be complete.
	if !data.IsProductComplete() {
		return GateResult{
			Ready:         false,
			MissingFields: data.MissingFields(false),
		}
	}

	// For feature-level artifacts, feature intake must also be complete.
	if isFeatureArtifact {
		// Overlay feature intake data on top of product data so feature-level
		// checks inherit already-collected product fields.
		featureData := data
		if len(feature.IntakeData) > 0 {
			if err := json.Unmarshal(feature.IntakeData, &featureData); err != nil {
				return GateResult{Error: fmt.Sprintf("corrupt feature intake data: %v", err)}
			}
		}

		if !featureData.IsFeatureComplete() {
			return GateResult{
				Ready:         false,
				MissingFields: featureData.MissingFields(true),
			}
		}
	}

	return GateResult{Ready: true}
}

// FormatGateError returns a user-friendly message for a blocked gate.
func FormatGateError(artifactType string, result GateResult) string {
	if result.Error != "" {
		return fmt.Sprintf("✗ %s", result.Error)
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("✗ Not ready to generate %s yet.\n\n", artifactType))
	sb.WriteString("  Missing: ")
	sb.WriteString(strings.Join(result.MissingFields, ", "))
	sb.WriteString("\n\n  Run /session start to continue the intake conversation,\n")
	sb.WriteString("  or talk to me here — I'll pick up where we left off.\n")
	if artifactType == "spec" || artifactType == "stories" {
		sb.WriteString("  To preserve unknowns in an explicit draft, use /generate ")
		sb.WriteString(artifactType)
		sb.WriteString(" --draft.")
	}
	return sb.String()
}

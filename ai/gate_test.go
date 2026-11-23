package ai

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mwistrand/skycap/db"
)

func completeProductData() json.RawMessage {
	d := IntakeData{
		ProblemStatement: "X",
		TargetUser:       "Y",
		CoreJobs:         "Z",
		OutOfScope:       "W",
		SuccessMetrics:   "V",
	}
	data, _ := json.Marshal(d)
	return data
}

func TestGateEmptyIntake(t *testing.T) {
	p := &db.Product{Name: "Test"}
	result := CheckIntakeGate(p, nil, "prd")

	if result.Ready {
		t.Error("expected gate to block")
	}
	if len(result.MissingFields) != 5 {
		t.Errorf("missing = %d, want 5", len(result.MissingFields))
	}
}

func TestGatePartialIntake(t *testing.T) {
	partial, _ := json.Marshal(IntakeData{ProblemStatement: "X", TargetUser: "Y"})
	p := &db.Product{Name: "Test", IntakeData: partial}

	result := CheckIntakeGate(p, nil, "prd")
	if result.Ready {
		t.Error("expected gate to block")
	}
	if len(result.MissingFields) != 3 {
		t.Errorf("missing = %d, want 3", len(result.MissingFields))
	}
}

func TestGateCompleteProductPassesPRD(t *testing.T) {
	p := &db.Product{Name: "Test", IntakeData: completeProductData()}

	result := CheckIntakeGate(p, nil, "prd")
	if !result.Ready {
		t.Errorf("expected gate to pass, missing: %v", result.MissingFields)
	}
}

func TestGateCompleteProductPassesGlossary(t *testing.T) {
	p := &db.Product{Name: "Test", IntakeData: completeProductData()}

	result := CheckIntakeGate(p, nil, "glossary")
	if !result.Ready {
		t.Error("expected gate to pass for glossary")
	}
}

func TestGateFeatureIncompleteBlocksSpec(t *testing.T) {
	p := &db.Product{Name: "Test", IntakeData: completeProductData()}
	f := &db.Feature{Name: "Auth"} // no intake data

	result := CheckIntakeGate(p, f, "spec")
	if result.Ready {
		t.Error("expected gate to block for spec without feature intake")
	}
	// Should list feature-specific missing fields.
	found := false
	for _, m := range result.MissingFields {
		if m == "motivating scenario" || m == "acceptance criteria" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected feature fields in missing: %v", result.MissingFields)
	}
}

func TestGateFeatureCompletePassesSpec(t *testing.T) {
	p := &db.Product{Name: "Test", IntakeData: completeProductData()}
	featureData, _ := json.Marshal(IntakeData{
		MotivatingScenario: "A",
		AcceptanceCriteria: "B",
	})
	f := &db.Feature{Name: "Auth", IntakeData: featureData}

	result := CheckIntakeGate(p, f, "spec")
	if !result.Ready {
		t.Errorf("expected gate to pass, missing: %v", result.MissingFields)
	}
}

func TestGateExplicitDraftAllowsIncompleteFeature(t *testing.T) {
	p := &db.Product{Name: "Test"}
	f := &db.Feature{Name: "Auth"}

	result := CheckIntakeGate(p, f, "spec", true)
	if !result.Ready {
		t.Errorf("expected explicit draft to pass with unknown intake, got: %+v", result)
	}
}

func TestGateDraftOnlySupportsDeliveryArtifacts(t *testing.T) {
	p := &db.Product{Name: "Test"}
	result := CheckIntakeGate(p, nil, "prd", true)
	if result.Ready || !strings.Contains(result.Error, "only supported") {
		t.Errorf("expected draft mode error, got: %+v", result)
	}
}

func TestGateNilProduct(t *testing.T) {
	result := CheckIntakeGate(nil, nil, "prd")
	if result.Ready {
		t.Error("expected gate to block with nil product")
	}
	if result.Error == "" {
		t.Error("expected error message")
	}
}

func TestFormatGateErrorMissingFields(t *testing.T) {
	result := GateResult{
		MissingFields: []string{"target user", "success metrics"},
	}
	msg := FormatGateError("prd", result)
	if !strings.Contains(msg, "prd") {
		t.Error("expected artifact type in message")
	}
	if !strings.Contains(msg, "target user") {
		t.Error("expected missing fields in message")
	}
	if !strings.Contains(msg, "/session start") {
		t.Error("expected actionable guidance in message")
	}
}

func TestFormatGateErrorWithError(t *testing.T) {
	result := GateResult{Error: "no active product"}
	msg := FormatGateError("prd", result)
	if !strings.Contains(msg, "no active product") {
		t.Errorf("expected error in message, got: %q", msg)
	}
}

func TestGateProductArtifactWithFeatureSet(t *testing.T) {
	p := &db.Product{Name: "Test", IntakeData: completeProductData()}
	featureData, _ := json.Marshal(IntakeData{
		MotivatingScenario: "A",
		AcceptanceCriteria: "B",
	})
	f := &db.Feature{Name: "Auth", IntakeData: featureData}

	result := CheckIntakeGate(p, f, "prd")
	if !result.Ready {
		t.Errorf("expected product-level artifact to pass with feature set, missing: %v", result.MissingFields)
	}
}

func TestGateCorruptProductJSON(t *testing.T) {
	p := &db.Product{Name: "Test", IntakeData: json.RawMessage(`{invalid`)}
	result := CheckIntakeGate(p, nil, "prd")
	if result.Ready {
		t.Error("expected gate to block with corrupt JSON")
	}
	if result.Error == "" {
		t.Error("expected error message for corrupt JSON")
	}
}

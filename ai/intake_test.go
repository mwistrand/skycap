package ai

import (
	"encoding/json"
	"testing"
)

func TestIntakeDataProductComplete(t *testing.T) {
	d := &IntakeData{}
	if d.IsProductComplete() {
		t.Error("empty should not be complete")
	}
	if len(d.MissingFields(false)) != 5 {
		t.Errorf("missing = %d, want 5", len(d.MissingFields(false)))
	}

	d.ProblemStatement = "X"
	d.TargetUser = "Y"
	d.CoreJobs = "Z"
	d.OutOfScope = "W"
	d.SuccessMetrics = "V"

	if !d.IsProductComplete() {
		t.Error("expected complete")
	}
	if len(d.MissingFields(false)) != 0 {
		t.Errorf("missing = %d, want 0", len(d.MissingFields(false)))
	}
}

func TestIntakeDataFeatureComplete(t *testing.T) {
	d := &IntakeData{
		ProblemStatement:   "X",
		TargetUser:         "Y",
		CoreJobs:           "Z",
		OutOfScope:         "W",
		SuccessMetrics:     "V",
		MotivatingScenario: "A",
		AcceptanceCriteria: "B",
	}

	if !d.IsFeatureComplete() {
		t.Error("expected feature complete")
	}
	if len(d.MissingFields(true)) != 0 {
		t.Errorf("missing = %d, want 0", len(d.MissingFields(true)))
	}

	// Without feature fields.
	d2 := &IntakeData{
		ProblemStatement: "X",
		TargetUser:       "Y",
		CoreJobs:         "Z",
		OutOfScope:       "W",
		SuccessMetrics:   "V",
	}
	if d2.IsFeatureComplete() {
		t.Error("expected feature incomplete without scenario/criteria")
	}
	missing := d2.MissingFields(true)
	if len(missing) != 2 {
		t.Errorf("missing = %d, want 2 (feature fields)", len(missing))
	}
}

func TestMergeIntakeDataPartial(t *testing.T) {
	existing := &IntakeData{ProblemStatement: "old problem"}

	merged, err := MergeIntakeData(existing, json.RawMessage(`{"target_user": "devs"}`))
	if err != nil {
		t.Fatalf("MergeIntakeData: %v", err)
	}

	// Old field preserved.
	if merged.ProblemStatement != "old problem" {
		t.Errorf("ProblemStatement = %q, want %q", merged.ProblemStatement, "old problem")
	}
	// New field set.
	if merged.TargetUser != "devs" {
		t.Errorf("TargetUser = %q, want %q", merged.TargetUser, "devs")
	}
}

func TestMergeIntakeDataOverwrite(t *testing.T) {
	existing := &IntakeData{ProblemStatement: "old"}

	merged, err := MergeIntakeData(existing, json.RawMessage(`{"problem_statement": "new"}`))
	if err != nil {
		t.Fatalf("MergeIntakeData: %v", err)
	}

	if merged.ProblemStatement != "new" {
		t.Errorf("ProblemStatement = %q, want %q", merged.ProblemStatement, "new")
	}
}

func TestMergeIntakeDataFromNil(t *testing.T) {
	merged, err := MergeIntakeData(nil, json.RawMessage(`{"core_jobs": "build widgets"}`))
	if err != nil {
		t.Fatalf("MergeIntakeData: %v", err)
	}
	if merged.CoreJobs != "build widgets" {
		t.Errorf("CoreJobs = %q, want %q", merged.CoreJobs, "build widgets")
	}
}

// TestMergeIntakeData_ExplicitClear verifies that an empty string for a
// key present in the payload retracts a previously resolved field rather
// than being silently ignored.
func TestMergeIntakeData_ExplicitClear(t *testing.T) {
	existing := &IntakeData{ProblemStatement: "filled", TargetUser: "devs"}

	merged, err := MergeIntakeData(existing, json.RawMessage(`{"problem_statement": ""}`))
	if err != nil {
		t.Fatalf("MergeIntakeData: %v", err)
	}

	if merged.ProblemStatement != "" {
		t.Errorf("ProblemStatement should have been cleared, got %q", merged.ProblemStatement)
	}
	if merged.TargetUser != "devs" {
		t.Errorf("TargetUser was untouched key, should remain %q, got %q", "devs", merged.TargetUser)
	}
}

// TestMergeIntakeData_AbsentKeyLeavesValue verifies that not including
// a key is still a no-op — only an explicit empty-string clears.
func TestMergeIntakeData_AbsentKeyLeavesValue(t *testing.T) {
	existing := &IntakeData{ProblemStatement: "filled"}

	merged, err := MergeIntakeData(existing, json.RawMessage(`{"target_user": "devs"}`))
	if err != nil {
		t.Fatalf("MergeIntakeData: %v", err)
	}

	if merged.ProblemStatement != "filled" {
		t.Errorf("ProblemStatement should be untouched, got %q", merged.ProblemStatement)
	}
	if merged.TargetUser != "devs" {
		t.Errorf("TargetUser = %q, want %q", merged.TargetUser, "devs")
	}
}

func TestMergeIntakeDataInvalidJSON(t *testing.T) {
	existing := &IntakeData{ProblemStatement: "keep this"}

	merged, err := MergeIntakeData(existing, json.RawMessage(`{invalid`))
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
	if merged.ProblemStatement != "keep this" {
		t.Errorf("ProblemStatement = %q, want %q (should preserve existing)", merged.ProblemStatement, "keep this")
	}
}

func TestProductIntakeToolsDef(t *testing.T) {
	tools := ProductIntakeTools()
	if len(tools) != 1 {
		t.Fatalf("len = %d, want 1", len(tools))
	}
	if tools[0].Name != "update_intake" {
		t.Errorf("Name = %q, want %q", tools[0].Name, "update_intake")
	}

	props := tools[0].InputSchema["properties"].(map[string]any)
	if _, ok := props["motivating_scenario"]; ok {
		t.Error("product tools should not include motivating_scenario")
	}
}

func TestFeatureIntakeToolsDef(t *testing.T) {
	tools := FeatureIntakeTools()
	props := tools[0].InputSchema["properties"].(map[string]any)
	if _, ok := props["motivating_scenario"]; !ok {
		t.Error("feature tools should include motivating_scenario")
	}
	if _, ok := props["acceptance_criteria"]; !ok {
		t.Error("feature tools should include acceptance_criteria")
	}
}

package ai

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mwistrand/skycap/db"
)

func TestBuildSystemPromptNilProduct(t *testing.T) {
	prompt := BuildSystemPrompt(nil, nil)
	if !strings.Contains(prompt, "Skycap") {
		t.Error("expected persona in prompt")
	}
	if strings.Contains(prompt, "Product:") {
		t.Error("should not contain product context when nil")
	}
}

func TestBuildSystemPromptWithProduct(t *testing.T) {
	p := &db.Product{
		Name:       "Skycap",
		IntakeData: json.RawMessage(`{"problem_statement":"devs skip PM"}`),
	}
	prompt := BuildSystemPrompt(p, nil)
	if !strings.Contains(prompt, "Product: Skycap") {
		t.Error("expected product name in prompt")
	}
	if !strings.Contains(prompt, "problem_statement") {
		t.Error("expected intake data in prompt")
	}
}

func TestBuildSystemPromptWithFeature(t *testing.T) {
	p := &db.Product{Name: "Skycap"}
	f := &db.Feature{Name: "Jira Export", IntakeData: json.RawMessage(`{"motivating_scenario":"push stories"}`)}

	prompt := BuildSystemPrompt(p, f)
	if !strings.Contains(prompt, "Feature: Jira Export (part of Skycap)") {
		t.Error("expected feature context")
	}
	if !strings.Contains(prompt, "motivating_scenario") {
		t.Error("expected feature intake data")
	}
}

func TestBuildIntakeSystemPromptProduct(t *testing.T) {
	p := &db.Product{Name: "MyApp"}
	prompt := BuildIntakeSystemPrompt(p, nil)

	if !strings.Contains(prompt, "Problem Statement") {
		t.Error("expected product intake rules")
	}
	if !strings.Contains(prompt, "update_intake") {
		t.Error("expected tool instruction")
	}
	if strings.Contains(prompt, "MOTIVATING SCENARIO") {
		t.Error("should not contain feature rules for product intake")
	}
}

func TestBuildIntakeSystemPromptFeature(t *testing.T) {
	p := &db.Product{Name: "MyApp"}
	f := &db.Feature{Name: "Auth"}
	prompt := BuildIntakeSystemPrompt(p, f)

	if !strings.Contains(prompt, "MOTIVATING SCENARIO") {
		t.Error("expected feature intake rules")
	}
	if !strings.Contains(prompt, "update_intake") {
		t.Error("expected tool instruction")
	}
}

func TestBuildSystemPromptEndsWithClosingConstraint(t *testing.T) {
	prompt := BuildSystemPrompt(nil, nil)
	if !strings.Contains(prompt, "MANDATORY") {
		t.Error("expected closing constraint in system prompt")
	}
	// The closing constraint should appear after the persona.
	personaIdx := strings.Index(prompt, "Skycap")
	mandatoryIdx := strings.Index(prompt, "MANDATORY")
	if mandatoryIdx < personaIdx {
		t.Error("closing constraint should appear after persona")
	}
}

func TestBuildIntakeSystemPromptEndsWithClosingConstraint(t *testing.T) {
	p := &db.Product{Name: "TestApp"}
	prompt := BuildIntakeSystemPrompt(p, nil)
	if !strings.Contains(prompt, "MANDATORY") {
		t.Error("expected closing constraint in intake system prompt")
	}
}

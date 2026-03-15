package ai

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mwistrand/skycap/db"
)

func testProduct() *db.Product {
	return &db.Product{
		Name:       "TestApp",
		IntakeData: json.RawMessage(`{"problem_statement":"devs skip PM","target_user":"indie devs"}`),
	}
}

func testFeature() *db.Feature {
	return &db.Feature{
		Name:       "Auth",
		IntakeData: json.RawMessage(`{"motivating_scenario":"SSO login"}`),
	}
}

func TestBuildGenerationRequestPRD(t *testing.T) {
	req, err := BuildGenerationRequest("prd", testProduct(), nil, "")
	if err != nil {
		t.Fatalf("BuildGenerationRequest: %v", err)
	}
	if !strings.Contains(req.System, "Product Requirements Document") {
		t.Error("expected PRD instructions in system prompt")
	}
	if !strings.Contains(req.System, "devs skip PM") {
		t.Error("expected intake data in system prompt")
	}
	if req.MaxTokens != 8192 {
		t.Errorf("MaxTokens = %d, want 8192", req.MaxTokens)
	}
}

func TestBuildGenerationRequestDeepDive(t *testing.T) {
	req, err := BuildGenerationRequest("deep-dive", testProduct(), nil, "authentication")
	if err != nil {
		t.Fatalf("BuildGenerationRequest: %v", err)
	}
	if !strings.Contains(req.System, "authentication") {
		t.Error("expected topic in system prompt")
	}
}

func TestBuildGenerationRequestDeepDiveNoTopic(t *testing.T) {
	_, err := BuildGenerationRequest("deep-dive", testProduct(), nil, "")
	if err == nil {
		t.Fatal("expected error for deep-dive without topic")
	}
}

func TestBuildGenerationRequestSpec(t *testing.T) {
	req, err := BuildGenerationRequest("spec", testProduct(), testFeature(), "")
	if err != nil {
		t.Fatalf("BuildGenerationRequest: %v", err)
	}
	if !strings.Contains(req.System, "TestApp") {
		t.Error("expected product name in system prompt")
	}
	if !strings.Contains(req.System, "Auth") {
		t.Error("expected feature name in system prompt")
	}
	if !strings.Contains(req.System, "SSO login") {
		t.Error("expected feature intake data in system prompt")
	}
}

func TestBuildGenerationRequestUnknown(t *testing.T) {
	_, err := BuildGenerationRequest("invalid", testProduct(), nil, "")
	if err == nil {
		t.Fatal("expected error for unknown artifact type")
	}
}

func TestBuildGenerationRequestAllTypes(t *testing.T) {
	types := []struct {
		name    string
		feature bool
		topic   string
		keyword string // unique keyword from the prompt template
	}{
		{"prd", false, "", "Product Requirements Document"},
		{"competitive", false, "", "competitive landscape"},
		{"glossary", false, "", "glossary"},
		{"deep-dive", false, "auth", "deep-dive brief"},
		{"research-brief", true, "", "research brief"},
		{"spec", true, "", "feature specification"},
		{"stories", true, "", "user stories"},
	}

	for _, tt := range types {
		var f *db.Feature
		if tt.feature {
			f = testFeature()
		}
		req, err := BuildGenerationRequest(tt.name, testProduct(), f, tt.topic)
		if err != nil {
			t.Errorf("BuildGenerationRequest(%q): %v", tt.name, err)
			continue
		}
		if !strings.Contains(req.System, tt.keyword) {
			t.Errorf("BuildGenerationRequest(%q): expected %q in system prompt", tt.name, tt.keyword)
		}
		if len(req.Messages) == 0 {
			t.Errorf("BuildGenerationRequest(%q): no messages", tt.name)
		}
	}
}

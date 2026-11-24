package ai

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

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

func TestBuildScopedGenerationRequestPreservesDecisionAndEvidenceGaps(t *testing.T) {
	decision := &db.DecisionBrief{
		Status:         "build",
		DesiredOutcome: "reduce export effort",
		UserProblem:    "Users rely on a script",
		DecisionOwner:  "team lead",
		ChosenOption:   sql.NullString{String: "CSV export", Valid: true},
		Rationale:      sql.NullString{String: "Recurring workaround", Valid: true},
		ScopeIn:        sql.NullString{String: "One complete download journey", Valid: true},
		ScopeOut:       sql.NullString{String: "Scheduling", Valid: true},
	}
	request, err := BuildScopedGenerationRequest("spec", testProduct(), testFeature(), DeliveryContext{
		Decision: decision,
		Alternatives: []db.DecisionAlternative{{
			Name: "CSV export", UserBenefit: "faster", StrategicFit: "fits", Uncertainty: "adoption", Effort: "medium", Dependencies: "permissions", Maintenance: "formatting", Selected: true,
		}},
		Evidence:     []DecisionEvidence{{Finding: db.EvidenceFinding{ID: "finding-1", Kind: "observation", Text: "A user runs a script every Friday.", PassageID: sql.NullString{String: "passage-1", Valid: true}}, Relation: "supports", SourceReference: "interview.md"}},
		EvidenceGap:  "One linked finding still needs review.",
		Outcome:      &db.OutcomeMeasure{Status: "planned", Definition: "weekly export completion", UserSegment: "weekly exporters", Baseline: "one script", Target: "80 percent", ObservationPeriod: "four weeks", Source: "analytics", Owner: "team lead", Guardrail: "failed exports below 5 percent", ReviewAt: time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)},
		Observations: []db.OutcomeObservation{{Value: "62 percent", GuardrailValue: "3 percent", Source: sql.NullString{String: "analytics", Valid: true}, ObservedAt: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)}},
		NextAction:   &db.NextAction{Action: "Run three more export tasks", Owner: "team lead", ReviewAt: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Reason: sql.NullString{String: "Resolve the short window", Valid: true}},
	})
	if err != nil {
		t.Fatalf("BuildScopedGenerationRequest: %v", err)
	}
	for _, want := range []string{"CSV export", "One complete download journey", "Scheduling", "finding-1", "interview.md", "passage-1", "One linked finding still needs review", "weekly export completion", "62 percent", "Run three more export tasks", "learning prototype", "Explicit exclusions"} {
		if !strings.Contains(request.System, want) {
			t.Errorf("scoped prompt missing %q", want)
		}
	}
}

func TestBuildScopedGenerationRequestDraftNamesUnknowns(t *testing.T) {
	request, err := BuildScopedGenerationRequest("stories", testProduct(), testFeature(), DeliveryContext{Draft: true, EvidenceGap: "No baseline is recorded."})
	if err != nil {
		t.Fatalf("BuildScopedGenerationRequest: %v", err)
	}
	for _, want := range []string{"explicit draft", "Decision: no decision", "No baseline is recorded", "preserve named"} {
		if !strings.Contains(request.System, want) {
			t.Errorf("draft prompt missing %q", want)
		}
	}
}

func TestBuildDecisionBriefRequestUsesPersistedDecisionInputs(t *testing.T) {
	decision := &db.DecisionBrief{
		Status:          "build",
		DesiredOutcome:  "reduce export effort",
		UserProblem:     "Users rely on a script",
		DecisionOwner:   "team lead",
		ChosenOption:    sql.NullString{String: "CSV export", Valid: true},
		Rationale:       sql.NullString{String: "Recurring workaround", Valid: true},
		ScopeIn:         sql.NullString{String: "One download", Valid: true},
		ScopeOut:        sql.NullString{String: "Scheduling", Valid: true},
		ChangeCondition: sql.NullString{String: "If interviews disprove recurrence", Valid: true},
		ReviewAt:        sql.NullTime{Time: time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), Valid: true},
	}
	request := BuildDecisionBriefRequest(testProduct(), testFeature(), decision, []db.DecisionAlternative{{Name: "CSV export", Selected: true, UserBenefit: "faster", StrategicFit: "fits", Uncertainty: "adoption", Effort: "medium", Dependencies: "permissions", Maintenance: "formatting"}}, []DecisionEvidence{{Finding: db.EvidenceFinding{ID: "finding-1", Kind: "observation", Text: "A user runs a script every Friday.", PassageID: sql.NullString{String: "passage-1", Valid: true}}, Relation: "contradicts", SourceReference: "interview.md"}})
	for _, want := range []string{"CSV export", "finding-1", "contradicts", "interview.md", "passage-1", "A user runs a script every Friday.", "Scope out", "2026-12-15", "Do not present inference"} {
		if !strings.Contains(request.System, want) {
			t.Errorf("decision prompt missing %q", want)
		}
	}
}

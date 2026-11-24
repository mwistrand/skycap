package ai

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/mwistrand/skycap/db"
)

// PRDPrompt is the system prompt for generating a Product Requirements Document.
const PRDPrompt = `You are generating a Product Requirements Document for a developer who has completed
a product discovery session with Skycap.

Product context:
%s

Generate a PRD in Markdown with these sections:
1. Problem Statement
2. Target Users (primary and secondary)
3. Jobs to Be Done
4. Proposed Solution Overview
5. Feature Requirements (what the product must do, organized by priority: must/should/nice)
6. Out of Scope
7. Success Metrics
8. Open Questions

Write for a technical audience. Be precise. Do not add fluff. If a section cannot be
completed due to missing context, say so explicitly rather than filling it with generic text.
Output raw Markdown only — no preamble, no "Here is your PRD:" wrapper.`

// CompetitivePrompt is the system prompt for generating a competitive landscape analysis.
const CompetitivePrompt = `You are generating a competitive landscape analysis for a developer who has
completed product discovery with Skycap.

Product context:
%s

Generate a competitive analysis in Markdown with:
1. Market Overview — brief summary of the space
2. Key Competitors — for each: name, what they do, strengths, weaknesses, pricing model
3. Differentiation — what makes this product different
4. Gaps and Opportunities — what competitors miss that this product can address
5. Risks — where competitors have an advantage that will be hard to overcome

Be specific and honest. Do not fabricate competitor names — if you don't have enough
context to name real competitors, describe the category of tools instead.
Output raw Markdown only.`

// GlossaryPrompt is the system prompt for generating a domain terminology glossary.
const GlossaryPrompt = `You are generating a domain terminology glossary for a developer who has
completed product discovery with Skycap.

Product context:
%s

Generate a glossary in Markdown:
- Each term as a ## heading
- Definition in plain language (1-3 sentences)
- Include domain-specific terms, acronyms, and any jargon used during discovery
- Order alphabetically
- Include 10-25 terms that are most relevant to this product's domain

Output raw Markdown only.`

// DeepDivePrompt is the system prompt for generating a domain knowledge deep-dive.
const DeepDivePrompt = `You are generating a domain knowledge brief on the topic "%s" for a developer
building the following product.

Product context:
%s

Generate a deep-dive brief in Markdown covering:
1. Background — what this topic is and why it matters for this product
2. Key Concepts — the essential things a developer needs to understand
3. Common Patterns — how this is typically implemented or handled
4. Pitfalls — mistakes to avoid, edge cases, security considerations
5. Resources — where to learn more (general categories, not specific URLs)

Write for a developer audience. Be practical, not academic.
Output raw Markdown only.`

// ResearchBriefPrompt is the system prompt for generating a feature research brief.
const ResearchBriefPrompt = `You are generating a research brief for a feature within a product that has
completed discovery with Skycap.

Product context:
%s

Feature context:
%s

Generate a research brief in Markdown with:
1. Problem Framing — what user problem this feature addresses
2. User Context — when and where the user encounters this need
3. Prior Art — how similar features work in other products
4. Constraints — technical or business constraints to consider
5. Open Questions — what still needs to be figured out

Output raw Markdown only.`

// DecisionBriefPrompt is used with the persisted comparison and accepted evidence,
// so the generated brief can show why a scope was chosen without inventing support.
const DecisionBriefPrompt = `You are generating a concise decision brief for a feature.

Product context:
%s

Feature context:
%s

Persisted decision:
%s

Candidate solutions:
%s

Accepted evidence:
%s

Generate raw Markdown only with:
1. Decision and desired outcome
2. User problem
3. Alternatives considered, including tradeoffs
4. Chosen option and rationale
5. Smallest useful scope and explicit exclusions
6. Unresolved assumptions and what would change the decision
7. Evidence links and limitations

Do not present inference as an observed customer finding. If evidence is missing, say so.`

// SpecPrompt is the system prompt for generating a feature specification.
const SpecPrompt = `You are generating a feature specification for a feature that has completed
discovery with Skycap.

Product context:
%s

Feature context:
%s

Generate a feature spec in Markdown with:
1. Overview — one paragraph summary
2. User Stories — who does what and why
3. Functional Requirements — what the feature must do (numbered list)
4. Non-Functional Requirements — performance, security, accessibility
5. Data Model Changes — any new entities or fields needed
6. API/Interface Changes — endpoints, commands, or UI elements
7. Edge Cases — unusual states and how to handle them
8. Acceptance Criteria — how to verify the feature works

Output raw Markdown only.`

// StoriesPrompt is the system prompt for generating user stories.
const StoriesPrompt = `You are generating user stories for a feature that has completed discovery
with Skycap. These stories should be ready to import into a project management tool.

Product context:
%s

Feature context:
%s

Generate user stories in Markdown using this exact format for each story:

## Story: As a [user type], I want to [action] so that [benefit]

**Acceptance Criteria:**
- Given [context], when [action], then [result]
- ...

**Story Points:** [1-8]
**Priority:** [High|Medium|Low]
---

Rules:
- Each story should be independently deliverable
- Keep stories small (1-5 story points)
- Write acceptance criteria in Given/When/Then format
- Order by priority (High first)
- Include 5-15 stories depending on feature complexity
Output raw Markdown only.`

// These prompts keep delivery artifacts anchored to the persisted decision
// instead of asking the provider to recreate scope from intake prose alone.
const ScopedSpecPrompt = `You are generating a feature specification for a Skycap decision.

Product context:
%s

Feature context:
%s

Persisted delivery context:
%s

Generate raw Markdown only with:
1. Decision and desired outcome
2. One complete user journey for the smallest useful release
3. Release posture — distinguish a learning prototype from a customer release
4. Functional requirements inside scope
5. Explicit exclusions — do not turn scope-out items into requirements
6. Non-functional requirements, including accessibility and error recovery
7. Acceptance criteria for the complete journey
8. Evidence, unknowns, risks, and what remains unmeasured

Treat the persisted decision as authoritative. Keep accepted evidence traceable
to its source and passage. Do not present inference as an observed finding.
If this is a draft, label it clearly and preserve unknowns instead of inventing
answers or engineering commitments.`

const ScopedStoriesPrompt = `You are generating user stories for a Skycap decision.

Product context:
%s

Feature context:
%s

Persisted delivery context:
%s

Generate only the stories needed for one complete user journey inside the
smallest useful release. Do not create stories for explicit exclusions.
Distinguish a learning prototype from a customer release, preserve named
unknowns, and do not treat AI-generated story points as engineering commitments.

Use this exact Markdown format for each story:

## Story: As a [user type], I want to [action] so that [benefit]

**Acceptance Criteria:**
- Given [context], when [action], then [result]
- ...

**Story Points:** [1-8]
**Priority:** [High|Medium|Low]
---

Order stories by the actual scoped journey, then priority. Keep each story
independently deliverable. Preserve the scope boundaries and include only as
many stories as the journey requires. Output raw Markdown only.`

// BuildGenerationRequest creates a CompletionRequest for generating an artifact.
func BuildGenerationRequest(artifactType string, product *db.Product, feature *db.Feature, topic string) (CompletionRequest, error) {
	productContext := formatContext(product)
	featureContext := ""
	if feature != nil {
		featureContext = formatFeatureContext(feature)
	}

	var system string
	switch artifactType {
	case "prd":
		system = fmt.Sprintf(PRDPrompt, productContext)
	case "competitive":
		system = fmt.Sprintf(CompetitivePrompt, productContext)
	case "glossary":
		system = fmt.Sprintf(GlossaryPrompt, productContext)
	case "deep-dive":
		if topic == "" {
			return CompletionRequest{}, fmt.Errorf("deep-dive requires a topic")
		}
		system = fmt.Sprintf(DeepDivePrompt, topic, productContext)
	case "research-brief":
		system = fmt.Sprintf(ResearchBriefPrompt, productContext, featureContext)
	case "spec":
		system = fmt.Sprintf(SpecPrompt, productContext, featureContext)
	case "stories":
		system = fmt.Sprintf(StoriesPrompt, productContext, featureContext)
	default:
		return CompletionRequest{}, fmt.Errorf("unknown artifact type: %s", artifactType)
	}

	return CompletionRequest{
		MaxTokens: 8192,
		System:    system,
		Messages:  []Message{{Role: "user", Content: fmt.Sprintf("Generate the %s now.", artifactType)}},
	}, nil
}

// DeliveryContext is the reviewed, persisted input used to scope spec and
// story generation. Evidence is accepted evidence only; gaps remain explicit.
type DeliveryContext struct {
	Decision     *db.DecisionBrief
	Alternatives []db.DecisionAlternative
	Evidence     []DecisionEvidence
	EvidenceGap  string
	Outcome      *db.OutcomeMeasure
	Observations []db.OutcomeObservation
	NextAction   *db.NextAction
	Draft        bool
}

// BuildScopedGenerationRequest builds spec or story requests from the saved
// decision and its reviewed evidence. It accepts a missing decision so an
// explicit draft can name the gap instead of inventing scope.
func BuildScopedGenerationRequest(artifactType string, product *db.Product, feature *db.Feature, delivery DeliveryContext) (CompletionRequest, error) {
	var prompt string
	switch artifactType {
	case "spec":
		prompt = ScopedSpecPrompt
	case "stories":
		prompt = ScopedStoriesPrompt
	default:
		return CompletionRequest{}, fmt.Errorf("scoped generation does not support artifact type: %s", artifactType)
	}

	return CompletionRequest{
		MaxTokens: 8192,
		System:    fmt.Sprintf(prompt, formatContext(product), formatFeatureContext(feature), formatDeliveryContext(delivery)),
		Messages:  []Message{{Role: "user", Content: fmt.Sprintf("Generate the %s now.", artifactType)}},
	}, nil
}

// DecisionEvidence is a reviewed finding linked to a decision, including the
// provenance needed to make the generated brief traceable.
type DecisionEvidence struct {
	Finding         db.EvidenceFinding
	Relation        string
	SourceReference string
}

func formatDeliveryContext(delivery DeliveryContext) string {
	var sb strings.Builder
	if delivery.Draft {
		sb.WriteString("Status: explicit draft; unknowns are not resolved and this is not an engineering commitment.\n")
	} else {
		sb.WriteString("Status: scoped delivery artifact.\n")
	}

	if delivery.Decision == nil {
		sb.WriteString("Decision: no decision brief recorded yet.\n")
	} else {
		decision := delivery.Decision
		fmt.Fprintf(&sb, "Decision status: %s\nDesired outcome: %s\nUser problem: %s\nOwner: %s\nChosen option: %s\nRationale: %s\nScope in: %s\nScope out: %s\nWhat would change it: %s\nReview date: %s\n", decision.Status, decision.DesiredOutcome, decision.UserProblem, decision.DecisionOwner, nullString(decision.ChosenOption), nullString(decision.Rationale), nullString(decision.ScopeIn), nullString(decision.ScopeOut), nullString(decision.ChangeCondition), reviewDate(decision.ReviewAt))
	}

	if len(delivery.Alternatives) == 0 {
		sb.WriteString("Alternatives: none recorded.\n")
	} else {
		sb.WriteString("Alternatives:\n")
		for _, alternative := range delivery.Alternatives {
			fmt.Fprintf(&sb, "- %s%s; benefit: %s; fit: %s; uncertainty: %s; effort: %s; dependencies: %s; maintenance: %s\n", alternative.Name, selectedLabel(alternative.Selected), alternative.UserBenefit, alternative.StrategicFit, alternative.Uncertainty, alternative.Effort, alternative.Dependencies, alternative.Maintenance)
		}
	}

	if len(delivery.Evidence) == 0 {
		sb.WriteString("Accepted evidence: none linked to this delivery decision.\n")
	} else {
		sb.WriteString("Accepted evidence:\n")
		for _, item := range delivery.Evidence {
			passage := "(no passage)"
			if item.Finding.PassageID.Valid {
				passage = item.Finding.PassageID.String
			}
			source := item.SourceReference
			if source == "" {
				source = "(unknown source)"
			}
			fmt.Fprintf(&sb, "- finding %s [%s, %s] source %q passage %s: %s\n", item.Finding.ID, item.Relation, item.Finding.Kind, source, passage, item.Finding.Text)
		}
	}
	if delivery.EvidenceGap != "" {
		sb.WriteString("Evidence gap: " + delivery.EvidenceGap + "\n")
	}

	if delivery.Outcome == nil {
		sb.WriteString("Outcome measure: none recorded; the result cannot yet be evaluated.\n")
	} else {
		outcome := delivery.Outcome
		fmt.Fprintf(&sb, "Outcome measure [%s]: %s; segment: %s; baseline: %s; target: %s; observation period: %s; source: %s; owner: %s; guardrail: %s; review date: %s\n", outcome.Status, outcome.Definition, outcome.UserSegment, outcome.Baseline, outcome.Target, outcome.ObservationPeriod, outcome.Source, outcome.Owner, outcome.Guardrail, outcome.ReviewAt.UTC().Format("2006-01-02"))
		if len(delivery.Observations) == 0 {
			sb.WriteString("Outcome observations: none recorded yet.\n")
		} else {
			sb.WriteString("Outcome observations:\n")
			for _, observation := range delivery.Observations {
				fmt.Fprintf(&sb, "- %s; guardrail: %s; observed: %s; source: %s\n", observation.Value, observation.GuardrailValue, observation.ObservedAt.UTC().Format("2006-01-02"), nullString(observation.Source))
			}
		}
		if outcome.ReviewSummary.Valid {
			sb.WriteString("Outcome review: " + outcome.ReviewSummary.String + "\n")
		}
	}
	if delivery.NextAction == nil {
		sb.WriteString("Next action: none saved.\n")
	} else {
		fmt.Fprintf(&sb, "Next action: %s; owner: %s; review date: %s; reason: %s\n", delivery.NextAction.Action, delivery.NextAction.Owner, delivery.NextAction.ReviewAt.UTC().Format("2006-01-02"), nullString(delivery.NextAction.Reason))
	}

	return sb.String()
}

// BuildDecisionBriefRequest builds a decision document from persisted, reviewed inputs.
func BuildDecisionBriefRequest(product *db.Product, feature *db.Feature, decision *db.DecisionBrief, alternatives []db.DecisionAlternative, evidence []DecisionEvidence) CompletionRequest {
	var decisionText strings.Builder
	if decision == nil {
		decisionText.WriteString("No decision has been recorded.")
	} else {
		fmt.Fprintf(&decisionText, "Status: %s\nDesired outcome: %s\nUser problem: %s\nOwner: %s\nChosen option: %s\nRationale: %s\nScope in: %s\nScope out: %s\nWhat would change it: %s\nReview date: %s", decision.Status, decision.DesiredOutcome, decision.UserProblem, decision.DecisionOwner, nullString(decision.ChosenOption), nullString(decision.Rationale), nullString(decision.ScopeIn), nullString(decision.ScopeOut), nullString(decision.ChangeCondition), reviewDate(decision.ReviewAt))
	}

	var alternativesText strings.Builder
	for _, alternative := range alternatives {
		fmt.Fprintf(&alternativesText, "- %s%s\n  User benefit: %s\n  Strategic fit: %s\n  Uncertainty: %s\n  Effort: %s\n  Dependencies: %s\n  Maintenance: %s\n", alternative.Name, selectedLabel(alternative.Selected), alternative.UserBenefit, alternative.StrategicFit, alternative.Uncertainty, alternative.Effort, alternative.Dependencies, alternative.Maintenance)
	}
	if alternativesText.Len() == 0 {
		alternativesText.WriteString("(none recorded)")
	}

	var findingsText strings.Builder
	for _, item := range evidence {
		passage := "(no passage)"
		if item.Finding.PassageID.Valid {
			passage = item.Finding.PassageID.String
		}
		source := item.SourceReference
		if source == "" {
			source = "(unknown source)"
		}
		fmt.Fprintf(&findingsText, "- finding %s [%s, %s] source %q passage %s: %s\n", item.Finding.ID, item.Relation, item.Finding.Kind, source, passage, item.Finding.Text)
	}
	if findingsText.Len() == 0 {
		findingsText.WriteString("(no accepted evidence linked yet)")
	}

	return CompletionRequest{
		MaxTokens: 8192,
		System:    fmt.Sprintf(DecisionBriefPrompt, formatContext(product), formatFeatureContext(feature), decisionText.String(), alternativesText.String(), findingsText.String()),
		Messages:  []Message{{Role: "user", Content: "Generate the decision brief now."}},
	}
}

func nullString(value sql.NullString) string {
	if value.Valid {
		return value.String
	}
	return "(not recorded)"
}

func selectedLabel(selected bool) string {
	if selected {
		return " [chosen]"
	}
	return ""
}

func reviewDate(value sql.NullTime) string {
	if value.Valid {
		return value.Time.UTC().Format("2006-01-02")
	}
	return "(not scheduled)"
}

func formatContext(p *db.Product) string {
	if p == nil {
		return "(no product context)"
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Product: %s\n", p.Name))
	if p.Description.Valid {
		sb.WriteString(fmt.Sprintf("Description: %s\n", p.Description.String))
	}
	if len(p.IntakeData) > 0 {
		sb.WriteString("Intake data:\n")
		sb.WriteString(string(p.IntakeData))
	}
	return sb.String()
}

func formatFeatureContext(f *db.Feature) string {
	if f == nil {
		return "(no feature context)"
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Feature: %s\n", f.Name))
	if f.Description.Valid {
		sb.WriteString(fmt.Sprintf("Description: %s\n", f.Description.String))
	}
	if len(f.IntakeData) > 0 {
		sb.WriteString("Intake data:\n")
		sb.WriteString(string(f.IntakeData))
	}
	return sb.String()
}

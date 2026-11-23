package ai

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mwistrand/skycap/db"
)

// EvidenceFindingInput is the small, provider-facing shape used when
// extracting claims from a selected source. Extracted findings start
// unaccepted so a developer can inspect them before they affect context.
type EvidenceFindingInput struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

type evidenceExtraction struct {
	Findings []EvidenceFindingInput `json:"findings"`
}

// EvidenceExtractionPrompt asks the provider to keep observed material
// separate from its own inference. The source itself is included verbatim so
// extraction never depends on unselected context.
const EvidenceExtractionPrompt = `Extract product evidence from the selected source below.

Return JSON only, with this exact shape:
{"findings":[{"kind":"quotation|observation|inference","text":"..."}]}

Rules:
- quotation must be a short exact passage from the source.
- observation is a behavior or fact directly supported by the source.
- inference is a conclusion drawn from the source and must be labeled as such.
- Do not invent users, demand, outcomes, or facts not present in the source.
- Return an empty findings array if the source contains no useful evidence.

Source reference: %s

Selected source:
---
%s
---`

// BuildEvidenceExtractionRequest constructs the provider request for exactly
// the selected source content.
func BuildEvidenceExtractionRequest(product *db.Product, feature *db.Feature, reference, content string) CompletionRequest {
	context := ""
	if product != nil {
		context = fmt.Sprintf("Product: %s", product.Name)
	}
	if feature != nil {
		context += fmt.Sprintf("\nFeature: %s", feature.Name)
	}
	if context != "" {
		context += "\n\n"
	}

	return CompletionRequest{
		MaxTokens: 4096,
		System:    context + fmt.Sprintf(EvidenceExtractionPrompt, reference, content),
		Messages:  []Message{{Role: "user", Content: "Extract the evidence from this selected source now."}},
	}
}

// ParseEvidenceFindings validates the provider response before anything is
// persisted. A fenced JSON response is accepted because some providers add
// Markdown despite the request for raw JSON.
func ParseEvidenceFindings(response string) ([]EvidenceFindingInput, error) {
	text := strings.TrimSpace(response)
	if strings.HasPrefix(text, "```") {
		text = strings.TrimPrefix(text, "```")
		if newline := strings.IndexByte(text, '\n'); newline >= 0 {
			text = text[newline+1:]
		}
		text = strings.TrimSuffix(strings.TrimSpace(text), "```")
	}

	var extracted *evidenceExtraction
	if err := json.Unmarshal([]byte(text), &extracted); err != nil {
		return nil, fmt.Errorf("parse evidence extraction: %w", err)
	}
	if extracted == nil {
		return nil, fmt.Errorf("parse evidence extraction: response must be an object")
	}
	if len(extracted.Findings) > 100 {
		return nil, fmt.Errorf("parse evidence extraction: too many findings (%d)", len(extracted.Findings))
	}
	for i := range extracted.Findings {
		finding := &extracted.Findings[i]
		if finding.Kind != "quotation" && finding.Kind != "observation" && finding.Kind != "inference" {
			return nil, fmt.Errorf("parse evidence extraction: finding %d has invalid kind %q", i+1, finding.Kind)
		}
		if strings.TrimSpace(finding.Text) == "" {
			return nil, fmt.Errorf("parse evidence extraction: finding %d has empty text", i+1)
		}
	}
	if extracted.Findings == nil {
		return []EvidenceFindingInput{}, nil
	}
	return extracted.Findings, nil
}

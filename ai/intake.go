package ai

import "encoding/json"

// IntakeData holds the structured fields extracted during an intake conversation.
type IntakeData struct {
	ProblemStatement   string `json:"problem_statement,omitempty"`
	TargetUser         string `json:"target_user,omitempty"`
	CoreJobs           string `json:"core_jobs,omitempty"`
	OutOfScope         string `json:"out_of_scope,omitempty"`
	SuccessMetrics     string `json:"success_metrics,omitempty"`
	MotivatingScenario string `json:"motivating_scenario,omitempty"`
	AcceptanceCriteria string `json:"acceptance_criteria,omitempty"`
}

// IsProductComplete returns true if all product-level fields are resolved.
func (d *IntakeData) IsProductComplete() bool {
	return d.ProblemStatement != "" &&
		d.TargetUser != "" &&
		d.CoreJobs != "" &&
		d.OutOfScope != "" &&
		d.SuccessMetrics != ""
}

// IsFeatureComplete returns true if all feature-level fields are resolved.
// This assumes product-level fields are already complete.
func (d *IntakeData) IsFeatureComplete() bool {
	return d.MotivatingScenario != "" && d.AcceptanceCriteria != ""
}

// MissingFields returns the names of fields that are still empty.
func (d *IntakeData) MissingFields(isFeature bool) []string {
	var missing []string
	if d.ProblemStatement == "" {
		missing = append(missing, "problem statement")
	}
	if d.TargetUser == "" {
		missing = append(missing, "target user")
	}
	if d.CoreJobs == "" {
		missing = append(missing, "core jobs to be done")
	}
	if d.OutOfScope == "" {
		missing = append(missing, "out of scope")
	}
	if d.SuccessMetrics == "" {
		missing = append(missing, "success metrics")
	}
	if isFeature {
		if d.MotivatingScenario == "" {
			missing = append(missing, "motivating scenario")
		}
		if d.AcceptanceCriteria == "" {
			missing = append(missing, "acceptance criteria")
		}
	}
	return missing
}

// MergeIntakeData merges fields from toolInput into existing data, using
// JSON key presence (not string emptiness) as the "update this field"
// signal. Decoding through pointer fields distinguishes three cases:
//
//   - key absent: no change to the existing value.
//   - key present, non-empty string: revise.
//   - key present, empty string: clear the previously resolved answer.
func MergeIntakeData(existing *IntakeData, toolInput json.RawMessage) (*IntakeData, error) {
	if existing == nil {
		existing = &IntakeData{}
	}

	var incoming struct {
		ProblemStatement   *string `json:"problem_statement"`
		TargetUser         *string `json:"target_user"`
		CoreJobs           *string `json:"core_jobs"`
		OutOfScope         *string `json:"out_of_scope"`
		SuccessMetrics     *string `json:"success_metrics"`
		MotivatingScenario *string `json:"motivating_scenario"`
		AcceptanceCriteria *string `json:"acceptance_criteria"`
	}
	if err := json.Unmarshal(toolInput, &incoming); err != nil {
		return existing, err
	}

	if incoming.ProblemStatement != nil {
		existing.ProblemStatement = *incoming.ProblemStatement
	}
	if incoming.TargetUser != nil {
		existing.TargetUser = *incoming.TargetUser
	}
	if incoming.CoreJobs != nil {
		existing.CoreJobs = *incoming.CoreJobs
	}
	if incoming.OutOfScope != nil {
		existing.OutOfScope = *incoming.OutOfScope
	}
	if incoming.SuccessMetrics != nil {
		existing.SuccessMetrics = *incoming.SuccessMetrics
	}
	if incoming.MotivatingScenario != nil {
		existing.MotivatingScenario = *incoming.MotivatingScenario
	}
	if incoming.AcceptanceCriteria != nil {
		existing.AcceptanceCriteria = *incoming.AcceptanceCriteria
	}

	return existing, nil
}

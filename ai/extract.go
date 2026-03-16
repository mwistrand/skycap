package ai

// ProductIntakeTools returns the tool definitions for product-level intake.
func ProductIntakeTools() []ToolDefinition {
	return []ToolDefinition{intakeToolDef(false)}
}

// FeatureIntakeTools returns the tool definitions for feature-level intake.
func FeatureIntakeTools() []ToolDefinition {
	return []ToolDefinition{intakeToolDef(true)}
}

func intakeToolDef(includeFeatureFields bool) ToolDefinition {
	props := map[string]any{
		"problem_statement": map[string]any{
			"type":        "string",
			"description": "What problem does this solve and why existing solutions are insufficient",
		},
		"target_user": map[string]any{
			"type":        "string",
			"description": "Specific description of the primary user and their context",
		},
		"core_jobs": map[string]any{
			"type":        "string",
			"description": "Jobs to be done — what the user needs to accomplish",
		},
		"out_of_scope": map[string]any{
			"type":        "string",
			"description": "What this product explicitly will not do",
		},
		"success_metrics": map[string]any{
			"type":        "string",
			"description": "How to measure success at 3 months; kill criteria",
		},
	}

	if includeFeatureFields {
		props["motivating_scenario"] = map[string]any{
			"type":        "string",
			"description": "The specific user scenario that motivates this feature",
		}
		props["acceptance_criteria"] = map[string]any{
			"type":        "string",
			"description": "How to know when this feature is done",
		}
	}

	return ToolDefinition{
		Name: "update_intake",
		Description: "Update resolved intake fields based on the conversation so far. " +
			"Only call this when a field's answer is specific enough to make product decisions from — " +
			"not just because the user mentioned the topic. " +
			"You may call it to revise a previously resolved field if the conversation has refined " +
			"or contradicted the earlier answer.",
		InputSchema: map[string]any{
			"type":       "object",
			"properties": props,
			"required":   []string{},
		},
	}
}

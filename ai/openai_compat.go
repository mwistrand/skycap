package ai

// toOpenAICompatRequest converts a CompletionRequest to the OpenAI-compatible
// request format used by OpenAI, Gemini, and Ollama.
func toOpenAICompatRequest(req CompletionRequest, defaultModel string) openAIRequest {
	model := req.Model
	if model == "" {
		model = defaultModel
	}

	var msgs []openAIMessage
	if req.System != "" {
		msgs = append(msgs, openAIMessage{Role: "system", Content: req.System})
	}
	for _, m := range req.Messages {
		msgs = append(msgs, openAIMessage{Role: m.Role, Content: m.Content})
	}

	var tools []openAITool
	for _, t := range req.Tools {
		tools = append(tools, openAITool{
			Type: "function",
			Function: openAIFunction{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  t.InputSchema,
			},
		})
	}

	return openAIRequest{
		Model:     model,
		Messages:  msgs,
		Tools:     tools,
		Stream:    req.Stream,
		MaxTokens: req.MaxTokens,
	}
}

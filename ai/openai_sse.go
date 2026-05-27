package ai

import (
	"encoding/json"
	"sort"
	"strings"
)

// OpenAISSEParser parses OpenAI streaming SSE events line by line.
// It accumulates tool call arguments across multiple deltas and emits
// a single StreamChunk when the tool call completes.
type OpenAISSEParser struct {
	// Tool call accumulation state.
	toolCalls map[int]*openAIToolCallAccum
}

type openAIToolCallAccum struct {
	name  string
	args  strings.Builder
}

// NewOpenAISSEParser creates a new parser for OpenAI SSE streams.
func NewOpenAISSEParser() *OpenAISSEParser {
	return &OpenAISSEParser{
		toolCalls: make(map[int]*openAIToolCallAccum),
	}
}

// openAIStreamChunk represents a single chunk from the OpenAI streaming API.
type openAIStreamChunk struct {
	Choices []struct {
		Delta struct {
			Content   string              `json:"content"`
			ToolCalls []openAIToolCallDelta `json:"tool_calls"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

type openAIToolCallDelta struct {
	Index    int `json:"index"`
	ID       string `json:"id,omitempty"`
	Function struct {
		Name      string `json:"name,omitempty"`
		Arguments string `json:"arguments,omitempty"`
	} `json:"function"`
}

// Parse processes a single SSE line and returns any resulting StreamChunks.
// The bool return indicates whether the stream has ended.
func (p *OpenAISSEParser) Parse(line string) ([]StreamChunk, bool) {
	if !strings.HasPrefix(line, "data: ") {
		return nil, false
	}

	data := strings.TrimPrefix(line, "data: ")

	// OpenAI signals end-of-stream with [DONE].
	if data == "[DONE]" {
		// Flush any pending tool calls.
		chunks := p.flushToolCalls()
		chunks = append(chunks, StreamChunk{Type: "message_stop"})
		return chunks, true
	}

	var chunk openAIStreamChunk
	if err := json.Unmarshal([]byte(data), &chunk); err != nil {
		return nil, false
	}

	var chunks []StreamChunk

	// Handle usage reporting.
	if chunk.Usage != nil && chunk.Usage.CompletionTokens > 0 {
		chunks = append(chunks, StreamChunk{
			Type:         "usage",
			OutputTokens: chunk.Usage.CompletionTokens,
		})
	}

	if len(chunk.Choices) == 0 {
		return chunks, false
	}

	choice := chunk.Choices[0]
	delta := choice.Delta

	// Text content.
	if delta.Content != "" {
		chunks = append(chunks, StreamChunk{
			Type:  "content_block_delta",
			Delta: delta.Content,
		})
	}

	// Tool call deltas.
	for _, tc := range delta.ToolCalls {
		accum, ok := p.toolCalls[tc.Index]
		if !ok {
			accum = &openAIToolCallAccum{}
			p.toolCalls[tc.Index] = accum
		}
		if tc.Function.Name != "" {
			accum.name = tc.Function.Name
		}
		if tc.Function.Arguments != "" {
			accum.args.WriteString(tc.Function.Arguments)
		}
	}

	// Check if the choice is finished.
	if choice.FinishReason != nil {
		switch *choice.FinishReason {
		case "tool_calls":
			chunks = append(chunks, p.flushToolCalls()...)
		case "stop":
			// Normal completion — will be followed by [DONE].
		}
	}

	return chunks, false
}

// flushToolCalls emits StreamChunks for all accumulated tool calls and
// resets state. Tool calls are emitted in ascending index order so the
// abstraction's ordered-tools promise holds — Go map iteration is
// randomized, which would otherwise reorder a multi-tool response on
// every run and surprise any caller that expects positional semantics.
func (p *OpenAISSEParser) flushToolCalls() []StreamChunk {
	if len(p.toolCalls) == 0 {
		return nil
	}

	indices := make([]int, 0, len(p.toolCalls))
	for i := range p.toolCalls {
		indices = append(indices, i)
	}
	sort.Ints(indices)

	chunks := make([]StreamChunk, 0, len(indices))
	for _, i := range indices {
		tc := p.toolCalls[i]
		chunks = append(chunks, StreamChunk{
			Type:      "tool_use",
			ToolName:  tc.name,
			ToolInput: tc.args.String(),
		})
	}
	p.toolCalls = make(map[int]*openAIToolCallAccum)
	return chunks
}

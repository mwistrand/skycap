package ai

import (
	"testing"
)

func TestOpenAISSEParserTextDelta(t *testing.T) {
	parser := NewOpenAISSEParser()

	chunks, done := parser.Parse(`data: {"choices":[{"delta":{"content":"Hello"},"finish_reason":null}]}`)
	if done {
		t.Fatal("unexpected done")
	}
	if len(chunks) != 1 {
		t.Fatalf("chunks = %d, want 1", len(chunks))
	}
	if chunks[0].Type != "content_block_delta" || chunks[0].Delta != "Hello" {
		t.Errorf("chunk = %+v, want content_block_delta with Delta=Hello", chunks[0])
	}
}

func TestOpenAISSEParserDone(t *testing.T) {
	parser := NewOpenAISSEParser()

	chunks, done := parser.Parse("data: [DONE]")
	if !done {
		t.Fatal("expected done")
	}
	// Should have message_stop.
	found := false
	for _, c := range chunks {
		if c.Type == "message_stop" {
			found = true
		}
	}
	if !found {
		t.Error("expected message_stop chunk")
	}
}

func TestOpenAISSEParserToolCall(t *testing.T) {
	parser := NewOpenAISSEParser()

	// First chunk: tool call start with name and partial args.
	parser.Parse(`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"update_intake","arguments":"{\"name\":"}}]},"finish_reason":null}]}`)

	// Second chunk: more arguments.
	parser.Parse(`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"test\"}"}}]},"finish_reason":null}]}`)

	// Finish with tool_calls reason.
	stop := "tool_calls"
	chunks, _ := parser.Parse(`data: {"choices":[{"delta":{},"finish_reason":"` + stop + `"}]}`)

	if len(chunks) != 1 {
		t.Fatalf("chunks = %d, want 1", len(chunks))
	}
	if chunks[0].Type != "tool_use" {
		t.Errorf("type = %q, want tool_use", chunks[0].Type)
	}
	if chunks[0].ToolName != "update_intake" {
		t.Errorf("tool name = %q, want update_intake", chunks[0].ToolName)
	}
	if chunks[0].ToolInput != `{"name":"test"}` {
		t.Errorf("tool input = %q, want %q", chunks[0].ToolInput, `{"name":"test"}`)
	}
}

func TestOpenAISSEParserUsage(t *testing.T) {
	parser := NewOpenAISSEParser()

	chunks, _ := parser.Parse(`data: {"choices":[],"usage":{"completion_tokens":42}}`)
	if len(chunks) != 1 {
		t.Fatalf("chunks = %d, want 1", len(chunks))
	}
	if chunks[0].Type != "usage" || chunks[0].OutputTokens != 42 {
		t.Errorf("chunk = %+v, want usage with 42 tokens", chunks[0])
	}
}

func TestOpenAISSEParserToolCallFlushedOnDone(t *testing.T) {
	parser := NewOpenAISSEParser()

	// Accumulate a tool call without a finish_reason.
	parser.Parse(`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"my_tool","arguments":"{\"a\":1}"}}]},"finish_reason":null}]}`)

	// Stream ends with [DONE] before an explicit finish_reason.
	chunks, done := parser.Parse("data: [DONE]")
	if !done {
		t.Fatal("expected done")
	}

	var toolChunks []StreamChunk
	for _, c := range chunks {
		if c.Type == "tool_use" {
			toolChunks = append(toolChunks, c)
		}
	}
	if len(toolChunks) != 1 {
		t.Fatalf("tool chunks = %d, want 1", len(toolChunks))
	}
	if toolChunks[0].ToolName != "my_tool" {
		t.Errorf("tool name = %q, want my_tool", toolChunks[0].ToolName)
	}
}

func TestOpenAISSEParserMalformedJSON(t *testing.T) {
	parser := NewOpenAISSEParser()

	chunks, done := parser.Parse("data: {invalid json")
	if done {
		t.Fatal("unexpected done")
	}
	if len(chunks) != 0 {
		t.Fatalf("chunks = %d, want 0", len(chunks))
	}
}

func TestOpenAISSEParserIgnoresNonDataLines(t *testing.T) {
	parser := NewOpenAISSEParser()

	chunks, done := parser.Parse("event: message")
	if done {
		t.Fatal("unexpected done")
	}
	if len(chunks) != 0 {
		t.Fatalf("chunks = %d, want 0", len(chunks))
	}

	chunks, done = parser.Parse("")
	if done {
		t.Fatal("unexpected done")
	}
	if len(chunks) != 0 {
		t.Fatalf("chunks = %d, want 0", len(chunks))
	}
}

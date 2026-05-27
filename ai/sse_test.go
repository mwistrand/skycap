package ai

import (
	"bufio"
	"os"
	"testing"
)

func parseFixture(t *testing.T, filename string) []StreamChunk {
	t.Helper()

	f, err := os.Open("testdata/" + filename)
	if err != nil {
		t.Fatalf("open fixture %s: %v", filename, err)
	}
	defer f.Close()

	parser := NewSSEParser()
	var chunks []StreamChunk

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		newChunks, _ := parser.Parse(line)
		chunks = append(chunks, newChunks...)
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan fixture: %v", err)
	}
	return chunks
}

func TestSSETextOnly(t *testing.T) {
	chunks := parseFixture(t, "text_only.sse")

	// Should have text chunks + usage + message_stop.
	var textChunks, usageChunks, stopChunks int
	var fullText string

	for _, c := range chunks {
		switch c.Type {
		case "content_block_delta":
			textChunks++
			fullText += c.Delta
		case "usage":
			usageChunks++
			if c.OutputTokens != 15 {
				t.Errorf("OutputTokens = %d, want 15", c.OutputTokens)
			}
		case "message_stop":
			stopChunks++
		}
	}

	if textChunks != 3 {
		t.Errorf("text chunks = %d, want 3", textChunks)
	}
	if fullText != "Hello world!" {
		t.Errorf("full text = %q, want %q", fullText, "Hello world!")
	}
	if usageChunks != 1 {
		t.Errorf("usage chunks = %d, want 1", usageChunks)
	}
	if stopChunks != 1 {
		t.Errorf("stop chunks = %d, want 1", stopChunks)
	}
}

func TestSSEToolUse(t *testing.T) {
	chunks := parseFixture(t, "tool_use.sse")

	var textContent string
	var toolChunks []StreamChunk

	for _, c := range chunks {
		switch c.Type {
		case "content_block_delta":
			textContent += c.Delta
		case "tool_use":
			toolChunks = append(toolChunks, c)
		}
	}

	if textContent != "Let me note that down." {
		t.Errorf("text = %q, want %q", textContent, "Let me note that down.")
	}

	if len(toolChunks) != 1 {
		t.Fatalf("tool_use chunks = %d, want 1", len(toolChunks))
	}

	tc := toolChunks[0]
	if tc.ToolName != "update_intake" {
		t.Errorf("ToolName = %q, want %q", tc.ToolName, "update_intake")
	}

	expectedInput := `{"problem_statement": "Devs skip product thinking"}`
	if tc.ToolInput != expectedInput {
		t.Errorf("ToolInput = %q, want %q", tc.ToolInput, expectedInput)
	}
}

func TestSSEError(t *testing.T) {
	chunks := parseFixture(t, "error.sse")

	var hasText, hasError bool
	for _, c := range chunks {
		switch c.Type {
		case "content_block_delta":
			hasText = true
		case "error":
			hasError = true
			if c.Error == "" {
				t.Error("expected non-empty error message")
			}
		}
	}

	if !hasText {
		t.Error("expected text chunks before error")
	}
	if !hasError {
		t.Error("expected error chunk")
	}
}

func TestFormatErrorEvent(t *testing.T) {
	tests := []struct {
		name   string
		errObj map[string]any
		want   string
	}{
		{"both present", map[string]any{"type": "overloaded_error", "message": "server busy"}, "overloaded_error: server busy"},
		{"type only", map[string]any{"type": "overloaded_error"}, "overloaded_error"},
		{"message only", map[string]any{"message": "server busy"}, "server busy"},
		{"both absent", map[string]any{}, "unknown error"},
		{"nil error object", nil, "unknown error"},
	}
	for _, tt := range tests {
		if got := formatErrorEvent(tt.errObj); got != tt.want {
			t.Errorf("%s: formatErrorEvent = %q, want %q", tt.name, got, tt.want)
		}
	}
}

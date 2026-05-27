package ai

import (
	"encoding/json"
	"log/slog"
	"strings"
	"unicode/utf8"
)

// truncate returns s clipped to at most n bytes with an ellipsis when
// shortened. Used to bound the size of log payloads on malformed input.
// The cut is backed up to a rune boundary so we never emit a split
// multi-byte sequence into the log.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

// SSEParser parses Anthropic streaming SSE events line by line.
// It accumulates tool_use input across multiple deltas and emits
// a single StreamChunk when the tool block completes.
type SSEParser struct {
	eventType string

	// Tool use accumulation state.
	toolName  string
	toolID    string
	toolInput strings.Builder
	inTool    bool
}

// NewSSEParser creates a new parser.
func NewSSEParser() *SSEParser {
	return &SSEParser{}
}

// Parse processes a single SSE line and returns any resulting chunks.
// The bool return indicates whether the stream has ended (message_stop or error).
func (p *SSEParser) Parse(line string) ([]StreamChunk, bool) {
	// Empty lines are SSE event boundaries.
	if line == "" {
		p.eventType = ""
		return nil, false
	}

	// Track event type.
	if strings.HasPrefix(line, "event: ") {
		p.eventType = strings.TrimPrefix(line, "event: ")
		return nil, false
	}

	// Only process data lines.
	if !strings.HasPrefix(line, "data: ") {
		return nil, false
	}

	data := strings.TrimPrefix(line, "data: ")

	var event map[string]any
	if err := json.Unmarshal([]byte(data), &event); err != nil {
		// Don't terminate the stream — a single malformed event
		// (provider hiccup, mid-flight truncation) shouldn't kill an
		// otherwise healthy turn. Log so it's diagnosable post-hoc.
		// The line itself can be sensitive (tool inputs, prompts), so
		// log the truncated head and the error rather than the full
		// payload.
		slog.Debug("SSE event JSON parse failed",
			"err", err,
			"head", truncate(data, 120),
			"len", len(data),
		)
		return nil, false
	}

	typ, _ := event["type"].(string)

	var chunks []StreamChunk

	switch typ {
	case "content_block_start":
		block, _ := event["content_block"].(map[string]any)
		if block != nil && block["type"] == "tool_use" {
			p.inTool = true
			p.toolName, _ = block["name"].(string)
			p.toolID, _ = block["id"].(string)
			p.toolInput.Reset()
		}

	case "content_block_delta":
		delta, _ := event["delta"].(map[string]any)
		if delta == nil {
			break
		}
		deltaType, _ := delta["type"].(string)

		switch deltaType {
		case "text_delta":
			text, _ := delta["text"].(string)
			if text != "" {
				chunks = append(chunks, StreamChunk{Type: "content_block_delta", Delta: text})
			}
		case "input_json_delta":
			partial, _ := delta["partial_json"].(string)
			if partial != "" {
				p.toolInput.WriteString(partial)
			}
		}

	case "content_block_stop":
		if p.inTool {
			chunks = append(chunks, StreamChunk{
				Type:      "tool_use",
				ToolName:  p.toolName,
				ToolInput: p.toolInput.String(),
			})
			p.inTool = false
			p.toolName = ""
			p.toolID = ""
			p.toolInput.Reset()
		}

	case "message_delta":
		usage, _ := event["usage"].(map[string]any)
		if usage != nil {
			if tokens, ok := usage["output_tokens"].(float64); ok {
				chunks = append(chunks, StreamChunk{Type: "usage", OutputTokens: int(tokens)})
			}
		}

	case "message_stop":
		chunks = append(chunks, StreamChunk{Type: "message_stop"})
		return chunks, true

	case "error":
		errObj, _ := event["error"].(map[string]any)
		errType, _ := errObj["type"].(string)
		chunks = append(chunks, StreamChunk{Type: "error", Error: formatErrorEvent(errObj), ErrorType: errType})
		return chunks, true

		// Ignored event types: message_start, ping, etc.
	}

	return chunks, false
}

// formatErrorEvent renders an Anthropic error object into a
// human-readable string. Either the type or the message may be missing
// in a malformed or truncated event; keep whichever is present and drop
// the absent one rather than emitting "<nil>".
func formatErrorEvent(errObj map[string]any) string {
	if errObj == nil {
		return "unknown error"
	}
	typ, _ := errObj["type"].(string)
	msg, _ := errObj["message"].(string)
	switch {
	case typ != "" && msg != "":
		return typ + ": " + msg
	case typ != "":
		return typ
	case msg != "":
		return msg
	default:
		return "unknown error"
	}
}

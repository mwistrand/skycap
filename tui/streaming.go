package tui

import (
	"errors"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mwistrand/skycap/ai"
)

// StreamTokenMsg is emitted by waitForStreamChunk as chunks arrive.
type StreamTokenMsg struct {
	Token string
	Done  bool
	Err   error
}

// ToolUseMsg is emitted when the AI calls a tool during streaming.
type ToolUseMsg struct {
	ToolName   string
	ToolInput  string
	ToolResult chan<- error
}

// errStreamEndedEarly is returned when the chunk channel closes before
// any message_stop or error chunk. handleStreamToken's error branch
// refuses to commit the accumulated buffer as a completed turn.
var errStreamEndedEarly = errors.New("stream ended before completion")

// waitForStreamChunk returns a tea.Cmd that reads one chunk from the stream.
func waitForStreamChunk(ch <-chan ai.StreamChunk) tea.Cmd {
	return func() tea.Msg {
		chunk, ok := <-ch
		if !ok {
			return StreamTokenMsg{Err: errStreamEndedEarly}
		}
		switch chunk.Type {
		case "content_block_delta":
			return StreamTokenMsg{Token: chunk.Delta}
		case "tool_use":
			return ToolUseMsg{ToolName: chunk.ToolName, ToolInput: chunk.ToolInput, ToolResult: chunk.ToolResult}
		case "usage":
			// Track token usage silently.
			return StreamTokenMsg{}
		case "message_stop":
			return StreamTokenMsg{Done: true}
		case "error":
			return StreamTokenMsg{Err: errors.New(chunk.Error)}
		}
		return StreamTokenMsg{}
	}
}

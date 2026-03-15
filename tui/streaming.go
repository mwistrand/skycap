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
	ToolName  string
	ToolInput string
}

// waitForStreamChunk returns a tea.Cmd that reads one chunk from the stream.
func waitForStreamChunk(ch <-chan ai.StreamChunk) tea.Cmd {
	return func() tea.Msg {
		chunk, ok := <-ch
		if !ok {
			return StreamTokenMsg{Done: true}
		}
		switch chunk.Type {
		case "content_block_delta":
			return StreamTokenMsg{Token: chunk.Delta}
		case "tool_use":
			return ToolUseMsg{ToolName: chunk.ToolName, ToolInput: chunk.ToolInput}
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

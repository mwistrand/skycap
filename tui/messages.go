package tui

import (
	"time"

	"github.com/mwistrand/skycap/ai"
)

// MessageRole determines how a chat message is rendered.
type MessageRole string

const (
	RoleUser     MessageRole = "user"
	RoleAI       MessageRole = "assistant"
	RoleCommand  MessageRole = "command"
	RoleArtifact MessageRole = "artifact"
	RoleSystem   MessageRole = "system"
)

// ChatMessage is a single entry in the chat viewport.
type ChatMessage struct {
	Role    MessageRole
	Content string
	Time    time.Time
}

// SubmitMsg is emitted by the prompt when the user presses Enter.
type SubmitMsg struct {
	Text string
}

// streamReadyMsg is emitted when the async StreamWithRetry call completes.
type streamReadyMsg struct {
	Ch  <-chan ai.StreamChunk
	Err error
}

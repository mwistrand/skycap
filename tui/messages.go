package tui

import (
	"time"

	"github.com/mwistrand/skycap/ai"
	"github.com/mwistrand/skycap/db"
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

// checkpointSavedMsg is the result of an async auto-checkpoint write.
type checkpointSavedMsg struct {
	err error
}

// generationCompletedMsg is the result of an async artifact write +
// DB record. failedAt distinguishes which stage failed ("write" or
// "record"); empty on success.
type generationCompletedMsg struct {
	originSession   *ai.ConversationSession
	originDBSession *db.Session
	streamSerial    uint64
	documentID      string
	productID       string
	proposal        bool
	path            string
	wordCount       int
	failedAt        string
	err             error
}

// evidenceExtractionCompletedMsg is the result of parsing and persisting a
// selected source's provider response.
type evidenceExtractionCompletedMsg struct {
	reference string
	findings  int
	err       error
}

// intakeToolProcessedMsg is the result of an async intake-tool merge.
// justCompleted is true on the transition from incomplete to complete
// so the next-steps card fires exactly once.
type intakeToolProcessedMsg struct {
	err           error
	justCompleted bool
}

// jiraExportCompletedMsg is the result of an async /export jira run.
type jiraExportCompletedMsg struct {
	summary string
}

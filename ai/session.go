package ai

import (
	"encoding/json"
	"fmt"

	"github.com/mwistrand/skycap/db"
)

// ConversationSession holds the in-memory state of an active conversation.
type ConversationSession struct {
	SystemPrompt string
	Messages     []Message
	Tools        []ToolDefinition
	TokensUsed   int
}

// NewIntakeSession creates a session configured for product or feature intake.
func NewIntakeSession(product *db.Product, feature *db.Feature) *ConversationSession {
	prompt := BuildIntakeSystemPrompt(product, feature)

	var tools []ToolDefinition
	if feature != nil {
		tools = FeatureIntakeTools()
	} else {
		tools = ProductIntakeTools()
	}

	return &ConversationSession{
		SystemPrompt: prompt,
		Tools:        tools,
	}
}

// NewGeneralSession creates a session for general conversation (no intake tools).
func NewGeneralSession(product *db.Product, feature *db.Feature) *ConversationSession {
	return &ConversationSession{
		SystemPrompt: BuildSystemPrompt(product, feature),
	}
}

// RestoreSession creates a session from a checkpoint's saved state.
func RestoreSession(systemPrompt string, tools []ToolDefinition, messages []Message) *ConversationSession {
	return &ConversationSession{
		SystemPrompt: systemPrompt,
		Messages:     messages,
		Tools:        tools,
	}
}

// SeedIntakeOpening adds a brief user turn to trigger the AI's opening move.
// The system prompt already instructs the AI on how to open; this provides
// the minimal user turn that the API requires to generate a response.
func (s *ConversationSession) SeedIntakeOpening(productName string) {
	s.AddUser(fmt.Sprintf("I'm starting a new product called %q.", productName))
}

// AddUser appends a user turn to the conversation.
func (s *ConversationSession) AddUser(content string) {
	s.Messages = append(s.Messages, Message{Role: "user", Content: content})
}

// AddAssistant appends a completed assistant turn.
func (s *ConversationSession) AddAssistant(content string) {
	s.Messages = append(s.Messages, Message{Role: "assistant", Content: content})
}

// ToRequest builds a CompletionRequest from the current session state.
func (s *ConversationSession) ToRequest(model string) CompletionRequest {
	return CompletionRequest{
		Model:     model,
		MaxTokens: 4096,
		System:    s.SystemPrompt,
		Messages:  s.Messages,
		Tools:     s.Tools,
	}
}

// MarshalMessages serializes the message history for checkpoint storage.
func (s *ConversationSession) MarshalMessages() (json.RawMessage, error) {
	return json.Marshal(s.Messages)
}

// UnmarshalMessages deserializes message history from a checkpoint.
func UnmarshalMessages(data json.RawMessage) ([]Message, error) {
	var msgs []Message
	if err := json.Unmarshal(data, &msgs); err != nil {
		return nil, err
	}
	return msgs, nil
}

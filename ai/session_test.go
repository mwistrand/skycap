package ai

import (
	"encoding/json"
	"testing"

	"github.com/mwistrand/skycap/db"
)

func TestNewIntakeSession(t *testing.T) {
	p := &db.Product{Name: "TestApp"}
	sess := NewIntakeSession(p, nil)

	if sess.SystemPrompt == "" {
		t.Error("expected non-empty system prompt")
	}
	if len(sess.Tools) == 0 {
		t.Error("expected intake tools")
	}
	if sess.Tools[0].Name != "update_intake" {
		t.Errorf("tool name = %q, want %q", sess.Tools[0].Name, "update_intake")
	}

	req := sess.ToRequest("test-model")
	if req.System == "" {
		t.Error("expected system prompt in request")
	}
	if len(req.Tools) == 0 {
		t.Error("expected tools in request")
	}
}

func TestSessionAddMessages(t *testing.T) {
	sess := &ConversationSession{SystemPrompt: "test"}
	sess.AddUser("hello")
	sess.AddAssistant("hi there")
	sess.AddUser("what now?")

	if len(sess.Messages) != 3 {
		t.Fatalf("len = %d, want 3", len(sess.Messages))
	}
	if sess.Messages[0].Role != "user" {
		t.Errorf("msg[0].Role = %q, want %q", sess.Messages[0].Role, "user")
	}
	if sess.Messages[1].Role != "assistant" {
		t.Errorf("msg[1].Role = %q, want %q", sess.Messages[1].Role, "assistant")
	}
}

func TestSessionMarshalUnmarshal(t *testing.T) {
	sess := &ConversationSession{SystemPrompt: "test"}
	sess.AddUser("hello")
	sess.AddAssistant("world")

	data, err := sess.MarshalMessages()
	if err != nil {
		t.Fatalf("MarshalMessages: %v", err)
	}

	msgs, err := UnmarshalMessages(data)
	if err != nil {
		t.Fatalf("UnmarshalMessages: %v", err)
	}

	if len(msgs) != 2 {
		t.Fatalf("len = %d, want 2", len(msgs))
	}
	if msgs[0].Content != "hello" {
		t.Errorf("msg[0].Content = %q, want %q", msgs[0].Content, "hello")
	}
	if msgs[1].Content != "world" {
		t.Errorf("msg[1].Content = %q, want %q", msgs[1].Content, "world")
	}
}

func TestRestoreSession(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: "hello"},
		{Role: "assistant", Content: "hi"},
	}
	tools := []ToolDefinition{{Name: "test_tool"}}

	sess := RestoreSession("system prompt", tools, msgs)

	req := sess.ToRequest("test-model")
	if len(req.Messages) != 2 {
		t.Errorf("messages = %d, want 2", len(req.Messages))
	}
	if len(req.Tools) != 1 {
		t.Errorf("tools = %d, want 1", len(req.Tools))
	}
	if req.System != "system prompt" {
		t.Errorf("system = %q, want %q", req.System, "system prompt")
	}
}

func TestNewGeneralSession(t *testing.T) {
	p := &db.Product{Name: "TestApp"}
	sess := NewGeneralSession(p, nil)

	if sess.SystemPrompt == "" {
		t.Error("expected non-empty system prompt")
	}
	if len(sess.Tools) != 0 {
		t.Errorf("tools = %d, want 0 (general session has no tools)", len(sess.Tools))
	}
}

func TestToRequestMaxTokens(t *testing.T) {
	sess := &ConversationSession{SystemPrompt: "test"}
	req := sess.ToRequest("test-model")
	if req.MaxTokens != 4096 {
		t.Errorf("MaxTokens = %d, want 4096", req.MaxTokens)
	}
}

func TestNewIntakeSessionFeature(t *testing.T) {
	p := &db.Product{Name: "TestApp", IntakeData: json.RawMessage(`{"problem_statement":"test"}`)}
	f := &db.Feature{Name: "Auth"}

	sess := NewIntakeSession(p, f)

	// Feature intake should have the feature tool with motivating_scenario.
	if len(sess.Tools) != 1 {
		t.Fatalf("tools = %d, want 1", len(sess.Tools))
	}
	props := sess.Tools[0].InputSchema["properties"].(map[string]any)
	if _, ok := props["motivating_scenario"]; !ok {
		t.Error("feature intake tool should include motivating_scenario")
	}
}

package tui

import (
	"errors"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mwistrand/skycap/ai"
)

// TestStartStream_FreshContextEachCall guards against the regression
// where a single long-lived context, created once in NewApp, was reused
// for every stream: any cancel then left every subsequent stream
// starting from an already-cancelled context, so Stream() returned
// context.Canceled forever and the app appeared bricked. startStream
// must produce a non-cancelled context on every call, even after a
// prior cancel.
func TestStartStream_FreshContextEachCall(t *testing.T) {
	app := newTestApp(t)

	ctx1 := app.startStream()
	if ctx1.Err() != nil {
		t.Fatalf("first ctx already cancelled: %v", ctx1.Err())
	}

	// Simulate an in-flight cancel (Ctrl+C while streaming, etc.).
	app.endStream()
	if ctx1.Err() == nil {
		t.Error("endStream did not cancel the in-flight ctx")
	}
	if app.streamCancel != nil {
		t.Error("endStream did not clear streamCancel")
	}

	// The next stream must get a brand-new, non-cancelled context.
	ctx2 := app.startStream()
	if ctx2.Err() != nil {
		t.Fatalf("second ctx unexpectedly cancelled: %v", ctx2.Err())
	}
	if ctx2 == ctx1 {
		t.Error("startStream returned the same ctx instance as before")
	}
}

// TestStartStream_CancelsPriorCtx verifies that calling startStream
// while a previous stream is still in flight cancels the prior ctx, so
// the prior producer can exit promptly instead of running in parallel.
func TestStartStream_CancelsPriorCtx(t *testing.T) {
	app := newTestApp(t)

	ctx1 := app.startStream()
	ctx2 := app.startStream()

	if ctx1.Err() == nil {
		t.Error("starting a new stream did not cancel the prior ctx")
	}
	if ctx2.Err() != nil {
		t.Errorf("new ctx unexpectedly cancelled: %v", ctx2.Err())
	}
}

// TestEndStream_SafeWithoutActiveStream verifies endStream is a no-op
// when no stream is in flight. This matters because Ctrl+C calls
// endStream unconditionally — including immediately after launch,
// before any stream has been started.
func TestEndStream_SafeWithoutActiveStream(t *testing.T) {
	app := newTestApp(t)

	// Should not panic.
	app.endStream()

	if app.streamCancel != nil {
		t.Error("endStream on a fresh app left streamCancel non-nil")
	}
}

func TestWaitForStreamChunkText(t *testing.T) {
	ch := make(chan ai.StreamChunk, 1)
	ch <- ai.StreamChunk{Type: "content_block_delta", Delta: "hello"}

	cmd := waitForStreamChunk(ch)
	msg := cmd().(StreamTokenMsg)
	if msg.Token != "hello" {
		t.Errorf("Token = %q, want %q", msg.Token, "hello")
	}
	if msg.Done {
		t.Error("expected Done = false")
	}
}

func TestWaitForStreamChunkToolUse(t *testing.T) {
	ch := make(chan ai.StreamChunk, 1)
	ch <- ai.StreamChunk{Type: "tool_use", ToolName: "update_intake", ToolInput: `{"key":"val"}`}

	cmd := waitForStreamChunk(ch)
	msg := cmd().(ToolUseMsg)
	if msg.ToolName != "update_intake" {
		t.Errorf("ToolName = %q, want %q", msg.ToolName, "update_intake")
	}
}

func TestWaitForStreamChunkStop(t *testing.T) {
	ch := make(chan ai.StreamChunk, 1)
	ch <- ai.StreamChunk{Type: "message_stop"}

	cmd := waitForStreamChunk(ch)
	msg := cmd().(StreamTokenMsg)
	if !msg.Done {
		t.Error("expected Done = true for message_stop")
	}
}

func TestWaitForStreamChunkError(t *testing.T) {
	ch := make(chan ai.StreamChunk, 1)
	ch <- ai.StreamChunk{Type: "error", Error: "overloaded"}

	cmd := waitForStreamChunk(ch)
	msg := cmd().(StreamTokenMsg)
	if msg.Err == nil {
		t.Fatal("expected error")
	}
	if msg.Err.Error() != "overloaded" {
		t.Errorf("error = %q, want %q", msg.Err.Error(), "overloaded")
	}
}

func TestWaitForStreamChunkClosed(t *testing.T) {
	ch := make(chan ai.StreamChunk)
	close(ch)

	cmd := waitForStreamChunk(ch)
	msg := cmd().(StreamTokenMsg)
	if !msg.Done {
		t.Error("expected Done = true for closed channel")
	}
}

func TestWaitForStreamChunkUsage(t *testing.T) {
	ch := make(chan ai.StreamChunk, 1)
	ch <- ai.StreamChunk{Type: "usage", OutputTokens: 42}

	cmd := waitForStreamChunk(ch)
	msg := cmd()

	// Usage should produce a StreamTokenMsg with no token and not done.
	stm, ok := msg.(StreamTokenMsg)
	if !ok {
		t.Fatalf("expected StreamTokenMsg, got %T", msg)
	}
	if stm.Token != "" || stm.Done || stm.Err != nil {
		t.Error("usage chunk should produce empty StreamTokenMsg")
	}
}

// Verify the message types implement tea.Msg.
var (
	_ tea.Msg = StreamTokenMsg{}
	_ tea.Msg = ToolUseMsg{}
	_ tea.Msg = streamReadyMsg{}
)

func TestStreamReadyMsgErrorClearsStreaming(t *testing.T) {
	app := newTestApp(t)
	app.streaming = true
	app.chatView.AddMessage(ChatMessage{Role: RoleAI, Content: "..."})

	msg := streamReadyMsg{Err: errors.New("overloaded")}
	result, cmd := app.Update(msg)
	updated := result.(*App)

	if updated.streaming {
		t.Error("expected streaming = false after error")
	}
	if cmd != nil {
		t.Error("expected nil cmd after error")
	}
	last := updated.chatView.messages[len(updated.chatView.messages)-1]
	if last.Role != RoleSystem {
		t.Errorf("expected system message, got %q", last.Role)
	}
}

func TestStreamReadyMsgSuccessSetsChannel(t *testing.T) {
	app := newTestApp(t)
	app.streaming = true

	ch := make(chan ai.StreamChunk, 1)
	msg := streamReadyMsg{Ch: ch}
	result, cmd := app.Update(msg)
	updated := result.(*App)

	if updated.streamCh != ch {
		t.Error("expected streamCh to be set")
	}
	if cmd == nil {
		t.Error("expected non-nil cmd to read from stream")
	}
}

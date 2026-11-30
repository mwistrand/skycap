package tui

import (
	"context"
	"errors"
	"sync/atomic"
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
	ack := make(chan error, 1)
	ch <- ai.StreamChunk{Type: "tool_use", ToolName: "update_intake", ToolInput: `{"key":"val"}`, ToolResult: ack}

	cmd := waitForStreamChunk(ch)
	msg := cmd().(ToolUseMsg)
	if msg.ToolResult != ack {
		t.Fatal("tool acknowledgement channel lost")
	}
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

// TestWaitForStreamChunkClosed_SurfacesError pins the contract that
// fixes C3: a channel-close without a preceding message_stop or error
// chunk must surface as an Err, not a clean Done. handleStreamToken's
// Done branch commits the accumulated content to the session and runs
// autoCheckpoint; if a cancelled or hung-up stream landed there, the
// partial response would be persisted as if it were a finished turn.
func TestWaitForStreamChunkClosed_SurfacesError(t *testing.T) {
	ch := make(chan ai.StreamChunk)
	close(ch)

	cmd := waitForStreamChunk(ch)
	msg := cmd().(StreamTokenMsg)
	if msg.Err == nil {
		t.Fatal("expected Err to be set for a closed-without-terminator channel; got Done=true with no error")
	}
	if msg.Done {
		t.Error("Done must be false on an early channel close so handleStreamToken does not commit the partial turn")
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

// TestHandleStreamToken_EarlyCloseDoesNotCommitPartial is the end-to-end
// guard for C3. Before the fix, a Ctrl+C-cancelled stream (which closes
// the channel mid-response without sending message_stop) was treated as
// a successful completion: the streamBuf contents got AddAssistant'd
// onto the session, and the next autoCheckpoint persisted a half-finished
// sentence as the model's final answer. This test wires the actual
// channel-close → waitForStreamChunk → handleStreamToken path and
// asserts the session is left untouched.
func TestHandleStreamToken_EarlyCloseDoesNotCommitPartial(t *testing.T) {
	app := newTestApp(t)
	app.session = &ai.ConversationSession{
		SystemPrompt: "test",
		Messages: []ai.Message{
			{Role: "user", Content: "tell me a story"},
		},
	}
	// Simulate the state mid-stream: streaming flag set, partial bytes
	// buffered, AI placeholder in the chat view.
	app.streaming = true
	app.streamBuf.WriteString("Once upon a t")
	app.chatView.AddMessage(ChatMessage{Role: RoleAI, Content: "Once upon a t"})

	// Close the channel without sending message_stop — exactly what
	// happens when the producer goroutine returns on ctx cancellation.
	ch := make(chan ai.StreamChunk)
	close(ch)
	app.streamCh = ch

	// Drive the read: waitForStreamChunk produces the StreamTokenMsg,
	// Update routes it to handleStreamToken.
	msg := waitForStreamChunk(ch)()
	app.Update(msg)

	if len(app.session.Messages) != 1 {
		t.Errorf("session.Messages = %d, want 1 — the partial assistant turn must not be committed; got: %+v", len(app.session.Messages), app.session.Messages)
	}
	if app.session.Messages[0].Role != "user" {
		t.Errorf("first message role = %q, want %q", app.session.Messages[0].Role, "user")
	}
	if app.streaming {
		t.Error("streaming flag should be cleared after an early-close")
	}
	if app.streamBuf.Len() != 0 {
		t.Error("streamBuf should be reset after an early-close")
	}
}

// collectMsgs drives a (possibly-batched) tea.Cmd to completion and
// returns every leaf tea.Msg it produces. nil Cmds yield nothing.
// Used by the C4 tests below to introspect what work handleStreamToken
// scheduled — specifically, whether a checkpointSavedMsg shows up.
func collectMsgs(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, sub := range batch {
			out = append(out, collectMsgs(sub)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

func containsCheckpointMsg(msgs []tea.Msg) bool {
	for _, m := range msgs {
		if _, ok := m.(checkpointSavedMsg); ok {
			return true
		}
	}
	return false
}

// TestHandleStreamToken_EmptyResponseSkipsCheckpoint guards C4. The
// empty-content branch leaves session.Messages untouched, so running
// autoCheckpoint just re-saves the previous turn's bytes — accumulating
// duplicate checkpoint rows that all decode to the same history.
func TestHandleStreamToken_EmptyResponseSkipsCheckpoint(t *testing.T) {
	app := newTestApp(t)
	p, _ := app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	app.ctx.ProductSlug = "skycap"
	sess, _ := app.store.CreateSession(ctx(), p.ID, nil, "intake")
	app.dbSession = sess
	app.session = &ai.ConversationSession{
		SystemPrompt: "test",
		Messages:     []ai.Message{{Role: "user", Content: "hi"}},
	}
	// Mid-stream state: AI placeholder, empty buf, streaming flag set.
	// followUpAttempted true so the empty-content branch falls through
	// to the warning rather than launching a follow-up.
	app.streaming = true
	app.followUpAttempted = true
	app.chatView.AddMessage(ChatMessage{Role: RoleAI, Content: "..."})

	_, cmd := app.Update(StreamTokenMsg{Done: true})

	if containsCheckpointMsg(collectMsgs(cmd)) {
		t.Error("autoCheckpoint was scheduled on an empty-content turn — session.Messages did not change, so this is a redundant write")
	}
}

// TestHandleStreamToken_GenerationSkipsCheckpoint guards the same
// invariant for /generate streams: artifact generation produces a file
// + an artifacts row but never appends to session.Messages, so a
// session checkpoint here would also be a no-op duplicate.
func TestHandleStreamToken_GenerationSkipsCheckpoint(t *testing.T) {
	app := newTestApp(t)
	p, _ := app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	app.ctx.ProductSlug = "skycap"
	sess, _ := app.store.CreateSession(ctx(), p.ID, nil, "intake")
	app.dbSession = sess
	app.session = &ai.ConversationSession{
		SystemPrompt: "test",
		Messages:     []ai.Message{{Role: "user", Content: "previously"}},
	}
	tmp := t.TempDir()
	app.generation = &GenerationMeta{
		ArtifactType: "prd",
		BasePath:     tmp,
		Directory:    testOutput(t, tmp),
		RelativePath: "product.prd.md",
		Title:        "PRD",
		ProductID:    p.ID,
	}
	app.streaming = true
	app.streamBuf.WriteString("# PRD content")
	app.chatView.AddMessage(ChatMessage{Role: RoleAI, Content: "# PRD content"})

	_, cmd := app.Update(StreamTokenMsg{Done: true})

	msgs := collectMsgs(cmd)
	if containsCheckpointMsg(msgs) {
		t.Error("autoCheckpoint was scheduled for a generation stream — generation bypasses session.Messages, so the checkpoint is a redundant duplicate")
	}
	// Sanity: the generation Cmd itself did run.
	var sawGen bool
	for _, m := range msgs {
		if _, ok := m.(generationCompletedMsg); ok {
			sawGen = true
		}
	}
	if !sawGen {
		t.Error("expected generationCompletedMsg from the generation Cmd")
	}
}

// countingProvider records how many times StreamWithRetry has been
// invoked. Used by the C5 test below to prove the call is dispatched
// from a tea.Cmd rather than inline inside Update.
type countingProvider struct {
	stubProvider
	calls atomic.Int32
}

func (c *countingProvider) StreamWithRetry(ctx context.Context, req ai.CompletionRequest) (<-chan ai.StreamChunk, error) {
	c.calls.Add(1)
	return c.Stream(ctx, req)
}

// TestHandleStreamToken_FollowUpDeferredToCmd guards C5. The follow-up
// branch in handleStreamToken (tool_use with no text, no prior follow-up
// attempt) used to call StreamWithRetry inline during Update — freezing
// the redraw loop for the length of a provider round-trip. The other two
// streaming entry points (handleSubmit and the resume-continue branch)
// already returned a tea.Cmd that did the call asynchronously and posted
// streamReadyMsg back. This test pins the follow-up branch to that same
// pattern: the provider must not be hit until the returned Cmd actually
// runs, and the Cmd must surface its result as a streamReadyMsg so the
// existing handler can wire up the channel and start reading.
func TestHandleStreamToken_FollowUpDeferredToCmd(t *testing.T) {
	app := newTestApp(t)
	provider := &countingProvider{}
	app.aiClient = provider
	app.activeModel = "stub-model"
	app.session = &ai.ConversationSession{
		SystemPrompt: "test",
		Messages:     []ai.Message{{Role: "user", Content: "do the thing"}},
	}
	// Conditions for the follow-up branch: a tool was used, no prior
	// follow-up was attempted, and the AI emitted an empty text response.
	app.streaming = true
	app.streamToolUsed = true
	app.followUpAttempted = false
	app.chatView.AddMessage(ChatMessage{Role: RoleAI, Content: "..."})

	result, cmd := app.Update(StreamTokenMsg{Done: true})
	updated := result.(*App)

	// The crucial invariant: Update must NOT have called the provider
	// during dispatch. Inline calls would have already incremented this.
	if got := provider.calls.Load(); got != 0 {
		t.Fatalf("StreamWithRetry was invoked synchronously inside Update (calls=%d); the follow-up branch should defer the call to the returned tea.Cmd", got)
	}
	if cmd == nil {
		t.Fatal("expected a tea.Cmd that performs the follow-up StreamWithRetry call")
	}

	// State setup must have happened synchronously so the next render
	// already shows the placeholder and the followUpAttempted latch is
	// armed before the provider call returns.
	if !updated.followUpAttempted {
		t.Error("followUpAttempted should be set synchronously to block re-entry on the next Done")
	}
	if !updated.streaming {
		t.Error("streaming should be true synchronously so the prompt stays gated while the Cmd runs")
	}
	if updated.streamToolUsed {
		t.Error("streamToolUsed should be reset synchronously")
	}

	// Driving the Cmd is what actually invokes the provider, and the
	// returned message must be a streamReadyMsg so the existing handler
	// at the Update site wires up the channel.
	msg := cmd()
	if _, ok := msg.(streamReadyMsg); !ok {
		t.Fatalf("Cmd returned %T, want streamReadyMsg — the existing streamReadyMsg handler is what continues the read", msg)
	}
	if got := provider.calls.Load(); got != 1 {
		t.Errorf("StreamWithRetry call count after running the Cmd = %d, want 1", got)
	}
}

// TestHandleStreamToken_NonEmptyContentSchedulesCheckpoint is the
// positive control: when session.Messages actually changed (a real AI
// turn was committed), autoCheckpoint MUST be scheduled.
func TestHandleStreamToken_NonEmptyContentSchedulesCheckpoint(t *testing.T) {
	app := newTestApp(t)
	p, _ := app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	app.ctx.ProductSlug = "skycap"
	sess, _ := app.store.CreateSession(ctx(), p.ID, nil, "intake")
	app.dbSession = sess
	app.session = &ai.ConversationSession{
		SystemPrompt: "test",
		Messages:     []ai.Message{{Role: "user", Content: "hi"}},
	}
	app.streaming = true
	app.streamBuf.WriteString("Hello, world.")
	app.chatView.AddMessage(ChatMessage{Role: RoleAI, Content: "Hello, world."})

	_, cmd := app.Update(StreamTokenMsg{Done: true})

	if !containsCheckpointMsg(collectMsgs(cmd)) {
		t.Error("autoCheckpoint should have been scheduled — session.Messages now contains the assistant turn and the next resume must see it")
	}
}

// TestStreamReadyMsgErr_ResetsFollowUpLatch pins the contract that on
// follow-up setup failure the latch is cleared, so the next stale-tool
// turn can attempt its own follow-up rather than falling into the
// generic "empty response" branch.
func TestStreamReadyMsgErr_ResetsFollowUpLatch(t *testing.T) {
	app := newTestApp(t)
	app.streaming = true
	app.followUpAttempted = true
	app.chatView.AddMessage(ChatMessage{Role: RoleAI, Content: "..."})

	app.Update(streamReadyMsg{Err: errors.New("provider down")})

	if app.followUpAttempted {
		t.Error("followUpAttempted should be reset on streamReadyMsg.Err so the next turn can retry the follow-up")
	}
	if app.streaming {
		t.Error("streaming should be cleared on streamReadyMsg.Err")
	}
}

// TestHandleToolUse_SequencesIntakeBeforeNextChunk pins the contract
// that the intake-tool Cmd and the next-chunk read are serialised —
// otherwise message_stop can arrive before the Tools-clearing handler
// runs, and the follow-up branch fires with stale tools (re-launching
// the intake the moment it completes).
func TestHandleToolUse_SequencesIntakeBeforeNextChunk(t *testing.T) {
	app := newTestApp(t)
	app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	app.ctx.ProductSlug = "skycap"

	// A live stream channel — needed for the next-chunk Cmd to be
	// scheduled. The chunk it ultimately reads doesn't matter for this
	// test; we just need the Cmd factory to be invoked.
	ch := make(chan ai.StreamChunk, 1)
	ch <- ai.StreamChunk{Type: "message_stop"}
	app.streamCh = ch

	_, cmd := app.handleToolUse(ToolUseMsg{ToolName: "update_intake", ToolInput: `{"problem_statement":"P"}`})
	if cmd == nil {
		t.Fatal("expected a sequenced Cmd, got nil")
	}

	// tea.Sequence returns a Cmd whose execution yields a sequenceMsg
	// containing the chained Cmds in order. tea.Batch yields a
	// BatchMsg whose Cmds run concurrently — that is the failure mode
	// this test guards against.
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		t.Fatalf("handleToolUse returned a tea.Batch (%d concurrent Cmds); intake and next-chunk must be sequenced", len(msg))
	}
	// A successful sequence yields a non-batch msg type; the exact
	// type is an internal detail of bubbletea. The assertion above is
	// what matters: a BatchMsg means we lost the ordering invariant.
}

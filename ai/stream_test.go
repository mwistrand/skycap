package ai

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

func serveFixture(t *testing.T, filename string) *httptest.Server {
	t.Helper()
	data, err := os.ReadFile("testdata/" + filename)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		w.Write(data)
	}))
}

func TestStreamTextOnly(t *testing.T) {
	server := serveFixture(t, "text_only.sse")
	defer server.Close()

	client := NewClient("test-key", "test-model")
	client.baseURL = server.URL

	ch, err := client.Stream(context.Background(), CompletionRequest{
		MaxTokens: 100,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}

	var fullText string
	var gotStop bool
	for chunk := range ch {
		switch chunk.Type {
		case "content_block_delta":
			fullText += chunk.Delta
		case "message_stop":
			gotStop = true
		}
	}

	if fullText != "Hello world!" {
		t.Errorf("text = %q, want %q", fullText, "Hello world!")
	}
	if !gotStop {
		t.Error("expected message_stop")
	}
}

func TestStreamToolUse(t *testing.T) {
	server := serveFixture(t, "tool_use.sse")
	defer server.Close()

	client := NewClient("test-key", "test-model")
	client.baseURL = server.URL

	ch, err := client.Stream(context.Background(), CompletionRequest{
		MaxTokens: 100,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}

	var gotTool bool
	for chunk := range ch {
		if chunk.Type == "tool_use" {
			gotTool = true
			if chunk.ToolName != "update_intake" {
				t.Errorf("ToolName = %q, want %q", chunk.ToolName, "update_intake")
			}
		}
	}

	if !gotTool {
		t.Error("expected tool_use chunk")
	}
}

// TestStream_OversizedLineParses guards against silent stream
// truncation. bufio.Scanner's default 64 KB token cap terminated the
// stream on a single SSE line larger than that — a long input_json_delta
// or a provider that batched content into one event — leaving the
// consumer staring at an empty assistant message. The fix bumps the cap
// to 4 MB.
func TestStream_OversizedLineParses(t *testing.T) {
	const payloadSize = 100 * 1024 // 100 KB, comfortably over the old 64 KB cap
	payload := strings.Repeat("x", payloadSize)
	body := fmt.Sprintf(
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"%s\"}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n",
		payload,
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		w.Write([]byte(body))
	}))
	defer server.Close()

	client := NewClient("test-key", "test-model")
	client.baseURL = server.URL

	ch, err := client.Stream(context.Background(), CompletionRequest{
		MaxTokens: 100,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}

	var got string
	var sawStop, sawError bool
	for chunk := range ch {
		switch chunk.Type {
		case "content_block_delta":
			got += chunk.Delta
		case "message_stop":
			sawStop = true
		case "error":
			sawError = true
		}
	}

	if sawError {
		t.Error("oversized line should parse, not surface as an error")
	}
	if !sawStop {
		t.Error("expected message_stop after oversized line")
	}
	if len(got) != payloadSize {
		t.Errorf("payload length = %d, want %d (line truncated?)", len(got), payloadSize)
	}
}

func TestStreamServerError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		fmt.Fprint(w, `{"error":{"type":"api_error","message":"internal error"}}`)
	}))
	defer server.Close()

	client := NewClient("test-key", "test-model")
	client.baseURL = server.URL

	_, err := client.Stream(context.Background(), CompletionRequest{
		MaxTokens: 100,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected error for 500 response")
	}
	apiErr, ok := err.(*APIError)
	if !ok {
		t.Fatalf("expected *APIError, got %T", err)
	}
	if apiErr.StatusCode != 500 {
		t.Errorf("StatusCode = %d, want 500", apiErr.StatusCode)
	}
}

// streamProducerStacks returns the stack trace of every live goroutine whose
// frames mention marker. Inspecting stacks rather than runtime.NumGoroutine()
// keeps the assertion exact and immune to httptest, transport, and parallel-
// test goroutines that pollute a process-wide count.
func streamProducerStacks(marker string) []string {
	buf := make([]byte, 1<<20)
	n := runtime.Stack(buf, true)
	var matches []string
	for _, g := range strings.Split(string(buf[:n]), "\n\n") {
		if strings.Contains(g, marker) {
			matches = append(matches, g)
		}
	}
	return matches
}

// waitFor polls cond until it holds or timeout elapses.
func waitFor(timeout time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
	return true
}

// TestStreamConsumerDropDoesNotLeak is the regression test for the producer
// goroutine leak: when the consumer stops draining the channel and cancels its
// context, the producer must exit. Pre-fix, an unconditional `ch <- chunk`
// blocked forever once the 64-slot buffer filled — the consumer was gone, so
// nothing reached the parked send: ctx cancellation only ran at scanner.Scan()
// boundaries, never the send, and the goroutine + HTTP body leaked. The fix
// makes the send select on ctx.Done().
//
// The producer is identified by its stack frame, so the assertion is exact. We
// first wait until it is parked on a blocked send (buffer full, consumer gone),
// which is the precise precondition under which the leak manifests, then cancel
// and require the goroutine to disappear. We never drain ch: draining would let
// the pre-fix code make progress past the blocked send and mask the regression.
func TestStreamConsumerDropDoesNotLeak(t *testing.T) {
	const (
		numEvents = 200 // > the 64-slot buffer, so the producer must block on send
		marker    = "ai.(*Client).Stream.func1"
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		flusher, _ := w.(http.Flusher)
		for i := 0; i < numEvents; i++ {
			fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"x\"}}\n\n")
			if flusher != nil {
				flusher.Flush()
			}
		}
		// Hold the response open so the client drives its own context.
		<-r.Context().Done()
	}))
	defer server.Close()

	client := NewClient("test-key", "test-model")
	client.baseURL = server.URL

	ctx, cancel := context.WithCancel(context.Background())
	if _, err := client.Stream(ctx, CompletionRequest{
		MaxTokens: 100,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	}); err != nil {
		cancel()
		t.Fatalf("Stream: %v", err)
	}
	// Intentionally never read ch — the premise is a consumer that walks away.

	// Wait until the producer is parked trying to send, i.e. the buffer is
	// full and the consumer is gone. The blocked state is reported in the
	// goroutine header: "[chan send]" pre-fix, "[select]" post-fix.
	parkedOnSend := func() bool {
		s := streamProducerStacks(marker)
		return len(s) == 1 &&
			(strings.Contains(s[0], "[chan send]") || strings.Contains(s[0], "[select]"))
	}
	if !waitFor(2*time.Second, parkedOnSend) {
		cancel()
		t.Fatal("producer never parked on a blocked send")
	}

	cancel()

	if !waitFor(3*time.Second, func() bool { return len(streamProducerStacks(marker)) == 0 }) {
		t.Fatal("producer goroutine leaked after ctx cancel with consumer gone")
	}
}

func TestStreamContextCancel(t *testing.T) {
	// Server that blocks forever.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		flusher, _ := w.(http.Flusher)
		fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m1\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"model\":\"test\",\"stop_reason\":null,\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}}\n\n")
		flusher.Flush()
		// Block until client disconnects.
		<-r.Context().Done()
	}))
	defer server.Close()

	client := NewClient("test-key", "test-model")
	client.baseURL = server.URL

	ctx, cancel := context.WithCancel(context.Background())

	ch, err := client.Stream(ctx, CompletionRequest{
		MaxTokens: 100,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}

	// Cancel immediately.
	cancel()

	// Channel should close without panic.
	for range ch {
	}
}

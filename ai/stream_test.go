package ai

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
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

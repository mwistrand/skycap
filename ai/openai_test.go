package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOpenAIComplete(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Verify headers.
		if auth := r.Header.Get("Authorization"); auth != "Bearer test-key" {
			t.Errorf("Authorization = %q, want 'Bearer test-key'", auth)
		}

		// Verify request body.
		var req openAIRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if req.Model != "gpt-4o" {
			t.Errorf("model = %q, want gpt-4o", req.Model)
		}
		// Should have system message prepended.
		if len(req.Messages) != 2 {
			t.Fatalf("messages = %d, want 2", len(req.Messages))
		}
		if req.Messages[0].Role != "system" {
			t.Errorf("messages[0].role = %q, want system", req.Messages[0].Role)
		}

		json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{"content": "pong"}},
			},
		})
	}))
	defer server.Close()

	client := NewOpenAIClient("test-key", "gpt-4o")
	client.baseURL = server.URL

	result, err := client.Complete(context.Background(), CompletionRequest{
		MaxTokens: 16,
		System:    "You are a test assistant.",
		Messages:  []Message{{Role: "user", Content: "ping"}},
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if result != "pong" {
		t.Errorf("result = %q, want pong", result)
	}
}

func TestOpenAIStream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)

		lines := []string{
			`data: {"choices":[{"delta":{"content":"Hello"},"finish_reason":null}]}`,
			``,
			`data: {"choices":[{"delta":{"content":" world"},"finish_reason":null}]}`,
			``,
			`data: {"choices":[{"delta":{},"finish_reason":"stop"}]}`,
			``,
			`data: [DONE]`,
			``,
		}
		for _, line := range lines {
			w.Write([]byte(line + "\n"))
		}
	}))
	defer server.Close()

	client := NewOpenAIClient("test-key", "gpt-4o")
	client.baseURL = server.URL

	ch, err := client.Stream(context.Background(), CompletionRequest{
		MaxTokens: 100,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}

	var text string
	for chunk := range ch {
		if chunk.Type == "content_block_delta" {
			text += chunk.Delta
		}
	}
	if text != "Hello world" {
		t.Errorf("text = %q, want %q", text, "Hello world")
	}
}

func TestOpenAIToolConversion(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req openAIRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(req.Tools) != 1 {
			t.Fatalf("tools = %d, want 1", len(req.Tools))
		}
		if req.Tools[0].Type != "function" {
			t.Errorf("tool type = %q, want function", req.Tools[0].Type)
		}
		if req.Tools[0].Function.Name != "test_tool" {
			t.Errorf("tool name = %q, want test_tool", req.Tools[0].Function.Name)
		}

		json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{"content": "ok"}},
			},
		})
	}))
	defer server.Close()

	client := NewOpenAIClient("test-key", "")
	client.baseURL = server.URL

	_, err := client.Complete(context.Background(), CompletionRequest{
		MaxTokens: 16,
		Messages:  []Message{{Role: "user", Content: "hi"}},
		Tools: []ToolDefinition{{
			Name:        "test_tool",
			Description: "A test tool",
			InputSchema: map[string]any{"type": "object"},
		}},
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
}

func TestOpenAIErrorParsing(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{
				"type":    "invalid_api_key",
				"message": "Incorrect API key provided",
			},
		})
	}))
	defer server.Close()

	client := NewOpenAIClient("bad-key", "")
	client.baseURL = server.URL

	_, err := client.Complete(context.Background(), CompletionRequest{
		MaxTokens: 16,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected error")
	}

	oaiErr, ok := err.(*OpenAIError)
	if !ok {
		t.Fatalf("error type = %T, want *OpenAIError", err)
	}
	if oaiErr.StatusCode != 401 {
		t.Errorf("status = %d, want 401", oaiErr.StatusCode)
	}
	if oaiErr.IsRetryable() {
		t.Error("401 should not be retryable")
	}
	if oaiErr.Error() == "" {
		t.Error("Error() should return a non-empty string")
	}
}

func TestOpenAIErrorRetryable5xx(t *testing.T) {
	for _, code := range []int{500, 502, 503} {
		e := &OpenAIError{StatusCode: code, Type: "server_error", Message: "oops"}
		if !e.IsRetryable() {
			t.Errorf("%d should be retryable", code)
		}
	}
	e429 := &OpenAIError{StatusCode: 429, Type: "rate_limit", Message: "slow down"}
	if !e429.IsRetryable() {
		t.Error("429 should be retryable")
	}
}

func TestOpenAIErrorNonJSONBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(502)
		w.Write([]byte("Bad Gateway"))
	}))
	defer server.Close()

	client := NewOpenAIClient("key", "")
	client.baseURL = server.URL

	_, err := client.Complete(context.Background(), CompletionRequest{
		MaxTokens: 16,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	})

	oaiErr, ok := err.(*OpenAIError)
	if !ok {
		t.Fatalf("error type = %T, want *OpenAIError", err)
	}
	if oaiErr.StatusCode != 502 {
		t.Errorf("status = %d, want 502", oaiErr.StatusCode)
	}
	if oaiErr.Message != "Bad Gateway" {
		t.Errorf("message = %q, want 'Bad Gateway'", oaiErr.Message)
	}
}

func TestOpenAICompleteEmptyChoices(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{},
		})
	}))
	defer server.Close()

	client := NewOpenAIClient("key", "")
	client.baseURL = server.URL

	_, err := client.Complete(context.Background(), CompletionRequest{
		MaxTokens: 16,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected error for empty choices")
	}
}

func TestOpenAIListModels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("method = %q, want GET", r.Method)
		}
		if auth := r.Header.Get("Authorization"); auth != "Bearer test-key" {
			t.Errorf("Authorization = %q, want 'Bearer test-key'", auth)
		}

		json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"id": "gpt-4o"},
				{"id": "gpt-4o-mini"},
			},
		})
	}))
	defer server.Close()

	client := NewOpenAIClient("test-key", "")
	client.modelsURL = server.URL

	models, err := client.ListModels(context.Background())
	if err != nil {
		t.Fatalf("ListModels: %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("models = %d, want 2", len(models))
	}
	if models[0].ID != "gpt-4o" {
		t.Errorf("models[0].ID = %q, want gpt-4o", models[0].ID)
	}
}

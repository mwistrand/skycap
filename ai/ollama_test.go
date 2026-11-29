package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOllamaComplete(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Verify no Authorization header is set.
		if auth := r.Header.Get("Authorization"); auth != "" {
			t.Errorf("Authorization = %q, want empty (Ollama needs no auth)", auth)
		}

		var req openAIRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if req.Model != "llama3.2" {
			t.Errorf("model = %q, want llama3.2", req.Model)
		}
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

	client := NewOllamaClient("llama3.2", server.URL)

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

func TestOllamaStream(t *testing.T) {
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

	client := NewOllamaClient("llama3.2", server.URL)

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

func TestOllamaCompleteEmptyChoices(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{},
		})
	}))
	defer server.Close()

	client := NewOllamaClient("", server.URL)

	_, err := client.Complete(context.Background(), CompletionRequest{
		MaxTokens: 16,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected error for empty choices")
	}
}

func TestOllamaErrorParsing(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{
				"type":    "not_found",
				"message": "model 'nonexistent' not found",
			},
		})
	}))
	defer server.Close()

	client := NewOllamaClient("nonexistent", server.URL)

	_, err := client.Complete(context.Background(), CompletionRequest{
		MaxTokens: 16,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected error")
	}

	ollamaErr, ok := err.(*OllamaError)
	if !ok {
		t.Fatalf("error type = %T, want *OllamaError", err)
	}
	if ollamaErr.StatusCode != 404 {
		t.Errorf("status = %d, want 404", ollamaErr.StatusCode)
	}
	if ollamaErr.IsRetryable() {
		t.Error("404 should not be retryable")
	}
	if ollamaErr.Error() == "" {
		t.Error("Error() should return a non-empty string")
	}
}

func TestOllamaErrorRetryable(t *testing.T) {
	for _, code := range []int{500, 502, 503} {
		e := &OllamaError{StatusCode: code, Type: "server_error", Message: "oops"}
		if !e.IsRetryable() {
			t.Errorf("%d should be retryable", code)
		}
	}
	e429 := &OllamaError{StatusCode: 429, Type: "rate_limit", Message: "slow down"}
	if !e429.IsRetryable() {
		t.Error("429 should be retryable")
	}
}

func TestOllamaToolConversion(t *testing.T) {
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

	client := NewOllamaClient("", server.URL)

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

func TestOllamaErrorNonJSONBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(502)
		w.Write([]byte("Bad Gateway"))
	}))
	defer server.Close()

	client := NewOllamaClient("", server.URL)

	_, err := client.Complete(context.Background(), CompletionRequest{
		MaxTokens: 16,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected error")
	}

	ollamaErr, ok := err.(*OllamaError)
	if !ok {
		t.Fatalf("error type = %T, want *OllamaError", err)
	}
	if ollamaErr.StatusCode != 502 {
		t.Errorf("status = %d, want 502", ollamaErr.StatusCode)
	}
	if ollamaErr.Message != "Bad Gateway" {
		t.Errorf("message = %q, want %q", ollamaErr.Message, "Bad Gateway")
	}
}

func TestOllamaDefaultModel(t *testing.T) {
	client := NewOllamaClient("", "http://localhost:11434")
	if client.model != DefaultOllamaModel {
		t.Errorf("model = %q, want %q", client.model, DefaultOllamaModel)
	}
}

func TestOllamaDefaultBaseURL(t *testing.T) {
	client := NewOllamaClient("", "")
	if client.baseURL != DefaultOllamaBaseURL {
		t.Errorf("baseURL = %q, want %q", client.baseURL, DefaultOllamaBaseURL)
	}
}

// TestSanitizeOllamaBaseURL_StripsUserinfo guards S2. If a user configures
// `http://user:pass@host:11434/`, the credentials must be stripped before
// the URL is stored — otherwise they would propagate into every error
// message produced by Stream/Complete/ListModels and from there into
// chat output and slog logs.
func TestSanitizeOllamaBaseURL_StripsUserinfo(t *testing.T) {
	got, err := sanitizeOllamaBaseURL("http://user:pass@localhost:11434/")
	if err != nil {
		t.Fatalf("sanitizeOllamaBaseURL: %v", err)
	}
	if got != "http://localhost:11434" {
		t.Errorf("sanitized URL = %q, want http://localhost:11434 — userinfo must be stripped and trailing slash trimmed", got)
	}
	for _, leaked := range []string{"user", "pass", "@"} {
		if strings.Contains(got, leaked) {
			t.Errorf("sanitized URL leaks credential substring %q: %q", leaked, got)
		}
	}
}

// TestSanitizeOllamaBaseURL_RejectsNonHTTPScheme guards S2's scheme
// allow-list. Without it, a misconfigured config.toml entry like
// `file:///etc/passwd` or `javascript:alert(1)` would be passed straight
// through to http.NewRequest — at best causing confusing errors, at
// worst opening unexpected scheme handling.
func TestSanitizeOllamaBaseURL_RejectsNonHTTPScheme(t *testing.T) {
	for _, raw := range []string{
		"ftp://host:11434",
		"file:///etc/passwd",
		"javascript:alert(1)",
		"",
		"not a url at all",
	} {
		if _, err := sanitizeOllamaBaseURL(raw); err == nil {
			t.Errorf("sanitizeOllamaBaseURL(%q) succeeded; expected rejection", raw)
		}
	}
}

// TestNewOllamaClient_FallsBackOnInvalidURL is the end-to-end S2 guard:
// when the config holds a rejected URL, the constructed client must use
// the default rather than carrying garbage forward into every request.
func TestNewOllamaClient_FallsBackOnInvalidURL(t *testing.T) {
	client := NewOllamaClient("", "ftp://not-allowed")
	if client.baseURL != DefaultOllamaBaseURL {
		t.Errorf("baseURL = %q, want fallback %q", client.baseURL, DefaultOllamaBaseURL)
	}
}

// TestNewOllamaClient_StripsUserinfo is the end-to-end S2 guard for
// credential stripping: the constructor must use the cleaned URL so the
// stored baseURL never carries credentials forward.
func TestNewOllamaClient_StripsUserinfo(t *testing.T) {
	client := NewOllamaClient("", "http://secret:hunter2@localhost:11434")
	if client.baseURL != "http://localhost:11434" {
		t.Errorf("baseURL = %q, want http://localhost:11434 — credentials must not survive into the client", client.baseURL)
	}
}

func TestOllamaListModels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/show" {
			if r.Method != "POST" {
				t.Errorf("method = %q, want POST", r.Method)
			}
			var req struct{ Model string }
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			if req.Model == "llama3.2:latest" {
				json.NewEncoder(w).Encode(map[string]any{"thinking": map[string]any{"values": []bool{false}, "default": false}})
			} else {
				json.NewEncoder(w).Encode(map[string]any{"thinking": map[string]any{"values": []string{"low", "medium", "high", "custom"}, "default": "medium"}})
			}
			return
		}
		if r.Method != "GET" {
			t.Errorf("method = %q, want GET", r.Method)
		}
		if r.URL.Path != "/api/tags" {
			t.Errorf("path = %q, want /api/tags", r.URL.Path)
		}

		json.NewEncoder(w).Encode(map[string]any{
			"models": []map[string]any{
				{"name": "llama3.2:latest"},
				{"name": "mistral:latest"},
			},
		})
	}))
	defer server.Close()

	client := NewOllamaClient("", server.URL)

	models, err := client.ListModels(context.Background())
	if err != nil {
		t.Fatalf("ListModels: %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("models = %d, want 2", len(models))
	}
	if models[0].ID != "llama3.2:latest" {
		t.Errorf("models[0].ID = %q, want llama3.2:latest", models[0].ID)
	}
	if models[1].ID != "mistral:latest" {
		t.Errorf("models[1].ID = %q, want mistral:latest", models[1].ID)
	}
	if len(models[0].SupportedReasoningEfforts) != 0 {
		t.Fatal("non-thinking model offers reasoning controls")
	}
	if len(models[1].SupportedReasoningEfforts) != 4 || models[1].DefaultReasoningEffort != "medium" || models[1].SupportedReasoningEfforts[3].Effort != "custom" {
		t.Fatalf("reasoning model = %+v", models[1])
	}
}

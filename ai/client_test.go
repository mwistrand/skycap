package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCompleteSuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Verify headers.
		if r.Header.Get("x-api-key") != "test-key" {
			t.Errorf("api key = %q, want %q", r.Header.Get("x-api-key"), "test-key")
		}
		if r.Header.Get("anthropic-version") != AnthropicVersion {
			t.Errorf("version = %q, want %q", r.Header.Get("anthropic-version"), AnthropicVersion)
		}

		resp := map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": "Hello from Claude"},
			},
		}
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewClient("test-key", "test-model")
	client.baseURL = server.URL

	text, err := client.Complete(context.Background(), CompletionRequest{
		MaxTokens: 100,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if text != "Hello from Claude" {
		t.Errorf("text = %q, want %q", text, "Hello from Claude")
	}
}

func TestCompleteUnauthorized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{
				"type":    "authentication_error",
				"message": "invalid x-api-key",
			},
		})
	}))
	defer server.Close()

	client := NewClient("bad-key", "")
	client.baseURL = server.URL

	_, err := client.Complete(context.Background(), CompletionRequest{
		MaxTokens: 100,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected error")
	}
	apiErr, ok := err.(*APIError)
	if !ok {
		t.Fatalf("expected *APIError, got %T", err)
	}
	if apiErr.StatusCode != 401 {
		t.Errorf("StatusCode = %d, want 401", apiErr.StatusCode)
	}
}

func TestCompleteRateLimited(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(429)
		json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{
				"type":    "rate_limit_error",
				"message": "too many requests",
			},
		})
	}))
	defer server.Close()

	client := NewClient("test-key", "")
	client.baseURL = server.URL

	_, err := client.Complete(context.Background(), CompletionRequest{
		MaxTokens: 100,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected error")
	}
	apiErr, ok := err.(*APIError)
	if !ok {
		t.Fatalf("expected *APIError, got %T", err)
	}
	if apiErr.StatusCode != 429 {
		t.Errorf("StatusCode = %d, want 429", apiErr.StatusCode)
	}
	if !apiErr.IsRetryable() {
		t.Error("429 should be retryable")
	}
}

func TestValidate(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		resp := map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": "pong"},
			},
		}
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewClient("test-key", "")
	client.baseURL = server.URL

	if err := client.Validate(context.Background()); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if !called {
		t.Error("expected server to be called")
	}
}

func TestAnthropicListModels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("method = %q, want GET", r.Method)
		}
		if r.Header.Get("x-api-key") != "test-key" {
			t.Errorf("api key = %q, want test-key", r.Header.Get("x-api-key"))
		}

		json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"id": "claude-opus-4-6", "display_name": "Claude Opus 4.6", "capabilities": map[string]any{"effort": map[string]any{"supported": true, "low": map[string]bool{"supported": true}, "medium": map[string]bool{"supported": true}, "high": map[string]bool{"supported": true}, "max": map[string]bool{"supported": true}, "xhigh": map[string]bool{"supported": false}}}},
				{"id": "claude-sonnet-4-6", "display_name": "Claude Sonnet 4.6"},
			},
		})
	}))
	defer server.Close()

	client := NewClient("test-key", "")
	client.modelsURL = server.URL

	models, err := client.ListModels(context.Background())
	if err != nil {
		t.Fatalf("ListModels: %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("models = %d, want 2", len(models))
	}
	if models[0].ID != "claude-opus-4-6" {
		t.Errorf("models[0].ID = %q, want claude-opus-4-6", models[0].ID)
	}
	if models[0].Name != "Claude Opus 4.6" {
		t.Errorf("models[0].Name = %q, want Claude Opus 4.6", models[0].Name)
	}
	want := []string{"", "low", "medium", "high", "max"}
	if len(models[0].SupportedReasoningEfforts) != len(want) {
		t.Fatalf("efforts = %+v", models[0].SupportedReasoningEfforts)
	}
	for i, effort := range want {
		if models[0].SupportedReasoningEfforts[i].Effort != effort {
			t.Fatalf("effort[%d] = %+v", i, models[0].SupportedReasoningEfforts[i])
		}
	}
	if len(models[1].SupportedReasoningEfforts) != 0 {
		t.Fatal("offered effort without model capabilities")
	}
}

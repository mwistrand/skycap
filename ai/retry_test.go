package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestRetrySucceedsAfterTransientErrors(t *testing.T) {
	var attempts atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		if n <= 2 {
			w.WriteHeader(429)
			json.NewEncoder(w).Encode(map[string]any{
				"error": map[string]any{"type": "rate_limit_error", "message": "slow down"},
			})
			return
		}
		// 3rd attempt succeeds.
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"ok\"}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer server.Close()

	client := NewClient("test-key", "")
	client.baseURL = server.URL

	cfg := RetryConfig{MaxAttempts: 3, BaseDelay: 10 * time.Millisecond}
	ch, err := streamWithRetryGeneric(context.Background(), client, CompletionRequest{
		MaxTokens: 100,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	}, cfg)
	if err != nil {
		t.Fatalf("streamWithRetry: %v", err)
	}

	var text string
	for chunk := range ch {
		if chunk.Type == "content_block_delta" {
			text += chunk.Delta
		}
	}
	if text != "ok" {
		t.Errorf("text = %q, want %q", text, "ok")
	}
	if attempts.Load() != 3 {
		t.Errorf("attempts = %d, want 3", attempts.Load())
	}
}

func TestRetryExhausted(t *testing.T) {
	var attempts atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(429)
		json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{"type": "rate_limit_error", "message": "slow down"},
		})
	}))
	defer server.Close()

	client := NewClient("test-key", "")
	client.baseURL = server.URL

	cfg := RetryConfig{MaxAttempts: 3, BaseDelay: 10 * time.Millisecond}
	_, err := streamWithRetryGeneric(context.Background(), client, CompletionRequest{
		MaxTokens: 100,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	}, cfg)
	if err == nil {
		t.Fatal("expected error after exhausting retries")
	}
	if attempts.Load() != 3 {
		t.Errorf("attempts = %d, want 3", attempts.Load())
	}
}

func TestRetryNoRetryOn401(t *testing.T) {
	var attempts atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(401)
		json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{"type": "authentication_error", "message": "bad key"},
		})
	}))
	defer server.Close()

	client := NewClient("bad-key", "")
	client.baseURL = server.URL

	cfg := RetryConfig{MaxAttempts: 3, BaseDelay: 10 * time.Millisecond}
	_, err := streamWithRetryGeneric(context.Background(), client, CompletionRequest{
		MaxTokens: 100,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	}, cfg)
	if err == nil {
		t.Fatal("expected error")
	}
	if attempts.Load() != 1 {
		t.Errorf("attempts = %d, want 1 (no retry on 401)", attempts.Load())
	}
}

// TestRetryMidStreamRecoversBeforeCommit guards the mid-stream retry
// path. The pre-fix StreamWithRetry only retried HTTP setup errors; an
// `event: error` event arriving on a successfully-opened stream was
// forwarded as a fatal chunk and surfaced to the user. The fix retries
// such errors so long as no content has been delivered, so a transient
// "overloaded" mid-stream becomes invisible to the caller.
func TestRetryMidStreamRecoversBeforeCommit(t *testing.T) {
	var attempts atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		if n == 1 {
			// First attempt opens the stream cleanly but immediately
			// reports a server-side overload — pre-fix this leaked to
			// the user as "✗ overloaded_error: ...".
			w.Write([]byte("event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"server overloaded\"}}\n\n"))
			return
		}
		w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"recovered\"}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer server.Close()

	client := NewClient("test-key", "")
	client.baseURL = server.URL

	cfg := RetryConfig{MaxAttempts: 3, BaseDelay: 5 * time.Millisecond}
	ch, err := streamWithRetryGeneric(context.Background(), client, CompletionRequest{
		MaxTokens: 100,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	}, cfg)
	if err != nil {
		t.Fatalf("streamWithRetryGeneric: %v", err)
	}

	var text string
	var sawError bool
	for chunk := range ch {
		switch chunk.Type {
		case "content_block_delta":
			text += chunk.Delta
		case "error":
			sawError = true
		}
	}

	if sawError {
		t.Error("retryable mid-stream error must not leak to the consumer once a retry succeeds")
	}
	if text != "recovered" {
		t.Errorf("text = %q, want %q", text, "recovered")
	}
	if got := attempts.Load(); got != 2 {
		t.Errorf("attempts = %d, want 2", got)
	}
}

// TestRetryMidStreamRecoversOnTypeOnlyError verifies that a transient
// error carrying only a "type" (no "message") still triggers a retry.
// Classification keys on the structured ErrorType, so a missing message
// must not change the decision.
func TestRetryMidStreamRecoversOnTypeOnlyError(t *testing.T) {
	var attempts atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		if n == 1 {
			w.Write([]byte("event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\"}}\n\n"))
			return
		}
		w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"recovered\"}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer server.Close()

	client := NewClient("test-key", "")
	client.baseURL = server.URL

	cfg := RetryConfig{MaxAttempts: 3, BaseDelay: 5 * time.Millisecond}
	ch, err := streamWithRetryGeneric(context.Background(), client, CompletionRequest{
		MaxTokens: 100,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	}, cfg)
	if err != nil {
		t.Fatalf("streamWithRetryGeneric: %v", err)
	}

	var text string
	var sawError bool
	for chunk := range ch {
		switch chunk.Type {
		case "content_block_delta":
			text += chunk.Delta
		case "error":
			sawError = true
		}
	}

	if sawError {
		t.Error("message-less retryable error must not leak to the consumer once a retry succeeds")
	}
	if text != "recovered" {
		t.Errorf("text = %q, want %q", text, "recovered")
	}
	if got := attempts.Load(); got != 2 {
		t.Errorf("attempts = %d, want 2", got)
	}
}

// TestRetryMidStreamPassesThroughAfterCommit verifies that an error
// arriving after content has been delivered is not retried — a
// reconnect would produce contradictory or duplicated output that the
// user has already seen.
func TestRetryMidStreamPassesThroughAfterCommit(t *testing.T) {
	var attempts atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"partial\"}}\n\nevent: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"dropped\"}}\n\n"))
	}))
	defer server.Close()

	client := NewClient("test-key", "")
	client.baseURL = server.URL

	cfg := RetryConfig{MaxAttempts: 3, BaseDelay: 5 * time.Millisecond}
	ch, err := streamWithRetryGeneric(context.Background(), client, CompletionRequest{
		MaxTokens: 100,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	}, cfg)
	if err != nil {
		t.Fatalf("streamWithRetryGeneric: %v", err)
	}

	var text string
	var sawError bool
	for chunk := range ch {
		switch chunk.Type {
		case "content_block_delta":
			text += chunk.Delta
		case "error":
			sawError = true
		}
	}

	if !sawError {
		t.Error("error after committed content must reach the consumer")
	}
	if text != "partial" {
		t.Errorf("text = %q, want %q", text, "partial")
	}
	if got := attempts.Load(); got != 1 {
		t.Errorf("attempts = %d, want 1 (no retry after committed content)", got)
	}
}

// TestRetryMidStreamNonRetryableErrorPassesThrough verifies that
// terminal mid-stream errors (e.g. invalid_request_error) are not
// retried even before any content is committed. Retrying a 400-shaped
// failure wastes the attempt budget and delays the user-visible error.
func TestRetryMidStreamNonRetryableErrorPassesThrough(t *testing.T) {
	var attempts atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		w.Write([]byte("event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"invalid_request_error\",\"message\":\"context too long\"}}\n\n"))
	}))
	defer server.Close()

	client := NewClient("test-key", "")
	client.baseURL = server.URL

	cfg := RetryConfig{MaxAttempts: 3, BaseDelay: 5 * time.Millisecond}
	ch, err := streamWithRetryGeneric(context.Background(), client, CompletionRequest{
		MaxTokens: 100,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	}, cfg)
	if err != nil {
		t.Fatalf("streamWithRetryGeneric: %v", err)
	}

	var sawError bool
	for chunk := range ch {
		if chunk.Type == "error" {
			sawError = true
		}
	}
	if !sawError {
		t.Error("non-retryable error must reach the consumer")
	}
	if got := attempts.Load(); got != 1 {
		t.Errorf("attempts = %d, want 1 (no retry on non-retryable error)", got)
	}
}

// TestRetryBackoffHasJitter guards backoff jitter. Synchronized clients
// that all retried in lockstep (1s, 2s, 4s, ...) reinforced the same
// upstream pressure they were retrying against; with full jitter the
// same waits land in a band rather than at the same instant.
func TestRetryBackoffHasJitter(t *testing.T) {
	const base = 100 * time.Millisecond
	cfg := RetryConfig{BaseDelay: base}

	seen := make(map[time.Duration]struct{})
	for i := 0; i < 20; i++ {
		start := time.Now()
		if err := sleepBackoff(context.Background(), cfg, 0); err != nil {
			t.Fatalf("sleepBackoff: %v", err)
		}
		elapsed := time.Since(start)
		// For attemptIdx=0 the formula is base + rand[0, base).
		if elapsed < base || elapsed >= 2*base+50*time.Millisecond {
			t.Errorf("elapsed = %v, want in [%v, %v)", elapsed, base, 2*base)
		}
		// Bucket to ms to absorb scheduler noise.
		seen[elapsed.Truncate(5*time.Millisecond)] = struct{}{}
	}
	if len(seen) < 3 {
		t.Errorf("backoff appears non-jittered: only %d distinct delays in 20 runs", len(seen))
	}
}

func TestRetryNoRetryOn400(t *testing.T) {
	var attempts atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(400)
		json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{"type": "invalid_request_error", "message": "context too long"},
		})
	}))
	defer server.Close()

	client := NewClient("test-key", "")
	client.baseURL = server.URL

	cfg := RetryConfig{MaxAttempts: 3, BaseDelay: 10 * time.Millisecond}
	_, err := streamWithRetryGeneric(context.Background(), client, CompletionRequest{
		MaxTokens: 100,
		Messages:  []Message{{Role: "user", Content: "hi"}},
	}, cfg)
	if err == nil {
		t.Fatal("expected error")
	}
	if attempts.Load() != 1 {
		t.Errorf("attempts = %d, want 1 (no retry on 400)", attempts.Load())
	}
}

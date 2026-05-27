package ai

import (
	"context"
	"errors"
	"math/rand/v2"
	"strings"
	"time"
)

// RetryConfig controls retry behavior.
type RetryConfig struct {
	MaxAttempts int
	BaseDelay   time.Duration
}

// DefaultRetryConfig is the default retry configuration: 3 attempts, 1s base delay.
var DefaultRetryConfig = RetryConfig{
	MaxAttempts: 3,
	BaseDelay:   1 * time.Second,
}

// retryable is implemented by API error types that know whether they can be retried.
type retryable interface {
	IsRetryable() bool
}

// StreamWithRetry wraps Stream with exponential backoff for retryable
// errors. Retries cover both pre-stream failures (HTTP 429/5xx before
// the SSE stream begins) and mid-stream `event: error` events that
// arrive before any content has been delivered to the caller. Once
// content has been emitted, further errors pass through — a duplicate
// stream would contradict or duplicate output already shown to the
// user. 400 / 401 / other non-retryable HTTP errors fail fast.
func (c *Client) StreamWithRetry(ctx context.Context, req CompletionRequest) (<-chan StreamChunk, error) {
	return streamWithRetryGeneric(ctx, c, req, DefaultRetryConfig)
}

// streamWithRetryGeneric implements pre- and mid-stream retry logic for
// any Provider. See StreamWithRetry for semantics.
func streamWithRetryGeneric(ctx context.Context, p Provider, req CompletionRequest, cfg RetryConfig) (<-chan StreamChunk, error) {
	ch, attempts, err := dialWithBackoff(ctx, p, req, cfg, 0)
	if err != nil {
		return nil, err
	}

	out := make(chan StreamChunk, 64)
	go relayWithMidStreamRetry(ctx, p, req, cfg, attempts, ch, out)
	return out, nil
}

// dialWithBackoff calls p.Stream until it succeeds, the attempt budget
// is exhausted, the context is cancelled, or a non-retryable error is
// returned. `priorAttempts` is the number of attempts already consumed
// by an earlier mid-stream retry; the function never exceeds
// cfg.MaxAttempts in total. Returns the channel, the updated attempt
// count, and any final error.
func dialWithBackoff(ctx context.Context, p Provider, req CompletionRequest, cfg RetryConfig, priorAttempts int) (<-chan StreamChunk, int, error) {
	attempts := priorAttempts
	var lastErr error
	for attempts < cfg.MaxAttempts {
		if attempts > priorAttempts || priorAttempts > 0 {
			// Sleep before any attempt that follows a prior failure,
			// including the first attempt in a mid-stream retry chain.
			if err := sleepBackoff(ctx, cfg, attempts-1); err != nil {
				return nil, attempts, err
			}
		}
		ch, err := p.Stream(ctx, req)
		attempts++
		if err == nil {
			return ch, attempts, nil
		}
		var r retryable
		if errors.As(err, &r) && !r.IsRetryable() {
			return nil, attempts, err
		}
		lastErr = err
	}
	return nil, attempts, lastErr
}

// sleepBackoff waits for an exponentially-growing delay with full
// jitter — the formula is `base*2^attemptIdx + rand[0, base)`. Jitter
// de-correlates synchronized clients; without it several machines
// hitting a 429 at the same instant would retry in lockstep.
func sleepBackoff(ctx context.Context, cfg RetryConfig, attemptIdx int) error {
	if attemptIdx < 0 {
		attemptIdx = 0
	}
	delay := cfg.BaseDelay << attemptIdx
	if cfg.BaseDelay > 0 {
		delay += time.Duration(rand.Int64N(int64(cfg.BaseDelay)))
	}
	if delay <= 0 {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(delay):
		return nil
	}
}

// relayWithMidStreamRetry forwards chunks from the provider's channel
// to the caller's, transparently reconnecting on a retryable error
// chunk that arrives before any content has been committed. Once any
// content_block_delta or tool_use has been emitted, the stream is
// "committed" and further errors pass through — retrying would produce
// duplicate or contradictory output the user has already seen.
func relayWithMidStreamRetry(ctx context.Context, p Provider, req CompletionRequest, cfg RetryConfig, attempts int, ch <-chan StreamChunk, out chan<- StreamChunk) {
	defer close(out)
	var committed bool

	for {
		select {
		case <-ctx.Done():
			return
		case chunk, ok := <-ch:
			if !ok {
				return
			}

			if chunk.Type == "error" && !committed && attempts < cfg.MaxAttempts && isRetryableStreamError(chunk.Error) {
				newCh, newAttempts, err := dialWithBackoff(ctx, p, req, cfg, attempts)
				attempts = newAttempts
				if err != nil {
					// Retry budget exhausted, ctx cancelled, or a
					// non-retryable error during re-dial. Surface the
					// original mid-stream error so the user sees the
					// most informative message.
					sendOrCancel(ctx, out, chunk)
					return
				}
				ch = newCh
				continue
			}

			if chunk.Type == "content_block_delta" || chunk.Type == "tool_use" {
				committed = true
			}

			if !sendOrCancel(ctx, out, chunk) {
				return
			}

			if chunk.Type == "error" {
				return
			}
		}
	}
}

// sendOrCancel attempts to forward chunk; returns false if ctx is
// cancelled before the send completes.
func sendOrCancel(ctx context.Context, out chan<- StreamChunk, chunk StreamChunk) bool {
	select {
	case out <- chunk:
		return true
	case <-ctx.Done():
		return false
	}
}

// isRetryableStreamError reports whether a `Type:"error"` chunk's
// message indicates a transient server condition. The chunk's Error
// string is formatted as "<type>: <message>" by sse.go's error path,
// so we match on the type prefix and stay conservative — unknown error
// types are treated as terminal to avoid masking real failures with
// silent retries.
func isRetryableStreamError(msg string) bool {
	retryablePrefixes := []string{
		"overloaded_error:",
		"rate_limit_error:",
		"api_error:",
		"internal_server_error:",
	}
	for _, prefix := range retryablePrefixes {
		if strings.HasPrefix(msg, prefix) {
			return true
		}
	}
	return false
}

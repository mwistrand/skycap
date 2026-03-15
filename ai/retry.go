package ai

import (
	"context"
	"errors"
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

// StreamWithRetry wraps Stream with exponential backoff for retryable errors.
// Retries on 429 and 5xx; fails immediately on 400, 401, and other non-retryable errors.
func (c *Client) StreamWithRetry(ctx context.Context, req CompletionRequest) (<-chan StreamChunk, error) {
	return streamWithRetryGeneric(ctx, c, req, DefaultRetryConfig)
}

// streamWithRetryGeneric implements retry logic for any Provider.
func streamWithRetryGeneric(ctx context.Context, p Provider, req CompletionRequest, cfg RetryConfig) (<-chan StreamChunk, error) {
	var lastErr error

	for attempt := range cfg.MaxAttempts {
		ch, err := p.Stream(ctx, req)
		if err == nil {
			return ch, nil
		}

		var r retryable
		if errors.As(err, &r) && !r.IsRetryable() {
			return nil, err
		}

		lastErr = err

		// Don't sleep after the last attempt.
		if attempt < cfg.MaxAttempts-1 {
			delay := cfg.BaseDelay * (1 << attempt) // 1s, 2s, 4s
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(delay):
			}
		}
	}

	return nil, lastErr
}

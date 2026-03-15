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

// StreamWithRetry wraps Stream with exponential backoff for retryable errors.
// Retries on 429 and 5xx; fails immediately on 400, 401, and other non-retryable errors.
func (c *Client) StreamWithRetry(ctx context.Context, req CompletionRequest) (<-chan StreamChunk, error) {
	return c.streamWithRetry(ctx, req, DefaultRetryConfig)
}

func (c *Client) streamWithRetry(ctx context.Context, req CompletionRequest, cfg RetryConfig) (<-chan StreamChunk, error) {
	var lastErr error

	for attempt := range cfg.MaxAttempts {
		ch, err := c.Stream(ctx, req)
		if err == nil {
			return ch, nil
		}

		var apiErr *APIError
		if errors.As(err, &apiErr) && !apiErr.IsRetryable() {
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

package ai

import "context"

// Provider is the interface that all AI backends must implement.
type Provider interface {
	Complete(ctx context.Context, req CompletionRequest) (string, error)
	Stream(ctx context.Context, req CompletionRequest) (<-chan StreamChunk, error)
	StreamWithRetry(ctx context.Context, req CompletionRequest) (<-chan StreamChunk, error)
	Validate(ctx context.Context) error
}

package ai

import "context"

// ModelInfo describes an available model from a provider.
type ModelInfo struct {
	ID   string // model identifier used in API requests
	Name string // human-friendly display name (may equal ID)
}

// Provider is the interface that all AI backends must implement.
type Provider interface {
	Complete(ctx context.Context, req CompletionRequest) (string, error)
	Stream(ctx context.Context, req CompletionRequest) (<-chan StreamChunk, error)
	StreamWithRetry(ctx context.Context, req CompletionRequest) (<-chan StreamChunk, error)
	Validate(ctx context.Context) error
	ListModels(ctx context.Context) ([]ModelInfo, error)
}

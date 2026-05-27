package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// Stream sends a streaming request to the Ollama API and returns a channel of parsed chunks.
func (c *OllamaClient) Stream(ctx context.Context, req CompletionRequest) (<-chan StreamChunk, error) {
	req.Stream = true

	oaiReq := toOpenAICompatRequest(req, c.model)
	oaiReq.StreamOptions = &openAIStreamOptions{IncludeUsage: true}

	body, err := json.Marshal(oaiReq)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", c.endpoint(), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	c.setHeaders(httpReq)

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("cannot connect to Ollama at %s: %w", c.baseURL, err)
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		return nil, parseOllamaError(resp)
	}

	ch := make(chan StreamChunk, 64)

	go func() {
		defer close(ch)
		defer resp.Body.Close()

		parser := NewOpenAISSEParser()
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64<<10), maxSSELineSize)

		for scanner.Scan() {
			line := scanner.Text()
			chunks, done := parser.Parse(line)
			for _, chunk := range chunks {
				// Ctx-aware send. Without this, a dropped consumer
				// blocks forever on a full buffered channel, pinning
				// the goroutine and the underlying HTTP connection.
				select {
				case ch <- chunk:
				case <-ctx.Done():
					return
				}
			}
			if done {
				return
			}
		}
		if err := scanner.Err(); err != nil {
			select {
			case ch <- StreamChunk{Type: "error", Error: fmt.Sprintf("stream read failed: %v", err)}:
			case <-ctx.Done():
			}
		}
	}()

	return ch, nil
}

// StreamWithRetry wraps Stream with exponential backoff for retryable errors.
func (c *OllamaClient) StreamWithRetry(ctx context.Context, req CompletionRequest) (<-chan StreamChunk, error) {
	return streamWithRetryGeneric(ctx, c, req, DefaultRetryConfig)
}

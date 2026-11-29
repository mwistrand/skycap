package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// maxSSELineSize is the largest SSE line we accept from any provider.
// The default bufio.Scanner cap is 64 KB, which is smaller than a long
// input_json_delta or a provider that batches content into a single
// SSE event — exceeding 64 KB silently truncates the stream. 4 MB is
// well above any expected single-event payload while still bounding
// the memory a hostile or buggy server can force us to allocate.
const maxSSELineSize = 4 << 20

// Stream sends a streaming request and returns a channel of parsed chunks.
// The channel is closed when the stream ends or the context is cancelled.
func (c *Client) Stream(ctx context.Context, req CompletionRequest) (<-chan StreamChunk, error) {
	req.Stream = true
	if req.Model == "" {
		req.Model = c.model
	}

	body, err := json.Marshal(toAnthropicRequest(req))
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", c.baseURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	c.setHeaders(httpReq)

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("send request: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		return nil, parseAPIError(resp)
	}

	ch := make(chan StreamChunk, 64)

	go func() {
		defer close(ch)
		defer resp.Body.Close()

		parser := NewSSEParser()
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
		// Surface a non-EOF read error so the user sees why their
		// stream ended instead of an empty assistant message.
		if err := scanner.Err(); err != nil {
			select {
			case ch <- StreamChunk{Type: "error", Error: fmt.Sprintf("stream read failed: %v", err)}:
			case <-ctx.Done():
			}
		}
	}()

	return ch, nil
}

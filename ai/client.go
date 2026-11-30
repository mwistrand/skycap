package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/mwistrand/skycap/internal/httpclient"
)

const (
	DefaultModel     = "claude-opus-4-6"
	DefaultBaseURL   = "https://api.anthropic.com/v1/messages"
	AnthropicVersion = "2023-06-01"
)

// Compile-time check that Client satisfies Provider.
var _ Provider = (*Client)(nil)

// Client wraps the Anthropic Messages API.
type Client struct {
	apiKey     string
	model      string
	baseURL    string
	modelsURL  string
	httpClient *http.Client
}

// NewClient creates a new Anthropic API client.
func NewClient(apiKey, model string) *Client {
	if model == "" {
		model = DefaultModel
	}
	return &Client{
		apiKey:    apiKey,
		model:     model,
		baseURL:   DefaultBaseURL,
		modelsURL: "https://api.anthropic.com/v1/models?limit=100",
		httpClient: &http.Client{
			CheckRedirect: httpclient.SameOriginRedirect,
			Transport: &http.Transport{
				DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
				ResponseHeaderTimeout: 30 * time.Second,
			},
		},
	}
}

// Message represents a single conversation turn.
type Message struct {
	Role    string `json:"role"` // "user" | "assistant"
	Content string `json:"content"`
}

// ToolDefinition defines a tool the model can call.
type ToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"input_schema"`
}

// CompletionRequest is the request body for the Messages API.
type CompletionRequest struct {
	ReasoningEffort string           `json:"-"` // mapped to each provider's request format
	Model           string           `json:"model"`
	MaxTokens       int              `json:"max_tokens"`
	System          string           `json:"system,omitempty"`
	Messages        []Message        `json:"messages"`
	Tools           []ToolDefinition `json:"tools,omitempty"`
	Stream          bool             `json:"stream"`
}

type anthropicRequest struct {
	CompletionRequest
	OutputConfig map[string]string `json:"output_config,omitempty"`
}

func toAnthropicRequest(req CompletionRequest) anthropicRequest {
	result := anthropicRequest{CompletionRequest: req}
	if req.ReasoningEffort != "" {
		result.OutputConfig = map[string]string{"effort": req.ReasoningEffort}
	}
	return result
}

// StreamChunk represents a parsed SSE event from the streaming API.
type StreamChunk struct {
	Type         string       // "content_block_delta" | "tool_use" | "message_stop" | "usage" | "error"
	Delta        string       // text for content_block_delta
	ToolName     string       // tool name for tool_use
	ToolInput    string       // JSON input for tool_use
	ToolResult   chan<- error // optional acknowledgement after the tool is persisted
	OutputTokens int          // from message_delta usage
	Error        string       // human-readable error message
	ErrorType    string       // machine-readable error type (e.g. "overloaded_error"), used for retry classification
}

// Complete sends a non-streaming request and returns the full response text.
func (c *Client) Complete(ctx context.Context, req CompletionRequest) (string, error) {
	req.Stream = false
	if req.Model == "" {
		req.Model = c.model
	}

	body, err := json.Marshal(toAnthropicRequest(req))
	if err != nil {
		return "", fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", c.baseURL, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}
	c.setHeaders(httpReq)

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", parseAPIError(resp)
	}

	var result struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("decode response: %w", err)
	}

	for _, block := range result.Content {
		if block.Type == "text" {
			return block.Text, nil
		}
	}

	return "", fmt.Errorf("no text content in response")
}

// Validate tests the API key with a minimal request.
func (c *Client) Validate(ctx context.Context) error {
	_, err := c.Complete(ctx, CompletionRequest{
		Model:     c.model,
		MaxTokens: 16,
		Messages:  []Message{{Role: "user", Content: "ping"}},
	})
	return err
}

// ListModels fetches available models from the Anthropic API.
func (c *Client) ListModels(ctx context.Context) ([]ModelInfo, error) {
	httpReq, err := http.NewRequestWithContext(ctx, "GET", c.modelsURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	c.setHeaders(httpReq)

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, parseAPIError(resp)
	}

	var result struct {
		Data []struct {
			ID           string `json:"id"`
			DisplayName  string `json:"display_name"`
			Capabilities struct {
				Effort map[string]json.RawMessage `json:"effort"`
			} `json:"capabilities"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	models := make([]ModelInfo, len(result.Data))
	for i, m := range result.Data {
		name := m.DisplayName
		if name == "" {
			name = m.ID
		}
		models[i] = ModelInfo{ID: m.ID, Name: name}
		for _, effort := range []string{"low", "medium", "high", "xhigh", "max"} {
			var support struct{ Supported bool }
			if data := m.Capabilities.Effort[effort]; len(data) > 0 {
				if err := json.Unmarshal(data, &support); err != nil {
					return nil, fmt.Errorf("decode effort capability: %w", err)
				}
			}
			if support.Supported {
				models[i].SupportedReasoningEfforts = append(models[i].SupportedReasoningEfforts, ReasoningEffortOption{Effort: effort})
			}
		}
		if len(models[i].SupportedReasoningEfforts) > 0 {
			models[i].SupportedReasoningEfforts = append([]ReasoningEffortOption{{Description: "Provider default"}}, models[i].SupportedReasoningEfforts...)
		}
	}
	return models, nil
}

func (c *Client) setHeaders(req *http.Request) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", c.apiKey)
	req.Header.Set("anthropic-version", AnthropicVersion)
}

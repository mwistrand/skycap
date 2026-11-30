package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/mwistrand/skycap/internal/httpclient"
)

const (
	DefaultGeminiModel   = "gemini-2.5-flash"
	DefaultGeminiBaseURL = "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions"
)

// Compile-time check that GeminiClient satisfies Provider.
var _ Provider = (*GeminiClient)(nil)

// GeminiClient wraps the Google Gemini OpenAI-compatible API.
type GeminiClient struct {
	apiKey     string
	model      string
	baseURL    string
	modelsURL  string
	httpClient *http.Client
}

// NewGeminiClient creates a new Gemini API client.
func NewGeminiClient(apiKey, model string) *GeminiClient {
	if model == "" {
		model = DefaultGeminiModel
	}
	return &GeminiClient{
		apiKey:    apiKey,
		model:     model,
		baseURL:   DefaultGeminiBaseURL,
		modelsURL: "https://generativelanguage.googleapis.com/v1beta/models",
		httpClient: &http.Client{
			CheckRedirect: httpclient.SameOriginRedirect,
			Transport: &http.Transport{
				DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
				ResponseHeaderTimeout: 30 * time.Second,
			},
		},
	}
}

// Complete sends a non-streaming request and returns the full response text.
func (c *GeminiClient) Complete(ctx context.Context, req CompletionRequest) (string, error) {
	req.Stream = false

	oaiReq := toOpenAICompatRequest(req, c.model)
	body, err := json.Marshal(oaiReq)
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
		return "", parseGeminiError(resp)
	}

	var result struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("decode response: %w", err)
	}

	if len(result.Choices) > 0 {
		return result.Choices[0].Message.Content, nil
	}

	return "", fmt.Errorf("no choices in response")
}

// Validate tests the API key with a minimal request.
func (c *GeminiClient) Validate(ctx context.Context) error {
	_, err := c.Complete(ctx, CompletionRequest{
		Model:     c.model,
		MaxTokens: 16,
		Messages:  []Message{{Role: "user", Content: "ping"}},
	})
	return err
}

// ListModels fetches available models from the Gemini API. The native
// REST endpoint accepts the API key either as a `key` query parameter
// or in the `x-goog-api-key` header. We use the header form so the key
// never appears in URLs that downstream tooling (proxies, request logs,
// Go's own net/http error strings) treats as non-sensitive.
func (c *GeminiClient) ListModels(ctx context.Context) ([]ModelInfo, error) {
	httpReq, err := http.NewRequestWithContext(ctx, "GET", c.modelsURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	httpReq.Header.Set("x-goog-api-key", c.apiKey)

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, parseGeminiError(resp)
	}

	var result struct {
		Models []struct {
			Name        string `json:"name"`
			DisplayName string `json:"displayName"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	models := make([]ModelInfo, len(result.Models))
	for i, m := range result.Models {
		// Gemini returns "models/gemini-2.5-flash" — strip the prefix for the ID.
		id := m.Name
		if cut, ok := strings.CutPrefix(id, "models/"); ok {
			id = cut
		}
		name := m.DisplayName
		if name == "" {
			name = id
		}
		models[i] = ModelInfo{ID: id, Name: name}
		// shortcut: Gemini's model list omits thinking levels; update this catalog for new model families.
		var efforts []string
		switch strings.TrimSuffix(id, "-preview") {
		case "gemini-2.5-flash", "gemini-2.5-flash-lite":
			efforts = []string{"none", "low", "medium", "high"}
		case "gemini-2.5-pro", "gemini-3.1-pro", "gemini-4-argon", "gemini-3.8-flash":
			efforts = []string{"low", "medium", "high"}
		case "gemini-3-pro":
			efforts = []string{"low", "high"}
		case "gemini-3-flash", "gemini-3.1-flash-lite", "gemini-3.5-flash-lite", "gemini-3.6-flash":
			efforts = []string{"minimal", "low", "medium", "high"}
		case "gemini-4-neon", "gemini-4-hydrogen":
			efforts = []string{"low", "medium", "high", "xhigh"}
		}
		if len(efforts) > 0 {
			models[i].SupportedReasoningEfforts = []ReasoningEffortOption{{Description: "Provider default"}}
			for _, effort := range efforts {
				models[i].SupportedReasoningEfforts = append(models[i].SupportedReasoningEfforts, ReasoningEffortOption{Effort: effort})
			}
		}
	}
	return models, nil
}

func (c *GeminiClient) setHeaders(req *http.Request) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
}

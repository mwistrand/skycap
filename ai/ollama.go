package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/mwistrand/skycap/internal/httpclient"
)

const (
	DefaultOllamaModel   = "llama3.2"
	DefaultOllamaBaseURL = "http://localhost:11434"
)

// Compile-time check that OllamaClient satisfies Provider.
var _ Provider = (*OllamaClient)(nil)

// OllamaClient wraps the Ollama OpenAI-compatible API.
type OllamaClient struct {
	model      string
	baseURL    string
	httpClient *http.Client
}

// NewOllamaClient creates a new Ollama API client. The baseURL is
// validated and cleaned via sanitizeOllamaBaseURL: an unparseable URL or
// a scheme other than http/https falls back to DefaultOllamaBaseURL, and
// any userinfo in the URL is stripped before storage so embedded
// credentials never appear in error strings or logs.
func NewOllamaClient(model, baseURL string) *OllamaClient {
	if model == "" {
		model = DefaultOllamaModel
	}
	if baseURL == "" {
		baseURL = DefaultOllamaBaseURL
	}
	clean, err := sanitizeOllamaBaseURL(baseURL)
	if err != nil {
		// Never log the raw URL — it may carry credentials. The cleaned
		// value is empty on error, so the operator gets the rejection
		// reason without seeing the offending input echoed back.
		slog.Warn("invalid Ollama base URL; falling back to default", "reason", err.Error(), "fallback", DefaultOllamaBaseURL)
		clean = DefaultOllamaBaseURL
	}
	return &OllamaClient{
		model:   model,
		baseURL: clean,
		httpClient: &http.Client{
			CheckRedirect: httpclient.SameOriginRedirect,
			Transport: &http.Transport{
				DialContext:           (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
				ResponseHeaderTimeout: 120 * time.Second,
			},
		},
	}
}

// sanitizeOllamaBaseURL enforces the contract S2 calls out: only http
// and https are accepted (no file://, ftp://, javascript:, etc.), any
// userinfo segment is stripped so embedded credentials cannot reach
// error messages or logs, and trailing slashes are trimmed so endpoint
// concatenation does not produce double-slash paths that some servers
// reject. Returns ("", err) on rejection.
func sanitizeOllamaBaseURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("not a valid URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("scheme %q not allowed (only http or https)", u.Scheme)
	}
	if u.Host == "" {
		return "", errors.New("missing host")
	}
	u.User = nil
	// endpoint() appends "/v1/chat/completions" to the stored baseURL, so
	// any path/query a user pasted in (e.g. http://host:11434/v1) would
	// otherwise produce a doubled path and a silent 404. Keep origin only.
	u.Path = ""
	u.RawQuery = ""
	u.Fragment = ""
	return strings.TrimRight(u.String(), "/"), nil
}

func (c *OllamaClient) endpoint() string {
	return c.baseURL + "/v1/chat/completions"
}

// Complete sends a non-streaming request and returns the full response text.
func (c *OllamaClient) Complete(ctx context.Context, req CompletionRequest) (string, error) {
	req.Stream = false

	oaiReq := toOpenAICompatRequest(req, c.model)
	body, err := json.Marshal(oaiReq)
	if err != nil {
		return "", fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", c.endpoint(), bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}
	c.setHeaders(httpReq)

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("cannot connect to Ollama at %s: %w", c.baseURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", parseOllamaError(resp)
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

// Validate tests connectivity to the Ollama server with a minimal request.
func (c *OllamaClient) Validate(ctx context.Context) error {
	_, err := c.Complete(ctx, CompletionRequest{
		Model:     c.model,
		MaxTokens: 16,
		Messages:  []Message{{Role: "user", Content: "ping"}},
	})
	return err
}

// ListModels fetches available models from the local Ollama server.
func (c *OllamaClient) ListModels(ctx context.Context) ([]ModelInfo, error) {
	url := c.baseURL + "/api/tags"

	httpReq, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("cannot connect to Ollama at %s: %w", c.baseURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, parseOllamaError(resp)
	}

	var result struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	models := make([]ModelInfo, len(result.Models))
	for i, m := range result.Models {
		models[i] = ModelInfo{ID: m.Name, Name: m.Name}
		if err := c.loadReasoningEfforts(ctx, &models[i]); err != nil {
			return nil, err
		}
	}
	return models, nil
}

func (c *OllamaClient) loadReasoningEfforts(ctx context.Context, model *ModelInfo) error {
	body, err := json.Marshal(map[string]string{"model": model.ID})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.baseURL+"/api/show", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("load thinking controls for %s: %w", model.ID, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return parseOllamaError(resp)
	}
	var result struct {
		Thinking struct {
			Values  []json.RawMessage `json:"values"`
			Default json.RawMessage   `json:"default"`
		} `json:"thinking"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return fmt.Errorf("decode thinking controls: %w", err)
	}
	if len(result.Thinking.Values) == 1 && string(result.Thinking.Values[0]) == "false" {
		return nil
	}
	toEffort := func(raw json.RawMessage) (string, error) {
		switch string(raw) {
		case "true":
			return "high", nil
		case "false":
			return "none", nil
		case "", "null":
			return "", nil
		}
		var effort string
		err := json.Unmarshal(raw, &effort)
		return effort, err
	}
	for _, value := range result.Thinking.Values {
		effort, err := toEffort(value)
		if err != nil {
			return fmt.Errorf("decode thinking level: %w", err)
		}
		if effort != "" {
			model.SupportedReasoningEfforts = append(model.SupportedReasoningEfforts, ReasoningEffortOption{Effort: effort})
		}
	}
	model.DefaultReasoningEffort, err = toEffort(result.Thinking.Default)
	return err
}

func (c *OllamaClient) setHeaders(req *http.Request) {
	req.Header.Set("Content-Type", "application/json")
}

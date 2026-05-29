package ai

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// OllamaError represents an error response from the Ollama API.
type OllamaError struct {
	StatusCode int
	Type       string `json:"type"`
	Message    string `json:"message"`
}

func (e *OllamaError) Error() string {
	return fmt.Sprintf("ollama api: %d %s: %s", e.StatusCode, e.Type, e.Message)
}

// IsRetryable returns true for errors that may succeed on retry (429, 5xx).
func (e *OllamaError) IsRetryable() bool {
	return e.StatusCode == 429 || e.StatusCode >= 500
}

// parseOllamaError reads the response body and returns a structured OllamaError.
func parseOllamaError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodySize))

	ollamaErr := &OllamaError{StatusCode: resp.StatusCode}

	var envelope struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil && envelope.Error.Message != "" {
		ollamaErr.Type = envelope.Error.Type
		ollamaErr.Message = truncateForErrorMessage(envelope.Error.Message)
	} else {
		ollamaErr.Type = http.StatusText(resp.StatusCode)
		ollamaErr.Message = truncateForErrorMessage(string(body))
	}

	return ollamaErr
}

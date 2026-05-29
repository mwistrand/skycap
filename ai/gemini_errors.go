package ai

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// GeminiError represents an error response from the Gemini API.
type GeminiError struct {
	StatusCode int
	Type       string `json:"type"`
	Message    string `json:"message"`
}

func (e *GeminiError) Error() string {
	return fmt.Sprintf("gemini api: %d %s: %s", e.StatusCode, e.Type, e.Message)
}

// IsRetryable returns true for errors that may succeed on retry (429, 5xx).
func (e *GeminiError) IsRetryable() bool {
	return e.StatusCode == 429 || e.StatusCode >= 500
}

// parseGeminiError reads the response body and returns a structured GeminiError.
func parseGeminiError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodySize))

	geminiErr := &GeminiError{StatusCode: resp.StatusCode}

	var envelope struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil && envelope.Error.Message != "" {
		geminiErr.Type = envelope.Error.Type
		geminiErr.Message = truncateForErrorMessage(envelope.Error.Message)
	} else {
		geminiErr.Type = http.StatusText(resp.StatusCode)
		geminiErr.Message = truncateForErrorMessage(string(body))
	}

	return geminiErr
}

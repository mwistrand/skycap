package ai

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// OpenAIError represents an error response from the OpenAI API.
type OpenAIError struct {
	StatusCode int
	Type       string `json:"type"`
	Message    string `json:"message"`
}

func (e *OpenAIError) Error() string {
	return fmt.Sprintf("openai api: %d %s: %s", e.StatusCode, e.Type, e.Message)
}

// IsRetryable returns true for errors that may succeed on retry (429, 5xx).
func (e *OpenAIError) IsRetryable() bool {
	return e.StatusCode == 429 || e.StatusCode >= 500
}

// parseOpenAIError reads the response body and returns a structured OpenAIError.
func parseOpenAIError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodySize))

	oaiErr := &OpenAIError{StatusCode: resp.StatusCode}

	var envelope struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil && envelope.Error.Message != "" {
		oaiErr.Type = envelope.Error.Type
		oaiErr.Message = truncateForErrorMessage(envelope.Error.Message)
	} else {
		oaiErr.Type = http.StatusText(resp.StatusCode)
		oaiErr.Message = truncateForErrorMessage(string(body))
	}

	return oaiErr
}

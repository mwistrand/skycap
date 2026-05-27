package ai

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// maxErrorBodySize bounds how much of an error response body we read
// into memory before formatting an error. A misbehaving upstream or
// MITM proxy that streams gigabytes of garbage as a 500 body would
// otherwise inflate the process — 1 MB is far beyond any real error
// payload and small enough to be a non-event.
const maxErrorBodySize = 1 << 20

// APIError represents an error response from the Anthropic API.
type APIError struct {
	StatusCode int
	Type       string `json:"type"`
	Message    string `json:"message"`
}

func (e *APIError) Error() string {
	return fmt.Sprintf("anthropic api: %d %s: %s", e.StatusCode, e.Type, e.Message)
}

// IsRetryable returns true for errors that may succeed on retry (429, 5xx).
func (e *APIError) IsRetryable() bool {
	return e.StatusCode == 429 || e.StatusCode >= 500
}

// parseAPIError reads the response body and returns a structured APIError.
func parseAPIError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodySize))

	apiErr := &APIError{StatusCode: resp.StatusCode}

	// Try to parse structured error from body.
	var envelope struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil && envelope.Error.Type != "" {
		apiErr.Type = envelope.Error.Type
		apiErr.Message = envelope.Error.Message
	} else {
		apiErr.Type = http.StatusText(resp.StatusCode)
		apiErr.Message = string(body)
	}

	return apiErr
}

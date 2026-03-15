package ai

import (
	"testing"
)

func TestAPIErrorFormat(t *testing.T) {
	err := &APIError{StatusCode: 401, Type: "authentication_error", Message: "invalid key"}
	got := err.Error()
	want := "anthropic api: 401 authentication_error: invalid key"
	if got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

func TestAPIErrorIsRetryable(t *testing.T) {
	tests := []struct {
		code     int
		expected bool
	}{
		{400, false},
		{401, false},
		{403, false},
		{429, true},
		{500, true},
		{502, true},
		{503, true},
	}

	for _, tt := range tests {
		err := &APIError{StatusCode: tt.code}
		if got := err.IsRetryable(); got != tt.expected {
			t.Errorf("IsRetryable(%d) = %v, want %v", tt.code, got, tt.expected)
		}
	}
}

package ai

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestAPIErrorFormat(t *testing.T) {
	err := &APIError{StatusCode: 401, Type: "authentication_error", Message: "invalid key"}
	got := err.Error()
	want := "anthropic api: 401 authentication_error: invalid key"
	if got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

// TestParseAPIError_TruncatesRawBody guards S4. parseAPIError reads up
// to 1 MB of an error response so the process can't be inflated, but
// the unparseable-body branch used to assign that entire byte slice to
// apiErr.Message — which then landed in slog and in chat as "✗ <err>".
// The display cap keeps a chatty (or adversarial) upstream from
// dominating logs while preserving enough body for diagnosis.
func TestParseAPIError_TruncatesRawBody(t *testing.T) {
	big := strings.Repeat("x", maxErrorMessageDisplay*4)
	resp := &http.Response{
		StatusCode: 502,
		Body:       io.NopCloser(bytes.NewBufferString(big)),
	}

	err := parseAPIError(resp)
	apiErr, ok := err.(*APIError)
	if !ok {
		t.Fatalf("error type = %T, want *APIError", err)
	}
	if len(apiErr.Message) > maxErrorMessageDisplay+len("…(truncated)") {
		t.Errorf("Message length = %d, want <= %d (truncation must apply to the raw-body branch)", len(apiErr.Message), maxErrorMessageDisplay+len("…(truncated)"))
	}
	if !strings.HasSuffix(apiErr.Message, "(truncated)") {
		t.Errorf("Message should end with truncation marker; got tail %q", tail(apiErr.Message, 32))
	}
}

// TestParseAPIError_TruncatesStructuredMessage guards the same cap on
// the structured-envelope branch — a provider that returns a giant
// JSON-wrapped message field would otherwise sneak past the raw-body
// fix and still bloat logs.
func TestParseAPIError_TruncatesStructuredMessage(t *testing.T) {
	bigMsg := strings.Repeat("y", maxErrorMessageDisplay*4)
	// Build the envelope by hand to avoid encoding/escaping concerns.
	body := `{"error":{"type":"invalid_request_error","message":"` + bigMsg + `"}}`
	resp := &http.Response{
		StatusCode: 400,
		Body:       io.NopCloser(strings.NewReader(body)),
	}

	err := parseAPIError(resp)
	apiErr := err.(*APIError)
	if len(apiErr.Message) > maxErrorMessageDisplay+len("…(truncated)") {
		t.Errorf("Message length = %d, want <= %d (truncation must also apply when the envelope parses cleanly)", len(apiErr.Message), maxErrorMessageDisplay+len("…(truncated)"))
	}
	if apiErr.Type != "invalid_request_error" {
		t.Errorf("Type = %q, want envelope-derived type to survive truncation", apiErr.Type)
	}
}

// TestParseAPIError_TruncatesOnRuneBoundary guards against mojibake when
// the cut at maxErrorMessageDisplay lands in the middle of a multi-byte
// UTF-8 rune. The body is padded so that byte 512 falls inside a 3-byte
// rune; a naive s[:512] slice would emit a mangled partial sequence
// before the marker. The result must remain valid UTF-8 and still carry
// the truncation marker.
func TestParseAPIError_TruncatesOnRuneBoundary(t *testing.T) {
	// "世" is a 3-byte rune. Place one so it straddles byte 512: 510
	// ASCII bytes, then the rune occupies bytes 510-512, so the cut at
	// 512 lands one byte into it.
	body := strings.Repeat("a", maxErrorMessageDisplay-2) + strings.Repeat("世", 100)
	resp := &http.Response{
		StatusCode: 502,
		Body:       io.NopCloser(strings.NewReader(body)),
	}

	err := parseAPIError(resp)
	apiErr := err.(*APIError)
	if !utf8.ValidString(apiErr.Message) {
		t.Errorf("Message is not valid UTF-8 after truncation: %q", tail(apiErr.Message, 16))
	}
	if !strings.HasSuffix(apiErr.Message, "…(truncated)") {
		t.Errorf("Message should end with truncation marker; got tail %q", tail(apiErr.Message, 32))
	}
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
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

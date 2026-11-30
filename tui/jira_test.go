package tui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestJiraCreateIssue(t *testing.T) {
	var receivedBody map[string]any
	var receivedAuth string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Errorf("method = %q, want POST", r.Method)
		}
		if !strings.HasSuffix(r.URL.Path, "/rest/api/3/issue") {
			t.Errorf("path = %q", r.URL.Path)
		}

		receivedAuth = r.Header.Get("Authorization")
		json.NewDecoder(r.Body).Decode(&receivedBody)

		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]string{
			"key": "SKY-42",
			"id":  "10042",
		})
	}))
	defer server.Close()

	client := NewJiraClient(server.URL, "user@test.com", "api-token")

	key, id, err := client.CreateIssue(context.Background(), "SKY", Story{
		Title:              "As a developer, I want to push stories",
		AcceptanceCriteria: "- Given X, when Y, then Z",
		StoryPoints:        "3",
		Priority:           "High",
	})

	if err != nil {
		t.Fatalf("CreateIssue: %v", err)
	}
	if key != "SKY-42" {
		t.Errorf("key = %q, want %q", key, "SKY-42")
	}
	if id != "10042" {
		t.Errorf("id = %q, want %q", id, "10042")
	}

	// Check auth header is Basic base64(email:token).
	if !strings.HasPrefix(receivedAuth, "Basic ") {
		t.Errorf("auth = %q, expected Basic prefix", receivedAuth)
	}

	// Check body structure.
	fields, _ := receivedBody["fields"].(map[string]any)
	if fields == nil {
		t.Fatal("expected fields in body")
	}
	summary, _ := fields["summary"].(string)
	if summary != "As a developer, I want to push stories" {
		t.Errorf("summary = %q", summary)
	}
}

func TestJiraUpdateIssue(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PUT" {
			t.Errorf("method = %q, want PUT", r.Method)
		}
		if !strings.HasSuffix(r.URL.Path, "/rest/api/3/issue/10042") {
			t.Errorf("path = %q", r.URL.Path)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client := NewJiraClient(server.URL, "user@test.com", "api-token")
	err := client.UpdateIssue(context.Background(), "10042", Story{Title: "Updated title"})
	if err != nil {
		t.Fatalf("UpdateIssue: %v", err)
	}
}

func TestJiraCreateIssueUnauthorized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"errorMessages":["not authorized"]}`))
	}))
	defer server.Close()

	client := NewJiraClient(server.URL, "bad@test.com", "bad-token")
	_, _, err := client.CreateIssue(context.Background(), "SKY", Story{Title: "test"})
	if err == nil {
		t.Fatal("expected error for 401")
	}
	if !strings.Contains(err.Error(), "401") {
		t.Errorf("error = %q, expected 401", err.Error())
	}
}

// TestJiraReadError_ScrubsEchoedAuthHeader guards S3. Some Jira 401
// paths echo the inbound request (including the Authorization header)
// in the error body. Without scrubbing, the basic-auth credential would
// land in a chat error and the slog stream.
func TestJiraReadError_ScrubsEchoedAuthHeader(t *testing.T) {
	const email = "user@example.com"
	const token = "supersecrettoken"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Echo the inbound auth header back — exactly the leak path the
		// audit calls out. Real Jira deployments behind certain proxies
		// have been seen to do this on 401.
		auth := r.Header.Get("Authorization")
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"diagnostic":"received Authorization: ` + auth + `"}`))
	}))
	defer server.Close()

	client := NewJiraClient(server.URL, email, token)
	_, _, err := client.CreateIssue(context.Background(), "SKY", Story{Title: "test"})
	if err == nil {
		t.Fatal("expected error for 401")
	}
	msg := err.Error()
	if strings.Contains(msg, token) {
		t.Errorf("error leaks raw token: %q", msg)
	}
	// The base64 credential we send (`base64(email:token)`) must not
	// survive into the error either — that's what the scrubber pre-
	// computes and substitutes for.
	cred := base64.StdEncoding.EncodeToString([]byte(email + ":" + token))
	if strings.Contains(msg, cred) {
		t.Errorf("error leaks base64 credential %q: %q", cred, msg)
	}
	if !strings.Contains(msg, "[REDACTED]") {
		t.Errorf("error should mark the redacted field: %q", msg)
	}
}

// TestJiraReadError_TruncatesLongBody guards S3's secondary concern:
// even with auth scrubbed, a chatty Jira 5xx body shouldn't be allowed
// to dominate the chat transcript or a single slog line.
func TestJiraReadError_TruncatesLongBody(t *testing.T) {
	big := strings.Repeat("x", 4096)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		w.Write([]byte(big))
	}))
	defer server.Close()

	client := NewJiraClient(server.URL, "u@x", "t")
	_, _, err := client.CreateIssue(context.Background(), "SKY", Story{Title: "t"})
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "truncated") {
		t.Errorf("expected truncation marker in oversized error: %q", msg)
	}
	if len(msg) > 1024 {
		t.Errorf("error length = %d, want bounded (< ~1k including prefix)", len(msg))
	}
}

func TestJiraUpdateIssueNotFound(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"errorMessages":["Issue does not exist"]}`))
	}))
	defer server.Close()

	client := NewJiraClient(server.URL, "user@test.com", "api-token")
	err := client.UpdateIssue(context.Background(), "99999", Story{Title: "test"})
	if err == nil {
		t.Fatal("expected error for 404")
	}
}

func TestJiraRequiresTLSBeforeSettingRemoteCredentials(t *testing.T) {
	req, err := http.NewRequest("POST", "http://jira.example.test/rest/api/3/issue", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := NewJiraClient("", "user", "token").setHeaders(req); err == nil || req.Header.Get("Authorization") != "" {
		t.Fatal("accepted cleartext remote credentials")
	}
}

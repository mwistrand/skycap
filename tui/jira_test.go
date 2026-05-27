package tui

import (
	"context"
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

package tui

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// JiraClient wraps the Jira REST API v3.
type JiraClient struct {
	baseURL    string
	email      string
	token      string
	httpClient *http.Client
}

// NewJiraClient creates a Jira API client. The transport mirrors the
// AI client's defensive setup: dial timeout (so a stuck connect can't
// hang for the OS default minutes) and a separate response-header
// timeout (so a slow Jira can't sit on an open TCP connection for the
// full Timeout budget while serving nothing). Per-call cancellation
// runs through ctx on CreateIssue/UpdateIssue.
func NewJiraClient(baseURL, email, token string) *JiraClient {
	return &JiraClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		email:   email,
		token:   token,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
			Transport: &http.Transport{
				DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
				ResponseHeaderTimeout: 20 * time.Second,
			},
		},
	}
}

// CreateIssue creates a new Jira issue and returns the key and ID.
func (j *JiraClient) CreateIssue(ctx context.Context, projectKey string, story Story) (issueKey, issueID string, err error) {
	body := map[string]any{
		"fields": map[string]any{
			"project":     map[string]string{"key": projectKey},
			"summary":     story.Title,
			"description": buildADFDescription(story),
			"issuetype":   map[string]string{"name": "Story"},
		},
	}

	// Add priority if set.
	if story.Priority != "" {
		body["fields"].(map[string]any)["priority"] = map[string]string{"name": story.Priority}
	}

	data, err := json.Marshal(body)
	if err != nil {
		return "", "", fmt.Errorf("marshal issue: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", j.baseURL+"/rest/api/3/issue", bytes.NewReader(data))
	if err != nil {
		return "", "", fmt.Errorf("create request: %w", err)
	}
	j.setHeaders(req)

	resp, err := j.httpClient.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		return "", "", j.readError(resp)
	}

	var result struct {
		Key string `json:"key"`
		ID  string `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", "", fmt.Errorf("decode response: %w", err)
	}

	return result.Key, result.ID, nil
}

// UpdateIssue updates an existing Jira issue.
func (j *JiraClient) UpdateIssue(ctx context.Context, issueID string, story Story) error {
	body := map[string]any{
		"fields": map[string]any{
			"summary":     story.Title,
			"description": buildADFDescription(story),
		},
	}

	if story.Priority != "" {
		body["fields"].(map[string]any)["priority"] = map[string]string{"name": story.Priority}
	}

	data, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("marshal update: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "PUT", j.baseURL+"/rest/api/3/issue/"+issueID, bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	j.setHeaders(req)

	resp, err := j.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return j.readError(resp)
	}

	return nil
}

func (j *JiraClient) setHeaders(req *http.Request) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString(
		[]byte(j.email+":"+j.token),
	))
}

func (j *JiraClient) readError(resp *http.Response) error {
	// Bound the read so a misbehaving Jira instance (or a MITM that
	// substitutes the response) can't balloon memory by streaming a
	// huge body on an error response.
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return fmt.Errorf("jira api %d: %s", resp.StatusCode, string(body))
}

// buildADFDescription converts a story's acceptance criteria to Atlassian Document Format.
func buildADFDescription(story Story) map[string]any {
	var content []map[string]any

	if story.AcceptanceCriteria != "" {
		// Header.
		content = append(content, map[string]any{
			"type": "heading",
			"attrs": map[string]any{"level": 3},
			"content": []map[string]any{
				{"type": "text", "text": "Acceptance Criteria"},
			},
		})

		// Each criteria line as a list item.
		lines := strings.Split(story.AcceptanceCriteria, "\n")
		var items []map[string]any
		for _, line := range lines {
			line = strings.TrimPrefix(strings.TrimSpace(line), "- ")
			if line == "" {
				continue
			}
			items = append(items, map[string]any{
				"type": "listItem",
				"content": []map[string]any{
					{
						"type": "paragraph",
						"content": []map[string]any{
							{"type": "text", "text": line},
						},
					},
				},
			})
		}
		if len(items) > 0 {
			content = append(content, map[string]any{
				"type":    "bulletList",
				"content": items,
			})
		}
	}

	if story.StoryPoints != "" {
		content = append(content, map[string]any{
			"type": "paragraph",
			"content": []map[string]any{
				{"type": "text", "text": "Story Points: " + story.StoryPoints, "marks": []map[string]any{{"type": "strong"}}},
			},
		})
	}

	return map[string]any{
		"version": 1,
		"type":    "doc",
		"content": content,
	}
}

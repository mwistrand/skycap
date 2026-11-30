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
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mwistrand/skycap/internal/httpclient"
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
			CheckRedirect: httpclient.SameOriginRedirect,
			Timeout:       30 * time.Second,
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
	if err := j.setHeaders(req); err != nil {
		return "", "", err
	}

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
	if err := j.setHeaders(req); err != nil {
		return err
	}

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

func (j *JiraClient) setHeaders(req *http.Request) error {
	host := req.URL.Hostname()
	if req.URL.Scheme != "https" && !(req.URL.Scheme == "http" && (strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback())) {
		return fmt.Errorf("Jira credentials require HTTPS for remote servers")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString(
		[]byte(j.email+":"+j.token),
	))
	return nil
}

// jiraAuthHeaderRE matches an echoed Authorization header line so the
// scrubber can redact it without depending on the exact credential the
// scheme uses. Some Jira 401 paths echo the inbound request body
// (including headers serialized into the diagnostic), and a chat error
// surfaced from readError ends up in user-visible output and slog logs.
var jiraAuthHeaderRE = regexp.MustCompile(`(?i)Authorization:\s*[^\r\n",}]+`)

func (j *JiraClient) readError(resp *http.Response) error {
	// Bound the read so a misbehaving Jira instance (or a MITM that
	// substitutes the response) can't balloon memory by streaming a
	// huge body on an error response.
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	msg := scrubJiraSecrets(string(body), j.email, j.token)
	// Cap the displayed body so a chatty Jira can't dominate the chat
	// transcript or a log line. 1MB is the right ingestion ceiling, but
	// the human-readable surface is much smaller.
	if len(msg) > 512 {
		cut := 512
		for cut > 0 && !utf8.RuneStart(msg[cut]) {
			cut--
		}
		msg = msg[:cut] + "…(truncated)"
	}
	return fmt.Errorf("jira api %d: %s", resp.StatusCode, msg)
}

// scrubJiraSecrets removes the basic-auth credential and any echoed
// Authorization header from a Jira response body before it lands in an
// error surface. We redact:
//   - the exact base64 credential (`base64(email:token)`), in case Jira
//     echoes the token bare rather than the full header
//   - the full `Authorization: …` header line, in case the scheme or
//     credential format differs from what we sent
//   - the raw token wherever it appears (e.g. `invalid token: <token>`),
//     in case Jira surfaces the bare credential in a message body
//
// The credential pass is skipped when token is empty so that test
// fixtures using zero values do not over-redact normal text.
func scrubJiraSecrets(body, email, token string) string {
	out := jiraAuthHeaderRE.ReplaceAllString(body, "Authorization: [REDACTED]")
	if token != "" {
		cred := base64.StdEncoding.EncodeToString([]byte(email + ":" + token))
		out = strings.ReplaceAll(out, cred, "[REDACTED]")
		out = strings.ReplaceAll(out, token, "[REDACTED]")
	}
	return out
}

// buildADFDescription converts a story's acceptance criteria to Atlassian Document Format.
func buildADFDescription(story Story) map[string]any {
	var content []map[string]any

	if story.AcceptanceCriteria != "" {
		// Header.
		content = append(content, map[string]any{
			"type":  "heading",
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

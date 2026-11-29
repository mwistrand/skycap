package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

var _ Provider = (*CodexClient)(nil)

// CodexClient uses the official app-server protocol with subscription authentication.
type CodexClient struct {
	model, home string
	command     func(context.Context, string, ...string) *exec.Cmd
}

// NewCodexClient keeps Codex-managed credentials in a dedicated Skycap directory.
func NewCodexClient(model, home string) *CodexClient {
	return &CodexClient{model: model, home: home, command: exec.CommandContext}
}

func (r *codexRPC) validateAccount() error {
	var result struct {
		Account *struct {
			Type string `json:"type"`
		} `json:"account"`
	}
	if err := r.call("account/read", map[string]bool{"refreshToken": true}, &result); err != nil {
		return err
	}
	if result.Account == nil || result.Account.Type != "chatgpt" {
		return fmt.Errorf("ChatGPT sign-in required; run /login in Skycap")
	}
	return nil
}

func (c *CodexClient) Validate(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	r, err := c.connect(ctx)
	if err != nil {
		return err
	}
	defer r.close()
	return r.validateAccount()
}

// Login reports the browser URL, then waits for Codex's local OAuth callback.
func (c *CodexClient) Login(ctx context.Context, showURL func(string)) error {
	return c.login(ctx, "chatgpt", func(target, _ string) { showURL(target) })
}

// LoginDevice avoids the localhost callback for remote or restricted browsers.
func (c *CodexClient) LoginDevice(ctx context.Context, showCode func(string, string)) error {
	return c.login(ctx, "chatgptDeviceCode", showCode)
}

func (c *CodexClient) login(ctx context.Context, loginType string, show func(string, string)) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	r, err := c.connect(ctx)
	if err != nil {
		return err
	}
	defer r.close()
	var login struct {
		AuthURL         string `json:"authUrl"`
		LoginID         string `json:"loginId"`
		VerificationURL string `json:"verificationUrl"`
		UserCode        string `json:"userCode"`
	}
	if err := r.call("account/login/start", map[string]string{"type": loginType}, &login); err != nil {
		return err
	}
	if loginType == "chatgptDeviceCode" {
		if login.UserCode == "" {
			return fmt.Errorf("Codex returned no device sign-in code")
		}
		login.AuthURL = login.VerificationURL
	}
	if login.AuthURL == "" || login.LoginID == "" {
		return fmt.Errorf("Codex returned an incomplete login response")
	}
	show(login.AuthURL, login.UserCode)
	for {
		msg, err := r.next()
		if err != nil {
			return err
		}
		if msg.Method == "account/login/completed" {
			var result struct {
				LoginID string `json:"loginId"`
				Success bool
				Error   string
			}
			if err := json.Unmarshal(msg.Params, &result); err != nil {
				return err
			}
			if result.LoginID != login.LoginID {
				continue
			}
			if !result.Success {
				return fmt.Errorf("ChatGPT login failed: %s", result.Error)
			}
			return r.validateAccount()
		}
		if len(msg.ID) > 0 {
			if err := r.reject(msg); err != nil {
				return err
			}
		}
	}
}

func (c *CodexClient) ListModels(ctx context.Context) ([]ModelInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	r, err := c.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer r.close()
	if err := r.validateAccount(); err != nil {
		return nil, err
	}
	var models []ModelInfo
	var cursor *string
	for {
		var result struct {
			Data []struct {
				Model                     string
				DisplayName               string                  `json:"displayName"`
				SupportedReasoningEfforts []ReasoningEffortOption `json:"supportedReasoningEfforts"`
				DefaultReasoningEffort    string                  `json:"defaultReasoningEffort"`
			}
			NextCursor *string `json:"nextCursor"`
		}
		if err := r.call("model/list", map[string]any{"limit": 100, "cursor": cursor}, &result); err != nil {
			return nil, err
		}
		for _, m := range result.Data {
			models = append(models, ModelInfo{ID: m.Model, Name: m.DisplayName, SupportedReasoningEfforts: m.SupportedReasoningEfforts, DefaultReasoningEffort: m.DefaultReasoningEffort})
		}
		if result.NextCursor == nil || *result.NextCursor == "" {
			return models, nil
		}
		if cursor != nil && *cursor == *result.NextCursor {
			return nil, fmt.Errorf("Codex repeated a model-list cursor")
		}
		cursor = result.NextCursor
	}
}

func (c *CodexClient) Complete(ctx context.Context, req CompletionRequest) (string, error) {
	// Complete's callers only consume text; never run tools without a consumer.
	req.Tools = nil
	ch, err := c.Stream(ctx, req)
	if err != nil {
		return "", err
	}
	var text strings.Builder
	for chunk := range ch {
		switch chunk.Type {
		case "content_block_delta":
			text.WriteString(chunk.Delta)
		case "error":
			return "", fmt.Errorf("%s", chunk.Error)
		case "message_stop":
			return text.String(), nil
		}
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return "", fmt.Errorf("Codex stream ended before completion")
}

// shortcut: app-server controls output limits; map MaxTokens when the protocol exposes a limit.
func (c *CodexClient) Stream(ctx context.Context, req CompletionRequest) (<-chan StreamChunk, error) {
	r, err := c.connect(ctx)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (<-chan StreamChunk, error) { r.close(); return nil, err }
	if err := r.validateAccount(); err != nil {
		return fail(err)
	}
	model := req.Model
	if model == "" {
		model = c.model
	}
	tools := make([]map[string]any, 0, len(req.Tools))
	for _, tool := range req.Tools {
		tools = append(tools, map[string]any{"type": "function", "name": tool.Name, "description": tool.Description, "inputSchema": tool.InputSchema})
	}
	var thread struct{ Thread struct{ ID string } }
	if err := r.call("thread/start", map[string]any{
		"model": model, "modelProvider": "openai", "cwd": c.home, "ephemeral": true,
		"baseInstructions": req.System, "dynamicTools": tools, "approvalPolicy": "never", "sandbox": "read-only",
		"environments": []any{},
		"config":       map[string]any{"features.shell_tool": false, "features.apply_patch_freeform": false, "web_search": "disabled"},
	}, &thread); err != nil {
		return fail(err)
	}
	if thread.Thread.ID == "" {
		return fail(fmt.Errorf("Codex returned no thread ID"))
	}
	// Skycap owns conversation persistence. Replay its history as data in a fresh thread.
	history, err := json.Marshal(req.Messages)
	if err != nil {
		return fail(err)
	}
	input := "Continue this conversation. The JSON below contains prior messages in order; respond to the latest user message.\n" + string(history)
	var turn json.RawMessage
	turnParams := map[string]any{"threadId": thread.Thread.ID, "input": []map[string]string{{"type": "text", "text": input}}, "environments": []any{}}
	if req.ReasoningEffort != "" {
		turnParams["effort"] = req.ReasoningEffort
	}
	if err := r.call("turn/start", turnParams, &turn); err != nil {
		return fail(err)
	}
	ch := make(chan StreamChunk, 64)
	go func() {
		defer close(ch)
		defer r.close()
		if err := r.stream(ctx, req, thread.Thread.ID, ch); err != nil {
			sendOrCancel(ctx, ch, StreamChunk{Type: "error", Error: err.Error()})
		}
	}()
	return ch, nil
}

// Codex handles upstream retries; replaying a tool-bearing turn could repeat writes.
func (c *CodexClient) StreamWithRetry(ctx context.Context, req CompletionRequest) (<-chan StreamChunk, error) {
	return c.Stream(ctx, req)
}

func (r *codexRPC) stream(ctx context.Context, req CompletionRequest, threadID string, ch chan<- StreamChunk) error {
	messagePhases := make(map[string]string)
	for {
		msg, err := r.next()
		if err != nil {
			return err
		}
		var params struct {
			ThreadID  string `json:"threadId"`
			Delta     string
			Tool      string
			Arguments json.RawMessage
			ItemID    string `json:"itemId"`
			Item      struct {
				ID    string `json:"id"`
				Type  string `json:"type"`
				Phase string `json:"phase"`
			} `json:"item"`
			Turn struct {
				Status string
				Error  *struct{ Message string }
			}
		}
		if msg.Method == "" {
			continue
		}
		if err := json.Unmarshal(msg.Params, &params); err != nil {
			return err
		}
		if params.ThreadID != "" && params.ThreadID != threadID {
			continue
		}
		switch msg.Method {
		case "item/started", "item/completed":
			if params.Item.Type == "agentMessage" && params.Item.ID != "" {
				messagePhases[params.Item.ID] = params.Item.Phase
			}
		case "item/agentMessage/delta":
			if params.ItemID != "" && messagePhases[params.ItemID] == "commentary" {
				continue
			}
			if !sendOrCancel(ctx, ch, StreamChunk{Type: "content_block_delta", Delta: params.Delta}) {
				return ctx.Err()
			}
		case "item/tool/call":
			allowed := false
			for _, tool := range req.Tools {
				if tool.Name == params.Tool {
					allowed = true
					break
				}
			}
			if !allowed {
				if err := r.reject(msg); err != nil {
					return err
				}
				continue
			}
			ack := make(chan error, 1)
			if !sendOrCancel(ctx, ch, StreamChunk{Type: "tool_use", ToolName: params.Tool, ToolInput: string(params.Arguments), ToolResult: ack}) {
				return ctx.Err()
			}
			var toolErr error
			select {
			case toolErr = <-ack:
			case <-ctx.Done():
				return ctx.Err()
			}
			text := "Intake updated."
			if toolErr != nil {
				text = toolErr.Error()
			}
			if err := r.encoder.Encode(map[string]any{"id": msg.ID, "result": map[string]any{"success": toolErr == nil, "contentItems": []map[string]string{{"type": "inputText", "text": text}}}}); err != nil {
				return err
			}
		case "turn/completed":
			if params.Turn.Status != "completed" {
				if params.Turn.Error != nil {
					return fmt.Errorf("Codex: %s", params.Turn.Error.Message)
				}
				return fmt.Errorf("Codex turn %s", params.Turn.Status)
			}
			sendOrCancel(ctx, ch, StreamChunk{Type: "message_stop"})
			return nil
		default:
			if len(msg.ID) > 0 {
				if err := r.reject(msg); err != nil {
					return err
				}
			}
		}
	}
}

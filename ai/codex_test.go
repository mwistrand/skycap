package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"
)

func testCodex(t *testing.T, scenario string) *CodexClient {
	t.Helper()
	t.Setenv("SKYCAP_CODEX_HELPER", scenario)
	t.Setenv("OPENAI_API_KEY", "must-not-be-used")
	c := NewCodexClient("test-model", t.TempDir())
	c.command = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		if name != "codex" || !strings.Contains(strings.Join(args, " "), `forced_login_method="chatgpt"`) {
			t.Errorf("unexpected command: %s %v", name, args)
		}
		return exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCodexHelper$", "--", "app-server")
	}
	return c
}

// A real child process exercises JSONL framing, early notifications and cleanup.
func TestCodexHelper(t *testing.T) {
	scenario := os.Getenv("SKYCAP_CODEX_HELPER")
	if scenario == "" {
		return
	}
	if os.Getenv("OPENAI_API_KEY") != "" || os.Getenv("CODEX_HOME") == "" {
		os.Exit(2)
	}
	enc := json.NewEncoder(os.Stdout)
	dec := json.NewDecoder(os.Stdin)
	send := func(v any) {
		if err := enc.Encode(v); err != nil {
			os.Exit(3)
		}
	}
	notify := func(method string, params any) { send(map[string]any{"method": method, "params": params}) }
	for {
		var msg struct {
			ID     json.RawMessage
			Method string
			Params map[string]json.RawMessage
			Result json.RawMessage
			Error  json.RawMessage
		}
		if dec.Decode(&msg) != nil {
			os.Exit(0)
		}
		var result any = map[string]any{}
		switch msg.Method {
		case "initialize":
			if scenario == "invalid-json" {
				fmt.Fprintln(os.Stdout, "not json")
				continue
			}
			if scenario == "rpc-error" {
				send(map[string]any{"id": msg.ID, "error": map[string]any{"code": -32600, "message": "unsupported protocol"}})
				continue
			}
			if !strings.Contains(string(msg.Params["capabilities"]), `"experimentalApi":true`) {
				os.Exit(4)
			}
		case "initialized":
			continue
		case "account/read":
			typ := "chatgpt"
			if scenario == "api-key" {
				typ = "apiKey"
			}
			result = map[string]any{"account": map[string]string{"type": typ}}
			if scenario == "signed-out" {
				result = map[string]any{"account": nil}
			}
		case "account/login/start":
			wantType := `"chatgpt"`
			if scenario == "device" || scenario == "device-incomplete" {
				wantType = `"chatgptDeviceCode"`
			}
			if string(msg.Params["type"]) != wantType {
				os.Exit(5)
			}
			// Notifications can precede the response on the same connection.
			notify("account/login/completed", map[string]any{"loginId": "login-1", "success": scenario != "login-failed", "error": "access denied"})
			result = map[string]string{"authUrl": "https://auth.openai.com/test", "loginId": "login-1"}
			if scenario == "device" || scenario == "device-incomplete" {
				code := "ABCD-1234"
				if scenario == "device-incomplete" {
					code = ""
				}
				result = map[string]string{"verificationUrl": "https://auth.openai.com/codex/device", "loginId": "login-1", "userCode": code}
			}
		case "model/list":
			if string(msg.Params["cursor"]) == `"page-2"` {
				result = map[string]any{"data": []map[string]string{{"id": "alias-2", "model": "second-model", "displayName": "Second"}}, "nextCursor": nil}
			} else {
				result = map[string]any{"data": []map[string]any{{"id": "alias", "model": "test-model", "displayName": "Test", "defaultReasoningEffort": "medium", "supportedReasoningEfforts": []map[string]string{{"reasoningEffort": "low", "description": "Fast"}, {"reasoningEffort": "medium", "description": "Balanced"}, {"reasoningEffort": "high", "description": "Thorough"}, {"reasoningEffort": "xhigh", "description": "Extra thorough"}}}}, "nextCursor": "page-2"}
			}
		case "thread/start":
			if string(msg.Params["ephemeral"]) != "true" || string(msg.Params["sandbox"]) != `"read-only"` || string(msg.Params["approvalPolicy"]) != `"never"` || string(msg.Params["environments"]) != "[]" {
				os.Exit(6)
			}
			if string(msg.Params["model"]) != `"test-model"` || string(msg.Params["baseInstructions"]) != `"System instructions"` {
				os.Exit(7)
			}
			if scenario == "tools" || scenario == "tool-failed" {
				if !strings.Contains(string(msg.Params["dynamicTools"]), `"name":"update_intake"`) {
					os.Exit(8)
				}
			}
			result = map[string]any{"thread": map[string]string{"id": "thread-1"}}
		case "turn/start":
			if scenario == "effort" {
				if string(msg.Params["effort"]) != `"high"` {
					os.Exit(14)
				}
			} else if _, ok := msg.Params["effort"]; ok {
				os.Exit(15)
			}
			if !strings.Contains(string(msg.Params["input"]), "prior answer") {
				os.Exit(9)
			}
			if scenario == "commentary" {
				notify("item/started", map[string]any{"threadId": "thread-1", "item": map[string]string{"id": "commentary-1", "type": "agentMessage", "phase": "commentary"}})
				notify("item/agentMessage/delta", map[string]string{"threadId": "thread-1", "itemId": "commentary-1", "delta": "progress"})
				notify("item/started", map[string]any{"threadId": "thread-1", "item": map[string]string{"id": "message-2", "type": "agentMessage", "phase": "final_answer"}})
				notify("item/agentMessage/delta", map[string]string{"threadId": "thread-1", "itemId": "message-2", "delta": "Hello"})
			} else {
				notify("item/started", map[string]any{"threadId": "thread-1", "item": map[string]string{"id": "message-1", "type": "agentMessage", "phase": "final_answer"}})
				notify("item/agentMessage/delta", map[string]string{"threadId": "thread-1", "itemId": "message-1", "delta": "Hello"})
			}
			send(map[string]any{"id": msg.ID, "result": map[string]any{"turn": map[string]string{"id": "turn-1"}}})
			if scenario == "hang" {
				var next any
				_ = dec.Decode(&next)
				os.Exit(0)
			}
			if scenario == "disconnect" {
				os.Exit(0)
			}
			if scenario == "tools" || scenario == "tool-failed" {
				send(map[string]any{"id": "evil", "method": "item/tool/call", "params": map[string]any{"threadId": "thread-1", "tool": "not-registered", "arguments": map[string]string{}}})
				var reply map[string]json.RawMessage
				if dec.Decode(&reply) != nil || len(reply["error"]) == 0 {
					os.Exit(10)
				}
				send(map[string]any{"id": "tool-1", "method": "item/tool/call", "params": map[string]any{"threadId": "thread-1", "tool": "update_intake", "arguments": map[string]string{"target_user": "Developers"}}})
				var ack struct {
					Result struct {
						Success      bool
						ContentItems []struct{ Text string }
					}
				}
				if dec.Decode(&ack) != nil || ack.Result.Success != (scenario == "tools") {
					os.Exit(11)
				}
				if scenario == "tool-failed" && (len(ack.Result.ContentItems) == 0 || ack.Result.ContentItems[0].Text != "database locked") {
					os.Exit(12)
				}
			}
			status := "completed"
			if scenario == "turn-failed" {
				status = "failed"
			}
			notify("turn/completed", map[string]any{"threadId": "thread-1", "turn": map[string]any{"status": status, "error": map[string]string{"message": "quota exhausted"}}})
			continue
		default:
			os.Exit(13)
		}
		send(map[string]any{"id": msg.ID, "result": result})
	}
}

func codexRequest() CompletionRequest {
	return CompletionRequest{System: "System instructions", Messages: []Message{{Role: "user", Content: "question"}, {Role: "assistant", Content: "prior answer"}, {Role: "user", Content: "continue"}}, Tools: ProductIntakeTools()}
}

func TestCodexLogin(t *testing.T) {
	for _, scenario := range []string{"login", "login-failed"} {
		t.Run(scenario, func(t *testing.T) {
			c := testCodex(t, scenario)
			var url string
			err := c.Login(context.Background(), func(s string) { url = s })
			if url != "https://auth.openai.com/test" {
				t.Fatalf("URL = %q", url)
			}
			if (err != nil) != (scenario == "login-failed") {
				t.Fatalf("login error = %v", err)
			}
		})
	}
}

func TestCodexDeviceLogin(t *testing.T) {
	for _, scenario := range []string{"device", "device-incomplete"} {
		t.Run(scenario, func(t *testing.T) {
			c := testCodex(t, scenario)
			var target, code string
			err := c.LoginDevice(context.Background(), func(u, c string) { target, code = u, c })
			if scenario == "device-incomplete" {
				if err == nil {
					t.Fatal("accepted a missing device code")
				}
				return
			}
			if err != nil || target != "https://auth.openai.com/codex/device" || code != "ABCD-1234" {
				t.Fatalf("device login: URL=%q code=%q error=%v", target, code, err)
			}
		})
	}
}

func TestCodexModelsAndAuthentication(t *testing.T) {
	c := testCodex(t, "models")
	models, err := c.ListModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 || models[0].ID != "test-model" || models[1].Name != "Second" {
		t.Fatalf("models = %+v", models)
	}
	want := []ReasoningEffortOption{{Effort: "low", Description: "Fast"}, {Effort: "medium", Description: "Balanced"}, {Effort: "high", Description: "Thorough"}, {Effort: "xhigh", Description: "Extra thorough"}}
	if models[0].DefaultReasoningEffort != "medium" || !reflect.DeepEqual(models[0].SupportedReasoningEfforts, want) || len(models[1].SupportedReasoningEfforts) != 0 {
		t.Fatalf("model reasoning options = %+v", models)
	}
	for _, scenario := range []string{"api-key", "signed-out"} {
		t.Run(scenario, func(t *testing.T) {
			c := testCodex(t, scenario)
			if _, err := c.ListModels(context.Background()); err == nil || !strings.Contains(err.Error(), "/login") {
				t.Fatalf("expected sign-in error, got %v", err)
			}
			if _, err := c.Stream(context.Background(), codexRequest()); err == nil {
				t.Fatal("must reject unauthenticated generation")
			}
		})
	}
}

func TestCodexStream(t *testing.T) {
	for _, scenario := range []string{"text", "commentary", "tools", "tool-failed", "turn-failed", "disconnect"} {
		t.Run(scenario, func(t *testing.T) {
			c := testCodex(t, scenario)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			ch, err := c.StreamWithRetry(ctx, codexRequest())
			if err != nil {
				t.Fatal(err)
			}
			var text string
			var done, failed, tool bool
			for chunk := range ch {
				switch chunk.Type {
				case "content_block_delta":
					text += chunk.Delta
				case "tool_use":
					tool = true
					if chunk.ToolName != "update_intake" || chunk.ToolInput != `{"target_user":"Developers"}` {
						t.Fatalf("tool = %+v", chunk)
					}
					var err error
					if scenario == "tool-failed" {
						err = fmt.Errorf("database locked")
					}
					chunk.ToolResult <- err
				case "message_stop":
					done = true
				case "error":
					failed = true
				}
			}
			wantFailed := scenario == "turn-failed" || scenario == "disconnect"
			if text != "Hello" || failed != wantFailed || done == wantFailed || tool != (scenario == "tools" || scenario == "tool-failed") {
				t.Fatalf("text=%q done=%t failed=%t tool=%t", text, done, failed, tool)
			}
		})
	}
}

func TestCodexComplete(t *testing.T) {
	c := testCodex(t, "text")
	text, err := c.Complete(context.Background(), codexRequest())
	if err != nil || text != "Hello" {
		t.Fatalf("Complete = %q, %v", text, err)
	}
}

func TestCodexReasoningEffort(t *testing.T) {
	c := testCodex(t, "effort")
	req := codexRequest()
	req.ReasoningEffort = "high"
	text, err := c.Complete(context.Background(), req)
	if err != nil || text != "Hello" {
		t.Fatalf("Complete with effort = %q, %v", text, err)
	}
}

func TestCodexCancellation(t *testing.T) {
	c := testCodex(t, "hang")
	ctx, cancel := context.WithCancel(context.Background())
	ch, err := c.Stream(ctx, codexRequest())
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	<-ch
	cancel()
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled stream did not close")
	}
}

func TestCodexMissingCLI(t *testing.T) {
	c := NewCodexClient("", t.TempDir())
	c.command = func(ctx context.Context, _ string, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "/nonexistent/skycap-codex", args...)
	}
	if err := c.Validate(context.Background()); err == nil || !strings.Contains(err.Error(), "install the Codex CLI") {
		t.Fatalf("error = %v", err)
	}
}

func TestCodexProtocolErrors(t *testing.T) {
	for _, scenario := range []string{"invalid-json", "rpc-error"} {
		t.Run(scenario, func(t *testing.T) {
			c := testCodex(t, scenario)
			if err := c.Validate(context.Background()); err == nil {
				t.Fatal("expected a protocol error")
			}
		})
	}
}

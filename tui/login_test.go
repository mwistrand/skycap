package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mwistrand/skycap/ai"
	"github.com/mwistrand/skycap/config"
)

type loginStub struct {
	stubProvider
	finish chan error
}

type cancelledModelsStub struct{ stubProvider }

func (cancelledModelsStub) ListModels(ctx context.Context) ([]ai.ModelInfo, error) {
	return nil, ctx.Err()
}

func TestModelFetchUsesAppContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	msg := fetchModelsCmd(ctx, cancelledModelsStub{}, "codex")().(ModelsLoadedMsg)
	if msg.Err != context.Canceled || msg.Provider != "codex" {
		t.Fatalf("result = %+v", msg)
	}
}

func (s loginStub) Login(ctx context.Context, show func(string)) error {
	show("https://auth.openai.com/test")
	select {
	case err := <-s.finish:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s loginStub) LoginDevice(ctx context.Context, show func(string, string)) error {
	show("https://auth.openai.com/codex/device", "ABCD-1234")
	select {
	case err := <-s.finish:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestDeviceLoginReplacesBrowserAttempt(t *testing.T) {
	app := newTestApp(t)
	app.activeProvider = "codex"
	app.aiClient = loginStub{finish: make(chan error)}
	first := app.handleLoginCmd(nil)
	started := first.Cmd().(codexLoginStartedMsg)
	_, wait := app.Update(started)
	result := app.handleLoginCmd([]string{"device"})
	t.Cleanup(app.cancelLogin)
	app.Update(wait())
	if app.loginCancel == nil {
		t.Fatal("old browser cancellation ended the device attempt")
	}
	device := result.Cmd().(codexLoginStartedMsg)
	app.Update(device)
	if app.loginCode != "ABCD-1234" || !strings.Contains(app.loginView(), "ABCD-1234") || !strings.Contains(app.loginView(), "https://auth.openai.com/codex/device") {
		t.Fatal("device code not visible")
	}
	if app.loginURL != "https://auth.openai.com/codex/device" {
		t.Fatal("wrong device link")
	}
}

func TestLoginFlow(t *testing.T) {
	for _, failed := range []bool{false, true} {
		t.Run(fmt.Sprint(failed), func(t *testing.T) {
			app := newTestApp(t)
			app.activeProvider = "codex"
			finish := make(chan error, 1)
			app.aiClient = loginStub{finish: finish}
			result, _ := app.tryDispatchCommand("/login")
			if result.Err != nil || result.Cmd == nil {
				t.Fatalf("result = %+v", result)
			}
			t.Cleanup(app.cancelLogin)
			started, ok := result.Cmd().(codexLoginStartedMsg)
			if !ok {
				t.Fatal("expected sign-in link")
			}
			_, wait := app.Update(started)
			if wait == nil || app.loginURL != "https://auth.openai.com/test" || !strings.Contains(app.loginView(), "/login open") {
				t.Fatal("missing browser-opening instruction")
			}
			var err error
			if failed {
				err = fmt.Errorf("access denied")
			}
			finish <- err
			_, cmd := app.Update(wait())
			if app.loginCancel != nil || app.loginURL != "" || (cmd != nil) == failed {
				t.Fatalf("pending=%t models command=%t", app.loginCancel != nil, cmd != nil)
			}
		})
	}
}

func TestLoginCancelAndProviderSwitch(t *testing.T) {
	for _, command := range []string{"/login cancel", "/provider ollama", "/exit"} {
		t.Run(command, func(t *testing.T) {
			app := newTestApp(t)
			app.globalCfg = &config.GlobalConfig{}
			app.activeProvider = "codex"
			app.aiClient = loginStub{finish: make(chan error)}
			result, _ := app.tryDispatchCommand("/login")
			started := result.Cmd().(codexLoginStartedMsg)
			_, wait := app.Update(started)
			app.handleSubmit(SubmitMsg{Text: command})
			if app.loginCancel != nil {
				t.Fatal("login still pending")
			}
			completed := make(chan any, 1)
			go func() { completed <- wait() }()
			select {
			case msg := <-completed:
				_, cmd := app.Update(msg)
				if cmd != nil {
					t.Fatal("stale login triggered model loading")
				}
			case <-time.After(time.Second):
				t.Fatal("cancelled login did not return")
			}
		})
	}
}

func TestLoginRequiresCodex(t *testing.T) {
	app := newTestApp(t)
	result, _ := app.tryDispatchCommand("/login")
	if result.Err == nil {
		t.Fatal("expected provider error")
	}
}

func TestLoginViewUsesOpenCommand(t *testing.T) {
	target := "https://auth.openai.com/oauth/authorize?client_id=" + strings.Repeat("a", 200) + "&redirect_uri=http%3A%2F%2Flocalhost%3A1455%2Fauth%2Fcallback&state=exact%2Bstate%2Fwith%3Dequals"
	for _, width := range []int{40, 80, 120} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := newTestApp(t)
			app.width = width
			app.ready = true
			app.layout()
			app.activeProvider = "codex"
			app.aiClient = loginStub{finish: make(chan error)}
			app.handleLoginCmd(nil)
			t.Cleanup(app.cancelLogin)
			_, wait := app.Update(codexLoginStartedMsg{ID: app.loginID, URL: target, Done: make(chan error)})
			if wait == nil {
				t.Fatal("login was not kept active")
			}
			view := app.View()
			if !strings.Contains(view, "/login open") {
				t.Fatal("browser-opening command is missing")
			}
			if strings.Contains(view, "https://") || strings.Contains(view, "\x1b]8;") || strings.Contains(view, "-click") {
				t.Fatal("sign-in view still contains a link or click instruction")
			}
			if app.loginURL != target {
				t.Fatal("stored OAuth URL was modified")
			}
			for _, line := range strings.Split(view, "\n") {
				if lipgloss.Width(line) > width {
					t.Fatalf("line overflows terminal: %d > %d", lipgloss.Width(line), width)
				}
			}
			oldID := app.loginID
			app.handleLoginCmd([]string{"cancel"})
			if app.loginURL != "" || strings.Contains(app.View(), target) {
				t.Fatal("cancelled OAuth link is still available")
			}
			app.Update(codexLoginStartedMsg{ID: oldID, URL: target})
			if app.loginURL != "" {
				t.Fatal("stale sign-in event restored an expired link")
			}
		})
	}
}

func TestLoginOpenUsesExactCurrentURL(t *testing.T) {
	app := newTestApp(t)
	app.activeProvider = "codex"
	app.aiClient = loginStub{finish: make(chan error)}
	app.handleLoginCmd(nil)
	t.Cleanup(app.cancelLogin)
	target := "https://auth.openai.com/oauth/authorize?state=exact%2Bvalue%3D"
	app.Update(codexLoginStartedMsg{ID: app.loginID, URL: target, Done: make(chan error)})
	old := openLoginBrowser
	t.Cleanup(func() { openLoginBrowser = old })
	openLoginBrowser = func(ctx context.Context, url string) error {
		if url != target {
			t.Fatalf("browser URL changed: %q", url)
		}
		return fmt.Errorf("browser unavailable")
	}
	result := app.handleLoginCmd([]string{"open"})
	if result.Err != nil || result.Cmd == nil {
		t.Fatalf("open = %+v", result)
	}
	app.Update(result.Cmd())
	if !strings.Contains(app.loginView(), "browser unavailable") {
		t.Fatal("browser error is hidden")
	}
	app.cancelLogin()
	if result := app.handleLoginCmd([]string{"open"}); result.Err == nil {
		t.Fatal("expired sign-in URL can still be opened")
	}
}

func TestLoginRejectsUnsafeURLs(t *testing.T) {
	for _, target := range []string{"javascript:alert(1)", "https://auth.openai.com/\x1b]8;;evil\a", "https://user:secret@auth.openai.com/"} {
		t.Run(fmt.Sprintf("%q", target), func(t *testing.T) {
			app := newTestApp(t)
			app.activeProvider = "codex"
			app.aiClient = loginStub{finish: make(chan error)}
			app.handleLoginCmd(nil)
			app.Update(codexLoginStartedMsg{ID: app.loginID, URL: target})
			if app.loginCancel != nil || app.loginURL != "" {
				t.Fatal("unsafe sign-in URL accepted")
			}
		})
	}
}

func TestLoginEnterThroughCommandPalette(t *testing.T) {
	for _, tc := range []struct {
		name     string
		input    string
		complete tea.KeyType
	}{
		{name: "typed", input: "/login"},
		{name: "trailing space", input: "/login "},
		{name: "Enter completion", input: "/log", complete: tea.KeyEnter},
		{name: "Tab completion", input: "/log", complete: tea.KeyTab},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := newTestApp(t)
			app.activeProvider = "codex"
			app.aiClient = loginStub{finish: make(chan error)}
			t.Cleanup(app.cancelLogin)
			app.prompt.input.SetValue(tc.input)
			app.commandPalette.Update(tc.input)
			if tc.complete != 0 {
				app.Update(tea.KeyMsg{Type: tc.complete})
				if got := app.prompt.input.Value(); got != "/login" {
					t.Fatalf("completion = %q, want /login", got)
				}
			}
			_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyEnter})
			var submitted bool
			for _, msg := range collectMsgs(cmd) {
				if submit, ok := msg.(SubmitMsg); ok {
					submitted = true
					if submit.Text != "/login" {
						t.Fatalf("submitted %q, want /login", submit.Text)
					}
					_, cmd := app.Update(submit)
					if cmd == nil || app.loginCancel == nil {
						t.Fatal("Enter did not start sign-in")
					}
					started, ok := cmd().(codexLoginStartedMsg)
					if !ok || started.URL == "" {
						t.Fatal("sign-in did not return a browser link")
					}
				}
			}
			if !submitted {
				t.Fatal("Enter did not submit /login")
			}
		})
	}
}

func TestRemovedOpenAIProvider(t *testing.T) {
	app := newTestApp(t)
	app.globalCfg = &config.GlobalConfig{}
	result, _ := app.tryDispatchCommand("/provider openai")
	if result.Err == nil || newAIProviderForName(app.globalCfg, "openai") != nil {
		t.Fatal("removed provider accepted")
	}
}

func TestStaleCodexModelsAfterProviderSwitch(t *testing.T) {
	app := newTestApp(t)
	app.activeProvider = "ollama"
	_, cmd := app.Update(ModelsLoadedMsg{Provider: "codex", Models: []ai.ModelInfo{{ID: "codex-test-model"}}})
	if cmd != nil || app.modelPicker != nil {
		t.Fatal("Codex models shown after switching providers")
	}
}

func TestIntakeToolAcknowledgement(t *testing.T) {
	for _, input := range []string{`{"target_user":"Developers"}`, `invalid`} {
		t.Run(input, func(t *testing.T) {
			app := newTestApp(t)
			p, err := app.store.CreateProduct(context.Background(), "ack-test", "Ack test", "")
			if err != nil {
				t.Fatal(err)
			}
			app.ctx.ProductSlug = p.Slug
			ack := make(chan error, 1)
			_, cmd := app.handleToolUse(ToolUseMsg{ToolName: "update_intake", ToolInput: input, ToolResult: ack})
			if cmd == nil {
				t.Fatal("missing persistence command")
			}
			cmd()
			select {
			case err := <-ack:
				if (err != nil) != (input == "invalid") {
					t.Fatalf("ack = %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("missing acknowledgement")
			}
		})
	}
}

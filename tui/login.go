package tui

import (
	"context"
	"fmt"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mwistrand/skycap/internal/terminal"
)

type codexLoginProvider interface {
	Login(context.Context, func(string)) error
}

type codexDeviceLoginProvider interface {
	LoginDevice(context.Context, func(string, string)) error
}

type codexLoginStartedMsg struct {
	ID   int
	URL  string
	Code string
	Done <-chan error
}

type codexLoginCompletedMsg struct {
	ID  int
	Err error
}

type codexLoginBrowserMsg struct {
	ID  int
	Err error
}

var openLoginBrowser = func(ctx context.Context, target string) error {
	var command string
	var args []string
	switch runtime.GOOS {
	case "darwin":
		command, args = "open", []string{target}
	case "windows":
		command, args = "rundll32", []string{"url.dll,FileProtocolHandler", target}
	default:
		command, args = "xdg-open", []string{target}
	}
	return exec.CommandContext(ctx, command, args...).Run()
}

func (a *App) cancelLogin() {
	if a.loginCancel != nil {
		a.loginCancel()
		a.loginCancel = nil
	}
	a.loginID++
	a.loginCtx = nil
	a.loginURL = ""
	a.loginCode = ""
	a.loginBrowserErr = ""
}

func (a *App) handleLoginCmd(args []string) *CommandResult {
	if len(args) == 1 && args[0] == "open" {
		if a.loginCancel == nil || a.loginURL == "" {
			return &CommandResult{Err: fmt.Errorf("start sign-in with /login first")}
		}
		id, target, loginCtx := a.loginID, a.loginURL, a.loginCtx
		a.loginBrowserErr = ""
		return &CommandResult{Cmd: func() tea.Msg {
			ctx, cancel := context.WithTimeout(loginCtx, 10*time.Second)
			defer cancel()
			return codexLoginBrowserMsg{ID: id, Err: openLoginBrowser(ctx, target)}
		}}
	}
	if len(args) == 1 && args[0] == "cancel" {
		a.cancelLogin()
		return sysMsg("ChatGPT sign-in cancelled.")
	}
	device := len(args) == 1 && args[0] == "device"
	if len(args) > 0 && !device {
		return &CommandResult{Err: fmt.Errorf("usage: /login [open|device|cancel]")}
	}
	client, ok := a.aiClient.(codexLoginProvider)
	if !ok || a.activeProvider != "codex" {
		return &CommandResult{Err: fmt.Errorf("select /provider codex before /login")}
	}
	login := func(ctx context.Context, show func(string, string)) error {
		return client.Login(ctx, func(target string) { show(target, "") })
	}
	if device {
		deviceClient, ok := a.aiClient.(codexDeviceLoginProvider)
		if !ok {
			return &CommandResult{Err: fmt.Errorf("this provider does not support device sign-in")}
		}
		login = deviceClient.LoginDevice
		a.cancelLogin()
	}
	if a.loginCancel != nil {
		return sysMsg("ChatGPT sign-in is already pending. Use /login cancel to cancel.")
	}
	ctx, cancel := context.WithCancel(a.bgCtx)
	a.loginCtx = ctx
	a.loginCancel = cancel
	a.loginID++
	id := a.loginID
	return &CommandResult{
		ChatMessages: []ChatMessage{{Role: RoleSystem, Content: "Starting ChatGPT sign-in…"}},
		Cmd: func() tea.Msg {
			links := make(chan codexLoginStartedMsg, 1)
			done := make(chan error, 1)
			go func() {
				done <- login(ctx, func(url, code string) {
					select {
					case links <- codexLoginStartedMsg{ID: id, URL: url, Code: code, Done: done}:
					case <-ctx.Done():
					}
				})
			}()
			select {
			case link := <-links:
				return link
			case err := <-done:
				return codexLoginCompletedMsg{ID: id, Err: err}
			case <-ctx.Done():
				return codexLoginCompletedMsg{ID: id, Err: ctx.Err()}
			}
		},
	}
}

func (a *App) handleCodexLoginStarted(msg codexLoginStartedMsg) (tea.Model, tea.Cmd) {
	if msg.ID != a.loginID {
		return a, nil
	}
	u, err := url.Parse(msg.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.IndexFunc(msg.URL, unicode.IsControl) >= 0 || strings.IndexFunc(msg.Code, unicode.IsControl) >= 0 {
		return a.handleCodexLoginCompleted(codexLoginCompletedMsg{ID: msg.ID, Err: fmt.Errorf("Codex returned an invalid sign-in URL")})
	}
	a.loginURL = msg.URL
	a.loginCode = msg.Code
	return a, func() tea.Msg { return codexLoginCompletedMsg{ID: msg.ID, Err: <-msg.Done} }
}

func (a *App) loginView() string {
	lines := []string{StyleProductName.Bold(true).Render("ChatGPT sign-in"), ""}
	if a.loginURL == "" {
		lines = append(lines, "Preparing sign-in…")
	} else {
		lines = append(lines, "Open your browser with:", StyleProductName.Bold(true).Render("/login open"), "")
		if a.loginCode != "" {
			lines = append(lines, "Enter this one-time code:", StyleProductName.Bold(true).Render(a.loginCode), "", "Verification URL:", a.loginURL, "")
		}
		lines = append(lines, "Finish signing in in your browser.", "/login cancel")
		if a.loginCode == "" {
			lines = append(lines, "Trouble signing in? /login device")
		}
	}
	if a.loginBrowserErr != "" {
		lines = append(lines, "", StyleErrorMsg.Render(terminal.Text(a.loginBrowserErr)))
	}
	return lipgloss.NewStyle().Padding(1, 2).Width(a.width).Height(a.chatViewHeight()).Background(ColorBgMain).Render(strings.Join(lines, "\n"))
}

func (a *App) handleCodexLoginCompleted(msg codexLoginCompletedMsg) (tea.Model, tea.Cmd) {
	if msg.ID != a.loginID {
		return a, nil
	}
	a.cancelLogin()
	if msg.Err != nil {
		a.chatView.AddMessage(ChatMessage{Role: RoleSystem, Content: "✗ ChatGPT sign-in failed: " + msg.Err.Error()})
		return a, nil
	}
	a.chatView.AddMessage(ChatMessage{Role: RoleSystem, Content: "✓ Signed in to ChatGPT. Loading Codex models…"})
	return a, fetchModelsCmd(a.bgCtx, a.aiClient, a.activeProvider)
}

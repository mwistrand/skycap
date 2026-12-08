package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestInitReturnsNil(t *testing.T) {
	app := newTestApp(t)
	if cmd := app.Init(); cmd != nil {
		t.Error("Init() should return nil")
	}
}

func TestRenderLogoContainsName(t *testing.T) {
	logo := renderLogo()
	if !strings.Contains(logo, "skycap") {
		t.Errorf("renderLogo() = %q, want it to contain 'skycap'", logo)
	}
}

func TestViewRowCount(t *testing.T) {
	app := newTestApp(t)
	app.ready = true

	output := app.View()
	lines := strings.Split(output, "\n")
	if len(lines) != app.height {
		t.Errorf("View() produced %d lines, want %d", len(lines), app.height)
	}
}

func TestViewNotReadyRowCount(t *testing.T) {
	app := newTestApp(t)
	app.ready = false

	output := app.View()
	lines := strings.Split(output, "\n")
	if len(lines) != app.height {
		t.Errorf("View() not-ready produced %d lines, want %d", len(lines), app.height)
	}
}

func TestLayoutPromptWidth(t *testing.T) {
	app := newTestApp(t)
	app.width = 100
	app.height = 30
	app.layout()

	// SetWidth(98) is called (width - 2 for left padding).
	// textarea.SetWidth accounts for the prompt width internally.
	// With no product, sigil is "› " (2 chars), so text width = 98 - 2 = 96.
	want := 96
	if got := app.prompt.input.Width(); got != want {
		t.Errorf("prompt width = %d, want %d", got, want)
	}
}

func TestTypingDoesNotScrollChat(t *testing.T) {
	for _, position := range []string{"middle", "bottom"} {
		t.Run(position, func(t *testing.T) {
			app := newTestApp(t)
			app.ready = true
			app.chatView.AddMessage(ChatMessage{Role: RoleAI, Content: strings.Repeat("chat line\n", 100)})
			if position == "middle" {
				app.chatView.viewport.SetYOffset(30)
			}
			offset := app.chatView.viewport.YOffset
			text := "build jobs with useful feedback"
			for _, r := range text {
				app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
				if got := app.chatView.viewport.YOffset; got != offset {
					t.Fatalf("typing %q moved chat offset from %d to %d", r, offset, got)
				}
			}
			if got := app.prompt.input.Value(); got != text {
				t.Errorf("prompt = %q, want %q", got, text)
			}
			app.Update(tea.KeyMsg{Type: tea.KeyPgUp})
			if app.chatView.viewport.YOffset >= offset {
				t.Fatal("Page Up did not scroll chat up")
			}
			app.Update(tea.KeyMsg{Type: tea.KeyPgDown})
			if got := app.chatView.viewport.YOffset; got != offset {
				t.Errorf("Page Down returned to offset %d, want %d", got, offset)
			}
		})
	}
}

func TestCommandHistoryThroughPalette(t *testing.T) {
	app := newTestApp(t)
	app.ready = true
	for _, entry := range []struct {
		input    string
		complete tea.KeyType
		want     string
	}{
		{input: "/help", want: "/help"},
		{input: "/sta", complete: tea.KeyTab, want: "/status"},
		{input: "/product li", complete: tea.KeyEnter, want: "/product list"},
	} {
		app.prompt.input.SetValue(entry.input)
		app.commandPalette.Update(entry.input)
		app.layout()
		if entry.complete != 0 {
			app.Update(tea.KeyMsg{Type: entry.complete})
		}
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		msgs := collectMsgs(cmd)
		if len(msgs) != 1 || msgs[0] != (SubmitMsg{Text: entry.want}) {
			t.Fatalf("submit %q: messages = %#v", entry.input, msgs)
		}
		if app.chatView.height != app.chatViewHeight() {
			t.Fatal("submitting command did not reclaim the palette's space")
		}
		app.Update(msgs[0])
	}
	for _, step := range []struct {
		key  tea.KeyType
		want string
	}{
		{tea.KeyUp, "/product list"},
		{tea.KeyUp, "/status"},
		{tea.KeyUp, "/help"},
		{tea.KeyDown, "/status"},
		{tea.KeyDown, "/product list"},
		{tea.KeyDown, ""},
	} {
		app.Update(tea.KeyMsg{Type: step.key})
		if got := app.prompt.input.Value(); got != step.want {
			t.Fatalf("%s: input = %q, want %q", step.key, got, step.want)
		}
		if app.commandPalette.Visible() {
			t.Fatal("history recall opened the palette and took over arrow keys")
		}
	}
	app.Update(tea.KeyMsg{Type: tea.KeyUp})
	app.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	if !app.commandPalette.Visible() {
		t.Fatal("editing recalled command did not reopen autocomplete")
	}
}

func TestPaletteArrowsTakePriorityOverHistory(t *testing.T) {
	app := newTestApp(t)
	app.prompt.input.SetValue("previous")
	app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/")})
	app.Update(tea.KeyMsg{Type: tea.KeyDown})
	if app.commandPalette.Selected() != 1 || app.prompt.input.Value() != "/" {
		t.Fatal("Down did not navigate autocomplete")
	}
	app.Update(tea.KeyMsg{Type: tea.KeyUp})
	if app.commandPalette.Selected() != 0 || app.prompt.input.Value() != "/" {
		t.Fatal("Up did not navigate autocomplete")
	}
}

func TestAltEnterWithPaletteDoesNotSubmit(t *testing.T) {
	app := newTestApp(t)
	app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/help")})
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	for _, msg := range collectMsgs(cmd) {
		if _, ok := msg.(SubmitMsg); ok {
			t.Fatal("Alt+Enter submitted instead of inserting a newline")
		}
	}
	if got := app.prompt.input.Value(); got != "/help\n" {
		t.Fatalf("Alt+Enter input = %q, want /help followed by newline", got)
	}
	app.prompt.input.Reset()
	app.Update(tea.KeyMsg{Type: tea.KeyUp})
	if got := app.prompt.input.Value(); got != "" {
		t.Fatalf("Alt+Enter added %q to history", got)
	}
}

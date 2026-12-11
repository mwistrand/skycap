package tui

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Exercise Bubble Tea's real decoder: its unknown CSI message type is private,
// so synthetic KeyMsgs would miss changes to the compatibility bridge.
func TestTerminalNewlineSequences(t *testing.T) {
	for _, tt := range []struct {
		name, input string
	}{
		{"CSI-u Shift+Enter", "\x1b[13;2u"},
		{"modifyOtherKeys Shift+Enter", "\x1b[27;2;13~"},
		{"Alt+Enter", "\x1b\r"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := newTestApp(t)
			app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/help")})
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			var received bool
			program := tea.NewProgram(app,
				tea.WithContext(ctx),
				tea.WithInput(strings.NewReader(tt.input)),
				tea.WithOutput(io.Discard),
				tea.WithoutRenderer(),
				tea.WithoutSignalHandler(),
				tea.WithFilter(func(_ tea.Model, msg tea.Msg) tea.Msg {
					received = true
					_, cmd := app.Update(msg)
					for _, result := range collectMsgs(cmd) {
						if _, ok := result.(SubmitMsg); ok {
							t.Error("modified Enter submitted the prompt")
						}
					}
					return tea.QuitMsg{}
				}),
			)
			if _, err := program.Run(); err != nil {
				t.Fatal(err)
			}
			if !received {
				t.Fatal("no terminal input received")
			}
			if got := app.prompt.input.Value(); got != "/help\n" {
				t.Fatalf("prompt = %q, want /help followed by newline", got)
			}
			if len(app.prompt.history) != 0 {
				t.Fatal("modified Enter added an entry to history")
			}
		})
	}
}

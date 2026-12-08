package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestSelectionClipboardCommand(t *testing.T) {
	app := newScrollableSelectionApp(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "clipboard")
	helper := filepath.Join(dir, "pbcopy")
	t.Setenv("PATH", dir)
	t.Setenv("SKYCAP_TEST_CLIPBOARD", path)
	for _, script := range []string{"#!/bin/sh\n/bin/cat > \"$SKYCAP_TEST_CLIPBOARD\"\n", "#!/bin/sh\nexit 1\n"} {
		if err := os.WriteFile(helper, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		app.Update(tea.MouseMsg{X: 0, Y: 5, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
		y := app.chatTop() + app.chatView.height - 1
		_, tick := app.Update(tea.MouseMsg{X: 6, Y: y, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft})
		app.Update(tick())
		want := app.selection.text()
		_, cmd := app.Update(tea.MouseMsg{X: 6, Y: y, Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft})
		if cmd == nil {
			t.Fatal("selection did not schedule a clipboard write")
		}
		msg := cmd().(clipboardCopiedMsg)
		app.Update(msg)
		if strings.Contains(script, "exit 1") {
			if msg.err == nil || !strings.Contains(app.View(), "Copy failed:") {
				t.Fatal("clipboard command failure was not reported")
			}
		} else {
			got, err := os.ReadFile(path)
			if err != nil || string(got) != want {
				t.Fatalf("clipboard received %q, %v; want %q", got, err, want)
			}
			if msg.err != nil || !strings.Contains(app.View(), "Selection copied to clipboard") {
				t.Fatalf("clipboard success was not reported: %v", msg.err)
			}
		}
	}
}

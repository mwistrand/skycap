package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func TestSelectionText(t *testing.T) {
	for _, tt := range []struct {
		name, screen string
		start, end   selectionPoint
		want         string
	}{
		{"forward", "hello world", selectionPoint{0, 0}, selectionPoint{4, 0}, "hello"},
		{"backward", "hello world", selectionPoint{4, 0}, selectionPoint{0, 0}, "hello"},
		{"multiline", "hello    \n  world  ", selectionPoint{2, 0}, selectionPoint{6, 1}, "llo\n  world"},
		{"backward multiline", "hello    \n  world  ", selectionPoint{6, 1}, selectionPoint{2, 0}, "llo\n  world"},
		{"styled", "\x1b[31mhello\x1b[0m world", selectionPoint{0, 0}, selectionPoint{4, 0}, "hello"},
		{"Unicode", "a界👩🏽‍💻e\u0301z", selectionPoint{2, 0}, selectionPoint{5, 0}, "界👩🏽‍💻e\u0301"},
		{"wide end", "a界z", selectionPoint{0, 0}, selectionPoint{1, 0}, "a界"},
		{"click", "hello world", selectionPoint{1, 0}, selectionPoint{1, 0}, ""},
		{"blank", "     ", selectionPoint{0, 0}, selectionPoint{4, 0}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := &textSelection{lines: strings.Split(tt.screen, "\n"), start: tt.start, end: tt.end}
			if got := s.text(); got != tt.want {
				t.Fatalf("selection = %q, want %q", got, tt.want)
			}
			if got := ansi.Strip(s.view()); got != ansi.Strip(tt.screen) {
				t.Fatalf("highlight changed visible text: %q", got)
			}
		})
	}
}

func TestSelectionHighlight(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })
	s := &textSelection{lines: []string{"hello world"}, start: selectionPoint{0, 0}, end: selectionPoint{4, 0}}
	view := s.view()
	if !strings.Contains(view, "\x1b[") || ansi.Strip(view) != "hello world" {
		t.Fatalf("selection was not highlighted: %q", view)
	}
}

func TestSelectionDuringStreaming(t *testing.T) {
	app := newTestApp(t)
	app.ready = true
	app.streaming = true
	app.chatView = NewChatView(app.width, app.chatView.height)
	app.chatView.AddMessage(ChatMessage{Role: RoleAI, Content: "hello world"})
	app.Update(tea.MouseMsg{X: 2, Y: 3, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	app.Update(tea.MouseMsg{X: 6, Y: 3, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft})
	if got := app.selection.text(); got != "hello" {
		t.Fatalf("selected text = %q, want hello", got)
	}
	frame := app.View()
	app.Update(StreamTokenMsg{Token: "changed output"})
	if app.View() != frame {
		t.Fatal("streaming changed the frame during selection")
	}
	_, cmd := app.Update(tea.MouseMsg{X: 6, Y: 3, Action: tea.MouseActionRelease, Button: tea.MouseButtonNone})
	if cmd == nil || app.selection != nil {
		t.Fatal("releasing a selection did not schedule copying and end the drag")
	}
	if !strings.Contains(app.View(), "changed output") {
		t.Fatal("releasing a selection did not restore live rendering")
	}
}

func TestSelectionAcrossTUI(t *testing.T) {
	for _, area := range []string{"header", "prompt", "model picker", "login"} {
		t.Run(area, func(t *testing.T) {
			app := newTestApp(t)
			app.ready = true
			y := 0
			switch area {
			case "prompt":
				app.prompt.input.SetValue("draft text")
				y = app.height - 2
			case "model picker":
				app.modelPicker = NewModelPicker(nil, "", "codex", app.width, app.chatViewHeight())
				y = 3
			case "login":
				app.loginCancel = func() {}
				y = 4
			}
			app.Update(tea.MouseMsg{X: 0, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
			app.Update(tea.MouseMsg{X: app.width - 1, Y: y, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft})
			if app.selection == nil || strings.TrimSpace(app.selection.text()) == "" {
				t.Fatalf("could not select %s text", area)
			}
		})
	}
}

func TestSelectionCancelAndClamp(t *testing.T) {
	app := newTestApp(t)
	app.ready = true
	press := tea.MouseMsg{X: 0, Y: 0, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}
	for _, msg := range []tea.Msg{
		tea.KeyMsg{Type: tea.KeyEsc},
		tea.WindowSizeMsg{Width: 80, Height: 24},
		tea.MouseMsg{X: 5, Y: 5, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp},
	} {
		app.Update(press)
		app.Update(msg)
		if app.selection != nil {
			t.Fatalf("%T did not cancel selection", msg)
		}
	}
	app.Update(press)
	_, cmd := app.Update(tea.MouseMsg{X: 0, Y: 0, Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft})
	if cmd != nil {
		t.Fatal("a simple click should not overwrite the clipboard")
	}
	press.Shift = true
	app.Update(press)
	if app.selection != nil {
		t.Fatal("Shift selection should be left to the terminal")
	}
	press.Shift = false
	app.Update(press)
	app.Update(tea.MouseMsg{X: 999, Y: 999, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft})
	if app.selection.end != (selectionPoint{app.width - 1, app.height - 1}) {
		t.Fatal("drag outside terminal was not clamped")
	}
	app.View() // The clamped selection must remain renderable.
}

func TestClipboardFeedback(t *testing.T) {
	app := newTestApp(t)
	app.ready = true
	_, cmd := app.Update(clipboardCopiedMsg{})
	if cmd == nil || !strings.Contains(app.View(), "Selection copied to clipboard") {
		t.Fatal("successful copy did not show a temporary confirmation")
	}
	oldID := app.clipboardStatusID
	app.Update(clipboardCopiedMsg{err: errors.New("clipboard unavailable")})
	if !strings.Contains(app.View(), "Copy failed: clipboard unavailable") {
		t.Fatal("failed copy did not show the error")
	}
	app.Update(clearClipboardStatusMsg(oldID))
	if app.hintBar.status == "" {
		t.Fatal("an older timeout cleared the latest notification")
	}
	app.Update(clearClipboardStatusMsg(app.clipboardStatusID))
	if app.hintBar.status != "" || !strings.Contains(app.View(), "Drag to copy") {
		t.Fatal("notification did not restore the usual hints")
	}
	if got := len(strings.Split(app.View(), "\n")); got != app.height {
		t.Fatalf("notification changed screen height to %d", got)
	}
}

func newScrollableSelectionApp(t *testing.T) *App {
	t.Helper()
	app := newTestApp(t)
	app.ready = true
	app.chatView = NewChatView(app.width, app.chatView.height)
	var lines []string
	for i := range 60 {
		lines = append(lines, fmt.Sprintf("line %02d", i))
	}
	app.chatView.AddMessage(ChatMessage{Content: strings.Join(lines, "\n")})
	app.chatView.viewport.SetYOffset(20)
	return app
}

func TestSelectionAutoScroll(t *testing.T) {
	for _, direction := range []int{-1, 1} {
		t.Run(fmt.Sprint(direction), func(t *testing.T) {
			app := newScrollableSelectionApp(t)
			startX, endX := 0, 6
			if direction < 0 {
				startX, endX = endX, startX
			}
			app.Update(tea.MouseMsg{X: startX, Y: 5, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
			s := app.selection
			anchor := s.start
			y := app.chatTop()
			if direction > 0 {
				y += app.chatView.height - 1
			}
			edge := tea.MouseMsg{X: endX, Y: y, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft}
			_, cmd := app.Update(edge)
			if cmd == nil {
				t.Fatal("reaching the edge did not start automatic scrolling")
			}
			if _, duplicate := app.Update(edge); duplicate != nil {
				t.Fatal("mouse motion started a second scroll timer")
			}
			for i := 1; i <= 3; i++ {
				_, cmd = app.Update(cmd())
				if cmd == nil || s.chat.YOffset != 20+direction*i || app.chatView.viewport.YOffset != s.chat.YOffset {
					t.Fatalf("tick %d: offset = %d, want %d and another tick", i, s.chat.YOffset, 20+direction*i)
				}
			}
			if s.start != anchor {
				t.Fatal("scrolling moved the selection anchor")
			}
			start, end := s.bounds()
			var want []string
			for i := start.y; i <= end.y; i++ {
				want = append(want, fmt.Sprintf("line %02d", i))
			}
			if got := s.text(); got != strings.Join(want, "\n") {
				t.Fatalf("selection did not include scrolled text: %q", got)
			}
			frame := strings.Split(ansi.Strip(app.View()), "\n")
			if len(frame) != app.height || strings.TrimSpace(frame[s.chatTop]) != fmt.Sprintf("line %02d", s.chat.YOffset) {
				t.Fatal("view did not show the scrolled chat at its usual position")
			}
			if frame[0] != ansi.Strip(s.frame[0]) || frame[app.height-1] != ansi.Strip(s.frame[app.height-1]) {
				t.Fatal("scrolling changed the header or footer")
			}
			offset := s.chat.YOffset
			app.Update(tea.MouseMsg{X: endX, Y: y, Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft})
			if _, next := app.Update(cmd()); next != nil || app.chatView.viewport.YOffset != offset {
				t.Fatal("scrolling continued after release")
			}
		})
	}
}

func TestSelectionAutoScrollStops(t *testing.T) {
	for _, stop := range []string{"inside", "escape", "resize", "wheel", "new selection"} {
		t.Run(stop, func(t *testing.T) {
			app := newScrollableSelectionApp(t)
			press := tea.MouseMsg{X: 0, Y: 5, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}
			app.Update(press)
			_, tick := app.Update(tea.MouseMsg{X: 6, Y: app.chatTop(), Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft})
			var msg tea.Msg
			switch stop {
			case "inside":
				msg = tea.MouseMsg{X: 6, Y: 6, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft}
			case "escape":
				msg = tea.KeyMsg{Type: tea.KeyEsc}
			case "resize":
				msg = tea.WindowSizeMsg{Width: 60, Height: 20}
			case "wheel":
				msg = tea.MouseMsg{X: 6, Y: 6, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp}
			case "new selection":
				msg = press
			}
			app.Update(msg)
			offset := app.chatView.viewport.YOffset
			if _, next := app.Update(tick()); next != nil || app.chatView.viewport.YOffset != offset {
				t.Fatal("a stale tick kept scrolling")
			}
		})
	}
}

func TestSelectionAutoScrollContentLimits(t *testing.T) {
	for _, direction := range []int{-1, 1} {
		t.Run(fmt.Sprint(direction), func(t *testing.T) {
			app := newScrollableSelectionApp(t)
			offset, y := 1, app.chatTop()
			if direction > 0 {
				app.chatView.viewport.GotoBottom()
				offset = app.chatView.viewport.YOffset - 1
				y += app.chatView.height - 1
			}
			app.chatView.viewport.SetYOffset(offset)
			app.Update(tea.MouseMsg{X: 0, Y: 5, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
			edge := tea.MouseMsg{X: 6, Y: y, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft}
			_, tick := app.Update(edge)
			if _, next := app.Update(tick()); next != nil || app.chatView.viewport.YOffset != offset+direction {
				t.Fatal("scrolling did not stop at the end of the content")
			}
			if _, next := app.Update(edge); next != nil {
				t.Fatal("mouse motion at the content limit restarted scrolling")
			}
			app.View()
		})
	}
}

func TestSelectionAutoScrollFrozenContent(t *testing.T) {
	app := newScrollableSelectionApp(t)
	app.streaming = true
	app.chatView.AddMessage(ChatMessage{Role: RoleAI, Content: "..."})
	app.chatView.viewport.SetYOffset(20)
	app.Update(tea.MouseMsg{X: 0, Y: 5, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	_, tick := app.Update(tea.MouseMsg{X: 6, Y: 3, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft})
	frozen := strings.Join(app.selection.lines, "\n")
	app.Update(StreamTokenMsg{Token: "new streaming text"})
	app.Update(tick())
	if strings.Join(app.selection.lines, "\n") != frozen || strings.Contains(app.View(), "new streaming text") {
		t.Fatal("streaming changed the selection's content snapshot")
	}
	if app.selection.chat.YOffset != 19 {
		t.Fatal("streaming prevented selection scrolling")
	}
}

func TestSelectionWithWrappedHeader(t *testing.T) {
	for _, context := range []string{"no product", "long context"} {
		t.Run(context, func(t *testing.T) {
			app := newScrollableSelectionApp(t)
			if context == "long context" {
				app.contextBar.SetProduct(strings.Repeat("Product ", 5))
				app.contextBar.SetFeature(strings.Repeat("Feature ", 5))
				app.contextBar.SetModel("a model with a long name")
			}
			app.Update(tea.WindowSizeMsg{Width: 40, Height: 30})
			frame := strings.Split(ansi.Strip(app.View()), "\n")
			top := -1
			for y, line := range frame {
				if strings.TrimSpace(line) == "line 20" {
					top = y
					break
				}
			}
			if top <= 3 {
				t.Fatal("fixture must place chat below a wrapped header")
			}
			app.Update(tea.MouseMsg{X: 0, Y: top, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
			_, tick := app.Update(tea.MouseMsg{X: 6, Y: top, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft})
			if got := app.selection.text(); got != "line 20" {
				t.Fatalf("selected %q, want the visible line 20", got)
			}
			if got := ansi.Strip(app.View()); got != strings.Join(frame, "\n") {
				t.Fatal("highlighting changed the visible text or header")
			}
			if tick == nil {
				t.Fatal("the rendered top edge did not start scrolling")
			}
			_, next := app.Update(tick())
			if app.chatView.viewport.YOffset != 19 {
				t.Fatal("the rendered top edge did not scroll upward")
			}
			bottom := top + app.chatView.height - 1
			app.Update(tea.MouseMsg{X: 6, Y: bottom, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft})
			app.Update(next())
			if app.chatView.viewport.YOffset != 20 {
				t.Fatal("the rendered bottom edge did not scroll downward")
			}
			view := strings.Split(ansi.Strip(app.View()), "\n")
			if strings.Join(view[:top], "\n") != strings.Join(frame[:top], "\n") ||
				strings.Join(view[bottom+1:], "\n") != strings.Join(frame[bottom+1:], "\n") {
				t.Fatal("selection scrolling overwrote the header or footer")
			}
			if !strings.Contains(view[len(view)-1], "Drag to copy") {
				t.Fatal("the wrapped header pushed the hint bar offscreen")
			}
			app.Update(tea.MouseMsg{X: 0, Y: top - 1, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
			if app.selection.chat != nil {
				t.Fatal("the header separator was treated as chat")
			}
			app.Update(tea.MouseMsg{X: 0, Y: top - 1, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp})
			if app.chatView.viewport.YOffset != 20 {
				t.Fatal("scrolling over the header separator moved the chat")
			}
		})
	}
}

func TestSelectionReleasePreservesStreamingPosition(t *testing.T) {
	for _, following := range []bool{true, false} {
		for _, drag := range []bool{false, true} {
			t.Run(fmt.Sprintf("following=%t/drag=%t", following, drag), func(t *testing.T) {
				app := newTestApp(t)
				app.ready = true
				app.streaming = true
				app.chatView.AddMessage(ChatMessage{Role: RoleAI, Content: "..."})
				app.Update(StreamTokenMsg{Token: strings.Repeat("chat line\n", 60)})
				if !following {
					app.chatView.viewport.SetYOffset(10)
				}
				point := tea.MouseMsg{X: 2, Y: 5, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}
				app.Update(point)
				if drag {
					point.X = 6
					point.Action = tea.MouseActionMotion
					app.Update(point)
				}
				app.Update(StreamTokenMsg{Token: strings.Repeat("more text\n", 10)})
				offset := app.chatView.viewport.YOffset
				point.Action = tea.MouseActionRelease
				_, cmd := app.Update(point)
				if (cmd != nil) != drag {
					t.Fatal("release should only copy after a drag")
				}
				if got := app.chatView.viewport.YOffset; got != offset {
					t.Fatalf("release moved the live viewport from %d to %d", offset, got)
				}
				app.Update(StreamTokenMsg{Token: "another line\n"})
				if app.chatView.viewport.AtBottom() != following ||
					(!following && app.chatView.viewport.YOffset != offset) {
					t.Fatal("release changed whether streaming follows the bottom")
				}
			})
		}
	}
}

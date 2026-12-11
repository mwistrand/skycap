package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestContentLinesEmpty(t *testing.T) {
	p := NewPromptInput()
	p.SetWidth(80)
	if got := p.contentLines(); got != 1 {
		t.Errorf("contentLines() empty = %d, want 1", got)
	}
}

func TestContentLinesSingleShort(t *testing.T) {
	p := NewPromptInput()
	p.SetWidth(80)
	p.input.SetValue("hello")
	if got := p.contentLines(); got != 1 {
		t.Errorf("contentLines() = %d, want 1", got)
	}
}

func TestContentLinesHardNewlines(t *testing.T) {
	p := NewPromptInput()
	p.SetWidth(80)
	p.input.SetValue("line1\nline2\nline3")
	if got := p.contentLines(); got != 3 {
		t.Errorf("contentLines() = %d, want 3", got)
	}
}

func TestContentLinesSoftWrap(t *testing.T) {
	p := NewPromptInput()
	p.SetWidth(12) // narrow width to force wrapping

	// Create a line longer than the available text width.
	w := p.input.Width()
	long := strings.Repeat("a", w*2+1)
	p.input.SetValue(long)

	if got := p.contentLines(); got != 3 {
		t.Errorf("contentLines() = %d, want 3", got)
	}
}

func TestSetMaxHeightClampsToOne(t *testing.T) {
	p := NewPromptInput()
	p.SetMaxHeight(0)
	if p.maxHeight != 1 {
		t.Errorf("SetMaxHeight(0) = %d, want 1", p.maxHeight)
	}
	p.SetMaxHeight(-5)
	if p.maxHeight != 1 {
		t.Errorf("SetMaxHeight(-5) = %d, want 1", p.maxHeight)
	}
}

func TestSetMaxHeightPositive(t *testing.T) {
	p := NewPromptInput()
	p.SetMaxHeight(5)
	if p.maxHeight != 5 {
		t.Errorf("SetMaxHeight(5) = %d, want 5", p.maxHeight)
	}
}

func TestResizeToContentCapsAtMax(t *testing.T) {
	p := NewPromptInput()
	p.SetWidth(80)
	p.SetMaxHeight(3)

	p.input.SetValue("1\n2\n3\n4\n5")
	p.resizeToContent()
	if got := p.Height(); got != 3 {
		t.Errorf("Height() = %d, want 3 (capped at maxHeight)", got)
	}
}

func TestResizeToContentGrows(t *testing.T) {
	p := NewPromptInput()
	p.SetWidth(80)
	p.SetMaxHeight(10)

	if got := p.Height(); got != 1 {
		t.Errorf("Height() empty = %d, want 1", got)
	}

	p.input.SetValue("line1\nline2\nline3")
	p.resizeToContent()
	if got := p.Height(); got != 3 {
		t.Errorf("Height() 3 lines = %d, want 3", got)
	}
}

func TestSubmitReturnsMsg(t *testing.T) {
	p := NewPromptInput()
	p.SetWidth(80)
	p.input.SetValue("hello world")

	_, cmd := p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected cmd on submit, got nil")
	}
	msg := cmd()
	submit, ok := msg.(SubmitMsg)
	if !ok {
		t.Fatalf("expected SubmitMsg, got %T", msg)
	}
	if submit.Text != "hello world" {
		t.Errorf("SubmitMsg.Text = %q, want %q", submit.Text, "hello world")
	}
}

func TestSubmitResetsHeight(t *testing.T) {
	p := NewPromptInput()
	p.SetWidth(80)
	p.SetMaxHeight(10)

	p.input.SetValue("line1\nline2\nline3")
	p.resizeToContent()
	if p.Height() < 2 {
		t.Fatal("expected height > 1 before submit")
	}

	p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if got := p.Height(); got != 1 {
		t.Errorf("Height() after submit = %d, want 1", got)
	}
}

func TestSubmitEmptyNoOp(t *testing.T) {
	p := NewPromptInput()
	p.SetWidth(80)

	_, cmd := p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil {
		t.Error("expected nil cmd on empty submit")
	}
}

func TestNewlineKeepsOriginalPromptVisible(t *testing.T) {
	p := NewPromptInput()
	p.SetProduct("project")
	p.SetWidth(80)
	p.View()
	for i := 0; i < 3; i++ {
		p.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
		view := p.View()
		if !strings.Contains(view, "project") {
			t.Fatalf("newline %d hid the original prompt: %q", i+1, view)
		}
		if p.Height() != i+2 {
			t.Fatalf("height = %d, want %d", p.Height(), i+2)
		}
	}
}

func TestAltEnterDoesNotSubmit(t *testing.T) {
	p := NewPromptInput()
	p.SetWidth(80)
	p.input.SetValue("hello world")

	_, cmd := p.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	if cmd != nil {
		msg := cmd()
		if _, ok := msg.(SubmitMsg); ok {
			t.Error("Alt+Enter should not produce a SubmitMsg")
		}
	}
}

func TestPromptHistoryNavigation(t *testing.T) {
	p := NewPromptInput()
	p.SetWidth(80)
	for _, text := range []string{"  first prompt  ", "/status", " \t "} {
		p.input.SetValue(text)
		p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	}
	p.input.SetValue("unfinished 日本語")
	for _, step := range []struct {
		key  tea.KeyType
		want string
	}{
		{tea.KeyDown, "unfinished 日本語"},
		{tea.KeyUp, "/status"},
		{tea.KeyUp, "first prompt"},
		{tea.KeyUp, "first prompt"},
		{tea.KeyDown, "/status"},
		{tea.KeyDown, "unfinished 日本語"},
		{tea.KeyDown, "unfinished 日本語"},
	} {
		_, cmd := p.Update(tea.KeyMsg{Type: step.key})
		if got := p.input.Value(); got != step.want {
			t.Fatalf("%s: input = %q, want %q", step.key, got, step.want)
		}
		if cmd != nil {
			if _, ok := cmd().(SubmitMsg); ok {
				t.Fatal("history navigation submitted input")
			}
		}
	}
}

func TestPromptHistoryEmpty(t *testing.T) {
	p := NewPromptInput()
	for _, draft := range []string{"", "draft"} {
		p.input.SetValue(draft)
		for _, key := range []tea.KeyType{tea.KeyUp, tea.KeyDown} {
			p.Update(tea.KeyMsg{Type: key})
			if got := p.input.Value(); got != draft {
				t.Fatalf("%s: input = %q, want %q", key, got, draft)
			}
		}
	}
}

func TestPromptHistoryRetainsLast100(t *testing.T) {
	p := NewPromptInput()
	for i := 0; i < 105; i++ {
		p.input.SetValue(fmt.Sprintf("entry %d", i))
		p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	}
	if len(p.history) != 100 {
		t.Fatalf("history has %d entries, want 100", len(p.history))
	}
	p.input.SetValue("unfinished draft")
	for i := 104; i >= 5; i-- {
		p.Update(tea.KeyMsg{Type: tea.KeyUp})
		if got, want := p.input.Value(), fmt.Sprintf("entry %d", i); got != want {
			t.Fatalf("recalled %q, want %q", got, want)
		}
	}
	p.Update(tea.KeyMsg{Type: tea.KeyUp})
	if got := p.input.Value(); got != "entry 5" {
		t.Fatalf("oldest entry = %q, want entry 5", got)
	}
	for i := 0; i < 100; i++ {
		p.Update(tea.KeyMsg{Type: tea.KeyDown})
	}
	if got := p.input.Value(); got != "unfinished draft" {
		t.Fatalf("restored draft = %q", got)
	}
}

func TestPromptHistoryEditAndResubmit(t *testing.T) {
	p := NewPromptInput()
	p.input.SetValue("original")
	p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	p.Update(tea.KeyMsg{Type: tea.KeyUp})
	p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" edited")})
	_, cmd := p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || cmd().(SubmitMsg).Text != "original edited" {
		t.Fatal("edited history entry was not submitted")
	}
	for _, want := range []string{"original edited", "original"} {
		p.Update(tea.KeyMsg{Type: tea.KeyUp})
		if got := p.input.Value(); got != want {
			t.Fatalf("recalled %q, want %q", got, want)
		}
	}
	p.Update(tea.KeyMsg{Type: tea.KeyDown})
	p.Update(tea.KeyMsg{Type: tea.KeyDown})
	if got := p.input.Value(); got != "" {
		t.Fatalf("draft after resubmitting = %q, want empty", got)
	}
}

func TestPromptHistoryPreservesMultilineNavigation(t *testing.T) {
	for _, draft := range []string{"first\nsecond", strings.Repeat("word ", 8)} {
		t.Run(draft, func(t *testing.T) {
			p := NewPromptInput()
			p.SetWidth(30)
			p.input.SetValue("previous")
			p.Update(tea.KeyMsg{Type: tea.KeyEnter})
			p.input.SetValue(draft)
			p.Update(tea.KeyMsg{Type: tea.KeyUp})
			if got := p.input.Value(); got != draft {
				t.Fatalf("Up within multiline input recalled %q", got)
			}
			p.Update(tea.KeyMsg{Type: tea.KeyDown})
			if got := p.input.Value(); got != draft {
				t.Fatalf("Down within multiline input recalled %q", got)
			}
			p.Update(tea.KeyMsg{Type: tea.KeyUp})
			p.Update(tea.KeyMsg{Type: tea.KeyUp})
			if got := p.input.Value(); got != "previous" {
				t.Fatalf("Up at first visual line = %q, want previous", got)
			}
			p.Update(tea.KeyMsg{Type: tea.KeyDown})
			if got := p.input.Value(); got != draft {
				t.Fatalf("restored draft = %q, want %q", got, draft)
			}
			if p.Height() != 2 {
				t.Fatalf("restored draft height = %d, want 2", p.Height())
			}
		})
	}
}

func TestPromptHistoryKeepsCursorVisible(t *testing.T) {
	for _, content := range []struct {
		name string
		text string
	}{
		{"multiline", "one\ntwo\nthree\nfour\nTAIL"},
		{"wrapped", strings.Repeat("word ", 20) + "TAIL"},
	} {
		for _, restoreDraft := range []bool{false, true} {
			name := "recall"
			if restoreDraft {
				name = "draft"
			}
			t.Run(content.name+"/"+name, func(t *testing.T) {
				p := NewPromptInput()
				p.SetWidth(24)
				p.SetMaxHeight(3)
				if restoreDraft {
					p.input.SetValue("previous")
					p.Update(tea.KeyMsg{Type: tea.KeyEnter})
					p.input.SetValue(content.text)
					p.Update(tea.KeyMsg{Type: tea.KeyCtrlHome})
					p.Update(tea.KeyMsg{Type: tea.KeyUp})
					p.View()
					p.Update(tea.KeyMsg{Type: tea.KeyDown})
				} else {
					p.input.SetValue(content.text)
					p.Update(tea.KeyMsg{Type: tea.KeyEnter})
					p.View()
					p.Update(tea.KeyMsg{Type: tea.KeyUp})
				}
				if got := p.input.Value(); got != content.text {
					t.Fatalf("input = %q, want %q", got, content.text)
				}
				if p.Height() != 3 {
					t.Fatalf("height = %d, want 3", p.Height())
				}
				line := p.input.LineInfo()
				if p.input.Line() != p.input.LineCount()-1 || line.RowOffset != line.Height-1 {
					t.Fatal("cursor is not on the final visual line")
				}
				if view := p.View(); !strings.Contains(view, "TAIL") {
					t.Fatalf("final line containing cursor is hidden:\n%s", view)
				}
				p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'!'}})
				if p.input.Value() != content.text+"!" || !strings.Contains(p.View(), "TAIL!") {
					t.Fatal("editing did not append to the visible final line")
				}
			})
		}
	}
}

func TestPromptSigilContinuationIndent(t *testing.T) {
	p := NewPromptInput()
	p.SetProduct("MyApp")
	p.SetWidth(80)

	// The sigil for product mode is "◆ MyApp › ".
	// Continuation lines should be indented with spaces, not the sigil.
	p.input.SetValue("line1\nline2")
	p.resizeToContent()

	view := p.View()
	lines := strings.Split(view, "\n")
	if len(lines) < 2 {
		t.Fatalf("expected at least 2 lines, got %d", len(lines))
	}
	// Second line should not contain the product sigil character.
	if strings.Contains(lines[1], "◆") {
		t.Error("continuation line should not contain the product sigil")
	}
}

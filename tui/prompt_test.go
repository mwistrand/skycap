package tui

import (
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

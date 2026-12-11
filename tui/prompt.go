package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mwistrand/skycap/db"
	"github.com/mwistrand/skycap/internal/terminal"
)

// PromptInput is the multi-line text input at the bottom of the TUI.
type PromptInput struct {
	input        textarea.Model
	productName  string
	featureName  string
	width        int
	maxHeight    int
	promptWidth  int // visual width of the current sigil
	history      []string
	historyIndex int
	draft        string
}

// NewPromptInput creates a focused prompt ready for input.
func NewPromptInput() PromptInput {
	ta := textarea.New()
	ta.Focus()
	ta.CharLimit = 4096
	ta.ShowLineNumbers = false
	ta.EndOfBufferCharacter = ' '
	ta.SetHeight(1)
	ta.SetWidth(80)
	ta.Placeholder = ""

	// Enter submits; Alt+Enter inserts a newline. App.Update also translates
	// terminal Shift+Enter sequences to Alt+Enter before routing input here.
	ta.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("alt+enter"))

	bgStyle := lipgloss.NewStyle().Background(ColorBgMain)
	style := textarea.Style{
		Base:        bgStyle,
		Text:        bgStyle.Foreground(ColorTextPrim),
		Placeholder: bgStyle.Foreground(ColorTextMuted),
		CursorLine:  bgStyle.Foreground(ColorTextPrim),
		Prompt:      bgStyle,
		EndOfBuffer: bgStyle,
		LineNumber:  bgStyle,
	}
	ta.FocusedStyle = style
	ta.BlurredStyle = style

	return PromptInput{input: ta, maxHeight: 10}
}

// SetProduct updates the product context shown in the sigil.
func (p *PromptInput) SetProduct(name string) {
	p.productName = terminal.Text(name)
	p.featureName = ""
	p.updatePrompt()
}

// SetFeature updates the feature context shown in the sigil.
func (p *PromptInput) SetFeature(name string) {
	p.featureName = terminal.Text(name)
	p.updatePrompt()
}

// ClearFeature returns the sigil to product mode.
func (p *PromptInput) ClearFeature() {
	p.featureName = ""
	p.updatePrompt()
}

// SetWidth adjusts the input width on resize.
func (p *PromptInput) SetWidth(w int) {
	p.width = w
	p.updatePrompt()
}

// SetMaxHeight sets the maximum prompt height (in lines).
func (p *PromptInput) SetMaxHeight(h int) {
	if h < 1 {
		h = 1
	}
	p.maxHeight = h
}

// Height returns the current rendered height of the prompt in lines.
func (p *PromptInput) Height() int {
	return p.input.Height()
}

// Update handles key events. Returns a SubmitMsg on Enter.
func (p *PromptInput) Update(msg tea.Msg) (*PromptInput, tea.Cmd) {
	if keyMsg, ok := msg.(tea.KeyMsg); ok && !keyMsg.Alt {
		switch keyMsg.Type {
		case tea.KeyEnter:
			text := strings.TrimSpace(p.input.Value())
			if text == "" {
				return p, nil
			}
			p.history = append(p.history, text)
			if len(p.history) > db.InputHistoryLimit {
				p.history = p.history[len(p.history)-db.InputHistoryLimit:]
			}
			p.historyIndex = len(p.history)
			p.draft = ""
			p.input.Reset()
			p.resizeToContent()
			return p, func() tea.Msg { return SubmitMsg{Text: text} }
		case tea.KeyUp, tea.KeyDown:
			line := p.input.LineInfo()
			if keyMsg.Type == tea.KeyUp && p.input.Line() == 0 && line.RowOffset == 0 && p.historyIndex > 0 {
				if p.historyIndex == len(p.history) {
					p.draft = p.input.Value()
				}
				p.historyIndex--
			} else if keyMsg.Type == tea.KeyDown && p.input.Line() == p.input.LineCount()-1 && line.RowOffset == line.Height-1 && p.historyIndex < len(p.history) {
				p.historyIndex++
			} else {
				break
			}
			text := p.draft
			if p.historyIndex < len(p.history) {
				text = p.history[p.historyIndex]
			}
			p.input.SetValue(text)
			p.resizeToContent()
			// Refresh viewport content before Update scrolls to the cursor.
			p.input.View()
			msg = nil
		}
	}

	var cmd tea.Cmd
	// Let the textarea use the available space before it moves the cursor.
	// Otherwise inserting a newline in a one-row input scrolls the first
	// line away before resizeToContent has a chance to grow the input.
	p.input.SetHeight(p.maxHeight)
	p.input, cmd = p.input.Update(msg)
	p.resizeToContent()
	// Reposition the cursor using the final height, including when content
	// exceeds the height limit and must scroll.
	p.input.View()
	var scrollCmd tea.Cmd
	p.input, scrollCmd = p.input.Update(nil)
	return p, tea.Batch(cmd, scrollCmd)
}

// View renders the prompt.
func (p *PromptInput) View() string {
	return p.input.View()
}

// Focus ensures the input is focused.
func (p *PromptInput) Focus() {
	p.input.Focus()
}

// resizeToContent adjusts the textarea height to fit content, capped at maxHeight.
func (p *PromptInput) resizeToContent() {
	lines := p.contentLines()
	if lines > p.maxHeight {
		lines = p.maxHeight
	}
	p.input.SetHeight(lines)
}

// contentLines returns the number of visual lines the content occupies,
// accounting for soft wraps. The wrapping width must exclude the prompt/sigil
// width, since the textarea reserves that space for the prompt function.
func (p *PromptInput) contentLines() int {
	val := p.input.Value()
	if val == "" {
		return 1
	}

	w := p.input.Width() - p.promptWidth
	if w <= 0 {
		return 1
	}

	total := 0
	for _, line := range strings.Split(val, "\n") {
		vw := lipgloss.Width(line)
		if vw <= w {
			total++
		} else {
			total += (vw + w - 1) / w
		}
	}
	return total
}

func (p *PromptInput) updatePrompt() {
	var sigil string
	var sigilStyle lipgloss.Style

	if p.featureName != "" {
		sigil = "◈ " + p.productName + " › " + p.featureName + " › "
		sigilStyle = StyleFeatureAccentText
	} else if p.productName != "" {
		sigil = "◆ " + p.productName + " › "
		sigilStyle = StyleProductAccentText
	} else {
		sigil = "› "
		sigilStyle = StyleDimText
	}

	p.promptWidth = lipgloss.Width(sigil)
	continuationIndent := strings.Repeat(" ", p.promptWidth)

	p.input.SetPromptFunc(p.promptWidth, func(lineIdx int) string {
		if lineIdx == 0 {
			return sigilStyle.Render(sigil)
		}
		return continuationIndent
	})

	// SetWidth must be called after SetPromptFunc so it accounts for the prompt width.
	if p.width > 0 {
		p.input.SetWidth(p.width)
	}
	p.resizeToContent()
}

// StyleProductAccentText is the accent style used for product names in the prompt.
var StyleProductAccentText = StyleProductName

// StyleFeatureAccentText is the accent style used for feature names in the prompt.
var StyleFeatureAccentText = StyleFeatureName

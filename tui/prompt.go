package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// PromptInput is the text input at the bottom of the TUI.
type PromptInput struct {
	input       textinput.Model
	productName string
	featureName string
	width       int
}

// NewPromptInput creates a focused prompt ready for input.
func NewPromptInput() PromptInput {
	ti := textinput.New()
	ti.Focus()
	ti.CharLimit = 4096
	ti.Width = 80

	bgStyle := lipgloss.NewStyle().Background(ColorBgMain)
	ti.TextStyle = bgStyle.Foreground(ColorTextPrim)
	ti.PlaceholderStyle = bgStyle.Foreground(ColorTextMuted)
	ti.Cursor.Style = bgStyle

	return PromptInput{input: ti}
}

// SetProduct updates the product context shown in the sigil.
func (p *PromptInput) SetProduct(name string) {
	p.productName = name
	p.featureName = ""
	p.updatePrompt()
}

// SetFeature updates the feature context shown in the sigil.
func (p *PromptInput) SetFeature(name string) {
	p.featureName = name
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

// Update handles key events. Returns a SubmitMsg on Enter.
func (p *PromptInput) Update(msg tea.Msg) (*PromptInput, tea.Cmd) {
	if keyMsg, ok := msg.(tea.KeyMsg); ok {
		if keyMsg.Type == tea.KeyEnter {
			text := strings.TrimSpace(p.input.Value())
			if text == "" {
				return p, nil
			}
			p.input.SetValue("")
			return p, func() tea.Msg { return SubmitMsg{Text: text} }
		}
	}

	var cmd tea.Cmd
	p.input, cmd = p.input.Update(msg)
	return p, cmd
}

// View renders the prompt sigil + input.
func (p *PromptInput) View() string {
	return p.input.View()
}

// Focus ensures the input is focused.
func (p *PromptInput) Focus() {
	p.input.Focus()
}

func (p *PromptInput) updatePrompt() {
	promptWidth := 0
	if p.featureName != "" {
		sigil := "◈ " + p.productName + " › " + p.featureName + " › "
		p.input.Prompt = StyleFeatureAccentText.Render(sigil)
		promptWidth = len(sigil)
	} else if p.productName != "" {
		sigil := "◆ " + p.productName + " › "
		p.input.Prompt = StyleProductAccentText.Render(sigil)
		promptWidth = len(sigil)
	} else {
		p.input.Prompt = StyleDimText.Render("› ")
		promptWidth = 2
	}

	// Set the input width to fill the available space minus the prompt.
	if p.width > promptWidth+2 {
		p.input.Width = p.width - promptWidth - 2
	}
}

var (
	StyleProductAccentText = StyleProductName
	StyleFeatureAccentText = StyleFeatureName
)

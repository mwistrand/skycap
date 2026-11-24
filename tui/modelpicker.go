package tui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mwistrand/skycap/ai"
)

// ModelsLoadedMsg is sent when the async model fetch completes.
type ModelsLoadedMsg struct {
	Provider string
	Models   []ai.ModelInfo
	Err      error
}

// ModelSelectedMsg is sent when the user picks a model from the picker.
type ModelSelectedMsg struct {
	Model ai.ModelInfo
}

// ModelPickerDismissedMsg is sent when the user cancels the picker.
type ModelPickerDismissedMsg struct{}

// fetchModelsCmd returns a tea.Cmd that fetches models from the provider.
func fetchModelsCmd(ctx context.Context, provider ai.Provider, name string) tea.Cmd {
	return func() tea.Msg {
		models, err := provider.ListModels(ctx)
		return ModelsLoadedMsg{Provider: name, Models: models, Err: err}
	}
}

// ModelPicker is an interactive list for selecting a model.
type ModelPicker struct {
	models   []ai.ModelInfo
	cursor   int
	active   string // currently active model ID (for marking)
	width    int
	height   int
	offset   int // scroll offset for long lists
	provider string
}

// NewModelPicker creates a model picker with the given models.
func NewModelPicker(models []ai.ModelInfo, activeModel, provider string, width, height int) *ModelPicker {
	cursor := 0
	for i, m := range models {
		if m.ID == activeModel {
			cursor = i
			break
		}
	}

	return &ModelPicker{
		models:   models,
		cursor:   cursor,
		active:   activeModel,
		width:    width,
		height:   height,
		provider: provider,
	}
}

// Update handles key events for the model picker.
func (p *ModelPicker) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.Type {
		case tea.KeyUp, tea.KeyShiftTab:
			if p.cursor > 0 {
				p.cursor--
				p.ensureVisible()
			}
		case tea.KeyDown, tea.KeyTab:
			if p.cursor < len(p.models)-1 {
				p.cursor++
				p.ensureVisible()
			}
		case tea.KeyEnter:
			if len(p.models) > 0 {
				return func() tea.Msg {
					return ModelSelectedMsg{Model: p.models[p.cursor]}
				}
			}
		case tea.KeyEsc:
			return func() tea.Msg {
				return ModelPickerDismissedMsg{}
			}
		}
	}
	return nil
}

// ensureVisible adjusts the scroll offset so the cursor is visible.
func (p *ModelPicker) ensureVisible() {
	visible := p.visibleRows()
	if p.cursor < p.offset {
		p.offset = p.cursor
	} else if p.cursor >= p.offset+visible {
		p.offset = p.cursor - visible + 1
	}
}

// visibleRows returns how many model rows fit in the available height.
func (p *ModelPicker) visibleRows() int {
	// header(2) + footer(2) + padding
	available := p.height - 5
	if available < 1 {
		available = 1
	}
	return available
}

// View renders the model picker.
func (p *ModelPicker) View() string {
	var sb strings.Builder

	title := StyleProductName.Render(fmt.Sprintf("  Select a model (%s)", p.provider))
	subtitle := StyleDimText.Render("  ↑/↓ navigate · Enter select · Esc cancel")
	sb.WriteString(title + "\n")
	sb.WriteString(subtitle + "\n")
	sb.WriteString(StyleDimText.Render("  "+strings.Repeat("─", p.width-4)) + "\n")

	visible := p.visibleRows()
	end := p.offset + visible
	if end > len(p.models) {
		end = len(p.models)
	}

	for i := p.offset; i < end; i++ {
		m := p.models[i]

		if i == p.cursor {
			marker := StyleProductAccent.Render("  ▸ ")
			text := StyleProductName.Render(m.ID)
			if m.Name != "" && m.Name != m.ID {
				text += StyleDimText.Render(" (" + m.Name + ")")
			}
			if m.ID == p.active {
				text += StyleDimText.Render(" [current]")
			}
			sb.WriteString(marker + text + "\n")
		} else {
			marker := "    "
			text := StyleSecondaryText.Render(m.ID)
			if m.Name != "" && m.Name != m.ID {
				text += StyleDimText.Render(" (" + m.Name + ")")
			}
			if m.ID == p.active {
				text += StyleDimText.Render(" [current]")
			}
			sb.WriteString(marker + text + "\n")
		}
	}

	if len(p.models) > visible {
		scrollInfo := StyleDimText.Render(fmt.Sprintf("  showing %d-%d of %d", p.offset+1, end, len(p.models)))
		sb.WriteString(scrollInfo + "\n")
	}

	return lipgloss.NewStyle().Background(ColorBgMain).Width(p.width).Render(sb.String())
}

var StyleProductAccent = lipgloss.NewStyle().
	Foreground(ColorProductAccent).
	Background(ColorBgMain)

package tui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mwistrand/skycap/ai"
	"github.com/mwistrand/skycap/internal/terminal"
)

// ModelsLoadedMsg is sent when the async model fetch completes.
type ModelsLoadedMsg struct {
	Provider string
	Models   []ai.ModelInfo
	Err      error
}

// ModelSelectedMsg is sent when the user picks a model from the picker.
type ModelSelectedMsg struct {
	Model           ai.ModelInfo
	ReasoningEffort string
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
	models           []ai.ModelInfo
	cursor           int
	active           string // currently active model ID (for marking)
	width            int
	height           int
	offset           int // scroll offset for long lists
	provider         string
	choosingEffort   bool
	effortCursor     int
	activeEffort     string
	configuredModel  string
	configuredEffort string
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
	cursor, count := &p.cursor, len(p.models)
	if p.choosingEffort {
		cursor, count = &p.effortCursor, len(p.models[p.cursor].SupportedReasoningEfforts)
	}
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.Type {
		case tea.KeyUp, tea.KeyShiftTab:
			if *cursor > 0 {
				*cursor--
				p.ensureVisible()
			}
		case tea.KeyDown, tea.KeyTab:
			if *cursor < count-1 {
				*cursor++
				p.ensureVisible()
			}
		case tea.KeyEnter:
			if len(p.models) > 0 {
				model := p.models[p.cursor]
				if !p.choosingEffort && len(model.SupportedReasoningEfforts) > 0 {
					p.choosingEffort = true
					p.effortCursor, p.offset = 0, 0
					selected := model.DefaultReasoningEffort
					if model.ID == p.configuredModel && p.configuredEffort != "" {
						selected = p.configuredEffort
					}
					if model.ID == p.active {
						selected = p.activeEffort
					}
					for i, option := range model.SupportedReasoningEfforts {
						if option.Effort == selected {
							p.effortCursor = i
							break
						}
						if option.Effort == model.DefaultReasoningEffort {
							p.effortCursor = i
						}
					}
					p.ensureVisible()
					return nil
				}
				selection := ModelSelectedMsg{Model: model}
				if p.choosingEffort {
					selection.ReasoningEffort = model.SupportedReasoningEfforts[p.effortCursor].Effort
				}
				return func() tea.Msg {
					return selection
				}
			}
		case tea.KeyEsc:
			if p.choosingEffort {
				p.choosingEffort = false
				p.offset = 0
				p.ensureVisible()
				return nil
			}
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
	cursor := p.cursor
	if p.choosingEffort {
		cursor = p.effortCursor
	}
	if cursor < p.offset {
		p.offset = cursor
	} else if cursor >= p.offset+visible {
		p.offset = cursor - visible + 1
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

	heading, escape := fmt.Sprintf("Select a model (%s)", p.provider), "cancel"
	count, cursor := len(p.models), p.cursor
	if p.choosingEffort {
		heading, escape = "Select reasoning effort ("+p.models[p.cursor].ID+")", "back"
		count, cursor = len(p.models[p.cursor].SupportedReasoningEfforts), p.effortCursor
	}
	title := StyleProductName.Render("  " + terminal.Text(heading))
	subtitle := StyleDimText.Render("  ↑/↓ navigate · Enter select · Esc " + escape)
	sb.WriteString(title + "\n")
	sb.WriteString(subtitle + "\n")
	sb.WriteString(StyleDimText.Render("  "+strings.Repeat("─", max(0, p.width-4))) + "\n")

	visible := p.visibleRows()
	end := p.offset + visible
	if end > count {
		end = count
	}

	for i := p.offset; i < end; i++ {
		var id, name, tag string
		if p.choosingEffort {
			model := p.models[p.cursor]
			option := model.SupportedReasoningEfforts[i]
			id, name = option.Effort, option.Description
			if model.ID == p.active && id == p.activeEffort {
				tag = " [current]"
			} else if model.ID == p.configuredModel && id != "" && id == p.configuredEffort {
				tag = " [configured]"
			} else if id == model.DefaultReasoningEffort {
				tag = " [default]"
			}
			if id == "" {
				id, name = name, ""
			}
		} else {
			model := p.models[i]
			id, name = model.ID, model.Name
			if id == p.active {
				tag = " [current]"
			}
		}
		marker, style := "    ", StyleSecondaryText
		if i == cursor {
			marker, style = StyleProductAccent.Render("  ▸ "), StyleProductName
		}
		text := style.Render(terminal.Text(id))
		if name != "" && name != id {
			text += StyleDimText.Render(" (" + terminal.Text(name) + ")")
		}
		sb.WriteString(marker + text + StyleDimText.Render(tag) + "\n")
	}

	if count > visible {
		scrollInfo := StyleDimText.Render(fmt.Sprintf("  showing %d-%d of %d", p.offset+1, end, count))
		sb.WriteString(scrollInfo + "\n")
	}

	return lipgloss.NewStyle().Background(ColorBgMain).Width(p.width).Render(sb.String())
}

var StyleProductAccent = lipgloss.NewStyle().
	Foreground(ColorProductAccent).
	Background(ColorBgMain)

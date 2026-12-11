package tui

import (
	"runtime"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// HintBar shows available commands at the bottom of the TUI.
type HintBar struct {
	inFeatureMode bool
	width         int
	status        string
}

// NewHintBar creates an empty hint bar.
func NewHintBar() HintBar {
	return HintBar{}
}

// SetFeatureMode toggles feature-mode hints.
func (h *HintBar) SetFeatureMode(featureMode bool) {
	h.inFeatureMode = featureMode
}

// SetWidth adjusts the bar width.
func (h *HintBar) SetWidth(w int) {
	h.width = w
}

// View renders the hint bar.
func (h *HintBar) View() string {
	if h.status != "" {
		return StyleHintBar.Width(h.width).MaxHeight(1).
			Render(StyleHintKey.MaxWidth(h.width).Render("  " + h.status))
	}
	newlineHint := "Shift/Alt+Enter newline"
	if runtime.GOOS == "darwin" {
		newlineHint = "Shift/Option+Enter newline"
	}

	var hints []string
	if h.inFeatureMode {
		hints = []string{newlineHint, "/feature", "/generate", "/model", "/session", "/product", "/status", "/help"}
	} else {
		hints = []string{newlineHint, "/product", "/feature", "/generate", "/model", "/session", "/status", "/help"}
	}

	hints = append([]string{"Drag to copy", "Wheel/PgUp/PgDn scroll"}, hints...)

	var styled []string
	for _, hint := range hints {
		styled = append(styled, StyleHintKey.Render(hint))
	}

	content := "  " + strings.Join(styled, StyleHintSep.Render("  ·  "))
	return StyleHintBar.Width(h.width).MaxHeight(1).
		Render(lipgloss.NewStyle().MaxWidth(h.width).Render(content))
}

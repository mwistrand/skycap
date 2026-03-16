package tui

import "strings"

// HintBar shows available commands at the bottom of the TUI.
type HintBar struct {
	inFeatureMode bool
	width         int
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
	var hints []string
	if h.inFeatureMode {
		hints = []string{"Alt+Enter newline", "/feature", "/generate", "/model", "/session", "/product", "/status", "/help"}
	} else {
		hints = []string{"Alt+Enter newline", "/product", "/feature", "/generate", "/model", "/session", "/status", "/help"}
	}

	var styled []string
	for _, hint := range hints {
		styled = append(styled, StyleHintKey.Render(hint))
	}

	content := "  " + strings.Join(styled, StyleHintSep.Render("  ·  "))
	return StyleHintBar.Width(h.width).Render(content)
}

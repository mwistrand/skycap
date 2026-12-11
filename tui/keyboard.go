package tui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
)

// normalizeShiftEnter translates modified Enter sequences before palette and
// prompt handling. Bubble Tea v1 exposes these as an unexported unknown CSI
// message, whose String method contains the sequence's decimal byte values.
// Reuse Alt+Enter, the newline event understood by the existing textarea.
func normalizeShiftEnter(msg tea.Msg) tea.Msg {
	if sequence, ok := msg.(fmt.Stringer); ok {
		switch sequence.String() {
		case "?CSI[49 51 59 50 117]?", // CSI 13;2u (Kitty/CSI-u)
			"?CSI[50 55 59 50 59 49 51 126]?": // CSI 27;2;13~ (modifyOtherKeys)
			return tea.KeyMsg{Type: tea.KeyEnter, Alt: true}
		}
	}
	return msg
}

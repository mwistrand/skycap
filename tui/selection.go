package tui

import (
	"strings"
	"time"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type selectionPoint struct{ x, y int }

type textSelection struct {
	lines         []string
	start, end    selectionPoint
	chat          *viewport.Model
	chatTop       int
	initialOffset int
	frame         []string
	pointer       selectionPoint
	scrollPending bool
}

type selectionScrollMsg struct{ selection *textSelection }
type clipboardCopiedMsg struct{ err error }
type clearClipboardStatusMsg uint64

func (a *App) selectText(msg tea.MouseMsg) (bool, tea.Cmd) {
	if !a.ready || a.width < 1 || a.height < 1 || msg.Shift {
		a.selection = nil
		return false, nil
	}
	point := selectionPoint{min(max(msg.X, 0), a.width-1), min(max(msg.Y, 0), a.height-1)}
	switch {
	case msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress:
		if msg.X < 0 || msg.X >= a.width || msg.Y < 0 || msg.Y >= a.height {
			return true, nil
		}
		// Freeze the visible frame so streaming cannot change text under the drag.
		a.selection = &textSelection{
			lines: strings.Split(a.renderView(), "\n"),
			start: point, end: point,
		}
		s := a.selection
		s.chatTop = a.chatTop()
		if a.modelPicker == nil && a.loginCancel == nil &&
			point.y >= s.chatTop && point.y < s.chatTop+a.chatView.height {
			chat := a.chatView.viewport
			chat.Height = min(chat.Height, a.height-s.chatTop)
			s.chat = &chat
			s.initialOffset = chat.YOffset
			s.frame = s.lines
			full := chat
			full.Height = max(full.TotalLineCount(), full.Height)
			full.SetYOffset(0)
			s.lines = strings.Split(full.View(), "\n")
			s.setEnd(point)
			s.start = s.end
		}
		return true, nil
	case a.selection != nil && msg.Action == tea.MouseActionMotion && msg.Button == tea.MouseButtonLeft:
		a.selection.setEnd(point)
		return true, a.selection.scrollCmd()
	case a.selection != nil && msg.Action == tea.MouseActionRelease &&
		(msg.Button == tea.MouseButtonLeft || msg.Button == tea.MouseButtonNone):
		a.selection.setEnd(point)
		if a.selection.chat != nil && a.selection.chat.YOffset != a.selection.initialOffset {
			a.chatView.viewport.SetYOffset(a.selection.chat.YOffset)
		}
		text := a.selection.text()
		a.selection = nil
		if strings.TrimSpace(text) == "" {
			return true, nil
		}
		return true, func() tea.Msg {
			return clipboardCopiedMsg{err: clipboard.WriteAll(text)}
		}
	default:
		a.selection = nil
		return false, nil
	}
}

func (s *textSelection) setEnd(point selectionPoint) {
	s.pointer = point
	if s.chat != nil {
		point.y = s.chat.YOffset + min(max(point.y-s.chatTop, 0), s.chat.Height-1)
	}
	s.end = point
}

func (s *textSelection) scrollDirection() int {
	if s.chat == nil {
		return 0
	}
	if s.pointer.y <= s.chatTop && !s.chat.AtTop() {
		return -1
	}
	if s.pointer.y >= s.chatTop+s.chat.Height-1 && !s.chat.AtBottom() {
		return 1
	}
	return 0
}

func (s *textSelection) scrollCmd() tea.Cmd {
	if s.scrollPending || s.scrollDirection() == 0 {
		return nil
	}
	s.scrollPending = true
	return tea.Tick(75*time.Millisecond, func(time.Time) tea.Msg {
		return selectionScrollMsg{selection: s}
	})
}

func (a *App) scrollSelection(msg selectionScrollMsg) tea.Cmd {
	s := a.selection
	if s == nil || s != msg.selection {
		return nil
	}
	s.scrollPending = false
	if direction := s.scrollDirection(); direction != 0 {
		s.chat.SetYOffset(s.chat.YOffset + direction)
		a.chatView.viewport.SetYOffset(s.chat.YOffset)
		s.setEnd(s.pointer)
		return s.scrollCmd()
	}
	return nil
}

func (s *textSelection) bounds() (selectionPoint, selectionPoint) {
	start, end := s.start, s.end
	if start.y > end.y || (start.y == end.y && start.x > end.x) {
		start, end = end, start
	}
	return start, end
}

func (s *textSelection) columns(y int) (int, int) {
	start, end := s.bounds()
	line := ansi.Strip(s.lines[y])
	left, right := 0, ansi.StringWidth(line)
	if y == start.y {
		left = start.x
	}
	if y == end.y {
		right = end.x + 1
	}
	// Include whole graphemes when an endpoint lands inside a wide character.
	column := 0
	for line != "" {
		cluster, width := ansi.FirstGraphemeCluster(line, ansi.GraphemeWidth)
		if left > column && left < column+width {
			left = column
		}
		if right > column && right < column+width {
			right = column + width
		}
		column += width
		line = line[len(cluster):]
	}
	return left, right
}

func (s *textSelection) text() string {
	if s.start == s.end {
		return ""
	}
	start, end := s.bounds()
	lines := make([]string, 0, end.y-start.y+1)
	for y := start.y; y <= end.y; y++ {
		left, right := s.columns(y)
		line := ansi.Cut(ansi.Strip(s.lines[y]), left, right)
		lines = append(lines, strings.TrimRight(line, " \t"))
	}
	return strings.Join(lines, "\n")
}

func (s *textSelection) view() string {
	visible, offset := s.lines, 0
	if s.chat != nil {
		offset = s.chat.YOffset
		visible = s.lines[offset : offset+s.chat.Height]
	}
	lines := append([]string(nil), visible...)
	if s.start != s.end {
		start, end := s.bounds()
		style := lipgloss.NewStyle().Foreground(ColorBgMain).Background(ColorProductAccent)
		for y := max(start.y, offset); y <= min(end.y, offset+len(lines)-1); y++ {
			left, right := s.columns(y)
			line := lines[y-offset]
			lines[y-offset] = ansi.Cut(line, 0, left) +
				style.Render(ansi.Cut(ansi.Strip(line), left, right)) +
				ansi.Cut(line, right, ansi.StringWidth(line))
		}
	}
	if s.chat != nil {
		frame := append([]string(nil), s.frame...)
		copy(frame[s.chatTop:], lines)
		return strings.Join(frame, "\n")
	}
	return strings.Join(lines, "\n")
}

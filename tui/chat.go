package tui

import (
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mwistrand/skycap/internal/terminal"
)

// ChatView manages the scrollable chat message area.
type ChatView struct {
	viewport viewport.Model
	messages []ChatMessage
	width    int
	height   int

	inFeatureMode bool
}

// NewChatView creates an empty chat viewport.
func NewChatView(width, height int) ChatView {
	vp := viewport.New(width, height)
	// Reserve typing and cursor keys for the prompt; pager shortcuts include letters.
	vp.KeyMap = viewport.KeyMap{
		PageUp:   key.NewBinding(key.WithKeys("pgup")),
		PageDown: key.NewBinding(key.WithKeys("pgdown")),
	}
	vp.Style = lipgloss.NewStyle().Background(ColorBgMain)
	vp.SetContent("")
	return ChatView{
		viewport: vp,
		width:    width,
		height:   height,
	}
}

// SetSize updates the viewport dimensions while preserving the scroll position.
// When only the height changes (e.g., prompt grows/shrinks during typing), the
// content is unchanged so we skip the expensive rerender.
func (c *ChatView) SetSize(width, height int) {
	offset := c.viewport.YOffset
	widthChanged := c.width != width
	c.width = width
	c.height = height
	c.viewport.Width = width
	c.viewport.Height = height
	if widthChanged {
		c.rerender()
	}
	c.viewport.SetYOffset(offset)
}

// SetFeatureMode controls the user badge color. The change takes effect on the
// next render (e.g., when a message is added or the viewport is resized).
func (c *ChatView) SetFeatureMode(featureMode bool) {
	c.inFeatureMode = featureMode
}

// AddMessage appends a message and scrolls to the bottom.
func (c *ChatView) AddMessage(msg ChatMessage) {
	if msg.Time.IsZero() {
		msg.Time = time.Now()
	}
	c.messages = append(c.messages, msg)
	c.rerender()
	c.viewport.GotoBottom()
}

// updateLastMessage replaces the content of the last message (for streaming updates).
func (c *ChatView) updateLastMessage(content string) {
	if len(c.messages) == 0 {
		return
	}
	c.messages[len(c.messages)-1].Content = content
	c.rerender()
	c.viewport.GotoBottom()
}

// replaceLastAIMessage finds the most recent AI message and replaces its content.
// This is used to update the "..." placeholder when the AI produces no text
// (e.g., tool-only responses), even if system messages were added after it.
func (c *ChatView) replaceLastAIMessage(content string) {
	for i := len(c.messages) - 1; i >= 0; i-- {
		if c.messages[i].Role == RoleAI {
			if content == "" {
				// Remove the message entirely to avoid phantom empty entries.
				c.messages = append(c.messages[:i], c.messages[i+1:]...)
			} else {
				c.messages[i].Content = content
			}
			c.rerender()
			c.viewport.GotoBottom()
			return
		}
	}
}

// Update delegates to the viewport for scrolling.
func (c *ChatView) Update(msg tea.Msg) (*ChatView, tea.Cmd) {
	var cmd tea.Cmd
	c.viewport, cmd = c.viewport.Update(msg)
	return c, cmd
}

// View returns the rendered viewport.
func (c *ChatView) View() string {
	return c.viewport.View()
}

// rerender rebuilds the viewport content from all messages.
func (c *ChatView) rerender() {
	var lines []string
	maxContentWidth := c.width - 4 // leave room for borders/padding

	padLine := lipgloss.NewStyle().
		Width(c.width).
		Background(ColorBgMain)

	for _, msg := range c.messages {
		rendered := c.renderMessage(msg, maxContentWidth)
		for _, line := range strings.Split(rendered, "\n") {
			lines = append(lines, padLine.Render(line))
		}
		lines = append(lines, padLine.Render("")) // blank line between messages
	}

	c.viewport.SetContent(strings.Join(lines, "\n"))
}

func (c *ChatView) renderMessage(msg ChatMessage, maxWidth int) string {
	msg.Content = terminal.Text(msg.Content)
	switch msg.Role {
	case RoleUser:
		style := StyleUserMsg
		if c.inFeatureMode {
			style = StyleUserMsgFeature
		}
		return style.Width(maxWidth).Render(lipglossWrap(msg.Content, maxWidth-2))

	case RoleAI:
		return StyleAIBorder.Width(maxWidth).Render(strings.TrimRight(msg.Content, " \t\n\r"))

	case RoleCommand:
		return StyleCommandMsg.Render("  ─ " + msg.Content)

	case RoleArtifact:
		return StyleArtifactBox.Width(maxWidth).Render(msg.Content)

	case RoleSystem:
		if strings.HasPrefix(msg.Content, "✗") {
			return StyleErrorMsg.Render("  " + msg.Content)
		}
		return StyleSystemMsg.Render("  " + msg.Content)

	default:
		return msg.Content
	}
}

// lipglossWrap wraps content on word boundaries by display width
// (lipgloss.Width) rather than byte count, so multi-byte runes (Unicode
// punctuation, emoji, CJK) line up with the rest of this file's width
// math. A single token wider than maxWidth is still emitted unbroken.
func lipglossWrap(s string, maxWidth int) string {
	if maxWidth <= 0 || lipgloss.Width(s) <= maxWidth {
		return s
	}

	var result strings.Builder
	words := strings.Fields(s)
	lineLen := 0

	for i, w := range words {
		wWidth := lipgloss.Width(w)
		if i > 0 && lineLen+1+wWidth > maxWidth {
			result.WriteByte('\n')
			lineLen = 0
		} else if i > 0 {
			result.WriteByte(' ')
			lineLen++
		}
		result.WriteString(w)
		lineLen += wWidth
	}

	return result.String()
}

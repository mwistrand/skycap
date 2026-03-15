package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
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
	vp.Style = lipgloss.NewStyle().Background(ColorBgMain)
	vp.SetContent("")
	return ChatView{
		viewport: vp,
		width:    width,
		height:   height,
	}
}

// SetSize updates the viewport dimensions, preserving the scroll position.
// If the viewport was pinned to the bottom (the common case during active
// conversation), it stays pinned after the resize so the chat doesn't
// visually bounce when the prompt grows or shrinks.
func (c *ChatView) SetSize(width, height int) {
	atBottom := c.viewport.AtBottom()
	c.width = width
	c.height = height
	c.viewport.Width = width
	c.viewport.Height = height
	c.rerender()
	if atBottom {
		c.viewport.GotoBottom()
	}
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
			c.messages[i].Content = content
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
	switch msg.Role {
	case RoleUser:
		badge := StyleProductName.Bold(true).Render("me")
		if c.inFeatureMode {
			badge = StyleFeatureName.Bold(true).Render("me")
		}
		return fmt.Sprintf("  %s  %s", badge, lipglossWrap(msg.Content, maxWidth))

	case RoleAI:
		return StyleAIBorder.Width(maxWidth).Render(msg.Content)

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

// lipglossWrap is a simple word wrapper for content.
func lipglossWrap(s string, maxWidth int) string {
	if maxWidth <= 0 || len(s) <= maxWidth {
		return s
	}

	var result strings.Builder
	words := strings.Fields(s)
	lineLen := 0

	for i, w := range words {
		if i > 0 && lineLen+1+len(w) > maxWidth {
			result.WriteString("\n         ") // indent continuation
			lineLen = 9
		} else if i > 0 {
			result.WriteByte(' ')
			lineLen++
		}
		result.WriteString(w)
		lineLen += len(w)
	}

	return result.String()
}

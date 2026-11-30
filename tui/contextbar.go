package tui

import (
	"github.com/charmbracelet/lipgloss"
	"github.com/mwistrand/skycap/internal/terminal"
)

// ContextBar displays the current product/feature context at the top of the TUI.
type ContextBar struct {
	productName string
	featureName string
	modelName   string
	statusTag   string // e.g. "intake 3/5", "ready to generate"
	width       int
}

// NewContextBar creates a context bar with no active context.
func NewContextBar() ContextBar {
	return ContextBar{}
}

// SetProduct switches to product mode.
func (c *ContextBar) SetProduct(name string) {
	c.productName = terminal.Text(name)
	c.featureName = ""
	c.statusTag = ""
}

// SetFeature switches to feature mode.
func (c *ContextBar) SetFeature(name string) {
	c.featureName = terminal.Text(name)
	c.statusTag = ""
}

// ClearFeature returns to product mode.
func (c *ContextBar) ClearFeature() {
	c.featureName = ""
	c.statusTag = ""
}

// SetStatusTag sets the compact status indicator shown after the breadcrumb.
func (c *ContextBar) SetStatusTag(tag string) {
	c.statusTag = tag
}

// SetWidth updates the bar width on resize.
func (c *ContextBar) SetWidth(w int) {
	c.width = w
}

// SetModel updates the displayed model name.
func (c *ContextBar) SetModel(name string) {
	c.modelName = terminal.Text(name)
}

// InFeatureMode returns true if a feature is active.
func (c *ContextBar) InFeatureMode() bool {
	return c.featureName != ""
}

// View renders the context bar.
func (c *ContextBar) View() string {
	modelTag := ""
	if c.modelName != "" {
		modelTag = StyleDimText.Render(" model:") + StyleSecondaryText.Render(c.modelName)
	}

	if c.productName == "" {
		left := StyleSecondaryText.Render("  No product active. Run /product open <name> or /init")
		if modelTag != "" {
			left += StyleDimText.Render("  ·") + modelTag
		}
		return StyleContextBarBg.Width(c.width).Render(left)
	}

	var badge, breadcrumb string

	if c.featureName != "" {
		badge = StyleFeatureBadge.Render("FEATURE")
		breadcrumb = StyleDimText.Render(c.productName) +
			StyleDimText.Render(" › ") +
			StyleFeatureName.Render(c.featureName)
	} else {
		badge = StyleProductBadge.Render("PRODUCT")
		breadcrumb = StyleProductName.Render(c.productName)
	}

	var tagStr string
	if c.statusTag != "" {
		tagStr = StyleDimText.Render(" [") +
			StyleSecondaryText.Render(c.statusTag) +
			StyleDimText.Render("]")
	}

	gap := lipgloss.NewStyle().Background(ColorBgMain).Render("  ")
	left := badge + gap + breadcrumb + tagStr
	if modelTag != "" {
		left += StyleDimText.Render("  ·") + modelTag
	}

	return StyleContextBarBg.Width(c.width).Render(
		lipgloss.NewStyle().Padding(0, 1).Background(ColorBgMain).Render(left),
	)
}

package tui

import "github.com/charmbracelet/lipgloss"

// Color palette — terminal-safe hex values.
var (
	ColorBg        = lipgloss.Color("#0c0c10")
	ColorBgPanel   = lipgloss.Color("#111116")
	ColorBgSubtle  = lipgloss.Color("#0f0f14")
	ColorBorder    = lipgloss.Color("#1e1e28")
	ColorTextPrim  = lipgloss.Color("#e8e6f0")
	ColorTextSec   = lipgloss.Color("#9d9baa")
	ColorTextMuted = lipgloss.Color("#4a4a62")

	// Product (purple)
	ColorProductBadgeBg = lipgloss.Color("#2a1f4a")
	ColorProductAccent  = lipgloss.Color("#a78bfa")
	ColorProductDim     = lipgloss.Color("#7c3aed")

	// Feature (teal)
	ColorFeatureBadgeBg = lipgloss.Color("#0f2d2d")
	ColorFeatureAccent  = lipgloss.Color("#2dd4bf")
	ColorFeatureDim     = lipgloss.Color("#0d9488")

	// Amber for sessions/checkpoints
	ColorSessionAccent = lipgloss.Color("#f59e0b")

	// Coral for generated artifacts
	ColorArtifactAccent = lipgloss.Color("#f97316")

	// Error
	ColorError = lipgloss.Color("#ef4444")
)

// Reusable styles.
var (
	StyleTitleBar = lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorTextPrim).
			Background(ColorBgPanel).
			Padding(0, 1)

	StyleProductBadge = lipgloss.NewStyle().
				Bold(true).
				Foreground(ColorProductAccent).
				Background(ColorProductBadgeBg).
				Padding(0, 1)

	StyleFeatureBadge = lipgloss.NewStyle().
				Bold(true).
				Foreground(ColorFeatureAccent).
				Background(ColorFeatureBadgeBg).
				Padding(0, 1)

	StyleContextBarBg = lipgloss.NewStyle().
				Background(ColorBgPanel)

	StyleProductName = lipgloss.NewStyle().
				Foreground(ColorProductAccent)

	StyleFeatureName = lipgloss.NewStyle().
				Foreground(ColorFeatureAccent)

	StyleDimText = lipgloss.NewStyle().
			Foreground(ColorTextMuted)

	StyleSecondaryText = lipgloss.NewStyle().
				Foreground(ColorTextSec)

	StyleUserBadge = lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorTextPrim)

	StyleAIBorder = lipgloss.NewStyle().
			BorderLeft(true).
			BorderStyle(lipgloss.NormalBorder()).
			BorderForeground(ColorBorder).
			PaddingLeft(1).
			Foreground(ColorTextSec)

	StyleCommandMsg = lipgloss.NewStyle().
			Foreground(ColorTextMuted)

	StyleArtifactBox = lipgloss.NewStyle().
				BorderLeft(true).
				BorderStyle(lipgloss.ThickBorder()).
				BorderForeground(ColorArtifactAccent).
				PaddingLeft(1).
				Foreground(ColorTextPrim)

	StyleSystemMsg = lipgloss.NewStyle().
			Italic(true).
			Foreground(ColorTextMuted)

	StyleErrorMsg = lipgloss.NewStyle().
			Foreground(ColorError)

	StyleHintBar = lipgloss.NewStyle().
			Foreground(ColorTextMuted).
			Background(ColorBgPanel).
			Padding(0, 1)
)

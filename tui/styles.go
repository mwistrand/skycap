package tui

import "github.com/charmbracelet/lipgloss"

// Color palette — terminal-safe hex values.
// ColorBgMain is the single background color used across the entire TUI.
var (
	ColorBgMain    = lipgloss.Color("#1c2030")
	ColorBorder    = lipgloss.Color("#2e3348")
	ColorBorderDim = lipgloss.Color("#252a3a")
	ColorTextPrim  = lipgloss.Color("#e2e4e9")
	ColorTextSec   = lipgloss.Color("#a0a4b4")
	ColorTextMuted = lipgloss.Color("#585e72")

	// Product (purple)
	ColorProductBadgeBg = lipgloss.Color("#2a1f4a")
	ColorProductAccent  = lipgloss.Color("#b49bff")
	ColorProductDim     = lipgloss.Color("#7c3aed")

	// Feature (teal)
	ColorFeatureBadgeBg = lipgloss.Color("#0f2d2d")
	ColorFeatureAccent  = lipgloss.Color("#3fe8d0")
	ColorFeatureDim     = lipgloss.Color("#0d9488")

	// User message backgrounds (subtle lift from ColorBgMain)
	ColorUserMsgBg        = lipgloss.Color("#252a3e")
	ColorUserMsgBgFeature = lipgloss.Color("#1a2e2e")

	// Amber for sessions/checkpoints
	ColorSessionAccent = lipgloss.Color("#f5ad1b")

	// Coral for generated artifacts
	ColorArtifactAccent = lipgloss.Color("#ff8533")

	// Error
	ColorError = lipgloss.Color("#f87171")

	// Logo gradient (purple tones)
	ColorLogoLight = lipgloss.Color("#c4b5fd")
	ColorLogoDim   = lipgloss.Color("#7c3aed")
)

// Reusable styles — all use ColorBgMain as background.
var (
	StyleTitleBar = lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorLogoLight).
			Background(ColorBgMain).
			Padding(0, 1)

	StyleTitleAccent = lipgloss.NewStyle().
				Foreground(ColorLogoDim).
				Background(ColorBgMain)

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
				Background(ColorBgMain)

	StyleProductName = lipgloss.NewStyle().
				Foreground(ColorProductAccent).
				Background(ColorBgMain)

	StyleFeatureName = lipgloss.NewStyle().
				Foreground(ColorFeatureAccent).
				Background(ColorBgMain)

	StyleDimText = lipgloss.NewStyle().
			Foreground(ColorTextMuted).
			Background(ColorBgMain)

	StyleSecondaryText = lipgloss.NewStyle().
				Foreground(ColorTextSec).
				Background(ColorBgMain)

	StyleUserBadge = lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorTextPrim).
			Background(ColorBgMain)

	StyleAIBorder = lipgloss.NewStyle().
			BorderLeft(true).
			BorderStyle(lipgloss.NormalBorder()).
			BorderForeground(ColorProductAccent).
			BorderBackground(ColorBgMain).
			PaddingLeft(1).
			Foreground(ColorTextSec).
			Background(ColorBgMain)

	StyleCommandMsg = lipgloss.NewStyle().
			Foreground(ColorTextSec).
			Background(ColorBgMain)

	StyleArtifactBox = lipgloss.NewStyle().
				BorderLeft(true).
				BorderStyle(lipgloss.ThickBorder()).
				BorderForeground(ColorArtifactAccent).
				BorderBackground(ColorBgMain).
				PaddingLeft(1).
				Foreground(ColorTextPrim).
				Background(ColorBgMain)

	StyleSystemMsg = lipgloss.NewStyle().
			Italic(true).
			Foreground(ColorTextSec).
			Background(ColorBgMain)

	StyleErrorMsg = lipgloss.NewStyle().
			Foreground(ColorError).
			Bold(true).
			Background(ColorBgMain)

	StyleUserMsg = lipgloss.NewStyle().
			Foreground(ColorTextPrim).
			Background(ColorUserMsgBg).
			PaddingLeft(1).
			PaddingRight(1)

	StyleUserMsgFeature = lipgloss.NewStyle().
				Foreground(ColorTextPrim).
				Background(ColorUserMsgBgFeature).
				PaddingLeft(1).
				PaddingRight(1)

	StyleHintBar = lipgloss.NewStyle().
			Foreground(ColorTextMuted).
			Background(ColorBgMain)

	StyleHintKey = lipgloss.NewStyle().
			Foreground(ColorTextSec).
			Background(ColorBgMain)

	StyleHintSep = lipgloss.NewStyle().
			Foreground(ColorBorderDim).
			Background(ColorBgMain)
)

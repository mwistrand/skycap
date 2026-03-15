package tui

import (
	"strings"
	"testing"
)

func TestInitReturnsNil(t *testing.T) {
	app := newTestApp(t)
	if cmd := app.Init(); cmd != nil {
		t.Error("Init() should return nil")
	}
}

func TestRenderLogoContainsName(t *testing.T) {
	logo := renderLogo()
	if !strings.Contains(logo, "skycap") {
		t.Errorf("renderLogo() = %q, want it to contain 'skycap'", logo)
	}
}

func TestViewRowCount(t *testing.T) {
	app := newTestApp(t)
	app.ready = true

	output := app.View()
	lines := strings.Split(output, "\n")
	if len(lines) != app.height {
		t.Errorf("View() produced %d lines, want %d", len(lines), app.height)
	}
}

func TestViewNotReadyRowCount(t *testing.T) {
	app := newTestApp(t)
	app.ready = false

	output := app.View()
	lines := strings.Split(output, "\n")
	if len(lines) != app.height {
		t.Errorf("View() not-ready produced %d lines, want %d", len(lines), app.height)
	}
}

func TestLayoutPromptWidth(t *testing.T) {
	app := newTestApp(t)
	app.width = 100
	app.height = 30
	app.layout()

	// SetWidth sets p.width = width - 2, then updatePrompt subtracts
	// the sigil width. With no product, sigil is "› " (2 chars).
	// So input.Width = (100 - 2) - 2 - 2 = 94.
	want := 94
	if app.prompt.input.Width != want {
		t.Errorf("prompt width = %d, want %d", app.prompt.input.Width, want)
	}
}

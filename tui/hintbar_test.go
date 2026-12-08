package tui

import (
	"strings"
	"testing"
)

func TestHintBarViewContainsExpectedHints(t *testing.T) {
	h := NewHintBar()
	h.SetWidth(160)

	view := h.View()
	for _, hint := range []string{"Drag to copy", "Wheel/PgUp/PgDn scroll", "/product", "/feature", "/help"} {
		if !strings.Contains(view, hint) {
			t.Errorf("expected %q in hint bar output", hint)
		}
	}
}

func TestHintBarViewSingleLine(t *testing.T) {
	h := NewHintBar()
	h.SetWidth(120)

	view := h.View()
	lines := strings.Split(view, "\n")
	if len(lines) != 1 {
		t.Errorf("expected 1 line, got %d", len(lines))
	}
}

func TestHintBarFeatureModeOrder(t *testing.T) {
	h := NewHintBar()
	h.SetWidth(160)
	h.SetFeatureMode(true)

	view := h.View()
	featureIdx := strings.Index(view, "/feature")
	productIdx := strings.Index(view, "/product")
	if featureIdx < 0 || productIdx < 0 {
		t.Fatal("expected both /feature and /product in view")
	}
	if featureIdx > productIdx {
		t.Error("in feature mode, /feature should appear before /product")
	}
}

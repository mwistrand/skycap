package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mwistrand/skycap/ai"
)

func TestModelPickerCursorStartsOnActive(t *testing.T) {
	models := []ai.ModelInfo{
		{ID: "model-a", Name: "Model A"},
		{ID: "model-b", Name: "Model B"},
		{ID: "model-c", Name: "Model C"},
	}

	picker := NewModelPicker(models, "model-b", "test", 80, 20)
	if picker.cursor != 1 {
		t.Errorf("cursor = %d, want 1 (should start on active model)", picker.cursor)
	}
}

func TestModelPickerCursorDefaultsToFirst(t *testing.T) {
	models := []ai.ModelInfo{
		{ID: "model-a", Name: "Model A"},
		{ID: "model-b", Name: "Model B"},
	}

	picker := NewModelPicker(models, "nonexistent", "test", 80, 20)
	if picker.cursor != 0 {
		t.Errorf("cursor = %d, want 0", picker.cursor)
	}
}

func TestModelPickerNavigation(t *testing.T) {
	models := []ai.ModelInfo{
		{ID: "model-a", Name: "Model A"},
		{ID: "model-b", Name: "Model B"},
		{ID: "model-c", Name: "Model C"},
	}

	picker := NewModelPicker(models, "", "test", 80, 20)

	// Move down.
	picker.Update(tea.KeyMsg{Type: tea.KeyDown})
	if picker.cursor != 1 {
		t.Errorf("after down: cursor = %d, want 1", picker.cursor)
	}

	// Move down again.
	picker.Update(tea.KeyMsg{Type: tea.KeyDown})
	if picker.cursor != 2 {
		t.Errorf("after down 2: cursor = %d, want 2", picker.cursor)
	}

	// Can't go past end.
	picker.Update(tea.KeyMsg{Type: tea.KeyDown})
	if picker.cursor != 2 {
		t.Errorf("after down 3: cursor = %d, want 2 (clamped)", picker.cursor)
	}

	// Move up.
	picker.Update(tea.KeyMsg{Type: tea.KeyUp})
	if picker.cursor != 1 {
		t.Errorf("after up: cursor = %d, want 1", picker.cursor)
	}
}

func TestModelPickerSelectReturnsCmd(t *testing.T) {
	models := []ai.ModelInfo{
		{ID: "model-a", Name: "Model A"},
		{ID: "model-b", Name: "Model B"},
	}

	picker := NewModelPicker(models, "", "test", 80, 20)
	picker.Update(tea.KeyMsg{Type: tea.KeyDown}) // cursor on model-b

	cmd := picker.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("Enter should return a cmd")
	}

	msg := cmd()
	selected, ok := msg.(ModelSelectedMsg)
	if !ok {
		t.Fatalf("msg type = %T, want ModelSelectedMsg", msg)
	}
	if selected.Model.ID != "model-b" {
		t.Errorf("selected = %q, want model-b", selected.Model.ID)
	}
}

func TestModelPickerEscDismisses(t *testing.T) {
	models := []ai.ModelInfo{{ID: "model-a", Name: "Model A"}}

	picker := NewModelPicker(models, "", "test", 80, 20)
	cmd := picker.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd == nil {
		t.Fatal("Esc should return a cmd")
	}

	msg := cmd()
	if _, ok := msg.(ModelPickerDismissedMsg); !ok {
		t.Fatalf("msg type = %T, want ModelPickerDismissedMsg", msg)
	}
}

func TestModelPickerEmptyModels(t *testing.T) {
	picker := NewModelPicker(nil, "", "test", 80, 20)
	if picker.cursor != 0 {
		t.Errorf("cursor = %d, want 0", picker.cursor)
	}

	// Enter on empty list should return nil (no selection).
	cmd := picker.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil {
		t.Error("Enter on empty list should return nil")
	}

	// View should still render without panic.
	view := picker.View()
	if view == "" {
		t.Error("View should not be empty even with no models")
	}
}

func TestModelPickerTabNavigation(t *testing.T) {
	models := []ai.ModelInfo{
		{ID: "model-a", Name: "Model A"},
		{ID: "model-b", Name: "Model B"},
	}

	picker := NewModelPicker(models, "", "test", 80, 20)

	// Tab moves down.
	picker.Update(tea.KeyMsg{Type: tea.KeyTab})
	if picker.cursor != 1 {
		t.Errorf("after tab: cursor = %d, want 1", picker.cursor)
	}

	// ShiftTab moves up.
	picker.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if picker.cursor != 0 {
		t.Errorf("after shift-tab: cursor = %d, want 0", picker.cursor)
	}
}

func TestModelPickerScrollOffset(t *testing.T) {
	// Create more models than can fit. With height=8, visibleRows = 8 - 5 = 3.
	models := make([]ai.ModelInfo, 10)
	for i := range models {
		models[i] = ai.ModelInfo{ID: "model-" + string(rune('a'+i)), Name: "Model"}
	}

	picker := NewModelPicker(models, "", "test", 80, 8)

	// Navigate past visible area.
	for i := 0; i < 5; i++ {
		picker.Update(tea.KeyMsg{Type: tea.KeyDown})
	}

	if picker.offset == 0 {
		t.Error("offset should have scrolled past 0 after navigating down")
	}
	if picker.cursor != 5 {
		t.Errorf("cursor = %d, want 5", picker.cursor)
	}
}

func TestModelPickerViewContent(t *testing.T) {
	models := []ai.ModelInfo{
		{ID: "model-a", Name: "Model A"},
		{ID: "model-b", Name: "Model B"},
	}

	picker := NewModelPicker(models, "model-a", "gemini", 80, 20)
	view := picker.View()

	if !strings.Contains(view, "model-a") {
		t.Error("View should contain model-a")
	}
	if !strings.Contains(view, "model-b") {
		t.Error("View should contain model-b")
	}
	if !strings.Contains(view, "gemini") {
		t.Error("View should contain provider name")
	}
	if !strings.Contains(view, "[current]") {
		t.Error("View should mark active model with [current]")
	}
}

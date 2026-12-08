package tui

import (
	"strings"
	"testing"
)

func TestCommandPalette_SlashShowsAll(t *testing.T) {
	cp := NewCommandPalette()
	cp.Update("/")

	if !cp.Visible() {
		t.Fatal("expected palette to be visible after typing /")
	}
	if len(cp.Matches()) != len(defaultCommandRegistry()) {
		t.Errorf("expected %d matches, got %d", len(defaultCommandRegistry()), len(cp.Matches()))
	}
}

func TestCommandPalette_FilterTopLevel(t *testing.T) {
	cp := NewCommandPalette()
	cp.Update("/se")

	if !cp.Visible() {
		t.Fatal("expected palette to be visible")
	}
	for _, m := range cp.Matches() {
		if !strings.HasPrefix(strings.ToLower(m.Name), "se") {
			t.Errorf("match %q doesn't start with 'se'", m.Name)
		}
	}
	// Should match "session"
	found := false
	for _, m := range cp.Matches() {
		if m.Name == "session" {
			found = true
		}
	}
	if !found {
		t.Error("expected 'session' in matches")
	}
}

func TestCommandPalette_SubcommandAfterSpace(t *testing.T) {
	cp := NewCommandPalette()
	cp.Update("/session ")

	if !cp.Visible() {
		t.Fatal("expected palette to be visible for subcommands")
	}
	// Should show session subcommands: start, list, recap, checkpoint, resume, delete, history, reset
	if len(cp.Matches()) != 8 {
		t.Errorf("expected 8 session subcommands, got %d", len(cp.Matches()))
	}
}

func TestCommandPalette_FilterSubcommands(t *testing.T) {
	cp := NewCommandPalette()
	cp.Update("/session re")

	if !cp.Visible() {
		t.Fatal("expected palette to be visible")
	}
	for _, m := range cp.Matches() {
		if !strings.HasPrefix(strings.ToLower(m.Name), "re") {
			t.Errorf("subcommand match %q doesn't start with 're'", m.Name)
		}
	}
}

func TestCommandPalette_ProductDelete(t *testing.T) {
	cp := NewCommandPalette()
	cp.Update("/product del")
	completed, leaf := cp.Complete()
	if !cp.Visible() || completed != "/product delete" || !leaf {
		t.Fatalf("product delete completion: visible=%v, text=%q, leaf=%v", cp.Visible(), completed, leaf)
	}
	if !strings.Contains(cp.Matches()[0].Description, "confirm") {
		t.Fatal("delete completion should mention confirmation")
	}
}

func TestCommandPalette_NoMatchHides(t *testing.T) {
	cp := NewCommandPalette()
	cp.Update("/zzz")

	if cp.Visible() {
		t.Error("expected palette to be hidden when no matches")
	}
}

func TestCommandPalette_NonSlashHides(t *testing.T) {
	cp := NewCommandPalette()
	cp.Update("hello")

	if cp.Visible() {
		t.Error("expected palette to be hidden for non-slash input")
	}
}

func TestCommandPalette_Navigation(t *testing.T) {
	cp := NewCommandPalette()
	cp.Update("/")

	if cp.Selected() != 0 {
		t.Error("expected initial selection at 0")
	}

	cp.MoveDown()
	if cp.Selected() != 1 {
		t.Errorf("expected selection at 1, got %d", cp.Selected())
	}

	cp.MoveUp()
	if cp.Selected() != 0 {
		t.Errorf("expected selection at 0, got %d", cp.Selected())
	}

	// MoveUp at top stays at 0
	cp.MoveUp()
	if cp.Selected() != 0 {
		t.Errorf("expected selection to stay at 0, got %d", cp.Selected())
	}

	// MoveDown at bottom stays at last index
	last := len(cp.Matches()) - 1
	for i := 0; i < last+5; i++ {
		cp.MoveDown()
	}
	if cp.Selected() != last {
		t.Errorf("expected selection to stay at %d, got %d", last, cp.Selected())
	}
}

func TestCommandPalette_Complete(t *testing.T) {
	cp := NewCommandPalette()
	cp.Update("/se")

	completed, leaf := cp.Complete()
	// "session" has subcommands, so should include trailing space and not be a leaf
	if completed != "/session " {
		t.Errorf("expected '/session ', got %q", completed)
	}
	if leaf {
		t.Error("expected leaf=false for command with subcommands")
	}
}

func TestCommandPalette_CompleteNoSubcommands(t *testing.T) {
	cp := NewCommandPalette()
	cp.Update("/hel")

	completed, leaf := cp.Complete()
	if completed != "/help" {
		t.Errorf("expected '/help', got %q", completed)
	}
	if !leaf {
		t.Error("expected leaf=true for command without subcommands")
	}
}

func TestCommandPalette_CompleteSubcommand(t *testing.T) {
	cp := NewCommandPalette()
	cp.Update("/session re")

	completed, leaf := cp.Complete()
	// First alphabetical match starting with "re" is "recap"
	if completed != "/session recap" {
		t.Errorf("expected '/session recap', got %q", completed)
	}
	if !leaf {
		t.Error("expected leaf=true for subcommand completion")
	}
}

func TestCommandPalette_Dismiss(t *testing.T) {
	cp := NewCommandPalette()
	cp.Update("/")
	if !cp.Visible() {
		t.Fatal("expected visible before dismiss")
	}

	cp.Dismiss()
	if cp.Visible() {
		t.Error("expected hidden after dismiss")
	}
	if cp.Selected() != 0 {
		t.Error("expected selection reset after dismiss")
	}
}

func TestCommandPalette_SelectionClamped(t *testing.T) {
	cp := NewCommandPalette()
	cp.Update("/")
	// Move to the end
	for i := 0; i < 20; i++ {
		cp.MoveDown()
	}
	// Now filter to fewer items
	cp.Update("/he")
	if cp.Selected() >= len(cp.Matches()) {
		t.Error("selection should be clamped to match count")
	}
}

func TestCommandPalette_Height(t *testing.T) {
	cp := NewCommandPalette()
	if cp.Height() != 0 {
		t.Error("expected height 0 when not visible")
	}

	cp.Update("/")
	if cp.Height() != len(cp.Matches()) {
		t.Errorf("expected height %d, got %d", len(cp.Matches()), cp.Height())
	}
}

func TestCommandPalette_ViewRendersLines(t *testing.T) {
	cp := NewCommandPalette()
	cp.SetWidth(80)
	cp.Update("/")

	view := cp.View()
	lines := strings.Split(view, "\n")
	if len(lines) != cp.Height() {
		t.Errorf("expected %d lines in view, got %d", cp.Height(), len(lines))
	}
}

func TestCommandPalette_MatchesSorted(t *testing.T) {
	cp := NewCommandPalette()
	cp.Update("/")

	matches := cp.Matches()
	for i := 1; i < len(matches); i++ {
		if matches[i-1].Name > matches[i].Name {
			t.Errorf("matches not sorted: %q > %q", matches[i-1].Name, matches[i].Name)
		}
	}
}

func TestCommandPalette_MultilineInputHides(t *testing.T) {
	cp := NewCommandPalette()
	cp.Update("/session\nmore text")

	if cp.Visible() {
		t.Error("expected palette hidden for multiline input")
	}
}

func TestCommandPalette_CommandWithoutSubcommands(t *testing.T) {
	cp := NewCommandPalette()
	cp.Update("/status ")

	// "status" has no subcommands, palette should hide
	if cp.Visible() {
		t.Error("expected palette hidden for command without subcommands")
	}
}

func TestCommandPalette_MaxVisible(t *testing.T) {
	cp := NewCommandPalette()
	cp.SetMaxVisible(5)
	cp.Update("/")

	totalMatches := len(cp.Matches())
	if totalMatches <= 5 {
		t.Fatal("test requires more than 5 matches")
	}
	if cp.Height() != 5 {
		t.Errorf("expected height capped at 5, got %d", cp.Height())
	}

	view := cp.View()
	lines := strings.Split(view, "\n")
	if len(lines) != 5 {
		t.Errorf("expected 5 lines in view, got %d", len(lines))
	}
}

func TestCommandPalette_MaxVisibleScrollsToSelected(t *testing.T) {
	cp := NewCommandPalette()
	cp.SetMaxVisible(3)
	cp.Update("/")

	// Move to item 5 (0-indexed).
	for i := 0; i < 5; i++ {
		cp.MoveDown()
	}
	if cp.Selected() != 5 {
		t.Fatalf("expected selected=5, got %d", cp.Selected())
	}

	// The view should include the selected item.
	view := cp.View()
	selectedName := cp.Matches()[5].Name
	if !strings.Contains(view, selectedName) {
		t.Errorf("view should contain selected item %q", selectedName)
	}
}

func TestCommandPalette_MaxVisibleZeroUnlimited(t *testing.T) {
	cp := NewCommandPalette()
	cp.SetMaxVisible(0) // unlimited
	cp.Update("/")

	if cp.Height() != len(cp.Matches()) {
		t.Errorf("expected height %d with unlimited, got %d", len(cp.Matches()), cp.Height())
	}
}

func TestCommandPalette_ViewCappedLines(t *testing.T) {
	cp := NewCommandPalette()
	cp.SetWidth(80)
	cp.SetMaxVisible(4)
	cp.Update("/")

	view := cp.View()
	lines := strings.Split(view, "\n")
	if len(lines) != 4 {
		t.Errorf("expected 4 lines with maxVisible=4, got %d", len(lines))
	}
}

func TestCommandPalette_DismissForSuppressesReopen(t *testing.T) {
	cp := NewCommandPalette()
	cp.Update("/session resume")
	if !cp.Visible() {
		t.Fatal("expected visible before dismiss")
	}

	cp.DismissFor("/session resume")
	if cp.Visible() {
		t.Error("expected hidden after DismissFor")
	}

	// Same input should not reopen.
	cp.Update("/session resume")
	if cp.Visible() {
		t.Error("expected palette to stay closed for same input")
	}
}

func TestCommandPalette_DismissForClearsOnChange(t *testing.T) {
	cp := NewCommandPalette()
	cp.Update("/session resume")
	cp.DismissFor("/session resume")

	// Changing input clears suppression.
	cp.Update("/session resum")
	if !cp.Visible() {
		t.Error("expected palette to reopen after input changed")
	}
}

func TestCommandPalette_DismissDoesNotSuppress(t *testing.T) {
	cp := NewCommandPalette()
	cp.Update("/session resume")
	cp.Dismiss() // plain dismiss (e.g. Escape) should not suppress

	cp.Update("/session resume")
	if !cp.Visible() {
		t.Error("expected palette to reopen after plain Dismiss")
	}
}

func TestCommandPalette_CompleteOnEmptyMatches(t *testing.T) {
	cp := NewCommandPalette()
	cp.Update("/zzz") // no matches

	completed, leaf := cp.Complete()
	if completed != "" {
		t.Errorf("expected empty string, got %q", completed)
	}
	if !leaf {
		t.Error("expected leaf=true for empty matches")
	}
}

func TestCommandPalette_ViewEmptyWhenHidden(t *testing.T) {
	cp := NewCommandPalette()
	if v := cp.View(); v != "" {
		t.Errorf("expected empty view before opening, got %q", v)
	}

	cp.Update("/")
	cp.Dismiss()
	if v := cp.View(); v != "" {
		t.Errorf("expected empty view after dismiss, got %q", v)
	}
}

func TestCommandPalette_CaseInsensitiveFilter(t *testing.T) {
	cp := NewCommandPalette()
	cp.Update("/Se")
	if !cp.Visible() {
		t.Fatal("expected visible for mixed-case input")
	}
	found := false
	for _, m := range cp.Matches() {
		if m.Name == "session" {
			found = true
		}
	}
	if !found {
		t.Error("expected 'session' to match '/Se'")
	}
}

func TestCommandPalette_ViewSelectedIndicator(t *testing.T) {
	cp := NewCommandPalette()
	cp.SetWidth(80)
	cp.Update("/")

	view := cp.View()
	if !strings.Contains(view, "▸") {
		t.Error("expected selected indicator '▸' in view")
	}
}

func TestCommandPalette_ScrollWindowAtTail(t *testing.T) {
	cp := NewCommandPalette()
	cp.SetMaxVisible(3)
	cp.Update("/")

	total := len(cp.Matches())
	// Move to the very last item.
	for i := 0; i < total; i++ {
		cp.MoveDown()
	}
	if cp.Selected() != total-1 {
		t.Fatalf("expected selected=%d, got %d", total-1, cp.Selected())
	}

	view := cp.View()
	lastName := cp.Matches()[total-1].Name
	if !strings.Contains(view, lastName) {
		t.Errorf("view should contain last item %q when scrolled to tail", lastName)
	}

	lines := strings.Split(view, "\n")
	if len(lines) != 3 {
		t.Errorf("expected 3 lines at tail, got %d", len(lines))
	}
}

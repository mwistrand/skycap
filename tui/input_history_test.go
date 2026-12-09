package tui

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mwistrand/skycap/db"
)

func TestInputHistoryContentionDoesNotBlockHelp(t *testing.T) {
	file := filepath.Join(t.TempDir(), "history.db")
	d, err := db.OpenSQLite(file)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if err := db.Migrate(d); err != nil {
		t.Fatal(err)
	}
	a := NewApp(t.Context(), nil, db.NewSQLiteStore(d), nil, nil)
	writer, err := db.OpenSQLite(file)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { writer.Close() })
	tx, err := writer.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec("INSERT INTO input_history (text) VALUES ('locked')"); err != nil {
		t.Fatal(err)
	}
	a.prompt.input.SetValue("/help")
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	start := time.Now()
	for _, msg := range collectMsgs(cmd) {
		a.Update(msg)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("/help blocked for %v while history was locked", elapsed)
	}
	var output strings.Builder
	for _, msg := range a.chatView.messages {
		output.WriteString(msg.Content)
	}
	if text := output.String(); !strings.Contains(text, "Could not save input history") || !strings.Contains(text, "/product") {
		t.Fatalf("missing save warning or help output: %s", text)
	}
	a.Update(tea.KeyMsg{Type: tea.KeyUp})
	if got := a.prompt.input.Value(); got != "/help" {
		t.Fatalf("unsaved input recall = %q, want /help", got)
	}
	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'!'}})
	if got := a.prompt.input.Value(); got != "/help!" {
		t.Fatalf("keyboard input after contention = %q, want /help!", got)
	}
}

func TestInputHistoryRestoredInNewApp(t *testing.T) {
	a := newTestApp(t)
	want := []string{"/help", "a chat\n日本語", "/help"}
	for _, text := range want {
		a.prompt.input.SetValue(text)
		_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})
		for _, msg := range collectMsgs(cmd) {
			a.Update(msg)
		}
	}
	if got, err := a.store.ListInputHistory(ctx()); err != nil || !slices.Equal(got, want) {
		t.Fatalf("saved history = %q, %v; want %q", got, err, want)
	}
	reopened := NewApp(ctx(), nil, a.store, nil, nil)
	reopened.prompt.input.SetValue("unfinished")
	for i := len(want) - 1; i >= 0; i-- {
		reopened.Update(tea.KeyMsg{Type: tea.KeyUp})
		if got := reopened.prompt.input.Value(); got != want[i] {
			t.Fatalf("recalled %q, want %q", got, want[i])
		}
		if reopened.commandPalette.Visible() {
			t.Fatal("restored command opened autocomplete")
		}
		// Move to the beginning so Up can recall the next entry after multiline input.
		reopened.prompt.Update(tea.KeyMsg{Type: tea.KeyCtrlHome})
	}
	for range want {
		reopened.Update(tea.KeyMsg{Type: tea.KeyDown})
	}
	if got := reopened.prompt.input.Value(); got != "unfinished" {
		t.Fatalf("restored draft = %q, want unfinished", got)
	}
}

type failedInputHistoryStore struct{ db.Store }

func (failedInputHistoryStore) ListInputHistory(context.Context) ([]string, error) {
	return nil, errors.New("history unavailable")
}

func (failedInputHistoryStore) RecordInputHistory(context.Context, string) error {
	return errors.New("history unavailable")
}

func TestInputHistoryFailureStillAllowsSubmission(t *testing.T) {
	base := newTestApp(t)
	a := NewApp(ctx(), nil, failedInputHistoryStore{base.store}, nil, nil)
	if !strings.Contains(a.chatView.View(), "Could not load input history") {
		t.Fatal("missing history load warning")
	}
	a.prompt.input.SetValue("/help")
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	for _, msg := range collectMsgs(cmd) {
		a.Update(msg)
	}
	if len(a.prompt.history) != 1 || a.prompt.history[0] != "/help" {
		t.Fatal("save failure lost in-memory history")
	}
	var output strings.Builder
	for _, msg := range a.chatView.messages {
		output.WriteString(msg.Content)
	}
	if text := output.String(); !strings.Contains(text, "Could not save input history") || !strings.Contains(text, "/product") {
		t.Fatalf("missing save warning or help output: %s", text)
	}
}

func TestResetClearsInputHistoryWithoutProducts(t *testing.T) {
	a := newTestApp(t)
	a.prompt.input.SetValue("previous chat")
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	for _, msg := range collectMsgs(cmd) {
		a.Update(msg)
	}
	r := a.resetAll(ctx(), false)
	if r.Err != nil || !strings.Contains(r.ChatMessages[0].Content, "input history") {
		t.Fatalf("missing history reset confirmation: %+v", r)
	}
	if entries, err := a.store.ListInputHistory(ctx()); err != nil || len(entries) != 1 || len(a.prompt.history) != 1 {
		t.Fatalf("preview changed history: %q, %v", entries, err)
	}
	r = a.resetAll(ctx(), true)
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if entries, err := a.store.ListInputHistory(ctx()); err != nil || len(entries) != 0 {
		t.Fatalf("history after reset = %q, %v", entries, err)
	}
	a.prompt.Update(tea.KeyMsg{Type: tea.KeyUp})
	if a.prompt.input.Value() != "" || len(a.prompt.history) != 0 || a.prompt.historyIndex != 0 || a.prompt.draft != "" {
		t.Fatal("reset retained prompt history")
	}
}

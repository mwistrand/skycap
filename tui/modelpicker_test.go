package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mwistrand/skycap/ai"
	"github.com/mwistrand/skycap/config"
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

type reasoningProvider struct {
	stubProvider
	request ai.CompletionRequest
}

func (p *reasoningProvider) StreamWithRetry(ctx context.Context, req ai.CompletionRequest) (<-chan ai.StreamChunk, error) {
	p.request = req
	return p.Stream(ctx, req)
}

func (p *reasoningProvider) Complete(_ context.Context, req ai.CompletionRequest) (string, error) {
	p.request = req
	return "recap", nil
}

func TestSelectedReasoningEffortReachesRequests(t *testing.T) {
	for _, path := range []string{"chat", "resume", "follow-up", "generation"} {
		t.Run(path, func(t *testing.T) {
			app := newTestApp(t)
			provider := &reasoningProvider{}
			app.aiClient = provider
			app.activeProvider = "codex"
			model := ai.ModelInfo{ID: "reasoning-model", SupportedReasoningEfforts: []ai.ReasoningEffortOption{{Effort: "high"}}}
			app.Update(ModelsLoadedMsg{Provider: "codex", Models: []ai.ModelInfo{model}})
			app.Update(tea.KeyMsg{Type: tea.KeyEnter})
			if app.activeModel != "" {
				t.Fatal("model changed before confirming effort")
			}
			_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyEnter})
			app.Update(cmd())
			if app.modelPicker != nil || !strings.Contains(app.contextBar.View(), "high") {
				t.Fatal("selection did not close picker and display effort")
			}
			app.session = &ai.ConversationSession{Messages: []ai.Message{{Role: "user", Content: "question"}}}
			switch path {
			case "chat":
				_, cmd = app.handleSubmit(SubmitMsg{Text: "hello"})
			case "resume":
				app.pendingResumeContinue = true
				_, cmd = app.handleSubmit(SubmitMsg{Text: "yes"})
			case "follow-up":
				app.streamToolUsed = true
				_, cmd = app.handleStreamToken(StreamTokenMsg{Done: true})
			case "generation":
				cmd = app.applyCommandResult(&CommandResult{StreamRequest: &ai.CompletionRequest{}})
			}
			if cmd == nil {
				t.Fatal("no generation command")
			}
			cmd()
			if provider.request.Model != model.ID || provider.request.ReasoningEffort != "high" {
				t.Fatalf("request = %+v", provider.request)
			}
			app.endStream()
		})
	}
}

func TestModelPickerPreservesEffortAndCancellation(t *testing.T) {
	app := newTestApp(t)
	app.activeProvider = "codex"
	model := ai.ModelInfo{ID: "reasoning", DefaultReasoningEffort: "low", SupportedReasoningEfforts: []ai.ReasoningEffortOption{{Effort: "low"}, {Effort: "high"}}}
	app.Update(ModelSelectedMsg{Model: model, ReasoningEffort: "high"})
	app.Update(ModelsLoadedMsg{Provider: "codex", Models: []ai.ModelInfo{model}})
	app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.modelPicker.effortCursor != 1 || !strings.Contains(app.modelPicker.View(), "[current]") {
		t.Fatal("current effort was not preserved")
	}
	app.Update(tea.KeyMsg{Type: tea.KeyUp})
	app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	app.Update(cmd())
	if app.activeReasoningEffort != "high" || app.modelPicker != nil {
		t.Fatal("cancellation changed the active selection")
	}
}

func TestModelAndProviderSwitchClearReasoningEffort(t *testing.T) {
	for _, command := range []string{"/model plain", "/provider ollama"} {
		t.Run(command, func(t *testing.T) {
			app := newTestApp(t)
			app.globalCfg = &config.GlobalConfig{Ollama: config.OllamaConfig{Model: "plain"}}
			app.aiClient = stubProvider{}
			app.activeReasoningEffort = "high"
			result, _ := app.tryDispatchCommand(command)
			if result.Err != nil || app.activeReasoningEffort != "" {
				t.Fatalf("switch did not clear effort: %+v", result)
			}
		})
	}
}

func TestConfiguredModelReasoningEffort(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("SKYCAP_PROVIDER", "codex")
	base := newTestApp(t)
	cfg := &config.GlobalConfig{Defaults: config.DefaultsConfig{Provider: "codex", Model: "configured-model"}, Codex: config.CodexConfig{ReasoningEffort: "high"}}
	app := NewApp(context.Background(), base.ctx, base.store, cfg, nil)
	app.contextBar.SetWidth(120)
	if app.activeModel != "configured-model" || app.activeReasoningEffort != "high" || !strings.Contains(app.contextBar.View(), "configured-model (high)") {
		t.Fatalf("startup model=%q effort=%q view=%s", app.activeModel, app.activeReasoningEffort, app.contextBar.View())
	}
	provider := &reasoningProvider{}
	app.aiClient = provider
	cmd := app.applyCommandResult(&CommandResult{StreamRequest: &ai.CompletionRequest{}})
	cmd()
	app.endStream()
	app.streaming = false
	if provider.request.Model != "configured-model" || provider.request.ReasoningEffort != "high" {
		t.Fatalf("configured request = %+v", provider.request)
	}
	for _, command := range []string{"/model other", "/model configured-model", "/provider ollama", "/provider codex"} {
		result, _ := app.tryDispatchCommand(command)
		if result.Err != nil {
			t.Fatal(result.Err)
		}
		want := ""
		if app.activeModel == "configured-model" {
			want = "high"
		}
		if app.activeReasoningEffort != want {
			t.Fatalf("%s effort = %q, want %q", command, app.activeReasoningEffort, want)
		}
		if want != "" && (!strings.Contains(app.contextBar.View(), "(high)") || !strings.Contains(result.ChatMessages[0].Content, "high")) {
			t.Fatalf("%s did not display configured effort", command)
		}
	}
}

func TestConfiguredEffortInModelPicker(t *testing.T) {
	app := newTestApp(t)
	app.activeProvider = "codex"
	app.activeModel = "other"
	app.globalCfg = &config.GlobalConfig{Codex: config.CodexConfig{Model: "configured", ReasoningEffort: "high"}}
	model := ai.ModelInfo{ID: "configured", DefaultReasoningEffort: "low", SupportedReasoningEfforts: []ai.ReasoningEffortOption{{Effort: "low"}, {Effort: "high"}}}
	app.Update(ModelsLoadedMsg{Provider: "codex", Models: []ai.ModelInfo{model}})
	app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.modelPicker.effortCursor != 1 || !strings.Contains(app.modelPicker.View(), "[configured]") {
		t.Fatalf("configured effort was not preselected: %s", app.modelPicker.View())
	}
	app.Update(tea.KeyMsg{Type: tea.KeyUp})
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	app.Update(cmd())
	if app.activeReasoningEffort != "low" || app.globalCfg.Codex.ReasoningEffort != "high" {
		t.Fatal("picker should override effort for this session without changing config")
	}
	app.Update(ModelsLoadedMsg{Provider: "codex", Models: []ai.ModelInfo{model}})
	app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.modelPicker.effortCursor != 0 {
		t.Fatal("current session effort should take precedence over config")
	}
}

func TestModelPickerConfiguredEffortFallback(t *testing.T) {
	model := ai.ModelInfo{ID: "configured", DefaultReasoningEffort: "high", SupportedReasoningEfforts: []ai.ReasoningEffortOption{{Effort: "low"}, {Effort: "medium"}, {Effort: "high"}}}
	picker := NewModelPicker([]ai.ModelInfo{model}, "", "codex", 80, 20)
	picker.configuredModel, picker.configuredEffort = model.ID, "unsupported"
	picker.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if picker.effortCursor != 2 {
		t.Fatal("unsupported configured effort should fall back to model default")
	}

	model.SupportedReasoningEfforts = append([]ai.ReasoningEffortOption{{Description: "Provider default"}}, model.SupportedReasoningEfforts...)
	picker = NewModelPicker([]ai.ModelInfo{model}, model.ID, "gemini", 80, 20)
	picker.configuredModel, picker.configuredEffort = model.ID, "high"
	picker.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if picker.effortCursor != 0 {
		t.Fatal("explicit provider default should take precedence over configured effort")
	}
}

func TestConfiguredEffortWithoutModel(t *testing.T) {
	t.Setenv("SKYCAP_PROVIDER", "codex")
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	base := newTestApp(t)
	cfg := &config.GlobalConfig{Codex: config.CodexConfig{ReasoningEffort: "high"}}
	app := NewApp(context.Background(), base.ctx, base.store, cfg, nil)
	if app.activeModel != "" || app.activeReasoningEffort != "" {
		t.Fatal("effort without a configured model should not be applied")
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

func TestModelPickerReasoningEffort(t *testing.T) {
	for _, provider := range []string{"codex", "gemini", "anthropic", "ollama"} {
		t.Run(provider, func(t *testing.T) {
			model := ai.ModelInfo{ID: "reasoning-model", DefaultReasoningEffort: "medium", SupportedReasoningEfforts: []ai.ReasoningEffortOption{
				{Effort: "low", Description: "Fast"}, {Effort: "medium", Description: "Balanced"}, {Effort: "high", Description: "Thorough"}, {Effort: "custom", Description: "Provider-specific"},
			}}
			picker := NewModelPicker([]ai.ModelInfo{model}, "", provider, 80, 8)
			if cmd := picker.Update(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil {
				t.Fatal("model selected before choosing reasoning effort")
			}
			if view := picker.View(); !strings.Contains(view, "reasoning effort") || !strings.Contains(view, "Balanced") || !strings.Contains(view, "[default]") {
				t.Fatalf("missing effort choices: %s", view)
			}
			picker.Update(tea.KeyMsg{Type: tea.KeyDown})
			picker.Update(tea.KeyMsg{Type: tea.KeyTab})
			cmd := picker.Update(tea.KeyMsg{Type: tea.KeyEnter})
			if cmd == nil {
				t.Fatal("no selection command")
			}
			selected := cmd().(ModelSelectedMsg)
			if selected.Model.ID != model.ID || selected.ReasoningEffort != "custom" {
				t.Fatalf("selection = %+v", selected)
			}
		})
	}
}

func TestModelPickerEffortBackAndCancel(t *testing.T) {
	models := []ai.ModelInfo{{ID: "plain"}, {ID: "reasoning", SupportedReasoningEfforts: []ai.ReasoningEffortOption{{Effort: "high"}}}}
	picker := NewModelPicker(models, "reasoning", "codex", 80, 20)
	picker.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd := picker.Update(tea.KeyMsg{Type: tea.KeyEsc}); cmd != nil {
		t.Fatal("Esc from effort should return to models")
	}
	if picker.cursor != 1 || !strings.Contains(picker.View(), "Select a model") {
		t.Fatal("did not return to selected model")
	}
	picker.Update(tea.KeyMsg{Type: tea.KeyUp})
	cmd := picker.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || cmd().(ModelSelectedMsg).ReasoningEffort != "" {
		t.Fatal("plain model should select immediately without an effort")
	}
}

func TestModelPickerProviderDefault(t *testing.T) {
	model := ai.ModelInfo{ID: "reasoning", SupportedReasoningEfforts: []ai.ReasoningEffortOption{{Description: "Provider default"}, {Effort: "high"}}}
	picker := NewModelPicker([]ai.ModelInfo{model}, "", "gemini", 80, 20)
	picker.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if view := picker.View(); !strings.Contains(view, "Provider default") || !strings.Contains(view, "[default]") {
		t.Fatalf("missing default: %s", view)
	}
	cmd := picker.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || cmd().(ModelSelectedMsg).ReasoningEffort != "" {
		t.Fatal("provider default must leave effort unset")
	}
}

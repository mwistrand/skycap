package tui

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/charmbracelet/lipgloss"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mwistrand/skycap/ai"
	"github.com/mwistrand/skycap/config"
	"github.com/mwistrand/skycap/db"
)

// App is the root Bubble Tea model for Skycap.
type App struct {
	ctx        *config.AppContext
	store      db.Store
	globalCfg  *config.GlobalConfig
	projectCfg *config.ProjectConfig

	contextBar ContextBar
	chatView   ChatView
	prompt     PromptInput
	hintBar    HintBar

	// AI state.
	aiClient   *ai.Client
	session    *ai.ConversationSession
	dbSession  *db.Session // current DB session record
	streaming  bool        // true while streaming an AI response
	streamBuf  strings.Builder // accumulates the current AI response
	streamCh   <-chan ai.StreamChunk // active stream channel

	width  int
	height int
	ready  bool
}

// NewApp creates the root TUI model.
func NewApp(
	appCtx *config.AppContext,
	store db.Store,
	globalCfg *config.GlobalConfig,
	projectCfg *config.ProjectConfig,
) App {
	cb := NewContextBar()
	chat := NewChatView(80, 20)
	prompt := NewPromptInput()
	hintBar := NewHintBar()

	if appCtx != nil && appCtx.ProductSlug != "" {
		if p, err := store.GetProduct(context.Background(), appCtx.ProductSlug); err == nil && p != nil {
			cb.SetProduct(p.Name)
			prompt.SetProduct(p.Name)
		}
	}

	// Create AI client if API key is available.
	var aiClient *ai.Client
	if globalCfg != nil {
		apiKey := globalCfg.ResolveAPIKey()
		if apiKey != "" {
			model := globalCfg.Defaults.Model
			aiClient = ai.NewClient(apiKey, model)
		}
	}

	return App{
		ctx:        appCtx,
		store:      store,
		globalCfg:  globalCfg,
		projectCfg: projectCfg,
		contextBar: cb,
		chatView:   chat,
		prompt:     prompt,
		hintBar:    hintBar,
		aiClient:   aiClient,
	}
}

// Init returns the initial command (just focus the prompt).
func (a App) Init() tea.Cmd {
	return textinputBlink()
}

// Update handles all messages.
func (a App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width = msg.Width
		a.height = msg.Height
		a.layout()
		a.ready = true
		return a, nil

	case tea.KeyMsg:
		switch msg.Type {
		case tea.KeyCtrlC:
			return a, tea.Quit
		}

	case SubmitMsg:
		return a.handleSubmit(msg)

	case StreamTokenMsg:
		return a.handleStreamToken(msg)

	case ToolUseMsg:
		return a.handleToolUse(msg)
	}

	// Delegate to sub-models.
	var cmd tea.Cmd

	p, cmd := a.prompt.Update(msg)
	a.prompt = *p
	cmds = append(cmds, cmd)

	cv, cmd := a.chatView.Update(msg)
	a.chatView = *cv
	cmds = append(cmds, cmd)

	return a, tea.Batch(cmds...)
}

// View renders the full TUI layout.
func (a App) View() string {
	if !a.ready {
		return "Loading..."
	}

	titleBar := StyleTitleBar.Width(a.width).Render("skycap")
	contextBar := a.contextBar.View()
	separator := lipgloss.NewStyle().
		Width(a.width).
		Foreground(ColorBorder).
		Render(repeat("─", a.width))
	chat := a.chatView.View()
	prompt := a.prompt.View()
	hintBar := a.hintBar.View()

	return lipgloss.JoinVertical(lipgloss.Left,
		titleBar,
		contextBar,
		separator,
		chat,
		separator,
		prompt,
		hintBar,
	)
}

// handleSubmit processes user input from the prompt.
func (a App) handleSubmit(msg SubmitMsg) (tea.Model, tea.Cmd) {
	// Don't accept input while streaming.
	if a.streaming {
		return a, nil
	}

	result, handled := a.tryDispatchCommand(msg.Text)
	if handled {
		if result != nil && result.Quit {
			return a, tea.Quit
		}
		a.applyCommandResult(result)
		return a, nil
	}

	// Free-form text → send to AI.
	a.chatView.AddMessage(ChatMessage{Role: RoleUser, Content: msg.Text})

	if a.aiClient == nil {
		a.chatView.AddMessage(ChatMessage{
			Role:    RoleSystem,
			Content: "✗ No API key configured. Run /config set api-key <key> or set SKYCAP_ANTHROPIC_API_KEY.",
		})
		return a, nil
	}

	// Ensure we have an active session.
	if a.session == nil {
		a.ensureSession()
	}

	a.session.AddUser(msg.Text)

	model := ""
	if a.globalCfg != nil {
		model = a.globalCfg.Defaults.Model
	}
	req := a.session.ToRequest(model)

	ch, err := a.aiClient.StreamWithRetry(context.Background(), req)
	if err != nil {
		a.chatView.AddMessage(ChatMessage{
			Role:    RoleSystem,
			Content: "✗ " + err.Error(),
		})
		return a, nil
	}

	a.streaming = true
	a.streamBuf.Reset()
	a.streamCh = ch
	// Add a placeholder AI message that will be updated as tokens arrive.
	a.chatView.AddMessage(ChatMessage{Role: RoleAI, Content: "..."})

	return a, waitForStreamChunk(ch)
}

// handleStreamToken processes a chunk from the streaming AI response.
func (a App) handleStreamToken(msg StreamTokenMsg) (tea.Model, tea.Cmd) {
	if msg.Err != nil {
		a.streaming = false
		a.chatView.AddMessage(ChatMessage{
			Role:    RoleSystem,
			Content: "✗ " + msg.Err.Error(),
		})
		return a, nil
	}

	if msg.Token != "" {
		a.streamBuf.WriteString(msg.Token)
		// Update the last message (the in-progress AI message).
		a.chatView.updateLastMessage(a.streamBuf.String())
	}

	if msg.Done {
		a.streaming = false
		content := a.streamBuf.String()
		if content != "" && a.session != nil {
			a.session.AddAssistant(content)
		}
		a.streamBuf.Reset()
		a.streamCh = nil
		return a, nil
	}

	// Continue reading from the stream.
	if a.streamCh != nil {
		return a, waitForStreamChunk(a.streamCh)
	}
	return a, nil
}

// handleToolUse processes a tool call from the AI during streaming.
func (a App) handleToolUse(msg ToolUseMsg) (tea.Model, tea.Cmd) {
	if msg.ToolName == "update_intake" {
		a.processIntakeToolUse(msg.ToolInput)
	}
	// Continue reading from the stream.
	if a.streamCh != nil {
		return a, waitForStreamChunk(a.streamCh)
	}
	return a, nil
}

// processIntakeToolUse merges tool output into the intake data and persists it.
func (a *App) processIntakeToolUse(toolInput string) {
	ctx := context.Background()

	if a.ctx == nil || a.ctx.ProductSlug == "" {
		return
	}

	p, err := a.store.GetProduct(ctx, a.ctx.ProductSlug)
	if err != nil || p == nil {
		return
	}

	var existing ai.IntakeData
	if len(p.IntakeData) > 0 {
		if err := json.Unmarshal(p.IntakeData, &existing); err != nil {
			return
		}
	}

	merged, err := ai.MergeIntakeData(&existing, json.RawMessage(toolInput))
	if err != nil {
		return
	}

	data, err := json.Marshal(merged)
	if err != nil {
		return
	}

	if a.ctx.FeatureSlug != "" {
		f, err := a.store.GetFeature(ctx, p.ID, a.ctx.FeatureSlug)
		if err != nil || f == nil {
			return
		}
		complete := merged.IsProductComplete() && merged.IsFeatureComplete()
		a.store.UpdateFeatureIntake(ctx, f.ID, data, complete)
	} else {
		complete := merged.IsProductComplete()
		a.store.UpdateProductIntake(ctx, a.ctx.ProductSlug, data, complete)
	}
}

// ensureSession creates a conversation session if none exists.
func (a *App) ensureSession() {
	ctx := context.Background()

	if a.ctx == nil || a.ctx.ProductSlug == "" {
		a.session = &ai.ConversationSession{SystemPrompt: ai.SkycapPersonaPrompt}
		return
	}

	p, _ := a.store.GetProduct(ctx, a.ctx.ProductSlug)

	var f *db.Feature
	if a.ctx.FeatureSlug != "" && p != nil {
		f, _ = a.store.GetFeature(ctx, p.ID, a.ctx.FeatureSlug)
	}

	// Start an intake session by default.
	a.session = ai.NewIntakeSession(p, f)

	// Create a DB session record.
	if p != nil {
		var featureID *string
		if f != nil {
			featureID = &f.ID
		}
		dbSess, err := a.store.CreateSession(ctx, p.ID, featureID, "intake")
		if err == nil {
			a.dbSession = dbSess
			a.ctx.SessionID = dbSess.ID
			config.SaveContext(a.ctx)
		}
	}
}

func (a *App) layout() {
	const chromeHeight = 6 // title + context + 2 separators + prompt + hints
	chatHeight := a.height - chromeHeight
	if chatHeight < 1 {
		chatHeight = 1
	}

	a.contextBar.SetWidth(a.width)
	a.chatView.SetSize(a.width, chatHeight)
	a.prompt.SetWidth(a.width)
	a.hintBar.SetWidth(a.width)
}

func repeat(s string, n int) string {
	if n <= 0 {
		return ""
	}
	b := make([]byte, n)
	for i := range b {
		b[i] = s[0]
	}
	return string(b)
}

func textinputBlink() tea.Cmd {
	return nil
}

package tui

import (
	"context"

	"github.com/charmbracelet/lipgloss"

	tea "github.com/charmbracelet/bubbletea"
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

	return App{
		ctx:        appCtx,
		store:      store,
		globalCfg:  globalCfg,
		projectCfg: projectCfg,
		contextBar: cb,
		chatView:   chat,
		prompt:     prompt,
		hintBar:    hintBar,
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
	result, handled := a.tryDispatchCommand(msg.Text)
	if handled {
		if result != nil && result.Quit {
			return a, tea.Quit
		}
		a.applyCommandResult(result)
		return a, nil
	}

	a.chatView.AddMessage(ChatMessage{Role: RoleUser, Content: msg.Text})
	a.chatView.AddMessage(ChatMessage{
		Role:    RoleSystem,
		Content: "AI responses not yet available — coming in Phase 3.",
	})

	return a, nil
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

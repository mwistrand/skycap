package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/google/uuid"
	"github.com/mwistrand/skycap/ai"
	"github.com/mwistrand/skycap/artifactfs"
	"github.com/mwistrand/skycap/config"
	"github.com/mwistrand/skycap/db"
	"github.com/mwistrand/skycap/internal/terminal"
)

// App is the root Bubble Tea model for Skycap.
type App struct {
	documentID string
	ctx        *config.AppContext
	store      db.Store
	globalCfg  *config.GlobalConfig
	projectCfg *config.ProjectConfig

	contextBar     ContextBar
	chatView       ChatView
	prompt         PromptInput
	hintBar        HintBar
	commandPalette *CommandPalette // slash-command autocomplete
	modelPicker    *ModelPicker    // non-nil when the model picker overlay is active

	selection         *textSelection
	clipboardStatusID uint64

	loginCancel     context.CancelFunc
	loginCtx        context.Context
	loginID         int
	loginURL        string
	loginCode       string
	loginBrowserErr string

	// AI state.
	activeProvider        string // current provider (overrides config default)
	activeModel           string // current model (overrides config default)
	activeReasoningEffort string
	aiClient              ai.Provider
	session               *ai.ConversationSession
	dbSession             *db.Session           // current DB session record
	streaming             bool                  // true while streaming an AI response
	streamBuf             *strings.Builder      // accumulates the current AI response
	streamCh              <-chan ai.StreamChunk // active stream channel
	streamCancel          context.CancelFunc    // cancels the in-flight stream; nil between streams
	streamSerial          uint64
	// streamLogger is slog.Default() pre-scoped with turn_id so that
	// every log entry produced inside one chat turn is greppable as a
	// unit. Set by startStream, used everywhere stream lifecycle events
	// are logged. Nil before the first stream — call streamLog() rather
	// than dereferencing directly.
	streamLogger *slog.Logger
	// bgCtx scopes background AI/DB work the user kicked off via the
	// UI but that we don't want to block the bubbletea loop on (recap
	// summarisation, auto-checkpoint, async UpdateCheckpointSummary).
	// It outlives any single stream so endStream doesn't cancel it,
	// and the owner (cmd/root.go) cancels it after Program.Run returns
	// so quit doesn't leave background goroutines stuck on slow
	// upstream calls.
	bgCtx                 context.Context
	streamToolUsed        bool            // true if a tool was invoked during the current stream
	pendingResumeContinue bool            // true when waiting for y/N after session resume
	followUpAttempted     bool            // true after one ephemeral follow-up to prevent loops
	generation            *GenerationMeta // non-nil when streaming a generation (not conversation)

	evidenceExtraction *EvidenceExtractionMeta
	pendingEvidence    *EvidenceImport
	// checkpointWarned suppresses the auto-checkpoint chat warning
	// after its first appearance. Auto-checkpoint runs after every AI
	// response, so a persistent DB failure (locked file, full disk)
	// would otherwise pile dozens of identical warnings into the chat
	// with no path for the user to act on them.
	checkpointWarned bool

	width  int
	height int
	ready  bool
}

// NewApp creates the root TUI model. Returns *App so that pointer-
// receiver methods (Init/Update/View and all the helpers) satisfy
// tea.Model and so mutations within helpers operate on the live model
// rather than a value-receiver copy. The value-receiver design Bubble
// Tea documents in some examples works for tiny models but is fragile
// once helpers fan out — a missing reassignment in any return path
// silently drops state. Pointer-only is the safer default here.
func NewApp(
	bgCtx context.Context,
	appCtx *config.AppContext,
	store db.Store,
	globalCfg *config.GlobalConfig,
	projectCfg *config.ProjectConfig,
) *App {
	if bgCtx == nil {
		bgCtx = context.Background()
	}
	cb := NewContextBar()
	chat := NewChatView(80, 20)
	prompt := NewPromptInput()
	hintBar := NewHintBar()
	palette := NewCommandPalette()
	if history, err := store.ListInputHistory(bgCtx); err != nil {
		chat.AddMessage(ChatMessage{Role: RoleSystem, Content: "✗ Could not load input history: " + terminal.Text(err.Error())})
	} else {
		prompt.history = history
		prompt.historyIndex = len(history)
	}

	if appCtx != nil && appCtx.ProductSlug != "" {
		if p, err := store.GetProduct(context.Background(), appCtx.ProductSlug); err == nil && p != nil {
			cb.SetProduct(p.Name)
			prompt.SetProduct(p.Name)

			if appCtx.FeatureSlug != "" {
				if f, err := store.GetFeature(context.Background(), p.ID, appCtx.FeatureSlug); err == nil && f != nil {
					cb.SetFeature(f.Name)
					prompt.SetFeature(f.Name)
					fid := f.ID
					arts, _ := store.ListArtifacts(context.Background(), p.ID, &fid)
					cb.SetStatusTag(intakeStatusTag(f.IntakeData, f.IntakeComplete, true, len(arts)))
				}
			} else {
				arts, _ := store.ListArtifacts(context.Background(), p.ID, nil)
				cb.SetStatusTag(intakeStatusTag(p.IntakeData, p.IntakeComplete, false, len(arts)))
			}
		}
	}

	// Show a startup briefing card so the user knows where they left off.
	for _, msg := range buildStartupBriefing(context.Background(), store, appCtx) {
		chat.AddMessage(msg)
	}

	// Create AI client based on configured provider.
	var aiClient ai.Provider
	var activeProvider string
	var activeModel string
	var activeReasoningEffort string
	if globalCfg != nil {
		activeProvider = globalCfg.ResolveProvider()
		if activeProvider == "openai" {
			chat.AddMessage(ChatMessage{Role: RoleSystem, Content: "The OpenAI API-key provider was removed. Use /provider codex, then /login, or run skycap setup to save a new default."})
		}
		aiClient = newAIProvider(globalCfg)
		activeModel = globalCfg.ResolveModelForProvider(activeProvider)
		if activeModel != "" {
			activeReasoningEffort = globalCfg.ResolveReasoningEffortForProvider(activeProvider)
			cb.SetModel(modelLabel(activeModel, activeReasoningEffort))
		}
	}

	return &App{
		bgCtx:                 bgCtx,
		ctx:                   appCtx,
		store:                 store,
		globalCfg:             globalCfg,
		projectCfg:            projectCfg,
		contextBar:            cb,
		chatView:              chat,
		prompt:                prompt,
		hintBar:               hintBar,
		commandPalette:        palette,
		activeProvider:        activeProvider,
		activeModel:           activeModel,
		activeReasoningEffort: activeReasoningEffort,
		aiClient:              aiClient,
		streamBuf:             &strings.Builder{},
	}
}

// startStream returns a fresh cancellable context for a new stream,
// cancelling any prior stream's context first. Each stream owns its own
// context so cancelling one (Ctrl+C, error cleanup) can never leave a
// later stream starting from an already-cancelled context. Pair with
// endStream when the stream ends or errors out.
func (a *App) startStream() context.Context {
	a.streamSerial++
	if a.streamCancel != nil {
		a.streamCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.streamCancel = cancel
	// Fresh turn_id for every stream so log entries for one chat turn
	// can be grep'd as a unit even when the user fires several in
	// quick succession.
	a.streamLogger = slog.Default().With(
		"turn_id", uuid.NewString(),
		"provider", a.activeProvider,
		"model", a.activeModel,
	)
	a.streamLogger.Debug("stream started")
	return ctx
}

// endStream cancels the in-flight stream's context, releasing any
// producer goroutine parked on it, and clears the cancel func. Safe to
// call when no stream is active.
func (a *App) endStream() {
	if a.streamCancel != nil {
		a.streamCancel()
		a.streamLog().Debug("stream ended")
	}
	a.streamCancel = nil
	a.streamLogger = nil
}

// streamLog returns the current per-turn logger, or slog.Default() if
// no stream is active. Callers can use it unconditionally without
// nil-checking.
func (a *App) streamLog() *slog.Logger {
	if a.streamLogger != nil {
		return a.streamLogger
	}
	return slog.Default()
}

// Init returns a command to trigger model selection if no model is configured.
func (a *App) Init() tea.Cmd {
	if a.activeModel == "" && a.aiClient != nil {
		return fetchModelsCmd(a.bgCtx, a.aiClient, a.activeProvider)
	}
	return nil
}

// Update handles all messages.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	msg = normalizeShiftEnter(msg)
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case selectionScrollMsg:
		return a, a.scrollSelection(msg)

	case clipboardCopiedMsg:
		a.clipboardStatusID++
		a.hintBar.status = "Selection copied to clipboard"
		if msg.err != nil {
			a.hintBar.status = "Copy failed: " + terminal.Text(msg.err.Error())
		}
		id := a.clipboardStatusID
		return a, tea.Tick(4*time.Second, func(time.Time) tea.Msg {
			return clearClipboardStatusMsg(id)
		})
	case clearClipboardStatusMsg:
		if uint64(msg) == a.clipboardStatusID {
			a.hintBar.status = ""
		}
		return a, nil

	case tea.WindowSizeMsg:
		a.selection = nil
		a.width = msg.Width
		a.height = msg.Height
		a.layout()
		if a.modelPicker != nil {
			a.modelPicker.width = a.width
			a.modelPicker.height = a.chatViewHeight()
		}
		a.ready = true
		return a, tea.ClearScreen

	case codexLoginStartedMsg:
		return a.handleCodexLoginStarted(msg)
	case codexLoginCompletedMsg:
		return a.handleCodexLoginCompleted(msg)
	case codexLoginBrowserMsg:
		if msg.ID == a.loginID && msg.Err != nil {
			a.loginBrowserErr = "Could not open browser: " + msg.Err.Error()
		}
		return a, nil
	case ModelsLoadedMsg:
		return a.handleModelsLoaded(msg)

	case ModelSelectedMsg:
		return a.handleModelSelected(msg)

	case ModelPickerDismissedMsg:
		a.modelPicker = nil
		return a, nil

	case RecapLoadedMsg:
		if msg.Err != nil {
			a.chatView.AddMessage(ChatMessage{Role: RoleSystem, Content: fmt.Sprintf("✗ Recap failed: %v", msg.Err)})
			return a, nil
		}
		// Cache the summary.
		if msg.CheckpointID != "" {
			_ = a.store.UpdateCheckpointSummary(a.bgCtx, msg.CheckpointID, msg.Summary)
		}
		a.chatView.AddMessage(ChatMessage{
			Role:    RoleSystem,
			Content: "Session recap\n\n  " + strings.ReplaceAll(strings.TrimSpace(msg.Summary), "\n", "\n  ") + a.savedLoopContext(a.bgCtx, msg.ProductID, msg.FeatureID) + "\n\n  Pick up here → /session resume",
		})
		return a, nil

	case tea.MouseMsg:
		if handled, cmd := a.selectText(msg); handled {
			return a, cmd
		}
		chatTop := a.chatTop()
		if a.modelPicker != nil || a.loginCancel != nil ||
			msg.X < 0 || msg.X >= a.width || msg.Y < chatTop || msg.Y >= chatTop+a.chatView.height {
			return a, nil
		}
		_, cmd := a.chatView.Update(msg)
		return a, cmd

	case tea.KeyMsg:
		a.selection = nil
		// When the model picker is active, delegate all keys to it.
		if a.modelPicker != nil {
			if msg.Type == tea.KeyCtrlC {
				a.endStream()
				a.cancelLogin()
				return a, tea.Quit
			}
			cmd := a.modelPicker.Update(msg)
			return a, cmd
		}

		switch msg.Type {
		case tea.KeyCtrlC:
			a.endStream()
			a.cancelLogin()
			return a, tea.Quit
		case tea.KeyEsc:
			if a.commandPalette.Visible() {
				a.commandPalette.Dismiss()
				return a, nil
			}
		case tea.KeyUp:
			if a.commandPalette.Visible() {
				a.commandPalette.MoveUp()
				return a, nil
			}
		case tea.KeyDown:
			if a.commandPalette.Visible() {
				a.commandPalette.MoveDown()
				return a, nil
			}
		case tea.KeyTab:
			if a.commandPalette.Visible() {
				a.completePalette()
				return a, nil
			}
		case tea.KeyEnter:
			if a.commandPalette.Visible() && !msg.Alt {
				completed, _ := a.commandPalette.Complete()
				input := a.prompt.input.Value()
				if completed == "" || input != completed {
					// Input is partial; complete like Tab.
					a.completePalette()
					return a, nil
				}
			}
		}

	case SubmitMsg:
		if a.modelPicker != nil {
			return a, nil // ignore input while picker is open
		}
		if err := a.store.RecordInputHistory(a.bgCtx, msg.Text); err != nil {
			a.chatView.AddMessage(ChatMessage{Role: RoleSystem, Content: "✗ Could not save input history: " + terminal.Text(err.Error())})
		}
		return a.handleSubmit(msg)

	case StreamTokenMsg:
		return a.handleStreamToken(msg)

	case ToolUseMsg:
		return a.handleToolUse(msg)

	case streamReadyMsg:
		if msg.Err != nil {
			a.streamLog().Error("stream setup failed", "err", msg.Err)
			a.streaming = false
			a.endStream()
			a.chatView.replaceLastAIMessage("")
			a.evidenceExtraction = nil
			a.chatView.AddMessage(ChatMessage{
				Role:    RoleSystem,
				Content: "✗ " + msg.Err.Error(),
			})
			// Reset the follow-up latch so the next turn that tool-uses
			// with no text content can attempt its follow-up again,
			// rather than falling into the "empty response" branch.
			a.followUpAttempted = false
			return a, nil
		}
		a.streamCh = msg.Ch
		return a, waitForStreamChunk(msg.Ch)

	case checkpointSavedMsg:
		if msg.err != nil {
			a.checkpointWarn(msg.err)
		}
		return a, nil

	case generationCompletedMsg:
		if msg.documentID != "" && msg.err == nil {
			if msg.productID == a.currentProductID() {
				if msg.proposal {
					a.chatView.AddMessage(ChatMessage{Role: RoleSystem, Content: "Proposed document changes saved. Review with /artifact diff " + msg.documentID + ", then /artifact apply " + msg.documentID})
				} else if !a.streaming && a.streamSerial == msg.streamSerial && a.session == msg.originSession && a.dbSession == msg.originDBSession {
					if d, e := a.findDocument(context.Background(), msg.documentID); e == nil {
						if e = a.openDocument(context.Background(), d); e != nil {
							a.chatView.AddMessage(ChatMessage{Role: RoleSystem, Content: e.Error()})
						} else {
							a.chatView.AddMessage(ChatMessage{Role: RoleSystem, Content: "Opened @" + d.Type + ":v1. Discuss open questions, then /artifact revise."})
						}
					}
				}
			}
			if msg.proposal {
				return a, nil
			}
		}
		switch msg.failedAt {
		case "write":
			a.chatView.AddMessage(ChatMessage{
				Role:    RoleSystem,
				Content: "✗ Failed to write artifact: " + msg.err.Error(),
			})
		case "record":
			a.chatView.AddMessage(ChatMessage{
				Role:    RoleSystem,
				Content: "✗ Failed to record artifact: " + msg.err.Error(),
			})
		default:
			a.chatView.AddMessage(ChatMessage{
				Role:    RoleArtifact,
				Content: fmt.Sprintf("↳ %s   %d words · generated", msg.path, msg.wordCount),
			})
		}
		return a, nil

	case evidenceExtractionCompletedMsg:
		if msg.err != nil {
			a.chatView.AddMessage(ChatMessage{Role: RoleSystem, Content: "✗ Evidence extraction failed: " + msg.err.Error()})
		} else {
			a.pendingEvidence = nil
			a.chatView.AddMessage(ChatMessage{Role: RoleSystem, Content: fmt.Sprintf("✓ Imported %s with %d unaccepted finding(s). Review them with /evidence list, then /evidence accept, /evidence correct, or /evidence discard.", msg.reference, msg.findings)})
		}
		return a, nil

	case intakeToolProcessedMsg:
		// On the just-completed transition, drop the intake tools from
		// the session so the next turn isn't pushed back into intake
		// mode, and emit the next-steps card.
		if msg.err != nil {
			a.intakeWarn(msg.err.Error())
		} else if msg.justCompleted {
			if a.session != nil {
				a.session.Tools = nil
			}
			nextCmd := "/generate prd"
			if a.ctx != nil && a.ctx.FeatureSlug != "" {
				nextCmd = "/generate spec"
			}
			a.chatView.AddMessage(ChatMessage{
				Role: RoleSystem,
				Content: fmt.Sprintf(
					"✓ All intake fields resolved.\n\n"+
						"Next steps:\n"+
						"  • %s — generate the first artifact\n"+
						"  • Keep talking — refine answers, explore competitors, or dig into edge cases\n"+
						"  • /feature new <name> — drill into a specific feature",
					nextCmd,
				),
			})
		}
		a.refreshContextBarTag()
		return a, nil

	case jiraExportCompletedMsg:
		a.chatView.AddMessage(ChatMessage{
			Role:    RoleSystem,
			Content: msg.summary,
		})
		return a, nil
	}

	// Don't delegate to sub-models while picker is active.
	if a.modelPicker != nil {
		return a, nil
	}

	// Delegate to sub-models.
	var cmd tea.Cmd

	prevH := a.prompt.Height()
	prevHistoryIndex := a.prompt.historyIndex
	p, cmd := a.prompt.Update(msg)
	a.prompt = *p
	cmds = append(cmds, cmd)

	// Update command palette based on current input.
	prevPaletteH := a.commandPalette.Height()
	if a.prompt.historyIndex != prevHistoryIndex {
		// Recalled commands keep arrow keys available for history until edited.
		a.commandPalette.DismissFor(a.prompt.input.Value())
	}
	a.commandPalette.Update(a.prompt.input.Value())
	newPaletteH := a.commandPalette.Height()

	if a.ready && (a.prompt.Height() != prevH || newPaletteH != prevPaletteH) {
		a.layout()
	}

	cv, cmd := a.chatView.Update(msg)
	a.chatView = *cv
	cmds = append(cmds, cmd)

	return a, tea.Batch(cmds...)
}

// View renders the full TUI layout.
func (a *App) View() string {
	if a.selection != nil {
		return a.selection.view()
	}
	return a.renderView()
}

func (a *App) renderView() string {
	w := a.width
	h := a.height
	bg := ColorBgMain

	// bgRow pads content to full width with the background color.
	bgRow := func(content string) string {
		return lipgloss.Place(w, 1, lipgloss.Left, lipgloss.Top, content,
			lipgloss.WithWhitespaceBackground(bg))
	}

	emptyRow := bgRow("")

	if !a.ready {
		rows := make([]string, h)
		for i := range rows {
			rows[i] = emptyRow
		}
		return strings.Join(rows, "\n")
	}

	var rows []string

	addLines := func(content string) {
		for _, line := range strings.Split(strings.TrimRight(content, "\n"), "\n") {
			rows = append(rows, bgRow(line))
		}
	}

	sep := lipgloss.NewStyle().Foreground(ColorBorder).Background(bg).
		Width(w).Render(strings.Repeat("─", w))

	addLines(a.headerView())
	addLines(sep)
	if a.modelPicker != nil {
		addLines(a.modelPicker.View())
	} else if a.loginCancel != nil {
		addLines(a.loginView())
	} else {
		addLines(a.chatView.View())
	}
	if a.commandPalette.Visible() {
		addLines(a.commandPalette.View())
	}
	addLines(sep)
	addLines(" " + a.prompt.View())
	addLines(a.hintBar.View())

	for len(rows) < h {
		rows = append(rows, emptyRow)
	}
	rows = rows[:h]

	return strings.Join(rows, "\n")
}

func (a *App) headerView() string {
	title := lipgloss.NewStyle().Background(ColorBgMain).Render("  ") + renderLogo()
	return title + "\n" + strings.TrimRight(a.contextBar.View(), "\n")
}

func (a *App) chatTop() int {
	return lipgloss.Height(a.headerView()) + 1 // header separator
}

// handleModelsLoaded processes the result of an async model fetch.
func (a *App) handleModelsLoaded(msg ModelsLoadedMsg) (tea.Model, tea.Cmd) {
	if a.loginCancel != nil {
		return a, nil
	}
	if msg.Provider != "" && msg.Provider != a.activeProvider {
		return a, nil
	}
	if msg.Err != nil {
		a.chatView.AddMessage(ChatMessage{
			Role:    RoleSystem,
			Content: "✗ Failed to load models: " + msg.Err.Error(),
		})
		return a, nil
	}
	if len(msg.Models) == 0 {
		a.chatView.AddMessage(ChatMessage{
			Role:    RoleSystem,
			Content: "No models available from this provider.",
		})
		return a, nil
	}

	provider := a.activeProvider
	if provider == "" {
		provider = "anthropic"
	}

	a.modelPicker = NewModelPicker(msg.Models, a.activeModel, provider, a.width, a.chatViewHeight())
	a.modelPicker.activeEffort = a.activeReasoningEffort
	if a.globalCfg != nil {
		a.modelPicker.configuredModel = a.globalCfg.ResolveModelForProvider(provider)
		a.modelPicker.configuredEffort = a.globalCfg.ResolveReasoningEffortForProvider(provider)
	}
	return a, nil
}

// handleModelSelected processes a model selection from the picker.
func (a *App) handleModelSelected(msg ModelSelectedMsg) (tea.Model, tea.Cmd) {
	a.modelPicker = nil
	a.activeModel = msg.Model.ID
	a.activeReasoningEffort = msg.ReasoningEffort
	label := modelLabel(msg.Model.ID, msg.ReasoningEffort)
	a.contextBar.SetModel(label)
	a.chatView.AddMessage(ChatMessage{
		Role:    RoleSystem,
		Content: fmt.Sprintf("Model set to %s", label),
	})
	return a, nil
}

func modelLabel(model, effort string) string {
	if model != "" && effort != "" {
		return model + " (" + effort + ")"
	}
	return model
}

// chatViewHeight returns the current height available for the chat area.
func (a *App) chatViewHeight() int {
	fixedChrome := a.chatTop() + 2 // prompt separator and hint bar
	promptHeight := a.prompt.Height()
	paletteHeight := a.commandPalette.Height()
	h := a.height - fixedChrome - promptHeight - paletteHeight
	if h < 1 {
		h = 1
	}
	return h
}

// handleSubmit processes user input from the prompt.
func (a *App) handleSubmit(msg SubmitMsg) (tea.Model, tea.Cmd) {
	// Don't accept input while streaming.
	if a.streaming {
		return a, nil
	}

	// Dismiss the palette on submit.
	a.commandPalette.Dismiss()

	result, handled := a.tryDispatchCommand(msg.Text)
	if handled {
		if result != nil && result.Quit {
			a.cancelLogin()
			return a, tea.Quit
		}
		cmd := a.applyCommandResult(result)
		return a, cmd
	}

	// Handle y/N confirmation after session resume.
	if a.pendingResumeContinue {
		a.pendingResumeContinue = false
		input := strings.TrimSpace(strings.ToLower(msg.Text))
		if input == "y" || input == "yes" {
			// Continue the conversation — send existing messages to AI
			// without adding "y" as a user turn.

			if a.aiClient == nil || a.activeModel == "" || a.session == nil {
				a.chatView.AddMessage(ChatMessage{
					Role:    RoleSystem,
					Content: "✗ Cannot continue — no AI client, model, or session available.",
				})
				return a, nil
			}

			a.streaming = true
			a.streamBuf.Reset()
			a.chatView.AddMessage(ChatMessage{Role: RoleAI, Content: "..."})

			req := a.session.ToRequest(a.activeModel)
			req.ReasoningEffort = a.activeReasoningEffort
			client := a.aiClient
			ctx := a.startStream()
			return a, func() tea.Msg {
				ch, err := client.StreamWithRetry(ctx, req)
				return streamReadyMsg{Ch: ch, Err: err}
			}
		}
		// Any other input — acknowledge and let them type normally.
		a.chatView.AddMessage(ChatMessage{
			Role:    RoleSystem,
			Content: "OK, standing by. Type anything to continue the conversation.",
		})
		return a, nil
	}

	// Free-form text → send to AI.
	a.chatView.AddMessage(ChatMessage{Role: RoleUser, Content: msg.Text})

	if a.aiClient == nil {
		a.chatView.AddMessage(ChatMessage{
			Role:    RoleSystem,
			Content: "✗ No AI provider configured. Run skycap setup or /provider codex followed by /login.",
		})
		return a, nil
	}

	if a.activeModel == "" {
		a.chatView.AddMessage(ChatMessage{
			Role:    RoleSystem,
			Content: "✗ No model selected. Run /model list to choose one.",
		})
		return a, fetchModelsCmd(a.bgCtx, a.aiClient, a.activeProvider)
	}

	// Ensure we have an active session.
	if a.session == nil {
		a.ensureSession()
	}

	resolved, err := a.resolveDocumentReferences(context.Background(), msg.Text)
	if err != nil {
		a.chatView.AddMessage(ChatMessage{Role: RoleSystem, Content: err.Error()})
		return a, nil
	}
	a.session.AddUser(resolved)

	// Mark as streaming and show placeholder immediately. The actual API
	// call runs asynchronously so the view renders the user message first.
	a.streaming = true
	a.streamBuf.Reset()
	a.chatView.AddMessage(ChatMessage{Role: RoleAI, Content: "..."})

	req := a.session.ToRequest(a.activeModel)
	req.ReasoningEffort = a.activeReasoningEffort
	client := a.aiClient
	ctx := a.startStream()
	return a, func() tea.Msg {
		ch, err := client.StreamWithRetry(ctx, req)
		return streamReadyMsg{Ch: ch, Err: err}
	}
}

// handleStreamToken processes a chunk from the streaming AI response.
func (a *App) handleStreamToken(msg StreamTokenMsg) (tea.Model, tea.Cmd) {
	if msg.Err != nil {
		a.streamLog().Error("stream chunk error", "err", msg.Err, "bytes_received", a.streamBuf.Len())
		a.streaming = false
		a.endStream()
		// Replace the "..." placeholder so it doesn't linger above the error.
		a.chatView.replaceLastAIMessage("")
		a.chatView.AddMessage(ChatMessage{
			Role:    RoleSystem,
			Content: "✗ " + msg.Err.Error(),
		})
		a.streamBuf.Reset()
		a.streamCh = nil
		a.streamToolUsed = false
		a.followUpAttempted = false
		a.evidenceExtraction = nil
		return a, nil
	}

	if msg.Token != "" {
		a.streamBuf.WriteString(msg.Token)
		// Update the last message (the in-progress AI message).
		a.chatView.replaceLastAIMessage(a.streamBuf.String())
	}

	if msg.Done {
		a.streaming = false
		content := a.streamBuf.String()

		if content == "" {
			// No text content — tool-only response or empty reply.
			if a.streamToolUsed && !a.followUpAttempted && a.session != nil && a.aiClient != nil && a.activeModel != "" {
				// The AI called a tool but didn't include text. Remove the
				// placeholder and trigger a follow-up turn so the AI
				// summarizes progress and continues the conversation.
				//
				// Build the request with ephemeral messages so the internal
				// instructions never appear in the session or checkpoints.
				a.chatView.replaceLastAIMessage("")

				followUp := "Summarize what you've captured so far. " +
					"If any intake fields are still missing detail, continue probing on those. " +
					"If all fields are resolved, present a concise synthesis and suggest next steps."
				ephemeralMsgs := make([]ai.Message, len(a.session.Messages), len(a.session.Messages)+2)
				copy(ephemeralMsgs, a.session.Messages)
				ephemeralMsgs = append(ephemeralMsgs,
					ai.Message{Role: "assistant", Content: "(acknowledged)"},
					ai.Message{Role: "user", Content: followUp},
				)

				req := ai.CompletionRequest{
					ReasoningEffort: a.activeReasoningEffort,
					Model:           a.activeModel,
					MaxTokens:       4096,
					System:          a.session.SystemPrompt,
					Messages:        ephemeralMsgs,
					Tools:           a.session.Tools,
				}
				a.streaming = true
				a.streamBuf.Reset()
				a.streamToolUsed = false
				a.followUpAttempted = true
				a.chatView.AddMessage(ChatMessage{Role: RoleAI, Content: "..."})

				client := a.aiClient
				ctx := a.startStream()
				return a, func() tea.Msg {
					ch, err := client.StreamWithRetry(ctx, req)
					if err != nil {
						err = fmt.Errorf("Follow-up failed: %w", err)
					}
					return streamReadyMsg{Ch: ch, Err: err}
				}
			} else {
				// The AI returned no content and no tool call. This typically
				// means the provider returned an empty response or the
				// connection closed unexpectedly.
				a.chatView.replaceLastAIMessage("")
				a.chatView.AddMessage(ChatMessage{
					Role:    RoleSystem,
					Content: "⚠ Received an empty response from the AI provider. Try sending your message again, or check your connection.",
				})
			}
		}

		var cmds []tea.Cmd
		sessionChanged := false
		if a.evidenceExtraction != nil {
			cmds = append(cmds, a.completeEvidenceExtractionCmd(content, a.evidenceExtraction))
			a.evidenceExtraction = nil
		} else if a.generation != nil {
			// Generation streams produce an artifact, not a conversation
			// turn, so no checkpoint is needed here.
			cmds = append(cmds, a.completeGenerationCmd(content))
			a.generation = nil
		} else if content != "" && a.session != nil {
			a.session.AddAssistant(content)
			sessionChanged = true
		}

		// Skip the no-op checkpoint when this turn produced no new
		// conversation bytes (empty AI response or generation stream).
		if sessionChanged {
			cmds = append(cmds, a.autoCheckpointCmd())
		}

		a.endStream()
		a.streamBuf.Reset()
		a.streamCh = nil
		a.streamToolUsed = false
		a.followUpAttempted = false
		return a, tea.Batch(cmds...)
	}

	if a.streamCh != nil {
		return a, waitForStreamChunk(a.streamCh)
	}
	return a, nil
}

// handleToolUse processes a tool call from the AI during streaming.
// The intake persistence runs async via processIntakeToolUseCmd, but
// is chained with tea.Sequence so the next chunk read does not start
// until intakeToolProcessedMsg has landed. Reading the next chunk
// concurrently would let message_stop arrive before the Tools-clearing
// handler runs, firing the follow-up branch with stale tools and
// pushing the AI back into intake mode the moment it completes; it
// would also let two update_intake calls race on the same baseline.
// The 64-chunk channel buffer (ai/stream.go) absorbs the brief pause
// while the write lands.
func (a *App) handleToolUse(msg ToolUseMsg) (tea.Model, tea.Cmd) {
	a.streamToolUsed = true
	var intakeCmd tea.Cmd
	if msg.ToolName == "update_intake" {
		intakeCmd = a.processIntakeToolUseCmd(msg.ToolInput)
	}
	if msg.ToolResult != nil {
		process := intakeCmd
		intakeCmd = func() tea.Msg {
			result := intakeToolProcessedMsg{err: fmt.Errorf("tool %s could not be processed", msg.ToolName)}
			if process != nil {
				result = process().(intakeToolProcessedMsg)
			}
			msg.ToolResult <- result.err
			return result
		}
	}
	var nextChunk tea.Cmd
	if a.streamCh != nil {
		nextChunk = waitForStreamChunk(a.streamCh)
	}
	switch {
	case intakeCmd != nil && nextChunk != nil:
		return a, tea.Sequence(intakeCmd, nextChunk)
	case intakeCmd != nil:
		return a, intakeCmd
	case nextChunk != nil:
		return a, nextChunk
	}
	return a, nil
}

// completeGenerationCmd returns a tea.Cmd that writes the artifact
// file and records it in the DB off the Update goroutine. Inputs are
// snapshotted at call time so a later /generate that reassigns
// a.generation does not race with the in-flight write. The result is
// surfaced as a generationCompletedMsg.
func (a *App) completeGenerationCmd(content string) tea.Cmd {
	if a.generation == nil || content == "" {
		return nil
	}
	gen := *a.generation
	originSession, originDBSession, streamSerial := a.session, a.dbSession, a.streamSerial
	store := a.store
	bgCtx := a.bgCtx

	return func() tea.Msg {
		if gen.DocumentID != "" {
			w, err := store.DocumentWork(bgCtx, gen.DocumentID)
			if err == nil {
				w.Base = gen.DocumentBase
				w.Proposal = content
				w.Inputs = gen.DocumentInputs
				err = store.SaveDocumentWork(bgCtx, gen.DocumentID, w)
			}
			if err != nil {
				return generationCompletedMsg{failedAt: "record", err: err}
			}
			return generationCompletedMsg{documentID: gen.DocumentID, productID: gen.ProductID, proposal: true}
		}
		file := artifactfs.File{Directory: gen.Directory, Path: gen.RelativePath}
		root, err := file.Directory.Open(true)
		if err == nil {
			file.Identity, err = artifactfs.WriteGenerated(root, file.Path, content)
			root.Close()
		}
		if err != nil {
			return generationCompletedMsg{failedAt: "write", err: err}
		}
		artifact, err := store.RecordGeneratedArtifact(bgCtx, gen.ProductID, gen.FeatureID, gen.ArtifactType, gen.Title, file, gen.Draft)
		if err != nil {
			return generationCompletedMsg{failedAt: "record", err: err}
		}
		if err = store.SaveDocumentRevision(bgCtx, artifact.ID, 0, content, "Initial generated draft", gen.DocumentInputs...); err != nil {
			return generationCompletedMsg{failedAt: "record", err: err}
		}
		documentID := artifact.ID
		return generationCompletedMsg{
			originSession: originSession, originDBSession: originDBSession, streamSerial: streamSerial,
			documentID: documentID, productID: gen.ProductID,
			path:      filepath.Join(file.Directory.BasePath(), file.Path),
			wordCount: len(strings.Fields(content)),
		}
	}
}

// completeEvidenceExtractionCmd validates the provider response and then
// persists the source, original passage, and unaccepted findings. Validation
// happens before the first write so a malformed response cannot create a
// source with no inspectable extraction.
func (a *App) completeEvidenceExtractionCmd(content string, meta *EvidenceExtractionMeta) tea.Cmd {
	if meta == nil || content == "" {
		return nil
	}
	store := a.store
	bgCtx := a.bgCtx
	return func() tea.Msg {
		findings, err := ai.ParseEvidenceFindings(content)
		if err != nil {
			return evidenceExtractionCompletedMsg{reference: meta.Reference, err: err}
		}
		source, err := store.CreateEvidenceSource(bgCtx, meta.ProductID, meta.FeatureID, meta.Reference, nil, "")
		if err != nil {
			return evidenceExtractionCompletedMsg{reference: meta.Reference, err: err}
		}
		passage, err := store.RecordEvidencePassage(bgCtx, source.ID, meta.Content)
		if err != nil {
			return evidenceExtractionCompletedMsg{reference: meta.Reference, err: err}
		}
		for _, extracted := range findings {
			if _, err := store.RecordEvidenceFinding(bgCtx, source.ID, &passage.ID, extracted.Kind, extracted.Text, false); err != nil {
				return evidenceExtractionCompletedMsg{reference: meta.Reference, err: err}
			}
		}
		return evidenceExtractionCompletedMsg{reference: meta.Reference, findings: len(findings)}
	}
}

// processIntakeToolUseCmd returns a tea.Cmd that merges the AI's tool
// output into the persisted intake data off the Update goroutine.
// Result lands as an intakeToolProcessedMsg. Returns nil (with an
// inline chat warning) when there's no active product to update.
func (a *App) processIntakeToolUseCmd(toolInput string) tea.Cmd {
	if a.ctx == nil || a.ctx.ProductSlug == "" {
		a.intakeWarn("no active product")
		return nil
	}

	productSlug := a.ctx.ProductSlug
	featureSlug := a.ctx.FeatureSlug
	store := a.store
	bgCtx := a.bgCtx

	return func() tea.Msg {
		p, err := store.GetProduct(bgCtx, productSlug)
		if err != nil {
			return intakeToolProcessedMsg{err: fmt.Errorf("load product: %w", err)}
		}
		if p == nil {
			return intakeToolProcessedMsg{err: fmt.Errorf("product %q not found", productSlug)}
		}

		var existing ai.IntakeData
		if len(p.IntakeData) > 0 {
			if err := json.Unmarshal(p.IntakeData, &existing); err != nil {
				return intakeToolProcessedMsg{err: fmt.Errorf("parse intake data: %w", err)}
			}
		}
		wasProductComplete := existing.IsProductComplete()

		merged, err := ai.MergeIntakeData(&existing, json.RawMessage(toolInput))
		if err != nil {
			return intakeToolProcessedMsg{err: fmt.Errorf("merge intake data: %w", err)}
		}

		data, err := json.Marshal(merged)
		if err != nil {
			return intakeToolProcessedMsg{err: fmt.Errorf("marshal intake data: %w", err)}
		}

		if featureSlug != "" {
			f, err := store.GetFeature(bgCtx, p.ID, featureSlug)
			if err != nil {
				return intakeToolProcessedMsg{err: fmt.Errorf("load feature: %w", err)}
			}
			if f == nil {
				return intakeToolProcessedMsg{err: fmt.Errorf("feature %q not found", featureSlug)}
			}
			wasFeatureComplete := existing.IsFeatureComplete()
			complete := merged.IsProductComplete() && merged.IsFeatureComplete()
			if err := store.UpdateFeatureIntake(bgCtx, f.ID, data, complete); err != nil {
				return intakeToolProcessedMsg{err: fmt.Errorf("save feature intake: %w", err)}
			}
			return intakeToolProcessedMsg{justCompleted: complete && !wasFeatureComplete}
		}

		complete := merged.IsProductComplete()
		if err := store.UpdateProductIntake(bgCtx, productSlug, data, complete); err != nil {
			return intakeToolProcessedMsg{err: fmt.Errorf("save product intake: %w", err)}
		}
		return intakeToolProcessedMsg{justCompleted: complete && !wasProductComplete}
	}
}

// refreshContextBarTag recomputes the context bar status tag from the current
// product/feature state. Call this after intake data changes.
func (a *App) refreshContextBarTag() {
	if a.ctx == nil || a.ctx.ProductSlug == "" {
		return
	}
	ctx := context.Background()
	p, err := a.store.GetProduct(ctx, a.ctx.ProductSlug)
	if err != nil || p == nil {
		return
	}

	if a.ctx.FeatureSlug != "" {
		f, err := a.store.GetFeature(ctx, p.ID, a.ctx.FeatureSlug)
		if err != nil || f == nil {
			return
		}
		fid := f.ID
		artifacts, _ := a.store.ListArtifacts(ctx, p.ID, &fid)
		a.contextBar.SetStatusTag(intakeStatusTag(f.IntakeData, f.IntakeComplete, true, len(artifacts)))
		return
	}

	artifacts, _ := a.store.ListArtifacts(ctx, p.ID, nil)
	a.contextBar.SetStatusTag(intakeStatusTag(p.IntakeData, p.IntakeComplete, false, len(artifacts)))
}

// intakeWarn adds a warning message to the chat for intake processing failures.
func (a *App) intakeWarn(msg string) {
	a.chatView.AddMessage(ChatMessage{
		Role:    RoleSystem,
		Content: fmt.Sprintf("⚠ intake update: %s", msg),
	})
}

// autoCheckpointCmd returns a tea.Cmd that saves the current
// conversation state off the Update goroutine. Called after each
// completed AI response to prevent data loss. Marshalling runs
// synchronously so the saved bytes reflect the session at end-of-turn
// rather than whatever it looks like when the goroutine actually runs.
// A marshal failure means a corrupt in-memory session — programmer
// error, not user-actionable — and is silently dropped.
func (a *App) autoCheckpointCmd() tea.Cmd {
	if a.session == nil || a.dbSession == nil {
		return nil
	}
	data, err := a.session.MarshalMessages()
	if err != nil {
		return nil
	}
	sessID := a.dbSession.ID
	store := a.store
	bgCtx := a.bgCtx
	return func() tea.Msg {
		_, err := store.SaveCheckpoint(bgCtx, sessID, "auto", data)
		return checkpointSavedMsg{err: err}
	}
}

// checkpointWarn surfaces an auto-checkpoint failure exactly once per
// app run. Tagging it as "auto-checkpoint" (not "intake update", which
// the previous code did) lets the user reason about what failed; the
// one-shot behaviour keeps a persistent failure (e.g. disk full) from
// drowning the chat in noise the user can't act on. Every failure is
// still logged so the suppression doesn't hide repeat occurrences from
// the debug log.
func (a *App) checkpointWarn(err error) {
	a.streamLog().Error("auto-checkpoint failed", "err", err, "suppressed_chat", a.checkpointWarned)
	if a.checkpointWarned {
		return
	}
	a.checkpointWarned = true
	a.chatView.AddMessage(ChatMessage{
		Role:    RoleSystem,
		Content: fmt.Sprintf("⚠ auto-checkpoint failed: %v (further failures suppressed this session)", err),
	})
}

// ensureSession creates a conversation session if none exists.
// If intake is already complete, a general advisor session is created
// instead of restarting the intake flow.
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

	// Only start an intake session if intake hasn't been completed yet.
	// Once intake is done, use a general advisor session to avoid
	// re-asking intake questions.
	intakeComplete := (f != nil && f.IntakeComplete) || (f == nil && p != nil && p.IntakeComplete)
	if intakeComplete {
		a.session = ai.NewGeneralSession(p, f)
	} else {
		a.session = ai.NewIntakeSession(p, f)
	}

	// Create a DB session record.
	purpose := "intake"
	if intakeComplete {
		purpose = "conversation"
	}
	if p != nil {
		var featureID *string
		if f != nil {
			featureID = &f.ID
		}
		dbSess, err := a.store.CreateSession(ctx, p.ID, featureID, purpose)
		if err == nil {
			a.dbSession = dbSess
			a.ctx.SessionID = dbSess.ID
			if saveErr := config.SaveContext(a.ctx); saveErr != nil {
				a.chatView.AddMessage(ChatMessage{Role: RoleSystem, Content: fmt.Sprintf("⚠ save context: %v", saveErr)})
			}
		}
	}
}

// completePalette fills in the selected palette entry into the prompt input.
// If the entry is a leaf (no subcommands), the palette is dismissed.
func (a *App) completePalette() {
	completed, leaf := a.commandPalette.Complete()
	if completed == "" {
		return
	}
	a.prompt.input.SetValue(completed)
	a.prompt.input.CursorEnd()
	a.prompt.resizeToContent()
	if leaf {
		a.commandPalette.DismissFor(completed)
	} else {
		a.commandPalette.Update(completed)
	}
	a.layout()
}

// layout recalculates sub-component sizes based on the current terminal dimensions.
func (a *App) layout() {
	a.contextBar.SetWidth(a.width)
	fixedChrome := a.chatTop() + 2 // prompt separator and hint bar

	a.prompt.SetMaxHeight(a.height / 2)
	a.prompt.SetWidth(a.width - 2) // -2 for left padding in View

	promptHeight := a.prompt.Height()

	// Cap the palette so it never pushes the prompt off-screen.
	// Reserve at least 3 lines for the chat viewport.
	maxPalette := a.height - fixedChrome - promptHeight - 3
	if maxPalette < 0 {
		maxPalette = 0
	}
	a.commandPalette.SetMaxVisible(maxPalette)

	paletteHeight := a.commandPalette.Height()
	chatHeight := a.height - fixedChrome - promptHeight - paletteHeight
	if chatHeight < 1 {
		chatHeight = 1
	}

	a.chatView.SetSize(a.width, chatHeight)
	a.commandPalette.SetWidth(a.width)
	a.hintBar.SetWidth(a.width)
}

// newAIProvider creates an AI provider based on the global config's default provider.
// Returns nil for an unsupported provider or missing API credentials.
func newAIProvider(cfg *config.GlobalConfig) ai.Provider {
	return newAIProviderForName(cfg, cfg.ResolveProvider())
}

// newAIProviderForName creates an AI provider for the given provider name.
// The model is resolved from per-provider config, falling back to defaults.
// Returns nil for an unsupported provider or missing API credentials.
func newAIProviderForName(cfg *config.GlobalConfig, provider string) ai.Provider {
	model := cfg.ResolveModelForProvider(provider)

	switch provider {
	case "codex":
		dir, err := config.DataDir()
		if err != nil {
			return nil
		}
		return ai.NewCodexClient(model, filepath.Join(dir, "codex"))
	case "gemini":
		apiKey := cfg.ResolveGeminiAPIKey()
		if apiKey == "" {
			return nil
		}
		return ai.NewGeminiClient(apiKey, model)
	case "ollama":
		baseURL := cfg.ResolveOllamaBaseURL()
		return ai.NewOllamaClient(model, baseURL)
	case "anthropic":
		apiKey := cfg.ResolveAPIKey()
		if apiKey == "" {
			return nil
		}
		return ai.NewClient(apiKey, model)
	default:
		return nil
	}
}

// renderLogo returns a stylized ASCII logo for the title bar.
func renderLogo() string {
	bright := lipgloss.NewStyle().
		Bold(true).
		Foreground(ColorLogoLight).
		Background(ColorBgMain)
	dim := lipgloss.NewStyle().
		Foreground(ColorLogoDim).
		Background(ColorBgMain)

	return dim.Render("◆ ") + bright.Render("skycap") + dim.Render(" ──")
}

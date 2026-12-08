package tui

import (
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// CommandEntry describes a slash command or subcommand for autocomplete.
type CommandEntry struct {
	Name        string         // e.g. "product", "new"
	Description string         // short description shown in the palette
	Subcommands []CommandEntry // nested subcommands (one level deep)
}

// CommandPalette renders an autocomplete popup for slash commands.
type CommandPalette struct {
	commands   []CommandEntry // full registry
	matches    []CommandEntry // filtered matches for the current input
	selected   int            // highlighted index in matches
	prefix     string         // the command prefix being completed (e.g. "/session ")
	width      int
	maxVisible int // max rows shown at once; 0 means unlimited
	visible    bool
	closedFor  string // input value when the palette was last closed; suppresses reopening
}

// NewCommandPalette creates a palette from the command registry.
func NewCommandPalette() *CommandPalette {
	return &CommandPalette{
		commands: defaultCommandRegistry(),
	}
}

// SetWidth updates the palette rendering width.
func (cp *CommandPalette) SetWidth(w int) {
	cp.width = w
}

// SetMaxVisible limits the number of visible rows. The view scrolls
// to keep the selected item in view. Pass 0 for unlimited.
func (cp *CommandPalette) SetMaxVisible(n int) {
	cp.maxVisible = n
}

// Visible returns whether the palette is currently showing.
func (cp *CommandPalette) Visible() bool {
	return cp.visible
}

// Matches returns the current filtered matches.
func (cp *CommandPalette) Matches() []CommandEntry {
	return cp.matches
}

// Selected returns the currently highlighted index.
func (cp *CommandPalette) Selected() int {
	return cp.selected
}

// Update recalculates visibility and matches based on the current prompt text.
// Should be called after every keystroke.
func (cp *CommandPalette) Update(input string) {
	// If the palette was closed for this exact input, stay closed.
	// Once the user changes the text, clear the suppression.
	if cp.closedFor != "" {
		if input == cp.closedFor {
			return
		}
		cp.closedFor = ""
	}

	if !strings.HasPrefix(input, "/") || strings.Contains(input, "\n") {
		cp.visible = false
		cp.matches = nil
		cp.selected = 0
		return
	}

	// Parse what the user has typed so far.
	// Cases:
	//   "/" → show all top-level commands
	//   "/ses" → filter top-level commands matching "ses"
	//   "/session " → show subcommands of "session"
	//   "/session re" → filter subcommands matching "re"
	trimmed := strings.TrimPrefix(input, "/")
	parts := strings.SplitN(trimmed, " ", 2)

	cmdPart := parts[0]
	hasSpace := len(parts) > 1

	if !hasSpace {
		// Filtering top-level commands.
		cp.prefix = "/"
		cp.matches = filterEntries(cp.commands, cmdPart)
	} else {
		// Look for subcommands of the matched top-level command.
		subPart := parts[1]
		parent := findExact(cp.commands, cmdPart)
		if parent == nil || len(parent.Subcommands) == 0 {
			cp.visible = false
			cp.matches = nil
			cp.selected = 0
			return
		}
		cp.prefix = "/" + cmdPart + " "
		cp.matches = filterEntries(parent.Subcommands, subPart)
	}

	if len(cp.matches) == 0 {
		cp.visible = false
		cp.selected = 0
		return
	}

	cp.visible = true
	// Clamp selection.
	if cp.selected >= len(cp.matches) {
		cp.selected = len(cp.matches) - 1
	}
}

// MoveUp moves the highlight up.
func (cp *CommandPalette) MoveUp() {
	if cp.selected > 0 {
		cp.selected--
	}
}

// MoveDown moves the highlight down.
func (cp *CommandPalette) MoveDown() {
	if cp.selected < len(cp.matches)-1 {
		cp.selected++
	}
}

// Complete returns the completed text for the currently highlighted item
// and whether it is a leaf (no further subcommands). If the completed
// command has subcommands, a trailing space is appended so the subcommand
// palette appears immediately.
func (cp *CommandPalette) Complete() (string, bool) {
	if len(cp.matches) == 0 {
		return "", true
	}
	entry := cp.matches[cp.selected]
	leaf := len(entry.Subcommands) == 0
	result := cp.prefix + entry.Name
	if !leaf {
		result += " "
	}
	return result, leaf
}

// Dismiss hides the palette.
func (cp *CommandPalette) Dismiss() {
	cp.visible = false
	cp.matches = nil
	cp.selected = 0
}

// DismissFor hides the palette and suppresses reopening until the input
// changes from the given value.
func (cp *CommandPalette) DismissFor(input string) {
	cp.Dismiss()
	cp.closedFor = input
}

// Height returns the number of lines the palette will occupy when visible.
func (cp *CommandPalette) Height() int {
	if !cp.visible {
		return 0
	}
	n := len(cp.matches)
	if cp.maxVisible > 0 && n > cp.maxVisible {
		n = cp.maxVisible
	}
	return n
}

// visibleWindow returns the start and end indices of the visible slice,
// keeping the selected item in view.
func (cp *CommandPalette) visibleWindow() (int, int) {
	n := len(cp.matches)
	max := n
	if cp.maxVisible > 0 && max > cp.maxVisible {
		max = cp.maxVisible
	}
	if max >= n {
		return 0, n
	}
	// Scroll so selected stays visible.
	start := cp.selected - max/2
	if start < 0 {
		start = 0
	}
	end := start + max
	if end > n {
		end = n
		start = end - max
	}
	return start, end
}

// View renders the palette as a styled block.
func (cp *CommandPalette) View() string {
	if !cp.visible || len(cp.matches) == 0 {
		return ""
	}

	normalName := lipgloss.NewStyle().
		Foreground(ColorTextPrim).
		Background(ColorBgMain)
	normalDesc := lipgloss.NewStyle().
		Foreground(ColorTextMuted).
		Background(ColorBgMain)
	selectedName := lipgloss.NewStyle().
		Foreground(ColorProductAccent).
		Bold(true).
		Background(ColorBgMain)
	selectedDesc := lipgloss.NewStyle().
		Foreground(ColorTextSec).
		Background(ColorBgMain)
	indicator := lipgloss.NewStyle().
		Foreground(ColorProductAccent).
		Background(ColorBgMain)

	start, end := cp.visibleWindow()
	var lines []string
	for i := start; i < end; i++ {
		entry := cp.matches[i]
		var line string
		if i == cp.selected {
			line = indicator.Render("▸ ") + selectedName.Render(cp.prefix+entry.Name)
			if entry.Description != "" {
				line += selectedDesc.Render("  " + entry.Description)
			}
		} else {
			line = normalName.Render("  " + cp.prefix + entry.Name)
			if entry.Description != "" {
				line += normalDesc.Render("  " + entry.Description)
			}
		}
		lines = append(lines, line)
	}

	return strings.Join(lines, "\n")
}

// filterEntries returns entries whose Name starts with the given prefix (case-insensitive).
func filterEntries(entries []CommandEntry, prefix string) []CommandEntry {
	if prefix == "" {
		// Return all, sorted alphabetically.
		result := make([]CommandEntry, len(entries))
		copy(result, entries)
		sort.Slice(result, func(i, j int) bool {
			return result[i].Name < result[j].Name
		})
		return result
	}

	lower := strings.ToLower(prefix)
	var result []CommandEntry
	for _, e := range entries {
		if strings.HasPrefix(strings.ToLower(e.Name), lower) {
			result = append(result, e)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].Name < result[j].Name
	})
	return result
}

// findExact returns the entry with an exact name match, or nil.
func findExact(entries []CommandEntry, name string) *CommandEntry {
	lower := strings.ToLower(name)
	for i := range entries {
		if strings.ToLower(entries[i].Name) == lower {
			return &entries[i]
		}
	}
	return nil
}

// defaultCommandRegistry returns the full set of slash commands and their subcommands.
func defaultCommandRegistry() []CommandEntry {
	return []CommandEntry{
		{
			Name:        "product",
			Description: "Manage products",
			Subcommands: []CommandEntry{
				{Name: "new", Description: "Create a new product"},
				{Name: "open", Description: "Switch to a product"},
				{Name: "list", Description: "List all products"},
				{Name: "info", Description: "Show product details"},
				{Name: "delete", Description: "Delete a product (requires confirm)"},
			},
		},
		{
			Name:        "feature",
			Description: "Manage features",
			Subcommands: []CommandEntry{
				{Name: "new", Description: "Create a new feature"},
				{Name: "open", Description: "Switch to a feature"},
				{Name: "list", Description: "List all features"},
				{Name: "info", Description: "Show feature details"},
			},
		},
		{
			Name:        "evidence",
			Description: "Import and review product evidence",
			Subcommands: []CommandEntry{
				{Name: "paste", Description: "Stage pasted notes"},
				{Name: "file", Description: "Stage a Markdown or text file"},
				{Name: "url", Description: "Save a URL reference"},
				{Name: "preview", Description: "Show staged material"},
				{Name: "extract", Description: "Extract unaccepted findings"},
				{Name: "list", Description: "List sources and findings"},
				{Name: "accept", Description: "Accept a finding"},
				{Name: "correct", Description: "Correct and accept a finding"},
				{Name: "discard", Description: "Discard a finding"},
			},
		},
		{
			Name:        "research",
			Description: "Plan and review research",
			Subcommands: []CommandEntry{
				{Name: "plan", Description: "Save a research plan"},
				{Name: "observe", Description: "Record an observation"},
				{Name: "review", Description: "Review the prediction"},
				{Name: "history", Description: "List prior research plans"},
				{Name: "show", Description: "Show the active plan"},
			},
		},
		{
			Name:        "decision",
			Description: "Compare alternatives and record scope",
			Subcommands: []CommandEntry{
				{Name: "create", Description: "Start a decision brief"},
				{Name: "option", Description: "Add a candidate solution"},
				{Name: "choose", Description: "Record the decision and scope"},
				{Name: "link", Description: "Link evidence to the decision"},
				{Name: "show", Description: "Show the current decision"},
				{Name: "history", Description: "List prior decisions"},
			},
		},
		{
			Name:        "outcome",
			Description: "Define and review feature outcomes",
			Subcommands: []CommandEntry{
				{Name: "plan", Description: "Define target and guardrail"},
				{Name: "baseline", Description: "Record a missing baseline"},
				{Name: "observe", Description: "Record a measurement"},
				{Name: "review", Description: "Review observed results"},
				{Name: "show", Description: "Show the outcome"},
			},
		},
		{
			Name:        "next",
			Description: "Save the next consequential action",
			Subcommands: []CommandEntry{
				{Name: "set", Description: "Save the next action"},
				{Name: "show", Description: "Show the next action"},
				{Name: "clear", Description: "Clear the next action"},
			},
		},
		{
			Name:        "roadmap",
			Description: "Set product direction and priorities",
			Subcommands: []CommandEntry{
				{Name: "context", Description: "Save strategy context"},
				{Name: "add", Description: "Add an initiative"},
				{Name: "move", Description: "Reorder an initiative"},
				{Name: "remove", Description: "Remove an initiative"},
				{Name: "show", Description: "Show the roadmap"},
			},
		},
		{
			Name:        "launch",
			Description: "Review launch readiness and adoption",
			Subcommands: []CommandEntry{
				{Name: "create", Description: "Start a launch review"},
				{Name: "draft", Description: "Save communication drafts"},
				{Name: "check", Description: "Add a readiness check"},
				{Name: "update", Description: "Record check evidence"},
				{Name: "status", Description: "Set review status"},
				{Name: "show", Description: "Show the launch review"},
			},
		},
		{
			Name:        "artifact",
			Description: "Review document authority and changes",
			Subcommands: []CommandEntry{
				{Name: "open", Description: "Open a working document"},
				{Name: "revise", Description: "Propose edits from the discussion"},
				{Name: "diff", Description: "Review pending changes"},
				{Name: "apply", Description: "Save the proposed revision"},
				{Name: "history", Description: "List document revisions"},
				{Name: "discard", Description: "Discard pending changes"},
				{Name: "import", Description: "Save editor changes as a revision"},
				{Name: "sync", Description: "Restore saved content to disk"},
				{Name: "delete", Description: "Delete a document (requires confirm)"},
				{Name: "register", Description: "Register an existing document"},
				{Name: "show", Description: "Show artifacts and review notes"},
				{Name: "source", Description: "Mark the source of truth"},
				{Name: "review", Description: "Save a proposed revision"},
				{Name: "update", Description: "Draft a stakeholder update"},
				{Name: "resolve", Description: "Mark a review handled"},
			},
		},
		{
			Name:        "model",
			Description: "Show, list, or switch models",
			Subcommands: []CommandEntry{
				{Name: "list", Description: "Open the model picker"},
			},
		},
		{
			Name:        "login",
			Description: "ChatGPT sign-in (/login open · device · cancel)",
		},
		{
			Name:        "provider",
			Description: "Switch AI provider",
			Subcommands: []CommandEntry{
				{Name: "anthropic", Description: "Switch to Anthropic (Claude)"},
				{Name: "codex", Description: "Switch to Codex (ChatGPT subscription)"},
				{Name: "gemini", Description: "Switch to Google Gemini"},
				{Name: "ollama", Description: "Switch to Ollama (local)"},
			},
		},
		{
			Name:        "session",
			Description: "Manage AI sessions",
			Subcommands: []CommandEntry{
				{Name: "start", Description: "Start a new session"},
				{Name: "list", Description: "List all sessions"},
				{Name: "recap", Description: "AI-powered session summary"},
				{Name: "checkpoint", Description: "Save current session state"},
				{Name: "resume", Description: "Resume from a checkpoint"},
				{Name: "delete", Description: "Delete a session"},
				{Name: "history", Description: "Show checkpoint history"},
				{Name: "reset", Description: "Reset the session"},
			},
		},
		{
			Name:        "generate",
			Description: "Generate artifacts",
			Subcommands: []CommandEntry{
				{Name: "prd", Description: "Product requirements document"},
				{Name: "competitive", Description: "Competitive analysis"},
				{Name: "glossary", Description: "Domain glossary"},
				{Name: "deep-dive", Description: "Deep dive on a topic"},
				{Name: "research-brief", Description: "Research brief"},
				{Name: "decision-brief", Description: "Decision brief"},
				{Name: "spec", Description: "Technical specification"},
				{Name: "stories", Description: "User stories"},
			},
		},
		{
			Name:        "export",
			Description: "Export artifacts",
			Subcommands: []CommandEntry{
				{Name: "jira", Description: "Push stories to Jira"},
				{Name: "markdown", Description: "Copy artifacts to directory"},
				{Name: "brief", Description: "Export compact decision context"},
			},
		},
		{
			Name:        "reset",
			Description: "Delete data (requires confirm)",
		},
		{
			Name:        "init",
			Description: "Link directory to a product",
		},
		{
			Name:        "status",
			Description: "Show current context",
		},
		{
			Name:        "clear",
			Description: "Clear chat",
		},
		{
			Name:        "exit",
			Description: "Quit skycap",
		},
		{
			Name:        "help",
			Description: "Show available commands",
		},
	}
}

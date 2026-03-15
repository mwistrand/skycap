package tui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/mwistrand/skycap/config"
	"github.com/mwistrand/skycap/db"
)

// CommandResult holds the output of a slash-command handler.
type CommandResult struct {
	ChatMessages []ChatMessage
	SetProduct   *string // product slug (nil = no change)
	SetFeature   *string // feature slug (nil = no change, "" = clear)
	Quit         bool
	Err          error
}

// tryDispatchCommand checks if input is a slash command and handles it.
// Returns the result and true if it was a command, or nil and false otherwise.
func (a *App) tryDispatchCommand(input string) (*CommandResult, bool) {
	if !strings.HasPrefix(input, "/") {
		return nil, false
	}

	parts := strings.Fields(input)
	cmdName := strings.TrimPrefix(parts[0], "/")
	args := parts[1:]

	result := a.dispatchCommand(cmdName, args)
	return result, true
}

// dispatchCommand routes a parsed command to the appropriate handler.
func (a *App) dispatchCommand(name string, args []string) *CommandResult {
	ctx := context.Background()

	switch name {
	case "product":
		return a.handleProductCmd(ctx, args)
	case "feature":
		return a.handleFeatureCmd(ctx, args)
	case "status":
		return a.handleStatusCmd(ctx)
	case "session":
		return stubResult("Session commands coming in Phase 3.")
	case "generate":
		return stubResult("Generate commands coming in Phase 4.")
	case "export":
		return stubResult("Export commands coming in Phase 5.")
	case "init":
		return a.handleInitCmd(ctx, args)
	case "help":
		return a.handleHelpCmd(args)
	case "exit":
		return &CommandResult{Quit: true}
	case "clear":
		a.chatView = NewChatView(a.width, a.height-6)
		return &CommandResult{}
	default:
		return &CommandResult{
			Err: fmt.Errorf("unknown command: /%s", name),
		}
	}
}

// handleProductCmd dispatches /product subcommands.
func (a *App) handleProductCmd(ctx context.Context, args []string) *CommandResult {
	if len(args) == 0 {
		return &CommandResult{Err: fmt.Errorf("usage: /product <new|open|list|info>")}
	}

	switch args[0] {
	case "list":
		products, err := a.store.ListProducts(ctx)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if len(products) == 0 {
			return sysMsg("No products yet. Run /product new <name> to create one.")
		}
		var lines []string
		for _, p := range products {
			status := "intake pending"
			if p.IntakeComplete {
				status = "intake complete"
			}
			lines = append(lines, fmt.Sprintf("  %s (%s) - %s", p.Name, p.Slug, status))
		}
		return sysMsg("Products:\n" + strings.Join(lines, "\n"))

	case "open":
		if len(args) < 2 {
			return &CommandResult{Err: fmt.Errorf("usage: /product open <slug>")}
		}
		slug := args[1]
		p, err := a.store.GetProduct(ctx, slug)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if p == nil {
			return &CommandResult{Err: fmt.Errorf("product %q not found", slug)}
		}
		return &CommandResult{
			ChatMessages: []ChatMessage{{Role: RoleSystem, Content: fmt.Sprintf("Switched to product: %s", p.Name)}},
			SetProduct:   &p.Slug,
		}

	case "new":
		return stubResult("Product creation will start intake (coming in Phase 3).")

	case "info":
		if a.ctx == nil || a.ctx.ProductSlug == "" {
			return &CommandResult{Err: fmt.Errorf("no active product — run /product open <slug>")}
		}
		p, err := a.store.GetProduct(ctx, a.ctx.ProductSlug)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if p == nil {
			return &CommandResult{Err: fmt.Errorf("product %q not found", a.ctx.ProductSlug)}
		}
		info := fmt.Sprintf("Product: %s (%s)", p.Name, p.Slug)
		if p.Description.Valid {
			info += "\n  " + p.Description.String
		}
		intake := "pending"
		if p.IntakeComplete {
			intake = "complete"
		}
		info += fmt.Sprintf("\n  Intake: %s", intake)
		return sysMsg(info)

	default:
		return &CommandResult{Err: fmt.Errorf("unknown subcommand: /product %s", args[0])}
	}
}

// handleFeatureCmd dispatches /feature subcommands.
func (a *App) handleFeatureCmd(ctx context.Context, args []string) *CommandResult {
	if a.ctx == nil || a.ctx.ProductSlug == "" {
		return &CommandResult{Err: fmt.Errorf("no active product — run /product open <slug> first")}
	}

	if len(args) == 0 {
		return &CommandResult{Err: fmt.Errorf("usage: /feature <new|open|list|info>")}
	}

	p, err := a.store.GetProduct(ctx, a.ctx.ProductSlug)
	if err != nil {
		return &CommandResult{Err: err}
	}
	if p == nil {
		return &CommandResult{Err: fmt.Errorf("product %q not found", a.ctx.ProductSlug)}
	}

	switch args[0] {
	case "list":
		features, err := a.store.ListFeatures(ctx, p.ID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if len(features) == 0 {
			return sysMsg("No features yet. Run /feature new <name> to create one.")
		}
		var lines []string
		for _, f := range features {
			lines = append(lines, fmt.Sprintf("  %s (%s)", f.Name, f.Slug))
		}
		return sysMsg("Features:\n" + strings.Join(lines, "\n"))

	case "open":
		if len(args) < 2 {
			return &CommandResult{Err: fmt.Errorf("usage: /feature open <slug>")}
		}
		slug := args[1]
		f, err := a.store.GetFeature(ctx, p.ID, slug)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if f == nil {
			return &CommandResult{Err: fmt.Errorf("feature %q not found", slug)}
		}
		return &CommandResult{
			ChatMessages: []ChatMessage{{Role: RoleSystem, Content: fmt.Sprintf("Switched to feature: %s", f.Name)}},
			SetFeature:   &f.Slug,
		}

	case "new":
		return stubResult("Feature creation will start intake (coming in Phase 3).")

	case "info":
		if a.ctx.FeatureSlug == "" {
			return &CommandResult{Err: fmt.Errorf("no active feature — run /feature open <slug>")}
		}
		f, err := a.store.GetFeature(ctx, p.ID, a.ctx.FeatureSlug)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if f == nil {
			return &CommandResult{Err: fmt.Errorf("feature %q not found", a.ctx.FeatureSlug)}
		}
		info := fmt.Sprintf("Feature: %s (%s)", f.Name, f.Slug)
		return sysMsg(info)

	default:
		return &CommandResult{Err: fmt.Errorf("unknown subcommand: /feature %s", args[0])}
	}
}

// handleStatusCmd renders the /status output.
func (a *App) handleStatusCmd(ctx context.Context) *CommandResult {
	if a.ctx == nil || a.ctx.ProductSlug == "" {
		return &CommandResult{Err: fmt.Errorf("no active product — run /product open <slug>")}
	}

	p, err := a.store.GetProduct(ctx, a.ctx.ProductSlug)
	if err != nil {
		return &CommandResult{Err: err}
	}
	if p == nil {
		return &CommandResult{Err: fmt.Errorf("product %q not found", a.ctx.ProductSlug)}
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Skycap - %s\n\n", p.Name))

	sessions, err := a.store.ListSessions(ctx, p.ID, nil)
	if err != nil {
		return &CommandResult{Err: fmt.Errorf("list sessions: %w", err)}
	}
	sb.WriteString("  Product context\n")
	sb.WriteString("  ──────────────────────────────────\n")
	sb.WriteString(fmt.Sprintf("  Sessions    %d\n", len(sessions)))

	artifacts, err := a.store.ListArtifacts(ctx, p.ID, nil)
	if err != nil {
		return &CommandResult{Err: fmt.Errorf("list artifacts: %w", err)}
	}
	sb.WriteString("  Artifacts   ")
	sb.WriteString(formatArtifactChecklist(artifacts, []string{"prd", "competitive", "glossary", "deep-dive"}))
	sb.WriteString("\n")

	if a.ctx.FeatureSlug != "" {
		f, err := a.store.GetFeature(ctx, p.ID, a.ctx.FeatureSlug)
		if err != nil {
			return &CommandResult{Err: fmt.Errorf("get feature: %w", err)}
		}
		if f != nil {
			sb.WriteString(fmt.Sprintf("\n  Active feature: %s\n", f.Name))
			sb.WriteString("  ──────────────────────────────────\n")

			fid := f.ID
			fSessions, err := a.store.ListSessions(ctx, p.ID, &fid)
			if err != nil {
				return &CommandResult{Err: fmt.Errorf("list feature sessions: %w", err)}
			}
			sb.WriteString(fmt.Sprintf("  Sessions    %d\n", len(fSessions)))

			fArtifacts, err := a.store.ListArtifacts(ctx, p.ID, &fid)
			if err != nil {
				return &CommandResult{Err: fmt.Errorf("list feature artifacts: %w", err)}
			}
			sb.WriteString("  Artifacts   ")
			sb.WriteString(formatArtifactChecklist(fArtifacts, []string{"research-brief", "spec", "stories"}))
			sb.WriteString("\n")
		}
	}

	return sysMsg(sb.String())
}

// handleInitCmd links the current directory to a product via .skycaprc.
func (a *App) handleInitCmd(ctx context.Context, args []string) *CommandResult {
	existing, dir, err := config.FindProjectConfig("")
	if err != nil {
		return &CommandResult{Err: err}
	}
	if existing != nil {
		return &CommandResult{Err: fmt.Errorf("already initialized at %s", dir)}
	}

	var slug string
	if len(args) > 0 {
		slug = args[0]
	} else if a.ctx != nil && a.ctx.ProductSlug != "" {
		slug = a.ctx.ProductSlug
	} else {
		return &CommandResult{Err: fmt.Errorf("usage: /init <slug> (or set an active product with /product open)")}
	}

	p, err := a.store.GetProduct(ctx, slug)
	if err != nil {
		return &CommandResult{Err: err}
	}
	if p == nil {
		return &CommandResult{Err: fmt.Errorf("product %q not found", slug)}
	}

	cwd, err := os.Getwd()
	if err != nil {
		return &CommandResult{Err: fmt.Errorf("get working directory: %w", err)}
	}

	docsDir := fmt.Sprintf("./docs/%s", slug)
	cfg := &config.ProjectConfig{
		Product: slug,
		Output: config.ProjectOutputConfig{
			Docs:    docsDir,
			Stories: docsDir + "/stories",
		},
	}

	if err := config.WriteProjectConfig(cwd, cfg); err != nil {
		return &CommandResult{Err: err}
	}

	return sysMsg(fmt.Sprintf("Created .skycaprc in %s, linked to product %s.", cwd, p.Name))
}

// handleHelpCmd shows help text.
func (a *App) handleHelpCmd(args []string) *CommandResult {
	help := `Available commands:
  /product <new|open|list|info>   Manage products
  /feature <new|open|list|info>   Manage features
  /session <start|checkpoint|resume|history|reset>
  /generate <prd|competitive|glossary|spec|stories|deep-dive>
  /export <jira|markdown>
  /init [slug]                    Link this directory to a product
  /status                         Show current context
  /clear                          Clear chat
  /exit                           Quit skycap
  /help                           Show this help`
	return sysMsg(help)
}

func formatArtifactChecklist(artifacts []db.Artifact, types []string) string {
	have := make(map[string]bool)
	for _, a := range artifacts {
		have[a.Type] = true
	}
	var parts []string
	for _, t := range types {
		if have[t] {
			parts = append(parts, "✓ "+titleCase(t))
		} else {
			parts = append(parts, "✗ "+titleCase(t))
		}
	}
	return strings.Join(parts, "  ")
}

func titleCase(s string) string {
	s = strings.ReplaceAll(s, "-", " ")
	words := strings.Fields(s)
	for i, w := range words {
		if len(w) > 0 {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

// applyCommandResult processes a CommandResult, updating the TUI state.
func (a *App) applyCommandResult(result *CommandResult) {
	if result == nil {
		return
	}

	if result.Err != nil {
		a.chatView.AddMessage(ChatMessage{
			Role:    RoleSystem,
			Content: "✗ " + result.Err.Error(),
			Time:    time.Now(),
		})
		return
	}

	for _, msg := range result.ChatMessages {
		a.chatView.AddMessage(msg)
	}

	if result.SetProduct != nil {
		a.ctx.ProductSlug = *result.SetProduct
		// Look up display name.
		if p, err := a.store.GetProduct(context.Background(), *result.SetProduct); err == nil && p != nil {
			a.contextBar.SetProduct(p.Name)
			a.prompt.SetProduct(p.Name)
		}
		a.ctx.FeatureSlug = ""
		a.contextBar.ClearFeature()
		a.prompt.ClearFeature()
		a.chatView.SetFeatureMode(false)
		a.hintBar.SetFeatureMode(false)
		_ = config.SaveContext(a.ctx)
	}

	if result.SetFeature != nil {
		slug := *result.SetFeature
		if slug == "" {
			// Clear feature.
			a.ctx.FeatureSlug = ""
			a.contextBar.ClearFeature()
			a.prompt.ClearFeature()
			a.chatView.SetFeatureMode(false)
			a.hintBar.SetFeatureMode(false)
		} else {
			a.ctx.FeatureSlug = slug
			// Look up display name.
			if p, err := a.store.GetProduct(context.Background(), a.ctx.ProductSlug); err == nil && p != nil {
				if f, err := a.store.GetFeature(context.Background(), p.ID, slug); err == nil && f != nil {
					a.contextBar.SetFeature(f.Name)
					a.prompt.SetFeature(f.Name)
				}
			}
			a.chatView.SetFeatureMode(true)
			a.hintBar.SetFeatureMode(true)
		}
		_ = config.SaveContext(a.ctx)
	}
}

func stubResult(msg string) *CommandResult {
	return &CommandResult{
		ChatMessages: []ChatMessage{{Role: RoleSystem, Content: msg}},
	}
}

func sysMsg(content string) *CommandResult {
	return &CommandResult{
		ChatMessages: []ChatMessage{{Role: RoleSystem, Content: content}},
	}
}

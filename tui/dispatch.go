package tui

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mwistrand/skycap/ai"
	"github.com/mwistrand/skycap/artifactfs"
	"github.com/mwistrand/skycap/config"
	"github.com/mwistrand/skycap/db"
)

// GenerationMeta tracks a pending artifact generation for post-stream handling.
type GenerationMeta struct {
	DocumentInputs []db.DocumentInput
	DocumentID     string
	DocumentBase   int
	ArtifactType   string
	Directory      artifactfs.Directory
	BasePath       string // resolved output directory for display
	RelativePath   string
	Title          string
	Draft          bool
	ProductID      string
	FeatureID      *string
}

// EvidenceImport is transient selected material waiting for extraction.
type EvidenceImport struct {
	Reference string
	Content   string
	ProductID string
	FeatureID string
}

// EvidenceExtractionMeta tracks a selected source while its provider request
// is in flight. The source is not persisted until the response validates.
type EvidenceExtractionMeta struct {
	Reference string
	Content   string
	ProductID string
	FeatureID *string
}

// CommandResult holds the output of a slash-command handler.
type CommandResult struct {
	ChatMessages       []ChatMessage
	SetProduct         *string // product slug (nil = no change)
	SetFeature         *string // feature slug (nil = no change, "" = clear)
	StreamRequest      *ai.CompletionRequest
	Generation         *GenerationMeta // non-nil if this is a generation stream
	EvidenceExtraction *EvidenceExtractionMeta
	Cmd                tea.Cmd // optional async command to execute
	Quit               bool
	Err                error
}

// tryDispatchCommand checks if input is a slash command and handles it.
// Returns the result and true if it was a command, or nil and false otherwise.
func (a *App) tryDispatchCommand(input string) (*CommandResult, bool) {
	if !strings.HasPrefix(input, "/") {
		return nil, false
	}

	parts := splitCommandArgs(input)
	if len(parts) == 0 {
		return nil, false
	}
	cmdName := strings.TrimPrefix(parts[0], "/")
	args := parts[1:]

	result := a.dispatchCommand(cmdName, args)
	return result, true
}

// splitCommandArgs tokenises a slash-command line preserving
// double-quoted strings as a single argument. `/product new "Foo Bar"`
// becomes ["/product", "new", "Foo Bar"] rather than four tokens with
// the literal `"` glued onto the boundary tokens (which strings.Fields
// would do). A trailing unterminated quote is treated as opening the
// rest of the line — friendlier than rejecting input mid-type. There is
// no escape syntax, so a literal `"` cannot appear inside an argument.
func splitCommandArgs(input string) []string {
	var (
		out    []string
		cur    strings.Builder
		inQ    bool
		hasCur bool
	)
	flush := func() {
		if hasCur {
			out = append(out, cur.String())
			cur.Reset()
			hasCur = false
		}
	}
	for _, r := range input {
		switch {
		case r == '"':
			inQ = !inQ
			hasCur = true // mark even an empty "" as a token
		case !inQ && (r == ' ' || r == '\t'):
			flush()
		default:
			cur.WriteRune(r)
			hasCur = true
		}
	}
	flush()
	return out
}

// dispatchCommand routes a parsed command to the appropriate handler.
func (a *App) dispatchCommand(name string, args []string) *CommandResult {
	ctx := context.Background()

	switch name {
	case "product":
		return a.handleProductCmd(ctx, args)
	case "feature":
		return a.handleFeatureCmd(ctx, args)
	case "evidence":
		return a.handleEvidenceCmd(ctx, args)
	case "research":
		return a.handleResearchCmd(ctx, args)
	case "decision":
		return a.handleDecisionCmd(ctx, args)
	case "outcome":
		return a.handleOutcomeCmd(ctx, args)
	case "next":
		return a.handleNextCmd(ctx, args)
	case "roadmap":
		return a.handleRoadmapCmd(ctx, args)
	case "launch":
		return a.handleLaunchCmd(ctx, args)
	case "artifact":
		return a.handleArtifactCmd(ctx, args)
	case "status":
		return a.handleStatusCmd(ctx)
	case "session":
		return a.handleSessionCmd(ctx, args)
	case "generate":
		return a.handleGenerateCmd(ctx, args)
	case "export":
		return a.handleExportCmd(ctx, args)
	case "reset":
		return a.handleResetCmd(ctx, args)
	case "init":
		return a.handleInitCmd(ctx, args)
	case "model":
		return a.handleModelCmd(ctx, args)
	case "login":
		return a.handleLoginCmd(args)
	case "provider":
		return a.handleProviderCmd(ctx, args)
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

// handleOutcomeCmd records one expected outcome, manual observations, and the
// developer's follow-up decision for the active feature.
func (a *App) handleOutcomeCmd(ctx context.Context, args []string) *CommandResult {
	if len(args) == 0 || args[0] == "help" {
		return sysMsg(outcomeHelp())
	}
	p, feature, featureID, err := a.evidenceContext(ctx)
	if err != nil {
		return &CommandResult{Err: err}
	}
	if feature == nil || featureID == nil {
		return &CommandResult{Err: fmt.Errorf("/outcome requires an active feature — run /feature open <slug> first")}
	}

	switch args[0] {
	case "plan", "create":
		if len(args) != 10 {
			return &CommandResult{Err: fmt.Errorf("usage: /outcome plan <definition> <user-segment> <baseline> <target> <observation-period> <source> <owner> <guardrail> <YYYY-MM-DD>")}
		}
		reviewAt, err := time.Parse("2006-01-02", args[9])
		if err != nil {
			return &CommandResult{Err: fmt.Errorf("review date must use YYYY-MM-DD: %w", err)}
		}
		measure, err := a.store.CreateOutcomeMeasure(ctx, p.ID, *featureID, args[1], args[2], args[3], args[4], args[5], args[6], args[7], args[8], reviewAt)
		if err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg(formatOutcome(measure, nil))

	case "baseline":
		if len(args) < 2 {
			return &CommandResult{Err: fmt.Errorf("usage: /outcome baseline <value>")}
		}
		measure, err := a.store.GetOutcomeMeasure(ctx, *featureID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if measure == nil {
			return &CommandResult{Err: fmt.Errorf("no outcome measure — use /outcome plan first")}
		}
		if err := a.store.SetOutcomeBaseline(ctx, measure.ID, strings.Join(args[1:], " ")); err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg("Recorded the outcome baseline. The original target and review remain unchanged.")

	case "observe":
		if len(args) < 4 || len(args) > 5 {
			return &CommandResult{Err: fmt.Errorf("usage: /outcome observe <outcome-value> <guardrail-value> <source> [YYYY-MM-DD]")}
		}
		measure, err := a.store.GetOutcomeMeasure(ctx, *featureID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if measure == nil {
			return &CommandResult{Err: fmt.Errorf("no outcome measure — use /outcome plan first")}
		}
		observedAt := time.Now().UTC()
		if len(args) == 5 {
			observedAt, err = time.Parse("2006-01-02", args[4])
			if err != nil {
				return &CommandResult{Err: fmt.Errorf("observation date must use YYYY-MM-DD: %w", err)}
			}
		}
		if _, err := a.store.RecordOutcomeObservation(ctx, measure.ID, args[1], args[2], args[3], observedAt); err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg("Recorded outcome observation. Use /outcome review after comparing it with the original target and guardrail.")

	case "review":
		if len(args) < 3 {
			return &CommandResult{Err: fmt.Errorf("usage: /outcome review <continue|change|stop|inconclusive> <summary>")}
		}
		measure, err := a.store.GetOutcomeMeasure(ctx, *featureID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if measure == nil {
			return &CommandResult{Err: fmt.Errorf("no outcome measure to review")}
		}
		if err := a.store.ReviewOutcome(ctx, measure.ID, args[1], strings.Join(args[2:], " ")); err != nil {
			return &CommandResult{Err: err}
		}
		if args[1] == "inconclusive" {
			return sysMsg("Recorded an inconclusive outcome review. The result remains unresolved; set a next learning action.")
		}
		return sysMsg(fmt.Sprintf("Recorded outcome review: %s.", args[1]))

	case "show":
		if len(args) != 1 {
			return &CommandResult{Err: fmt.Errorf("usage: /outcome show")}
		}
		measure, err := a.store.GetOutcomeMeasure(ctx, *featureID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if measure == nil {
			return sysMsg("No outcome measure yet. Use /outcome plan to define the expected result and guardrail.")
		}
		observations, err := a.store.ListOutcomeObservations(ctx, measure.ID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg(formatOutcome(measure, observations))

	default:
		return &CommandResult{Err: fmt.Errorf("unknown outcome command %q", args[0])}
	}
}

// handleNextCmd saves the one consequential action shown on return.
func (a *App) handleNextCmd(ctx context.Context, args []string) *CommandResult {
	if len(args) == 0 || args[0] == "help" {
		return sysMsg(nextActionHelp())
	}
	p, feature, featureID, err := a.evidenceContext(ctx)
	if err != nil {
		return &CommandResult{Err: err}
	}
	if feature == nil || featureID == nil {
		return &CommandResult{Err: fmt.Errorf("/next requires an active feature — run /feature open <slug> first")}
	}

	switch args[0] {
	case "set":
		if len(args) < 4 || len(args) > 5 {
			return &CommandResult{Err: fmt.Errorf("usage: /next set <action> <owner> <YYYY-MM-DD> [reason]")}
		}
		reviewAt, err := time.Parse("2006-01-02", args[3])
		if err != nil {
			return &CommandResult{Err: fmt.Errorf("review date must use YYYY-MM-DD: %w", err)}
		}
		action, err := a.store.SetNextAction(ctx, p.ID, *featureID, args[1], args[2], reviewAt, optionalArg(args, 4))
		if err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg(formatNextAction(action))

	case "show":
		if len(args) != 1 {
			return &CommandResult{Err: fmt.Errorf("usage: /next show")}
		}
		action, err := a.store.GetNextAction(ctx, *featureID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if action == nil {
			return sysMsg("No next action saved. Use /next set to record the next consequential step.")
		}
		return sysMsg(formatNextAction(action))

	case "clear":
		if len(args) != 1 {
			return &CommandResult{Err: fmt.Errorf("usage: /next clear")}
		}
		if err := a.store.ClearNextAction(ctx, *featureID); err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg("Cleared the saved next action.")

	default:
		return &CommandResult{Err: fmt.Errorf("unknown next command %q", args[0])}
	}
}

// handleRoadmapCmd keeps one product strategy context and a small revisable roadmap.
func (a *App) handleRoadmapCmd(ctx context.Context, args []string) *CommandResult {
	if len(args) == 0 || args[0] == "help" {
		return sysMsg(roadmapHelp())
	}
	p, _, _, err := a.evidenceContext(ctx)
	if err != nil {
		return &CommandResult{Err: err}
	}
	switch args[0] {
	case "context":
		if len(args) != 8 {
			return &CommandResult{Err: fmt.Errorf("usage: /roadmap context <vision> <target-segment> <customer-outcomes> <business-outcomes> <strategic-bets> <constraints> <tradeoffs>")}
		}
		roadmap, err := a.store.SetRoadmapContext(ctx, p.ID, args[1], args[2], args[3], args[4], args[5], args[6], args[7])
		if err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg(formatRoadmap(roadmap, nil))

	case "add":
		if len(args) != 8 {
			return &CommandResult{Err: fmt.Errorf("usage: /roadmap add <now|next|later> <initiative> <outcome> <rationale> <uncertainty> <dependencies> <effort>")}
		}
		item, err := a.store.AddRoadmapItem(ctx, p.ID, args[1], args[2], args[3], args[4], args[5], args[6], args[7])
		if err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg(formatRoadmapItem(item))

	case "move":
		if len(args) != 3 {
			return &CommandResult{Err: fmt.Errorf("usage: /roadmap move <item-id> <now|next|later>")}
		}
		if err := a.store.UpdateRoadmapItemStage(ctx, p.ID, args[1], args[2]); err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg(fmt.Sprintf("Moved roadmap item %s to %s.", args[1], args[2]))

	case "remove":
		if len(args) != 2 {
			return &CommandResult{Err: fmt.Errorf("usage: /roadmap remove <item-id>")}
		}
		if err := a.store.DeleteRoadmapItem(ctx, p.ID, args[1]); err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg(fmt.Sprintf("Removed roadmap item %s.", args[1]))

	case "show":
		if len(args) != 1 {
			return &CommandResult{Err: fmt.Errorf("usage: /roadmap show")}
		}
		roadmap, err := a.store.GetRoadmap(ctx, p.ID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		items, err := a.store.ListRoadmapItems(ctx, p.ID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if roadmap == nil && len(items) == 0 {
			return sysMsg("No roadmap yet. Use /roadmap context and /roadmap add to record product direction and priorities.")
		}
		return sysMsg(formatRoadmap(roadmap, items))

	default:
		return &CommandResult{Err: fmt.Errorf("unknown roadmap command %q", args[0])}
	}
}

// handleLaunchCmd records a manual, evidence-backed readiness and adoption review.
func (a *App) handleLaunchCmd(ctx context.Context, args []string) *CommandResult {
	if len(args) == 0 || args[0] == "help" {
		return sysMsg(launchHelp())
	}
	p, feature, featureID, err := a.evidenceContext(ctx)
	if err != nil {
		return &CommandResult{Err: err}
	}
	if feature == nil || featureID == nil {
		return &CommandResult{Err: fmt.Errorf("/launch requires an active feature — run /feature open <slug> first")}
	}
	switch args[0] {
	case "create", "start":
		if len(args) != 7 {
			return &CommandResult{Err: fmt.Errorf("usage: /launch create <audience> <risk> <benefit> <discovery> <onboarding> <YYYY-MM-DD>")}
		}
		followUpAt, err := time.Parse("2006-01-02", args[6])
		if err != nil {
			return &CommandResult{Err: fmt.Errorf("follow-up date must use YYYY-MM-DD: %w", err)}
		}
		review, err := a.store.CreateLaunchReview(ctx, p.ID, *featureID, args[1], args[2], args[3], args[4], args[5], followUpAt)
		if err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg(formatLaunchReview(review, nil))

	case "draft":
		if len(args) != 4 {
			return &CommandResult{Err: fmt.Errorf("usage: /launch draft <positioning> <release-notes> <support-guidance>")}
		}
		review, err := a.store.GetLatestLaunchReview(ctx, *featureID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if review == nil {
			return &CommandResult{Err: fmt.Errorf("no launch review — use /launch create first")}
		}
		if err := a.store.UpdateLaunchDraft(ctx, review.ID, args[1], args[2], args[3]); err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg("Saved launch positioning, release notes, and support guidance.")

	case "check":
		if len(args) < 4 || len(args) > 5 {
			return &CommandResult{Err: fmt.Errorf("usage: /launch check <category> <item> <owner> [evidence]")}
		}
		review, err := a.store.GetLatestLaunchReview(ctx, *featureID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if review == nil {
			return &CommandResult{Err: fmt.Errorf("no launch review — use /launch create first")}
		}
		check, err := a.store.AddLaunchCheck(ctx, review.ID, args[1], args[2], args[3], optionalArg(args, 4))
		if err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg(fmt.Sprintf("Added launch check %s [%s] for %s.", check.ID, check.Category, check.Owner))

	case "update":
		if len(args) < 3 || len(args) > 4 {
			return &CommandResult{Err: fmt.Errorf("usage: /launch update <check-id> <pending|done|blocked|na> [evidence|clear]")}
		}
		review, err := a.store.GetLatestLaunchReview(ctx, *featureID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if review == nil {
			return &CommandResult{Err: fmt.Errorf("no launch review — use /launch create first")}
		}
		var evidence *string
		if len(args) == 4 {
			value := args[3]
			if value == "clear" {
				value = ""
			}
			evidence = &value
		}
		if err := a.store.UpdateLaunchCheck(ctx, review.ID, args[1], args[2], evidence); err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg(fmt.Sprintf("Updated launch check %s: %s.", args[1], args[2]))

	case "status":
		if len(args) < 3 {
			return &CommandResult{Err: fmt.Errorf("usage: /launch status <draft|ready|launched|reviewed> <summary>")}
		}
		review, err := a.store.GetLatestLaunchReview(ctx, *featureID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if review == nil {
			return &CommandResult{Err: fmt.Errorf("no launch review — use /launch create first")}
		}
		if err := a.store.SetLaunchStatus(ctx, review.ID, args[1], strings.Join(args[2:], " ")); err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg(fmt.Sprintf("Recorded launch status: %s.", args[1]))

	case "show":
		if len(args) != 1 {
			return &CommandResult{Err: fmt.Errorf("usage: /launch show")}
		}
		review, err := a.store.GetLatestLaunchReview(ctx, *featureID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if review == nil {
			return sysMsg("No launch review yet. Use /launch create to plan readiness and adoption.")
		}
		checks, err := a.store.ListLaunchChecks(ctx, review.ID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg(formatLaunchReview(review, checks))

	default:
		return &CommandResult{Err: fmt.Errorf("unknown launch command %q", args[0])}
	}
}

// handleArtifactCmd records source-of-truth and document-review metadata. It
// supports versioned document editing through explicit review and apply.
func (a *App) handleArtifactCmd(ctx context.Context, args []string) *CommandResult {
	if len(args) == 0 {
		return sysMsg(artifactHelp())
	}
	if a.ctx == nil || a.ctx.ProductSlug == "" {
		return &CommandResult{Err: fmt.Errorf("no active product — run /product open <slug> first")}
	}
	p, err := a.store.GetProduct(ctx, a.ctx.ProductSlug)
	if err != nil {
		return &CommandResult{Err: err}
	}
	if p == nil {
		return &CommandResult{Err: fmt.Errorf("no active product — run /product open <slug> first")}
	}

	switch args[0] {
	case "open", "revise", "diff", "apply", "history", "discard", "import", "sync":
		return a.handleDocumentCmd(ctx, args)
	case "delete":
		return a.handleArtifactDelete(ctx, args)
	case "register":
		if len(args) != 4 {
			return &CommandResult{Err: fmt.Errorf("usage: /artifact register <type> <title> <path>")}
		}
		var featureID *string
		if a.ctx.FeatureSlug != "" {
			feature, _ := a.store.GetFeature(ctx, p.ID, a.ctx.FeatureSlug)
			if feature != nil {
				featureID = &feature.ID
			}
		}
		output, err := a.artifactOutput()
		if err != nil {
			return &CommandResult{Err: err}
		}
		filePath := normalizeRegisteredArtifactPath(output.BasePath(), args[3])
		artifact, err := a.store.RecordExternalArtifact(ctx, p.ID, featureID, args[1], args[2], filePath)
		if err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg(fmt.Sprintf("Registered artifact %s (%s). Mark it authoritative with /artifact source %s.", artifact.Title, artifact.FilePath, artifact.ID))

	case "show":
		if len(args) != 1 {
			return &CommandResult{Err: fmt.Errorf("usage: /artifact show")}
		}
		var featureID *string
		if a.ctx.FeatureSlug != "" {
			feature, _ := a.store.GetFeature(ctx, p.ID, a.ctx.FeatureSlug)
			if feature != nil {
				featureID = &feature.ID
			}
		}
		artifacts, err := a.store.ListArtifacts(ctx, p.ID, nil)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if featureID != nil {
			featureArtifacts, err := a.store.ListArtifacts(ctx, p.ID, featureID)
			if err != nil {
				return &CommandResult{Err: err}
			}
			artifacts = append(artifacts, featureArtifacts...)
		}
		if len(artifacts) == 0 {
			return sysMsg("No artifacts in the active context.")
		}
		return sysMsg(formatArtifactReviews(artifacts))

	case "source":
		if len(args) != 2 {
			return &CommandResult{Err: fmt.Errorf("usage: /artifact source <artifact-id>")}
		}
		if err := a.store.SetArtifactSourceOfTruth(ctx, p.ID, args[1]); err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg("Marked artifact as the source of truth.")

	case "review":
		if len(args) != 3 {
			return &CommandResult{Err: fmt.Errorf("usage: /artifact review <artifact-id> <proposed-revision>")}
		}
		if err := a.store.SetArtifactReview(ctx, p.ID, args[1], args[2]); err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg("Saved the proposed revision without changing the artifact file.")

	case "update":
		if len(args) != 3 {
			return &CommandResult{Err: fmt.Errorf("usage: /artifact update <artifact-id> <stakeholder-update>")}
		}
		if err := a.store.SetArtifactStakeholderUpdate(ctx, p.ID, args[1], args[2]); err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg("Saved the stakeholder update draft without changing the artifact file.")

	case "resolve":
		if len(args) != 2 {
			return &CommandResult{Err: fmt.Errorf("usage: /artifact resolve <artifact-id>")}
		}
		if err := a.store.ResolveArtifactReview(ctx, p.ID, args[1]); err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg("Marked the artifact review as handled.")

	default:
		return &CommandResult{Err: fmt.Errorf("unknown artifact command %q", args[0])}
	}
}

// handleProductCmd dispatches /product subcommands.
func (a *App) handleProductCmd(ctx context.Context, args []string) *CommandResult {
	if len(args) == 0 {
		return &CommandResult{Err: fmt.Errorf("usage: /product <new|open|list|info|delete>")}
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
		appCtx := &config.AppContext{ProductSlug: p.Slug}
		briefing := buildStartupBriefing(ctx, a.store, appCtx)
		return &CommandResult{
			ChatMessages: briefing,
			SetProduct:   &p.Slug,
		}

	case "new":
		return a.handleProductNew(ctx, args)

	case "delete":
		if len(args) < 2 || len(args) > 3 || args[1] == "" || (len(args) == 3 && args[2] != "confirm") {
			return &CommandResult{Err: fmt.Errorf("usage: /product delete <slug> [confirm]")}
		}
		return a.deleteProduct(ctx, args[1], len(args) == 3, "/product delete")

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
		appCtx := &config.AppContext{ProductSlug: a.ctx.ProductSlug, FeatureSlug: f.Slug}
		briefing := buildStartupBriefing(ctx, a.store, appCtx)
		return &CommandResult{
			ChatMessages: briefing,
			SetFeature:   &f.Slug,
		}

	case "new":
		return a.handleFeatureNew(ctx, args, p)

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

	// Product intake progress.
	sb.WriteString("  Product intake\n")
	sb.WriteString("  ──────────────────────────────────\n")
	sb.WriteString(formatIntakeProgress(p.IntakeData, false))
	sb.WriteString("\n")
	roadmap, err := a.store.GetRoadmap(ctx, p.ID)
	if err != nil {
		return &CommandResult{Err: err}
	}
	if roadmap != nil {
		sb.WriteString("\n  Roadmap: saved — /roadmap show\n")
	}

	// Track feature state for suggested next step.
	var activeFeature *db.Feature
	var featureArtifacts []db.Artifact
	var activeDecision *db.DecisionBrief
	var activeOutcome *db.OutcomeMeasure
	var activeNextAction *db.NextAction
	var activeLaunch *db.LaunchReview

	if a.ctx.FeatureSlug != "" {
		f, err := a.store.GetFeature(ctx, p.ID, a.ctx.FeatureSlug)
		if err != nil {
			return &CommandResult{Err: fmt.Errorf("get feature: %w", err)}
		}
		if f != nil {
			activeFeature = f
			activeOutcome, err = a.store.GetOutcomeMeasure(ctx, f.ID)
			if err != nil {
				return &CommandResult{Err: err}
			}
			activeNextAction, err = a.store.GetNextAction(ctx, f.ID)
			if err != nil {
				return &CommandResult{Err: err}
			}
			activeLaunch, err = a.store.GetLatestLaunchReview(ctx, f.ID)
			if err != nil {
				return &CommandResult{Err: err}
			}
			sb.WriteString(fmt.Sprintf("\n  Active feature: %s\n", f.Name))
			sb.WriteString("  ──────────────────────────────────\n")
			sb.WriteString(formatIntakeProgress(f.IntakeData, true))
			sb.WriteString("\n")
		}
	}

	// Artifacts section.
	sb.WriteString("\n  Artifacts\n")
	sb.WriteString("  ──────────────────────────────────\n")

	productArtifacts, err := a.store.ListArtifacts(ctx, p.ID, nil)
	if err != nil {
		return &CommandResult{Err: fmt.Errorf("list artifacts: %w", err)}
	}
	sb.WriteString("  Product   ")
	sb.WriteString(formatArtifactChecklist(productArtifacts, []string{"prd", "competitive", "glossary", "deep-dive"}))
	sb.WriteString("\n")
	if artifactStatus := formatArtifactStatus(productArtifacts); artifactStatus != "" {
		sb.WriteString(artifactStatus)
	}

	if activeFeature != nil {
		fid := activeFeature.ID
		fArtifacts, err := a.store.ListArtifacts(ctx, p.ID, &fid)
		if err != nil {
			return &CommandResult{Err: fmt.Errorf("list feature artifacts: %w", err)}
		}
		featureArtifacts = fArtifacts
		sb.WriteString(fmt.Sprintf("  %-10s", activeFeature.Name))
		sb.WriteString(formatArtifactChecklist(fArtifacts, []string{"research-brief", "decision-brief", "spec", "stories"}))
		sb.WriteString("\n")
		if artifactStatus := formatArtifactStatus(fArtifacts); artifactStatus != "" {
			sb.WriteString(artifactStatus)
		}
		activeDecision, err = a.store.GetLatestDecisionBrief(ctx, activeFeature.ID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if activeDecision != nil && activeDecision.ReviewAt.Valid {
			sb.WriteString(fmt.Sprintf("\n  Decision review date: %s\n", activeDecision.ReviewAt.Time.UTC().Format("2006-01-02")))
		}
		if activeOutcome != nil {
			sb.WriteString(fmt.Sprintf("\n  Outcome: %s — review %s\n", activeOutcome.Status, activeOutcome.ReviewAt.UTC().Format("2006-01-02")))
			if strings.TrimSpace(activeOutcome.Baseline) == "" {
				sb.WriteString(fmt.Sprintf("  Outcome baseline missing; measure it with owner %s.\n", activeOutcome.Owner))
			}
			if activeOutcome.Status == "planned" && !activeOutcome.ReviewAt.After(time.Now().UTC()) {
				sb.WriteString("  Outcome review is due.\n")
			}
		}
		if activeNextAction != nil {
			sb.WriteString(fmt.Sprintf("  Next action: %s (%s, review %s)\n", activeNextAction.Action, activeNextAction.Owner, activeNextAction.ReviewAt.UTC().Format("2006-01-02")))
			if !activeNextAction.ReviewAt.After(time.Now().UTC()) {
				sb.WriteString("  Next action review is due.\n")
			}
			if activeNextAction.Reason.Valid {
				sb.WriteString("  Why it matters: " + activeNextAction.Reason.String + "\n")
			}
		}
		if activeLaunch != nil {
			sb.WriteString(fmt.Sprintf("  Launch: %s — follow-up %s\n", activeLaunch.Status, activeLaunch.FollowUpAt.UTC().Format("2006-01-02")))
			if activeLaunch.Status != "reviewed" && !activeLaunch.FollowUpAt.After(time.Now().UTC()) {
				sb.WriteString("  Launch review is due.\n")
			}
		}
	}

	// Suggested next step.
	suggestion := suggestNextStep(p, activeFeature, productArtifacts, featureArtifacts)
	if activeFeature != nil && activeFeature.IntakeComplete {
		switch {
		case activeDecision == nil:
			suggestion = "Start a decision brief → /decision create ..."
		case activeDecision.Status == "draft":
			suggestion = "Compare alternatives → /decision option ..."
		case !hasArtifact(featureArtifacts, "decision-brief"):
			suggestion = "Share the decision rationale → /generate decision-brief"
		case activeOutcome == nil:
			suggestion = "Define the outcome to measure → /outcome plan ..."
		case strings.TrimSpace(activeOutcome.Baseline) == "":
			suggestion = fmt.Sprintf("Measure the missing baseline → /outcome show (owner: %s)", activeOutcome.Owner)
		case !activeOutcome.ReviewAt.After(time.Now().UTC()) && activeOutcome.Status == "planned":
			suggestion = "Review the observed outcome → /outcome show"
		case activeNextAction == nil:
			suggestion = "Save the next consequential action → /next set ..."
		case activeLaunch == nil:
			suggestion = "Review launch readiness → /launch create ..."
		case activeLaunch.Status == "draft":
			suggestion = "Complete launch checks → /launch check ..."
		}
	} else if p.IntakeComplete && roadmap == nil {
		suggestion = "Set product direction → /roadmap context ..."
	}
	if suggestion != "" {
		sb.WriteString(fmt.Sprintf("\n  Suggested next step: %s\n", suggestion))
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
		// Allow re-init if the referenced product no longer exists (e.g., after reset).
		p, _ := a.store.GetProduct(ctx, existing.Product)
		if p != nil {
			return &CommandResult{Err: fmt.Errorf("already initialized at %s", dir)}
		}
	}

	var name string
	if len(args) > 0 {
		name = strings.Join(args, " ")
	} else if a.ctx != nil && a.ctx.ProductSlug != "" {
		name = a.ctx.ProductSlug
	} else {
		return &CommandResult{Err: fmt.Errorf("usage: /init <name> (or set an active product with /product open)")}
	}

	slug := config.Slugify(name)

	// Use existing product if one matches, otherwise create it.
	p, err := a.store.GetProduct(ctx, slug)
	if err != nil {
		return &CommandResult{Err: err}
	}
	if p == nil {
		p, err = a.store.CreateProduct(ctx, slug, name, "")
		if err != nil {
			return &CommandResult{Err: fmt.Errorf("create product: %w", err)}
		}
	}

	cwd, err := os.Getwd()
	if err != nil {
		return &CommandResult{Err: fmt.Errorf("get working directory: %w", err)}
	}

	cfg := &config.ProjectConfig{
		Product: slug,
	}

	cfg.Directory, err = filepath.EvalSymlinks(cwd)
	if err != nil {
		return &CommandResult{Err: err}
	}
	if err := config.WriteProjectConfig(cfg.Directory, cfg); err != nil {
		return &CommandResult{Err: err}
	}
	a.projectCfg = cfg

	return &CommandResult{
		ChatMessages: []ChatMessage{{Role: RoleSystem, Content: fmt.Sprintf("Created .skycaprc in %s, linked to product %s.", cwd, p.Name)}},
		SetProduct:   &p.Slug,
	}
}

// handleProductNew creates a product and starts intake.
func (a *App) handleProductNew(ctx context.Context, args []string) *CommandResult {
	if len(args) < 2 {
		return &CommandResult{Err: fmt.Errorf("usage: /product new <name>")}
	}

	name := strings.Join(args[1:], " ")

	slug := config.Slugify(name)
	if slug == "" {
		return &CommandResult{Err: fmt.Errorf("product name must contain at least one letter or digit")}
	}
	p, err := a.store.CreateProduct(ctx, slug, name, "")
	if err != nil {
		return &CommandResult{Err: fmt.Errorf("create product: %w", err)}
	}

	a.session = ai.NewIntakeSession(p, nil)
	a.session.SeedIntakeOpening(p.Name)

	msgs := []ChatMessage{
		{Role: RoleSystem, Content: fmt.Sprintf("Created product: %s. Starting intake conversation.", p.Name)},
	}
	dbSess, err := a.store.CreateSession(ctx, p.ID, nil, "intake")
	if err != nil {
		msgs = append(msgs, ChatMessage{Role: RoleSystem, Content: fmt.Sprintf("⚠ Could not create session record: %v", err)})
	}
	a.dbSession = dbSess

	req := a.session.ToRequest("")

	return &CommandResult{
		ChatMessages:  msgs,
		SetProduct:    &p.Slug,
		StreamRequest: &req,
	}
}

// handleFeatureNew creates a feature and starts intake.
func (a *App) handleFeatureNew(ctx context.Context, args []string, p *db.Product) *CommandResult {
	if len(args) < 2 {
		return &CommandResult{Err: fmt.Errorf("usage: /feature new <name>")}
	}

	name := strings.Join(args[1:], " ")
	slug := config.Slugify(name)
	if slug == "" {
		return &CommandResult{Err: fmt.Errorf("feature name must contain at least one letter or digit")}
	}

	f, err := a.store.CreateFeature(ctx, p.ID, slug, name, "")
	if err != nil {
		return &CommandResult{Err: fmt.Errorf("create feature: %w", err)}
	}

	// Start feature intake session.
	a.session = ai.NewIntakeSession(p, f)
	fid := f.ID
	msgs := []ChatMessage{
		{Role: RoleSystem, Content: fmt.Sprintf("Created feature: %s. Starting intake conversation.", f.Name)},
	}
	dbSess, err := a.store.CreateSession(ctx, p.ID, &fid, "intake")
	if err != nil {
		msgs = append(msgs, ChatMessage{Role: RoleSystem, Content: fmt.Sprintf("⚠ Could not create session record: %v", err)})
	}
	a.dbSession = dbSess

	return &CommandResult{
		ChatMessages: msgs,
		SetFeature:   &f.Slug,
	}
}

const maxEvidenceImportSize = 256 * 1024

// handleEvidenceCmd implements the manual evidence notebook workflow. A
// source is staged and previewed first; only /evidence extract sends its exact
// contents to the configured provider.
func (a *App) handleEvidenceCmd(ctx context.Context, args []string) *CommandResult {
	if a.ctx == nil || a.ctx.ProductSlug == "" {
		return &CommandResult{Err: fmt.Errorf("no active product — run /product open <slug> first")}
	}
	p, feature, featureID, err := a.evidenceContext(ctx)
	if err != nil {
		return &CommandResult{Err: err}
	}
	if len(args) == 0 {
		return &CommandResult{Err: fmt.Errorf("usage: /evidence <paste|file|url|preview|extract|list|accept|correct|discard>")}
	}

	switch args[0] {
	case "paste":
		content := strings.TrimSpace(strings.Join(args[1:], " "))
		if content == "" {
			return &CommandResult{Err: fmt.Errorf("usage: /evidence paste <notes>")}
		}
		if len(content) > maxEvidenceImportSize {
			return &CommandResult{Err: fmt.Errorf("pasted evidence is %d bytes; max is %d", len(content), maxEvidenceImportSize)}
		}
		a.pendingEvidence = &EvidenceImport{Reference: "pasted notes", Content: content, ProductID: p.ID, FeatureID: evidenceFeatureID(featureID)}
		return sysMsg(formatEvidencePreview(a.pendingEvidence))

	case "file":
		if len(args) < 2 {
			return &CommandResult{Err: fmt.Errorf("usage: /evidence file <path>")}
		}
		path := args[1]
		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".md" && ext != ".markdown" && ext != ".txt" {
			return &CommandResult{Err: fmt.Errorf("evidence file must be Markdown or text (.md, .markdown, .txt)")}
		}
		info, err := os.Stat(path)
		if err != nil {
			return &CommandResult{Err: fmt.Errorf("stat evidence file: %w", err)}
		}
		if !info.Mode().IsRegular() {
			return &CommandResult{Err: fmt.Errorf("evidence path must be a regular file: %s", path)}
		}
		if info.Size() > maxEvidenceImportSize {
			return &CommandResult{Err: fmt.Errorf("evidence file is %d bytes; max is %d", info.Size(), maxEvidenceImportSize)}
		}
		file, err := os.Open(path)
		if err != nil {
			return &CommandResult{Err: err}
		}
		defer file.Close()
		content, err := io.ReadAll(io.LimitReader(file, maxEvidenceImportSize+1))
		if err != nil {
			return &CommandResult{Err: fmt.Errorf("read evidence file: %w", err)}
		}
		if len(content) > maxEvidenceImportSize {
			return &CommandResult{Err: fmt.Errorf("evidence file exceeds %d bytes", maxEvidenceImportSize)}
		}
		a.pendingEvidence = &EvidenceImport{Reference: path, Content: string(content), ProductID: p.ID, FeatureID: evidenceFeatureID(featureID)}
		return sysMsg(formatEvidencePreview(a.pendingEvidence))

	case "url":
		if len(args) != 2 {
			return &CommandResult{Err: fmt.Errorf("usage: /evidence url <http(s)://...>")}
		}
		u, err := url.Parse(args[1])
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return &CommandResult{Err: fmt.Errorf("evidence URL must be an http or https URL")}
		}
		if _, err := a.store.CreateEvidenceSource(ctx, p.ID, featureID, args[1], nil, ""); err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg("Saved URL as an evidence reference. Skycap did not retrieve its contents.")

	case "preview":
		if a.pendingEvidence == nil {
			return &CommandResult{Err: fmt.Errorf("no evidence staged — use /evidence paste or /evidence file first")}
		}
		return sysMsg(formatEvidencePreview(a.pendingEvidence))

	case "extract":
		if a.pendingEvidence == nil {
			return &CommandResult{Err: fmt.Errorf("no evidence staged — use /evidence paste or /evidence file first")}
		}
		if a.pendingEvidence.ProductID != p.ID || a.pendingEvidence.FeatureID != evidenceFeatureID(featureID) {
			return &CommandResult{Err: fmt.Errorf("staged evidence belongs to a different product or feature")}
		}
		if a.aiClient == nil || a.activeModel == "" {
			return &CommandResult{Err: fmt.Errorf("select an AI provider and model before extracting evidence")}
		}
		req := ai.BuildEvidenceExtractionRequest(p, feature, a.pendingEvidence.Reference, a.pendingEvidence.Content)
		return &CommandResult{
			ChatMessages:  []ChatMessage{{Role: RoleCommand, Content: fmt.Sprintf("/evidence extract · sending selected material from %s", a.pendingEvidence.Reference)}},
			StreamRequest: &req,
			EvidenceExtraction: &EvidenceExtractionMeta{
				Reference: a.pendingEvidence.Reference,
				Content:   a.pendingEvidence.Content,
				ProductID: p.ID,
				FeatureID: featureID,
			},
		}

	case "list":
		sources, err := a.store.ListEvidenceSources(ctx, p.ID, featureID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		findings, err := a.store.ListEvidenceFindings(ctx, p.ID, featureID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if len(sources) == 0 && len(findings) == 0 {
			return sysMsg("No evidence yet. Use /evidence paste or /evidence file to add a source.")
		}
		var lines []string
		for _, source := range sources {
			lines = append(lines, fmt.Sprintf("  Source %s — %s", source.ID, source.Reference))
		}
		for _, finding := range findings {
			state := "pending"
			if finding.Accepted {
				state = "accepted"
			}
			line := fmt.Sprintf("  Finding %s [source %s, %s/%s] — %s", finding.ID, finding.SourceID, finding.Kind, state, truncate(finding.Text, 120))
			if finding.Text != finding.OriginalText {
				line += fmt.Sprintf(" (original: %s)", truncate(finding.OriginalText, 80))
			}
			lines = append(lines, line)
		}
		return sysMsg("Evidence:\n" + strings.Join(lines, "\n"))

	case "accept", "discard", "correct":
		if len(args) < 2 {
			return &CommandResult{Err: fmt.Errorf("usage: /evidence %s <finding-id> [corrected text]", args[0])}
		}
		finding, err := a.findEvidenceFinding(ctx, p.ID, featureID, args[1])
		if err != nil {
			return &CommandResult{Err: err}
		}
		switch args[0] {
		case "accept":
			err = a.store.UpdateEvidenceFinding(ctx, finding.ID, finding.Text, true)
		case "discard":
			err = a.store.DeleteEvidenceFinding(ctx, finding.ID)
		case "correct":
			if len(args) < 3 {
				return &CommandResult{Err: fmt.Errorf("usage: /evidence correct <finding-id> <corrected text>")}
			}
			err = a.store.UpdateEvidenceFinding(ctx, finding.ID, strings.Join(args[2:], " "), true)
		}
		if err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg(fmt.Sprintf("Evidence finding %s %sed.", finding.ID, map[string]string{"accept": "accept", "correct": "correct", "discard": "discard"}[args[0]]))

	default:
		return &CommandResult{Err: fmt.Errorf("unknown evidence command %q", args[0])}
	}
}

// handleResearchCmd implements the smallest useful manual research loop. It
// takes a decision rule before observations so enthusiasm cannot be mistaken
// for evidence after the fact.
func (a *App) handleResearchCmd(ctx context.Context, args []string) *CommandResult {
	if len(args) == 0 || args[0] == "help" || args[0] == "methods" {
		return sysMsg(researchHelp())
	}
	if a.ctx == nil || a.ctx.ProductSlug == "" {
		return &CommandResult{Err: fmt.Errorf("no active product — run /product open <slug> first")}
	}
	p, feature, featureID, err := a.evidenceContext(ctx)
	if err != nil {
		return &CommandResult{Err: err}
	}
	if feature == nil || featureID == nil {
		return &CommandResult{Err: fmt.Errorf("/research requires an active feature — run /feature open <slug> first")}
	}
	switch args[0] {
	case "plan":
		if len(args) < 8 || len(args) > 9 {
			return &CommandResult{Err: fmt.Errorf("usage: /research plan <method> <decision> <hypothesis> <participant-fit> <procedure> <prediction> <decision-rule> [YYYY-MM-DD]")}
		}
		var followUp *time.Time
		if len(args) == 9 {
			parsed, parseErr := time.Parse("2006-01-02", args[8])
			if parseErr != nil {
				return &CommandResult{Err: fmt.Errorf("follow-up date must use YYYY-MM-DD: %w", parseErr)}
			}
			followUp = &parsed
		}
		plan, err := a.store.CreateResearchPlan(ctx, p.ID, *featureID, args[2], args[3], args[1], args[4], args[5], args[6], args[7], followUp)
		if err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg(formatResearchPlan(plan, nil))

	case "show":
		if len(args) > 2 {
			return &CommandResult{Err: fmt.Errorf("usage: /research show [plan-id]")}
		}
		var plan *db.ResearchPlan
		if len(args) == 2 {
			plan, err = a.store.GetResearchPlan(ctx, args[1])
		} else {
			plan, err = a.store.GetLatestResearchPlan(ctx, *featureID)
		}
		if err != nil {
			return &CommandResult{Err: err}
		}
		if plan != nil && plan.FeatureID != *featureID {
			plan = nil
		}
		if plan == nil {
			if len(args) == 2 {
				return &CommandResult{Err: fmt.Errorf("research plan %q not found", args[1])}
			}
			return sysMsg("No research plan yet. Use /research plan ... to define the decision, hypothesis, method, and rule before collecting observations.")
		}
		observations, err := a.store.ListResearchObservations(ctx, plan.ID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg(formatResearchPlan(plan, observations))

	case "history":
		if len(args) != 1 {
			return &CommandResult{Err: fmt.Errorf("usage: /research history")}
		}
		plans, err := a.store.ListResearchPlans(ctx, *featureID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if len(plans) == 0 {
			return sysMsg("No research plans yet. Use /research plan ... to define the first activity.")
		}
		var lines []string
		for _, plan := range plans {
			lines = append(lines, fmt.Sprintf("  %s [%s] %s — %s", plan.ID, plan.Status, plan.Method, truncate(plan.Decision, 100)))
		}
		return sysMsg("Research history (newest first):\n" + strings.Join(lines, "\n") + "\n\nUse /research show <plan-id> to inspect a plan and its observations.")

	case "observe":
		if len(args) < 2 || len(args) > 3 {
			return &CommandResult{Err: fmt.Errorf("usage: /research observe <observation> [source]")}
		}
		plan, err := a.store.GetLatestResearchPlan(ctx, *featureID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if plan == nil {
			return &CommandResult{Err: fmt.Errorf("no research plan — create one before recording observations")}
		}
		if _, err := a.store.RecordResearchObservation(ctx, plan.ID, args[1], optionalArg(args, 2), time.Now().UTC()); err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg("Recorded observation. Add behavior, workaround, or task evidence where possible; enthusiasm alone does not establish demand. Use /research show to compare it with the saved prediction.")

	case "review":
		if len(args) < 3 {
			return &CommandResult{Err: fmt.Errorf("usage: /research review <supports|does-not-support|inconclusive> <summary>")}
		}
		plan, err := a.store.GetLatestResearchPlan(ctx, *featureID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if plan == nil {
			return &CommandResult{Err: fmt.Errorf("no research plan to review")}
		}
		observations, err := a.store.ListResearchObservations(ctx, plan.ID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if len(observations) == 0 {
			return &CommandResult{Err: fmt.Errorf("record at least one observation before reviewing the plan")}
		}
		if err := a.store.ReviewResearchPlan(ctx, plan.ID, args[1], strings.Join(args[2:], " ")); err != nil {
			return &CommandResult{Err: err}
		}
		if args[1] == "inconclusive" {
			return sysMsg("Recorded an inconclusive review. The assumption remains unresolved; choose another learning action instead of treating it as demand.")
		}
		return sysMsg(fmt.Sprintf("Recorded review: %s. Use the observations and rule to inform the feature decision.", args[1]))

	default:
		return &CommandResult{Err: fmt.Errorf("unknown research command %q", args[0])}
	}
}

// handleDecisionCmd records one feature decision and the alternatives that led to it.
func (a *App) handleDecisionCmd(ctx context.Context, args []string) *CommandResult {
	if len(args) == 0 || args[0] == "help" {
		return sysMsg(decisionHelp())
	}
	if a.ctx == nil || a.ctx.ProductSlug == "" {
		return &CommandResult{Err: fmt.Errorf("no active product — run /product open <slug> first")}
	}
	p, feature, featureID, err := a.evidenceContext(ctx)
	if err != nil {
		return &CommandResult{Err: err}
	}
	if feature == nil || featureID == nil {
		return &CommandResult{Err: fmt.Errorf("/decision requires an active feature — run /feature open <slug> first")}
	}

	switch args[0] {
	case "create", "start":
		if len(args) < 4 || len(args) > 5 {
			return &CommandResult{Err: fmt.Errorf("usage: /decision create <desired-outcome> <user-problem> <owner> [YYYY-MM-DD]")}
		}
		var reviewAt *time.Time
		if len(args) == 5 {
			parsed, parseErr := time.Parse("2006-01-02", args[4])
			if parseErr != nil {
				return &CommandResult{Err: fmt.Errorf("review date must use YYYY-MM-DD: %w", parseErr)}
			}
			reviewAt = &parsed
		}
		brief, err := a.store.CreateDecisionBrief(ctx, p.ID, *featureID, args[1], args[2], args[3], reviewAt)
		if err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg(formatDecisionBrief(brief, nil, nil))

	case "option", "add":
		if len(args) != 8 {
			return &CommandResult{Err: fmt.Errorf("usage: /decision option <name> <user-benefit> <strategic-fit> <uncertainty> <effort> <dependencies> <maintenance>")}
		}
		brief, err := a.store.GetLatestDecisionBrief(ctx, *featureID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if brief == nil {
			return &CommandResult{Err: fmt.Errorf("no decision brief — use /decision create first")}
		}
		alternative, err := a.store.AddDecisionAlternative(ctx, brief.ID, args[1], args[2], args[3], args[4], args[5], args[6], args[7])
		if err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg(fmt.Sprintf("Added alternative %s (%s) to decision %s.", alternative.Name, alternative.ID, brief.ID))

	case "choose", "decide":
		if len(args) != 7 {
			return &CommandResult{Err: fmt.Errorf("usage: /decision choose <alternative-id> <build|revise|defer|stop> <rationale> <scope-in> <scope-out> <what-would-change>")}
		}
		brief, err := a.store.GetLatestDecisionBrief(ctx, *featureID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if brief == nil {
			return &CommandResult{Err: fmt.Errorf("no decision brief — use /decision create first")}
		}
		if err := a.store.FinalizeDecision(ctx, brief.ID, args[1], args[2], args[3], args[4], args[5], args[6]); err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg(fmt.Sprintf("Recorded decision %s for %s. Use /generate decision-brief to share the rationale and scope.", args[2], brief.ID))

	case "link":
		if len(args) != 3 || (args[2] != "supports" && args[2] != "contradicts" && args[2] != "informs") {
			return &CommandResult{Err: fmt.Errorf("usage: /decision link <finding-id> <supports|contradicts|informs>")}
		}
		finding, err := a.findDecisionFinding(ctx, p.ID, featureID, args[1])
		if err != nil {
			return &CommandResult{Err: err}
		}
		brief, err := a.store.GetLatestDecisionBrief(ctx, *featureID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if brief == nil {
			return &CommandResult{Err: fmt.Errorf("no decision brief — use /decision create first")}
		}
		if _, err := a.store.LinkEvidenceFinding(ctx, finding.ID, "decision", brief.ID, args[2]); err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg(fmt.Sprintf("Linked finding %s to decision %s (%s).", finding.ID, brief.ID, args[2]))

	case "show":
		if len(args) > 2 {
			return &CommandResult{Err: fmt.Errorf("usage: /decision show [decision-id]")}
		}
		var brief *db.DecisionBrief
		if len(args) == 2 {
			brief, err = a.store.GetDecisionBrief(ctx, args[1])
		} else {
			brief, err = a.store.GetLatestDecisionBrief(ctx, *featureID)
		}
		if err != nil {
			return &CommandResult{Err: err}
		}
		if brief == nil || brief.FeatureID != *featureID {
			return &CommandResult{Err: fmt.Errorf("decision brief not found for active feature")}
		}
		alternatives, err := a.store.ListDecisionAlternatives(ctx, brief.ID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		links, err := a.store.ListEvidenceLinksForTarget(ctx, "decision", brief.ID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		findings, err := a.listDecisionFindings(ctx, p.ID, featureID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		sources, err := a.listDecisionSources(ctx, p.ID, featureID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		return sysMsg(formatDecisionBrief(brief, alternatives, decisionFindingLinks(links, findings, sources)))

	case "history":
		if len(args) != 1 {
			return &CommandResult{Err: fmt.Errorf("usage: /decision history")}
		}
		briefs, err := a.store.ListDecisionBriefs(ctx, *featureID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if len(briefs) == 0 {
			return sysMsg("No decision briefs yet. Use /decision create to start one.")
		}
		var lines []string
		for _, brief := range briefs {
			review := ""
			if brief.ReviewAt.Valid {
				review = " · review " + brief.ReviewAt.Time.UTC().Format("2006-01-02")
			}
			lines = append(lines, fmt.Sprintf("  %s [%s] %s — %s%s", brief.ID, brief.Status, brief.DecisionOwner, truncate(brief.DesiredOutcome, 100), review))
		}
		return sysMsg("Decision history (newest first):\n" + strings.Join(lines, "\n"))

	default:
		return &CommandResult{Err: fmt.Errorf("unknown decision command %q", args[0])}
	}
}

type decisionFindingLink struct {
	Finding         db.EvidenceFinding
	Relation        string
	SourceReference string
}

func decisionFindingLinks(links []db.EvidenceLink, findings []db.EvidenceFinding, sources []db.EvidenceSource) []decisionFindingLink {
	byID := make(map[string]db.EvidenceFinding, len(findings))
	sourceByID := make(map[string]string, len(sources))
	for _, finding := range findings {
		byID[finding.ID] = finding
	}
	for _, source := range sources {
		sourceByID[source.ID] = source.Reference
	}
	var result []decisionFindingLink
	for _, link := range links {
		if finding, ok := byID[link.FindingID]; ok {
			result = append(result, decisionFindingLink{Finding: finding, Relation: link.Relation, SourceReference: sourceByID[finding.SourceID]})
		}
	}
	return result
}

func (a *App) listDecisionSources(ctx context.Context, productID string, featureID *string) ([]db.EvidenceSource, error) {
	sources, err := a.store.ListEvidenceSources(ctx, productID, nil)
	if err != nil {
		return nil, err
	}
	if featureID == nil {
		return sources, nil
	}
	featureSources, err := a.store.ListEvidenceSources(ctx, productID, featureID)
	if err != nil {
		return nil, err
	}
	return append(sources, featureSources...), nil
}

func decisionEvidenceForGeneration(links []decisionFindingLink) []ai.DecisionEvidence {
	evidence := make([]ai.DecisionEvidence, 0, len(links))
	for _, link := range links {
		if !link.Finding.Accepted {
			continue
		}
		evidence = append(evidence, ai.DecisionEvidence{
			Finding:         link.Finding,
			Relation:        link.Relation,
			SourceReference: link.SourceReference,
		})
	}
	return evidence
}

func decisionEvidenceGap(links []decisionFindingLink) string {
	var accepted, pending, contradictions int
	for _, link := range links {
		if link.Finding.Accepted {
			accepted++
			if link.Relation == "contradicts" {
				contradictions++
			}
		} else {
			pending++
		}
	}

	var gaps []string
	if accepted == 0 {
		gaps = append(gaps, "No accepted evidence is linked to this decision.")
	}
	if pending > 0 {
		gaps = append(gaps, fmt.Sprintf("%d linked finding(s) still need review.", pending))
	}
	if contradictions > 0 {
		gaps = append(gaps, "Contradictory accepted evidence remains part of the decision context.")
	}
	return strings.Join(gaps, " ")
}

func (a *App) findDecisionFinding(ctx context.Context, productID string, featureID *string, id string) (*db.EvidenceFinding, error) {
	findings, err := a.listDecisionFindings(ctx, productID, featureID)
	if err != nil {
		return nil, err
	}
	for _, finding := range findings {
		if finding.ID == id {
			copy := finding
			return &copy, nil
		}
	}
	return nil, fmt.Errorf("evidence finding %q not found in the active context", id)
}

func (a *App) listDecisionFindings(ctx context.Context, productID string, featureID *string) ([]db.EvidenceFinding, error) {
	findings, err := a.store.ListEvidenceFindings(ctx, productID, nil)
	if err != nil {
		return nil, err
	}
	if featureID == nil {
		return findings, nil
	}
	featureFindings, err := a.store.ListEvidenceFindings(ctx, productID, featureID)
	if err != nil {
		return nil, err
	}
	return append(findings, featureFindings...), nil
}

func formatDecisionBrief(brief *db.DecisionBrief, alternatives []db.DecisionAlternative, linked []decisionFindingLink) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Decision brief [%s] — %s\n\n", brief.Status, brief.ID))
	sb.WriteString(fmt.Sprintf("  Desired outcome: %s\n  User problem: %s\n  Owner: %s\n", brief.DesiredOutcome, brief.UserProblem, brief.DecisionOwner))
	if brief.ChosenOption.Valid {
		sb.WriteString(fmt.Sprintf("  Chosen option: %s\n  Rationale: %s\n  Scope in: %s\n  Scope out: %s\n  What would change it: %s\n", brief.ChosenOption.String, brief.Rationale.String, brief.ScopeIn.String, brief.ScopeOut.String, brief.ChangeCondition.String))
	}
	if len(alternatives) > 0 {
		sb.WriteString("\n  Alternatives:\n")
		for _, alternative := range alternatives {
			chosen := ""
			if alternative.Selected {
				chosen = " [chosen]"
			}
			sb.WriteString(fmt.Sprintf("    • %s — %s%s — benefit: %s; fit: %s; uncertainty: %s; effort: %s; dependencies: %s; maintenance: %s\n", alternative.ID, alternative.Name, chosen, alternative.UserBenefit, alternative.StrategicFit, alternative.Uncertainty, alternative.Effort, alternative.Dependencies, alternative.Maintenance))
		}
	}
	if brief.ReviewAt.Valid {
		sb.WriteString("\n  Review date: " + brief.ReviewAt.Time.UTC().Format("2006-01-02") + "\n")
	}
	if len(linked) > 0 {
		sb.WriteString("\n  Linked evidence:\n")
		for _, link := range linked {
			passage := ""
			if link.Finding.PassageID.Valid {
				passage = ", passage " + link.Finding.PassageID.String
			}
			sb.WriteString(fmt.Sprintf("    • %s [%s/%s] source %s%s — %s\n", link.Finding.ID, link.Relation, link.Finding.Kind, link.SourceReference, passage, truncate(link.Finding.Text, 120)))
		}
	}
	return sb.String()
}

func decisionHelp() string {
	return `Decision loop

  /decision create <desired-outcome> <user-problem> <owner> [YYYY-MM-DD]
  /decision option <name> <user-benefit> <strategic-fit> <uncertainty> <effort> <dependencies> <maintenance>
  /decision choose <alternative-id> <build|revise|defer|stop> <rationale> <scope-in> <scope-out> <what-would-change>
  /decision link <finding-id> <supports|contradicts|informs>
  /decision show [decision-id]
  /decision history

Create the brief and compare alternatives before choosing a scope. Accepted evidence can be linked without hiding contradictions.`
}

func outcomeHelp() string {
	return `Outcome loop

  /outcome plan <definition> <user-segment> <baseline> <target> <observation-period> <source> <owner> <guardrail> <YYYY-MM-DD>
  /outcome baseline <value>
  /outcome observe <outcome-value> <guardrail-value> <source> [YYYY-MM-DD]
  /outcome review <continue|change|stop|inconclusive> <summary>
  /outcome show

The target and guardrail are preserved as the original prediction. Record dated observations before deciding whether to continue, change, or stop.`
}

func nextActionHelp() string {
	return `Next action

  /next set <action> <owner> <YYYY-MM-DD> [reason]
  /next show
  /next clear

Only one action is shown for the active feature; setting another replaces it.`
}

func roadmapHelp() string {
	return `Product roadmap

  /roadmap context <vision> <target-segment> <customer-outcomes> <business-outcomes> <strategic-bets> <constraints> <tradeoffs>
  /roadmap add <now|next|later> <initiative> <outcome> <rationale> <uncertainty> <dependencies> <effort>
  /roadmap move <item-id> <now|next|later>
  /roadmap remove <item-id>
  /roadmap show

Use developer-supplied effort and constraints. The order is a revisable choice, not an AI-generated score.`
}

func formatRoadmap(roadmap *db.Roadmap, items []db.RoadmapItem) string {
	var sb strings.Builder
	sb.WriteString("Product roadmap\n")
	if roadmap != nil {
		sb.WriteString(fmt.Sprintf("\n  Vision: %s\n  Target segment: %s\n  Customer outcomes: %s\n  Business outcomes: %s\n  Strategic bets: %s\n  Constraints: %s\n  Tradeoffs: %s\n", roadmap.Vision, roadmap.TargetSegment, roadmap.CustomerOutcomes, roadmap.BusinessOutcomes, roadmap.StrategicBets, roadmap.Constraints, roadmap.Tradeoffs))
	}
	if len(items) == 0 {
		sb.WriteString("\n  Initiatives: none yet\n")
		return sb.String()
	}
	sb.WriteString("\n  Initiatives:\n")
	for _, item := range items {
		sb.WriteString(fmt.Sprintf("    • %s [%s] %s — outcome: %s; rationale: %s; uncertainty: %s; dependencies: %s; effort: %s\n", item.ID, strings.ToUpper(item.Stage), item.Initiative, item.Outcome, item.Rationale, item.Uncertainty, item.Dependencies, item.Effort))
	}
	return sb.String()
}

func formatRoadmapItem(item *db.RoadmapItem) string {
	return fmt.Sprintf("Added roadmap item [%s] %s — %s\n  ID: %s\n  Rationale: %s\n  Uncertainty: %s\n  Dependencies: %s\n  Effort: %s", strings.ToUpper(item.Stage), item.Initiative, item.Outcome, item.ID, item.Rationale, item.Uncertainty, item.Dependencies, item.Effort)
}

func launchHelp() string {
	return `Launch review (feature scope)

  /launch create <audience> <risk> <benefit> <discovery> <onboarding> <YYYY-MM-DD>
  /launch draft <positioning> <release-notes> <support-guidance>
  /launch check <category> <item> <owner> [evidence]
  /launch update <check-id> <pending|done|blocked|na> [evidence|clear]
  /launch status <draft|ready|launched|reviewed> <summary>
  /launch show

Categories: beta-feedback, journey, defects, security, infrastructure, instrumentation, rollout, rollback, support, communication.`
}

func artifactHelp() string {
	return `Working documents
  /artifact open <type-or-id>
  /artifact revise [type-or-id]
  /artifact diff [type-or-id]
  /artifact apply [type-or-id]
  /artifact history [type-or-id]
  /artifact discard [type-or-id]
  /artifact import [type-or-id]
  /artifact sync [type-or-id]
  /artifact delete [type-or-id] [confirm]

Discuss questions after opening. Revise prepares a full Markdown proposal.
Diff shows changes; apply saves a revision. Import saves editor changes.
Sync restores the latest saved revision to disk, replacing editor changes.
Delete permanently removes a document and its history after confirmation.
Reference @prd or @prd:v1 in chat.

Artifact review
  /artifact register <type> <title> <path>
  /artifact show
  /artifact source <artifact-id>
  /artifact review <artifact-id> <proposed-revision>
  /artifact update <artifact-id> <stakeholder-update>
  /artifact resolve <artifact-id>`
}

func formatLaunchReview(review *db.LaunchReview, checks []db.LaunchCheck) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Launch review [%s] — %s\n\n", review.Status, review.ID))
	sb.WriteString(fmt.Sprintf("  Audience: %s\n  Release risk: %s\n  Benefit: %s\n  Discovery: %s\n  Onboarding/help: %s\n  Follow-up: %s\n", review.Audience, review.Risk, review.Benefit, review.Discovery, review.Onboarding, review.FollowUpAt.UTC().Format("2006-01-02")))
	if review.Positioning != "" {
		sb.WriteString(fmt.Sprintf("  Positioning: %s\n  Release notes: %s\n  Support guidance: %s\n", review.Positioning, review.ReleaseNotes, review.SupportGuidance))
	} else {
		sb.WriteString("  Communication draft: incomplete\n")
	}
	if review.Summary.Valid {
		sb.WriteString("  Status summary: " + review.Summary.String + "\n")
	}
	if len(checks) == 0 {
		sb.WriteString("\n  Readiness checks: none yet\n")
		return sb.String()
	}
	done, blocked := 0, 0
	sb.WriteString("\n  Readiness checks:\n")
	for _, check := range checks {
		if check.Status == "done" || check.Status == "na" {
			done++
		}
		if check.Status == "blocked" {
			blocked++
		}
		sb.WriteString(fmt.Sprintf("    • %s [%s] %s — owner: %s", check.ID, check.Status, check.Category+": "+check.Item, check.Owner))
		if check.Evidence.Valid {
			sb.WriteString("; evidence: " + check.Evidence.String)
		}
		sb.WriteByte('\n')
	}
	sb.WriteString(fmt.Sprintf("  Readiness summary: %d/%d complete", done, len(checks)))
	if blocked > 0 {
		sb.WriteString(fmt.Sprintf("; %d blocked", blocked))
	}
	sb.WriteByte('\n')
	return sb.String()
}

func formatOutcome(measure *db.OutcomeMeasure, observations []db.OutcomeObservation) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Outcome measure [%s] — %s\n\n", measure.Status, measure.ID))
	sb.WriteString(fmt.Sprintf("  Definition: %s\n  User segment: %s\n  Baseline: %s\n  Target: %s\n  Observation period: %s\n  Source: %s\n  Owner: %s\n  Guardrail: %s\n  Review date: %s\n", measure.Definition, measure.UserSegment, measure.Baseline, measure.Target, measure.ObservationPeriod, measure.Source, measure.Owner, measure.Guardrail, measure.ReviewAt.UTC().Format("2006-01-02")))
	if strings.TrimSpace(measure.Baseline) == "" {
		sb.WriteString("  Measurement task: record the baseline before interpreting the result.\n")
	}
	if measure.ReviewSummary.Valid {
		sb.WriteString("  Review: " + measure.ReviewSummary.String + "\n")
	}
	if len(observations) == 0 {
		sb.WriteString("\n  Observations: none yet\n")
		return sb.String()
	}
	sb.WriteString(fmt.Sprintf("\n  Observations (%d):\n", len(observations)))
	for _, observation := range observations {
		sb.WriteString(fmt.Sprintf("    • %s — guardrail: %s (%s)", observation.Value, observation.GuardrailValue, observation.ObservedAt.UTC().Format("2006-01-02")))
		if observation.Source.Valid {
			sb.WriteString(" [" + observation.Source.String + "]")
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

func formatNextAction(action *db.NextAction) string {
	var sb strings.Builder
	sb.WriteString("Saved next action\n\n")
	sb.WriteString(fmt.Sprintf("  Action: %s\n  Owner: %s\n  Review date: %s\n", action.Action, action.Owner, action.ReviewAt.UTC().Format("2006-01-02")))
	if action.Reason.Valid {
		sb.WriteString("  Why it matters: " + action.Reason.String + "\n")
	}
	return sb.String()
}

func optionalArg(args []string, index int) string {
	if len(args) > index {
		return args[index]
	}
	return ""
}

func researchHelp() string {
	return `Research loop (available before intake is complete)

  /research plan <method> <decision> <hypothesis> <participant-fit> <procedure> <prediction> <decision-rule> [YYYY-MM-DD]
    Methods: interview, existing-data, prototype-task, concierge-trial
  /research observe <observation> [source]
  /research review <supports|does-not-support|inconclusive> <summary>
  /research history
  /research show [plan-id]

Method guide: interview = recent behavior and workarounds; existing-data = check a real usage record; prototype-task = watch a task on a small prototype; concierge-trial = manually deliver the proposed outcome.
Interview prompts: ask about recent behavior, the current workaround, and switching barriers. Avoid leading questions such as “Would you use this?” Record what happened, not just enthusiasm.`
}

func formatResearchPlan(plan *db.ResearchPlan, observations []db.ResearchObservation) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Research plan [%s] — %s\n\n", plan.Status, plan.ID))
	sb.WriteString(fmt.Sprintf("  Decision: %s\n  Hypothesis: %s\n  Method: %s\n  Participant fit: %s\n  Procedure: %s\n  Observable prediction: %s\n  Decision rule: %s\n", plan.Decision, plan.Hypothesis, plan.Method, plan.ParticipantFit, plan.Procedure, plan.ObservablePrediction, plan.DecisionRule))
	if plan.FollowUpAt.Valid {
		sb.WriteString("  Follow-up: " + plan.FollowUpAt.Time.Format("2006-01-02") + "\n")
	}
	if plan.ReviewSummary.Valid {
		sb.WriteString("  Review: " + plan.ReviewSummary.String + "\n")
	}
	if len(observations) == 0 {
		sb.WriteString("\n  Observations: none yet\n")
		return sb.String()
	}
	sb.WriteString(fmt.Sprintf("\n  Observations (%d):\n", len(observations)))
	for _, observation := range observations {
		sb.WriteString(fmt.Sprintf("    • %s", observation.Text))
		if observation.Source.Valid {
			sb.WriteString(" [" + observation.Source.String + "]")
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

func (a *App) evidenceContext(ctx context.Context) (*db.Product, *db.Feature, *string, error) {
	p, err := a.store.GetProduct(ctx, a.ctx.ProductSlug)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("get product: %w", err)
	}
	if p == nil {
		return nil, nil, nil, fmt.Errorf("product %q not found", a.ctx.ProductSlug)
	}
	if a.ctx.FeatureSlug == "" {
		return p, nil, nil, nil
	}
	f, err := a.store.GetFeature(ctx, p.ID, a.ctx.FeatureSlug)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("get feature: %w", err)
	}
	if f == nil {
		return nil, nil, nil, fmt.Errorf("feature %q not found", a.ctx.FeatureSlug)
	}
	return p, f, &f.ID, nil
}

func evidenceFeatureID(id *string) string {
	if id == nil {
		return ""
	}
	return *id
}

func (a *App) findEvidenceFinding(ctx context.Context, productID string, featureID *string, id string) (*db.EvidenceFinding, error) {
	findings, err := a.store.ListEvidenceFindings(ctx, productID, featureID)
	if err != nil {
		return nil, err
	}
	for i := range findings {
		if findings[i].ID == id {
			return &findings[i], nil
		}
	}
	return nil, fmt.Errorf("evidence finding %q not found in the active context", id)
}

func formatEvidencePreview(imported *EvidenceImport) string {
	return fmt.Sprintf("Selected evidence: %s (%d bytes)\n\nThis exact material will be sent to the configured AI provider only after /evidence extract.\n\n---\n%s\n---", imported.Reference, len(imported.Content), imported.Content)
}

// handleExportCmd dispatches /export subcommands.
func (a *App) handleExportCmd(ctx context.Context, args []string) *CommandResult {
	if a.ctx == nil || a.ctx.ProductSlug == "" {
		return &CommandResult{Err: fmt.Errorf("no active product — run /product open <slug> first")}
	}
	if len(args) == 0 {
		return &CommandResult{Err: fmt.Errorf("usage: /export <jira|markdown|brief> [path]")}
	}

	switch args[0] {
	case "jira":
		return a.handleExportJira(ctx)
	case "markdown":
		path := "."
		if len(args) > 1 {
			path = args[1]
		}
		return a.handleExportMarkdown(ctx, path)
	case "brief":
		path := "."
		if len(args) > 1 {
			path = args[1]
		}
		return a.handleExportDecisionBrief(ctx, path)
	default:
		return &CommandResult{Err: fmt.Errorf("unknown export target: %s", args[0])}
	}
}

// handleExportJira validates configuration and dispatches the
// create/update/sync HTTP loop to a goroutine that returns a
// jiraExportCompletedMsg. Setup (config, artifact lookup, story
// parsing) runs synchronously so config errors surface immediately.
func (a *App) handleExportJira(ctx context.Context) *CommandResult {
	if a.ctx.FeatureSlug == "" {
		return &CommandResult{Err: fmt.Errorf("no active feature — /export jira requires a feature with generated stories")}
	}

	// Check Jira config.
	if a.globalCfg == nil || a.globalCfg.Integrations.Jira.BaseURL == "" {
		return &CommandResult{Err: fmt.Errorf("Jira not configured. Set base_url, email, and api_token in config.toml under [integrations.jira]")}
	}
	jiraCfg := a.globalCfg.Integrations.Jira
	jiraToken := a.globalCfg.ResolveJiraAPIToken()
	if jiraCfg.Email == "" || jiraToken == "" {
		return &CommandResult{Err: fmt.Errorf("Jira email and api_token required in config.toml under [integrations.jira]")}
	}

	projectKey := ""
	if a.projectCfg != nil {
		if a.projectCfg.Product != a.ctx.ProductSlug {
			return &CommandResult{Err: fmt.Errorf("Jira export requires a .skycaprc for active product %q", a.ctx.ProductSlug)}
		}
		projectKey = a.projectCfg.Integrations.JiraProjectKey
	}
	if projectKey == "" {
		return &CommandResult{Err: fmt.Errorf("no jira_project_key in .skycaprc — add it under [integrations]")}
	}

	// Look up the stories artifact.
	p, err := a.store.GetProduct(ctx, a.ctx.ProductSlug)
	if err != nil || p == nil {
		return &CommandResult{Err: fmt.Errorf("product %q not found", a.ctx.ProductSlug)}
	}
	f, _ := a.store.GetFeature(ctx, p.ID, a.ctx.FeatureSlug)
	if f == nil {
		return &CommandResult{Err: fmt.Errorf("feature %q not found", a.ctx.FeatureSlug)}
	}

	artifact, err := a.store.GetCheckoutStories(ctx, p.ID, f.ID, a.projectCfg.Directory)
	if err != nil {
		return &CommandResult{Err: err}
	}
	if artifact == nil {
		return &CommandResult{Err: fmt.Errorf("no stories artifact recorded for this checkout — run /generate stories here first")}
	}
	if artifact.FileIdentity == "" {
		return &CommandResult{Err: fmt.Errorf("stories file identity was not recorded — regenerate stories here on a filesystem supporting file identities before exporting")}
	}

	// Read stories file.
	src, err := (artifactfs.File{Directory: artifact.Directory, Path: artifact.FilePath, Identity: artifact.FileIdentity}).OpenRegular()
	if err != nil {
		return &CommandResult{Err: fmt.Errorf("open stories: %w", err)}
	}
	defer src.Close()
	content, err := io.ReadAll(src)
	if err != nil {
		return &CommandResult{Err: fmt.Errorf("read stories: %w", err)}
	}

	stories := ParseStories(string(content))
	if len(stories) == 0 {
		return &CommandResult{Err: fmt.Errorf("no stories found in %s", artifact.FilePath)}
	}

	// Get existing Jira issues for this artifact.
	existingIssues, err := a.store.GetJiraIssues(ctx, artifact.ID)
	if err != nil {
		return &CommandResult{Err: fmt.Errorf("get jira issues: %w", err)}
	}
	existingByIndex := make(map[int]db.JiraIssue)
	for _, ji := range existingIssues {
		existingByIndex[ji.StoryIndex] = ji
	}

	jiraClient := NewJiraClient(jiraCfg.BaseURL, jiraCfg.Email, jiraToken)
	store := a.store
	bgCtx := a.bgCtx
	artifactID := artifact.ID

	return &CommandResult{
		ChatMessages: []ChatMessage{{
			Role:    RoleSystem,
			Content: fmt.Sprintf("Exporting %d story(ies) to Jira…", len(stories)),
		}},
		Cmd: func() tea.Msg {
			var created, updated []string
			var errors []string

			for i, story := range stories {
				if existing, ok := existingByIndex[i]; ok {
					if err := jiraClient.UpdateIssue(bgCtx, existing.JiraIssueID, story); err != nil {
						errors = append(errors, fmt.Sprintf("update %s: %v", existing.JiraIssueKey, err))
						continue
					}
					if err := store.UpdateJiraSync(bgCtx, existing.JiraIssueID); err != nil {
						errors = append(errors, fmt.Sprintf("sync %s: %v", existing.JiraIssueKey, err))
					}
					updated = append(updated, existing.JiraIssueKey)
				} else {
					key, id, err := jiraClient.CreateIssue(bgCtx, projectKey, story)
					if err != nil {
						errors = append(errors, fmt.Sprintf("create story %d: %v", i+1, err))
						continue
					}
					if err := store.RecordJiraIssue(bgCtx, artifactID, i, key, id); err != nil {
						errors = append(errors, fmt.Sprintf("record %s: %v", key, err))
					}
					created = append(created, key)
				}
			}

			var parts []string
			if len(created) > 0 {
				parts = append(parts, fmt.Sprintf("✓ Created %s", strings.Join(created, ", ")))
			}
			if len(updated) > 0 {
				parts = append(parts, fmt.Sprintf("✓ Updated %s", strings.Join(updated, ", ")))
			}
			if len(errors) > 0 {
				parts = append(parts, fmt.Sprintf("✗ Errors: %s", strings.Join(errors, "; ")))
			}
			if len(parts) == 0 {
				return jiraExportCompletedMsg{summary: "No stories to export."}
			}
			return jiraExportCompletedMsg{summary: strings.Join(parts, "  ·  ")}
		},
	}
}

// handleExportMarkdown copies artifacts to a target directory.
func (a *App) handleExportMarkdown(ctx context.Context, targetPath string) *CommandResult {
	p, err := a.store.GetProduct(ctx, a.ctx.ProductSlug)
	if err != nil || p == nil {
		return &CommandResult{Err: fmt.Errorf("product %q not found", a.ctx.ProductSlug)}
	}

	// Collect all artifacts.
	var allArtifacts []db.Artifact

	productArtifacts, err := a.store.ListArtifacts(ctx, p.ID, nil)
	if err != nil {
		return &CommandResult{Err: fmt.Errorf("list artifacts: %w", err)}
	}
	allArtifacts = append(allArtifacts, productArtifacts...)

	if a.ctx.FeatureSlug != "" {
		if f, err := a.store.GetFeature(ctx, p.ID, a.ctx.FeatureSlug); err == nil && f != nil {
			fid := f.ID
			featureArtifacts, err := a.store.ListArtifacts(ctx, p.ID, &fid)
			if err != nil {
				return &CommandResult{Err: fmt.Errorf("list feature artifacts: %w", err)}
			}
			allArtifacts = append(allArtifacts, featureArtifacts...)
		}
	}

	if len(allArtifacts) == 0 {
		return sysMsg("No artifacts to export.")
	}

	var copied int
	var failures []string
	var skipped []string

	// Resolve all destinations before copying: the destination may itself
	// contain the newest version of an artifact from an earlier output directory.
	newest := make(map[string]int)
	for i, artifact := range allArtifacts {
		if !artifact.FileOwned {
			skipped = append(skipped, artifact.Title)
			continue
		}
		path := filepath.Clean(artifact.FilePath)
		if j, ok := newest[path]; !ok || !artifact.GeneratedAt.Before(allArtifacts[j].GeneratedAt) {
			newest[path] = i
		}
	}
	for i, artifact := range allArtifacts {
		if !artifact.FileOwned || newest[filepath.Clean(artifact.FilePath)] != i {
			continue
		}
		if err := copyArtifact(targetPath, &artifact); err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", artifact.FilePath, err))
			continue
		}
		copied++
	}

	// Surface per-artifact failures inline so a partial export is
	// distinguishable from a successful one. Previously these were
	// swallowed by `continue` and the user saw an inflated "N exported"
	// count.
	summary := fmt.Sprintf("Exported %d artifact(s) to %s", copied, targetPath)
	if len(failures) > 0 {
		summary += fmt.Sprintf("\n%d failed:\n  - %s", len(failures), strings.Join(failures, "\n  - "))
	}
	if len(skipped) > 0 {
		summary += fmt.Sprintf("\nSkipped %d external reference(s): %s", len(skipped), strings.Join(skipped, ", "))
	}
	return sysMsg(summary)
}

// handleExportDecisionBrief writes a small, deterministic context export so a
// teammate can inspect the decision without depending on an AI provider.
func (a *App) handleExportDecisionBrief(ctx context.Context, targetPath string) *CommandResult {
	if a.ctx.FeatureSlug == "" {
		return &CommandResult{Err: fmt.Errorf("/export brief requires an active feature")}
	}
	p, err := a.store.GetProduct(ctx, a.ctx.ProductSlug)
	if err != nil || p == nil {
		return &CommandResult{Err: fmt.Errorf("product %q not found", a.ctx.ProductSlug)}
	}
	f, err := a.store.GetFeature(ctx, p.ID, a.ctx.FeatureSlug)
	if err != nil {
		return &CommandResult{Err: err}
	}
	if f == nil {
		return &CommandResult{Err: fmt.Errorf("feature %q not found", a.ctx.FeatureSlug)}
	}
	decision, err := a.store.GetLatestDecisionBrief(ctx, f.ID)
	if err != nil {
		return &CommandResult{Err: err}
	}
	if decision == nil {
		return &CommandResult{Err: fmt.Errorf("no decision brief yet — run /decision create first")}
	}
	alternatives, err := a.store.ListDecisionAlternatives(ctx, decision.ID)
	if err != nil {
		return &CommandResult{Err: err}
	}
	findings, err := a.listDecisionFindings(ctx, p.ID, &f.ID)
	if err != nil {
		return &CommandResult{Err: err}
	}
	sources, err := a.listDecisionSources(ctx, p.ID, &f.ID)
	if err != nil {
		return &CommandResult{Err: err}
	}
	links, err := a.store.ListEvidenceLinksForTarget(ctx, "decision", decision.ID)
	if err != nil {
		return &CommandResult{Err: err}
	}
	linked := decisionFindingLinks(links, findings, sources)
	outcome, err := a.store.GetOutcomeMeasure(ctx, f.ID)
	if err != nil {
		return &CommandResult{Err: err}
	}
	var observations []db.OutcomeObservation
	if outcome != nil {
		observations, err = a.store.ListOutcomeObservations(ctx, outcome.ID)
		if err != nil {
			return &CommandResult{Err: err}
		}
	}
	nextAction, err := a.store.GetNextAction(ctx, f.ID)
	if err != nil {
		return &CommandResult{Err: err}
	}

	content := formatDecisionBriefMarkdown(p, f, decision, alternatives, linked, outcome, observations, nextAction, a.store, ctx)
	if _, err := WriteArtifact(targetPath, "decision-brief.md", content); err != nil {
		return &CommandResult{Err: fmt.Errorf("write decision brief: %w", err)}
	}
	return sysMsg(fmt.Sprintf("Exported compact decision brief to %s", filepath.Join(targetPath, "decision-brief.md")))
}

func formatDecisionBriefMarkdown(p *db.Product, f *db.Feature, decision *db.DecisionBrief, alternatives []db.DecisionAlternative, linked []decisionFindingLink, outcome *db.OutcomeMeasure, observations []db.OutcomeObservation, nextAction *db.NextAction, store db.Store, ctx context.Context) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "# Decision brief: %s\n\nProduct: %s\nFeature: %s\nStatus: %s\nOwner: %s\n\n", f.Name, p.Name, f.Name, decision.Status, decision.DecisionOwner)
	fmt.Fprintf(&sb, "## Desired outcome\n\n%s\n\n## User problem\n\n%s\n\n", decision.DesiredOutcome, decision.UserProblem)
	sb.WriteString("## Scope\n\n")
	fmt.Fprintf(&sb, "- In: %s\n- Out: %s\n- Chosen option: %s\n- Rationale: %s\n- What would change it: %s\n\n", decisionValue(decision.ScopeIn), decisionValue(decision.ScopeOut), decisionValue(decision.ChosenOption), decisionValue(decision.Rationale), decisionValue(decision.ChangeCondition))

	sb.WriteString("## Alternatives\n\n")
	if len(alternatives) == 0 {
		sb.WriteString("- None recorded.\n\n")
	} else {
		for _, alternative := range alternatives {
			chosen := ""
			if alternative.Selected {
				chosen = " (chosen)"
			}
			fmt.Fprintf(&sb, "- **%s**%s — benefit: %s; fit: %s; uncertainty: %s; effort: %s; dependencies: %s; maintenance: %s\n", alternative.Name, chosen, alternative.UserBenefit, alternative.StrategicFit, alternative.Uncertainty, alternative.Effort, alternative.Dependencies, alternative.Maintenance)
		}
		sb.WriteByte('\n')
	}

	sb.WriteString("## Evidence\n\n")
	if len(linked) == 0 {
		sb.WriteString("No evidence is linked to this decision.\n\n")
	} else {
		for _, link := range linked {
			state := "needs review"
			if link.Finding.Accepted {
				state = "accepted"
			}
			passageID := "(none)"
			if link.Finding.PassageID.Valid {
				passageID = link.Finding.PassageID.String
			}
			fmt.Fprintf(&sb, "- [%s] %s (%s) from `%s`, passage `%s`: %s\n", state, link.Relation, link.Finding.Kind, link.SourceReference, passageID, link.Finding.Text)
			if link.Finding.PassageID.Valid {
				passages, passageErr := store.ListEvidencePassages(ctx, link.Finding.SourceID)
				if passageErr == nil {
					for _, passage := range passages {
						if passage.ID == link.Finding.PassageID.String {
							fmt.Fprintf(&sb, "  > %s\n", strings.ReplaceAll(passage.Text, "\n", "\n  > "))
							break
						}
					}
				}
			}
		}
		sb.WriteByte('\n')
	}

	sb.WriteString("## Unknowns\n\n")
	if gap := decisionEvidenceGap(linked); gap != "" {
		fmt.Fprintf(&sb, "- %s\n", gap)
	}
	if decision.ReviewAt.Valid {
		fmt.Fprintf(&sb, "- Decision review: %s\n", decision.ReviewAt.Time.UTC().Format("2006-01-02"))
	} else {
		sb.WriteString("- No decision review date is scheduled.\n")
	}
	sb.WriteByte('\n')

	if outcome != nil {
		fmt.Fprintf(&sb, "## Outcome\n\n- Definition: %s\n- Segment: %s\n- Baseline: %s\n- Target: %s\n- Guardrail: %s\n- Review: %s\n", outcome.Definition, outcome.UserSegment, outcome.Baseline, outcome.Target, outcome.Guardrail, outcome.ReviewAt.UTC().Format("2006-01-02"))
		fmt.Fprintf(&sb, "- Result: %s\n", outcome.Status)
		if outcome.ReviewSummary.Valid {
			fmt.Fprintf(&sb, "- Review rationale: %s\n", outcome.ReviewSummary.String)
		}
		if strings.TrimSpace(outcome.Baseline) == "" {
			fmt.Fprintf(&sb, "- Measurement task: record the baseline; owner: %s\n", outcome.Owner)
		}
		for _, observation := range observations {
			fmt.Fprintf(&sb, "- Observation (%s): %s; guardrail: %s\n", observation.ObservedAt.UTC().Format("2006-01-02"), observation.Value, observation.GuardrailValue)
		}
		sb.WriteByte('\n')
	}

	sb.WriteString("## Next action\n\n")
	if nextAction == nil {
		sb.WriteString("No next action is saved.\n")
	} else {
		fmt.Fprintf(&sb, "- %s\n- Owner: %s\n- Review: %s\n", nextAction.Action, nextAction.Owner, nextAction.ReviewAt.UTC().Format("2006-01-02"))
		if nextAction.Reason.Valid {
			fmt.Fprintf(&sb, "- Why it matters: %s\n", nextAction.Reason.String)
		}
	}
	return sb.String()
}

func decisionValue(value sql.NullString) string {
	if value.Valid {
		return value.String
	}
	return "(not recorded)"
}

func normalizeRegisteredArtifactPath(basePath, path string) string {
	cleaned := filepath.Clean(path)
	if !filepath.IsAbs(cleaned) {
		return cleaned
	}
	base, err := filepath.Abs(basePath)
	if err != nil {
		return cleaned
	}
	relative, err := filepath.Rel(base, cleaned)
	if err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return relative
	}
	return cleaned
}

// handleGenerateCmd dispatches /generate subcommands.
func (a *App) handleGenerateCmd(ctx context.Context, args []string) *CommandResult {
	if a.ctx == nil || a.ctx.ProductSlug == "" {
		return &CommandResult{Err: fmt.Errorf("no active product — run /product open <slug> first")}
	}
	if len(args) == 0 {
		return &CommandResult{Err: fmt.Errorf("usage: /generate <prd|competitive|glossary|deep-dive|research-brief|decision-brief|spec|stories>")}
	}

	artifactType := args[0]
	if !ai.ProductArtifactTypes[artifactType] && !ai.FeatureArtifactTypes[artifactType] {
		return &CommandResult{Err: fmt.Errorf("unknown artifact type %q; valid types: prd, competitive, glossary, deep-dive, research-brief, decision-brief, spec, stories", artifactType)}
	}

	var topic string
	draft := false
	if artifactType == "deep-dive" {
		if len(args) < 2 {
			return &CommandResult{Err: fmt.Errorf("usage: /generate deep-dive <topic>")}
		}
		topic = strings.Join(args[1:], " ")
	} else if artifactType == "spec" || artifactType == "stories" {
		if len(args) > 2 || (len(args) == 2 && args[1] != "--draft" && args[1] != "draft") {
			return &CommandResult{Err: fmt.Errorf("usage: /generate %s [--draft]", artifactType)}
		}
		draft = len(args) == 2
	}

	p, err := a.store.GetProduct(ctx, a.ctx.ProductSlug)
	if err != nil || p == nil {
		return &CommandResult{Err: fmt.Errorf("product %q not found", a.ctx.ProductSlug)}
	}

	var f *db.Feature
	var featureID *string
	featureSlug := ""
	if a.ctx.FeatureSlug != "" {
		f, _ = a.store.GetFeature(ctx, p.ID, a.ctx.FeatureSlug)
		if f != nil {
			featureID = &f.ID
			featureSlug = f.Slug
		}
	}

	// Check if feature-level artifact needs a feature.
	if ai.FeatureArtifactTypes[artifactType] && !ai.ProductArtifactTypes[artifactType] && f == nil {
		return &CommandResult{Err: fmt.Errorf("/%s requires an active feature — run /feature open <slug>", artifactType)}
	}

	var decision *db.DecisionBrief
	var alternatives []db.DecisionAlternative
	var findings []db.EvidenceFinding
	var decisionEvidence []ai.DecisionEvidence
	var delivery ai.DeliveryContext
	if artifactType == "decision-brief" || artifactType == "spec" || artifactType == "stories" {
		decision, err = a.store.GetLatestDecisionBrief(ctx, f.ID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if artifactType == "decision-brief" && decision == nil {
			return &CommandResult{Err: fmt.Errorf("no decision brief yet — run /decision create first")}
		}
		if artifactType == "decision-brief" && decision.Status == "draft" {
			return &CommandResult{Err: fmt.Errorf("decision brief is still a draft — add alternatives and choose a decision first")}
		}
		if (artifactType == "spec" || artifactType == "stories") && decision != nil && decision.Status == "draft" && !draft {
			return &CommandResult{Err: fmt.Errorf("decision brief is still a draft — choose a decision first, or use /generate %s --draft", artifactType)}
		}
		if decision != nil {
			alternatives, err = a.store.ListDecisionAlternatives(ctx, decision.ID)
			if err != nil {
				return &CommandResult{Err: err}
			}
			findings, err = a.listDecisionFindings(ctx, p.ID, featureID)
			if err != nil {
				return &CommandResult{Err: err}
			}
			links, err := a.store.ListEvidenceLinksForTarget(ctx, "decision", decision.ID)
			if err != nil {
				return &CommandResult{Err: err}
			}
			sources, err := a.listDecisionSources(ctx, p.ID, featureID)
			if err != nil {
				return &CommandResult{Err: err}
			}
			linked := decisionFindingLinks(links, findings, sources)
			decisionEvidence = decisionEvidenceForGeneration(linked)
			delivery = ai.DeliveryContext{
				Decision:     decision,
				Alternatives: alternatives,
				Evidence:     decisionEvidence,
				EvidenceGap:  decisionEvidenceGap(linked),
				Draft:        draft,
			}
		} else {
			if decision == nil && !draft {
				return &CommandResult{Err: fmt.Errorf("no finalized decision brief — use /decision create first, or generate an explicit draft with /generate %s --draft", artifactType)}
			}
			delivery = ai.DeliveryContext{
				EvidenceGap: "No decision brief is recorded; scope and success expectations remain unresolved.",
				Draft:       draft,
			}
		}
		if artifactType == "spec" || artifactType == "stories" {
			delivery.Outcome, err = a.store.GetOutcomeMeasure(ctx, f.ID)
			if err != nil {
				return &CommandResult{Err: err}
			}
			if delivery.Outcome != nil {
				delivery.Observations, err = a.store.ListOutcomeObservations(ctx, delivery.Outcome.ID)
				if err != nil {
					return &CommandResult{Err: err}
				}
			}
			delivery.NextAction, err = a.store.GetNextAction(ctx, f.ID)
			if err != nil {
				return &CommandResult{Err: err}
			}
		}
	}

	// Intake gate.
	gate := ai.CheckIntakeGate(p, f, artifactType, draft)
	if !gate.Ready {
		return &CommandResult{
			ChatMessages: []ChatMessage{{Role: RoleSystem, Content: ai.FormatGateError(artifactType, gate)}},
		}
	}

	// Build the generation request.
	var req ai.CompletionRequest
	if artifactType == "decision-brief" {
		req = ai.BuildDecisionBriefRequest(p, f, decision, alternatives, decisionEvidence)
	} else if artifactType == "spec" || artifactType == "stories" {
		req, err = ai.BuildScopedGenerationRequest(artifactType, p, f, delivery)
		if err != nil {
			return &CommandResult{Err: err}
		}
	} else {
		req, err = ai.BuildGenerationRequest(artifactType, p, f, topic)
		if err != nil {
			return &CommandResult{Err: err}
		}
	}

	var inputs []db.DocumentInput
	if artifactType != "prd" {
		source, e := a.store.GetArtifactByType(ctx, p.ID, nil, "prd")
		if e != nil {
			return &CommandResult{Err: e}
		}
		if source != nil {
			h, e := a.documentHistory(ctx, source)
			if e != nil {
				return &CommandResult{Err: e}
			}
			req.System += documentContext(source, h[len(h)-1]) + "\nKeep the document's scope boundaries and unresolved questions explicit."
			inputs = append(inputs, db.DocumentInput{SourceID: source.ID, Revision: len(h)})
		}
	}
	// Resolve output path.
	output, err := a.artifactOutput()
	if err != nil {
		return &CommandResult{Err: err}
	}
	basePath := output.BasePath()
	relPath := ResolveArtifactPath(a.projectCfg, artifactType, featureSlug, topic, draft)

	existingArtifacts, err := a.store.ListArtifacts(ctx, p.ID, featureID)
	if err != nil {
		return &CommandResult{Err: err}
	}
	for i := len(existingArtifacts) - 1; i >= 0; i-- {
		existing := &existingArtifacts[i]
		if existing.FileOwned && existing.Type == artifactType && existing.FilePath == relPath && existing.Directory == output {
			if err = a.openDocument(ctx, existing); err != nil {
				return &CommandResult{Err: err}
			}
			h, e := a.documentHistory(ctx, existing)
			if e != nil {
				return &CommandResult{Err: e}
			}
			req.System += documentContext(existing, h[len(h)-1]) + "\nRevise this document using the discussion. Preserve unresolved questions."
			req.Messages = append(append([]ai.Message(nil), a.session.Messages...), req.Messages...)
			return &CommandResult{StreamRequest: &req, Generation: &GenerationMeta{DocumentID: existing.ID, DocumentBase: len(h), ProductID: p.ID, ArtifactType: artifactType, DocumentInputs: inputs}}
		}
	}

	title := titleCase(artifactType)
	if draft {
		title = "Draft " + title
	}
	if topic != "" {
		title += ": " + topic
	}

	return &CommandResult{
		ChatMessages: []ChatMessage{
			{Role: RoleCommand, Content: fmt.Sprintf("/generate %s · writing to %s...", artifactType, filepath.Join(basePath, relPath))},
		},
		StreamRequest: &req,
		Generation: &GenerationMeta{
			DocumentInputs: inputs,
			ArtifactType:   artifactType,
			Directory:      output,
			BasePath:       basePath,
			RelativePath:   relPath,
			Title:          title,
			Draft:          draft,
			ProductID:      p.ID,
			FeatureID:      featureID,
		},
	}
}

// handleSessionCmd dispatches /session subcommands.
func (a *App) handleSessionCmd(ctx context.Context, args []string) *CommandResult {
	if a.ctx == nil || a.ctx.ProductSlug == "" {
		return &CommandResult{Err: fmt.Errorf("no active product — run /product open <slug> first")}
	}

	if len(args) == 0 {
		return &CommandResult{Err: fmt.Errorf("usage: /session <start|list|recap|checkpoint|resume|delete|history|reset>")}
	}

	p, err := a.store.GetProduct(ctx, a.ctx.ProductSlug)
	if err != nil || p == nil {
		return &CommandResult{Err: fmt.Errorf("product %q not found", a.ctx.ProductSlug)}
	}

	switch args[0] {
	case "start":
		var f *db.Feature
		var featureID *string
		if a.ctx.FeatureSlug != "" {
			f, _ = a.store.GetFeature(ctx, p.ID, a.ctx.FeatureSlug)
			if f != nil {
				featureID = &f.ID
			}
		}

		dbSess, err := a.store.CreateSession(ctx, p.ID, featureID, "intake")
		if err != nil {
			return &CommandResult{Err: fmt.Errorf("create session: %w", err)}
		}
		nextContext := *a.ctx
		nextContext.SessionID = dbSess.ID
		if err := config.SaveContext(&nextContext); err != nil {
			return &CommandResult{Err: fmt.Errorf("save context: %w", err)}
		}
		a.session = ai.NewIntakeSession(p, f)
		a.dbSession = dbSess
		a.ctx.SessionID = dbSess.ID
		a.documentID = ""

		return sysMsg("Session started. Tell me about what you're building.")

	case "checkpoint":
		if a.session == nil {
			return &CommandResult{Err: fmt.Errorf("no active session — run /session start")}
		}
		if a.dbSession == nil {
			return &CommandResult{Err: fmt.Errorf("no active DB session")}
		}

		note := ""
		if len(args) > 1 {
			note = strings.Join(args[1:], " ")
		}

		data, err := a.session.MarshalMessages()
		if err != nil {
			return &CommandResult{Err: fmt.Errorf("marshal messages: %w", err)}
		}

		cp, err := a.store.SaveCheckpoint(ctx, a.dbSession.ID, note, data)
		if err != nil {
			return &CommandResult{Err: fmt.Errorf("save checkpoint: %w", err)}
		}

		msg := fmt.Sprintf("Checkpoint saved (%d messages)", len(a.session.Messages))
		if cp.Note.Valid {
			msg += fmt.Sprintf(": %s", cp.Note.String)
		}
		return sysMsg(msg)

	case "list":
		return a.handleSessionList(ctx, p)

	case "delete":
		return a.handleSessionDelete(ctx, args, p)

	case "resume":
		dbSession := a.dbSession
		// Support resume-by-index: /session resume 2
		if len(args) > 1 {
			idx, err := strconv.Atoi(args[1])
			if err != nil {
				return &CommandResult{Err: fmt.Errorf("invalid session index: %s", args[1])}
			}
			summaries, err := a.store.ListSessionsWithSummary(ctx, p.ID)
			if err != nil {
				return &CommandResult{Err: fmt.Errorf("list sessions: %w", err)}
			}
			if idx < 1 || idx > len(summaries) {
				return &CommandResult{Err: fmt.Errorf("session index %d out of range (1–%d)", idx, len(summaries))}
			}
			sess := summaries[idx-1].Session
			dbSession = &sess
		}

		if dbSession == nil {
			// Try to find the most recent session.
			sessions, err := a.store.ListSessions(ctx, p.ID, nil)
			if err != nil {
				return &CommandResult{Err: fmt.Errorf("list sessions: %w", err)}
			}
			if len(sessions) == 0 {
				return &CommandResult{Err: fmt.Errorf("no sessions found — run /session start")}
			}
			dbSession = &sessions[0]
		}

		cp, err := a.store.GetLatestCheckpoint(ctx, dbSession.ID)
		if err != nil {
			return &CommandResult{Err: fmt.Errorf("get checkpoint: %w", err)}
		}
		if cp == nil {
			return &CommandResult{Err: fmt.Errorf("no checkpoints found for this session")}
		}

		msgs, err := ai.UnmarshalMessages(cp.Messages)
		if err != nil {
			return &CommandResult{Err: fmt.Errorf("unmarshal messages: %w", err)}
		}

		var f *db.Feature
		if a.ctx.FeatureSlug != "" {
			f, _ = a.store.GetFeature(ctx, p.ID, a.ctx.FeatureSlug)
		}

		// Restore the session with the correct prompt and tools based on
		// whether intake has been completed.
		intakeComplete := (f != nil && f.IntakeComplete) || (f == nil && p != nil && p.IntakeComplete)
		var prompt string
		var tools []ai.ToolDefinition
		if intakeComplete {
			prompt = ai.BuildSystemPrompt(p, f)
		} else {
			prompt = ai.BuildIntakeSystemPrompt(p, f)
			if f != nil {
				tools = ai.FeatureIntakeTools()
			} else {
				tools = ai.ProductIntakeTools()
			}
		}

		// If there's a significant time gap, inject a context-setting
		// system message so the AI gracefully reorients.
		gap := time.Since(dbSession.LastActive)
		if resumeGapMsg := buildResumeGapMessage(gap); resumeGapMsg != "" {
			prompt += "\n\n" + resumeGapMsg
		}

		nextContext := *a.ctx
		nextContext.SessionID = dbSession.ID
		if err := config.SaveContext(&nextContext); err != nil {
			return &CommandResult{Err: fmt.Errorf("save context: %w", err)}
		}
		a.session = ai.RestoreSession(prompt, tools, msgs)
		a.dbSession = dbSession
		a.ctx.SessionID = dbSession.ID
		a.documentID = ""

		// Replay messages into chat.
		for _, m := range msgs {
			role := RoleUser
			if m.Role == "assistant" {
				role = RoleAI
			}
			a.chatView.AddMessage(ChatMessage{Role: role, Content: m.Content})
		}

		label := ""
		if cp.Note.Valid {
			label = fmt.Sprintf(" (%s)", cp.Note.String)
		}

		// If the last message was from the user, offer to continue
		// so the AI can pick up where it left off.
		resumeMsg := fmt.Sprintf("Resumed from checkpoint%s with %d messages.", label, len(msgs))
		if len(msgs) > 0 && msgs[len(msgs)-1].Role == "user" {
			a.pendingResumeContinue = true
			resumeMsg += "\n\nYour last message was unanswered. Continue the conversation? (y/N)"
		}
		return sysMsg(resumeMsg)

	case "history":
		if a.dbSession == nil {
			return &CommandResult{Err: fmt.Errorf("no active session")}
		}
		cp, err := a.store.GetLatestCheckpoint(ctx, a.dbSession.ID)
		if err != nil {
			return &CommandResult{Err: err}
		}
		if cp == nil {
			return sysMsg("No checkpoints saved yet. Run /session checkpoint to save one.")
		}
		msg := fmt.Sprintf("Latest checkpoint: %s", cp.CreatedAt.Format("2006-01-02 15:04"))
		if cp.Note.Valid {
			msg += fmt.Sprintf(": %s", cp.Note.String)
		}
		return sysMsg(msg)

	case "recap":
		return a.handleSessionRecap(ctx, args, p)

	case "reset":
		a.documentID = ""
		a.session = nil
		a.dbSession = nil
		a.streamBuf.Reset()
		return sysMsg("Session reset. Run /session start to begin a new conversation.")

	default:
		return &CommandResult{Err: fmt.Errorf("unknown subcommand: /session %s", args[0])}
	}
}

// handleSessionList renders a numbered list of sessions for the active product.
func (a *App) handleSessionList(ctx context.Context, p *db.Product) *CommandResult {
	summaries, err := a.store.ListSessionsWithSummary(ctx, p.ID)
	if err != nil {
		return &CommandResult{Err: fmt.Errorf("list sessions: %w", err)}
	}
	if len(summaries) == 0 {
		return sysMsg("No sessions yet. Run /session start to begin.")
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Sessions for %s:\n\n", p.Name))

	for i, ss := range summaries {
		label := ss.Purpose
		if ss.FeatureName != "" {
			label += " (" + ss.FeatureName + ")"
		}

		completeMark := ""
		if ss.Purpose == "intake" && !ss.FeatureID.Valid && p.IntakeComplete {
			completeMark = " · ✓ complete"
		}

		sb.WriteString(fmt.Sprintf("  %d. %s · %d messages · %s%s\n",
			i+1, label, ss.MessageCount, timeAgo(time.Since(ss.LastActive)), completeMark))
	}

	sb.WriteString("\nResume a session: /session resume <number>")
	return sysMsg(sb.String())
}

// handleSessionDelete removes a session after showing a confirmation summary.
// Usage: /session delete <index> [confirm]
func (a *App) handleSessionDelete(ctx context.Context, args []string, p *db.Product) *CommandResult {
	if len(args) < 2 {
		return &CommandResult{Err: fmt.Errorf("usage: /session delete <number> [confirm]")}
	}

	idx, err := strconv.Atoi(args[1])
	if err != nil {
		return &CommandResult{Err: fmt.Errorf("invalid session index: %s", args[1])}
	}

	summaries, err := a.store.ListSessionsWithSummary(ctx, p.ID)
	if err != nil {
		return &CommandResult{Err: fmt.Errorf("list sessions: %w", err)}
	}
	if idx < 1 || idx > len(summaries) {
		return &CommandResult{Err: fmt.Errorf("session index %d out of range (1–%d)", idx, len(summaries))}
	}

	ss := summaries[idx-1]

	// Require explicit confirmation.
	confirmed := len(args) > 2 && args[2] == "confirm"
	if !confirmed {
		label := ss.Purpose
		if ss.FeatureName != "" {
			label += " (" + ss.FeatureName + ")"
		}
		return sysMsg(fmt.Sprintf(
			"Delete session %d?\n\n  %s · %d messages · %s\n\nRun /session delete %d confirm to proceed.",
			idx, label, ss.MessageCount, timeAgo(time.Since(ss.LastActive)), idx))
	}

	if err := a.store.DeleteSession(ctx, ss.ID); err != nil {
		return &CommandResult{Err: fmt.Errorf("delete session: %w", err)}
	}

	// If this was the active session, clear it.
	if a.dbSession != nil && a.dbSession.ID == ss.ID {
		a.documentID = ""
		a.session = nil
		a.dbSession = nil
		a.ctx.SessionID = ""
		if err := config.SaveContext(a.ctx); err != nil {
			return &CommandResult{Err: fmt.Errorf("save context: %w", err)}
		}
	}

	label := ss.Purpose
	if ss.FeatureName != "" {
		label += " (" + ss.FeatureName + ")"
	}
	return sysMsg(fmt.Sprintf("Deleted session %d: %s", idx, label))
}

// RecapLoadedMsg carries the result of an async AI recap request.
type RecapLoadedMsg struct {
	Summary      string
	CheckpointID string
	ProductID    string
	FeatureID    string
	Err          error
}

// recapSystemPrompt is the focused prompt sent to the AI for generating a session recap.
const recapSystemPrompt = `Summarize this product-discovery conversation concisely. Structure your response as:
1. One sentence on the overall topic.
2. "Resolved:" — list what's been established, with brief specifics.
3. "Still open:" — list what's unresolved or was left mid-discussion.
Keep it under 150 words. Do not ask questions or continue the conversation.`

// handleSessionRecap generates an AI-powered recap of a session.
// Usage: /session recap [index]
func (a *App) handleSessionRecap(ctx context.Context, args []string, p *db.Product) *CommandResult {
	// Resolve which session to recap.
	var targetSession *db.Session
	if len(args) > 1 {
		idx, err := strconv.Atoi(args[1])
		if err != nil {
			return &CommandResult{Err: fmt.Errorf("invalid session index: %s", args[1])}
		}
		summaries, err := a.store.ListSessionsWithSummary(ctx, p.ID)
		if err != nil {
			return &CommandResult{Err: fmt.Errorf("list sessions: %w", err)}
		}
		if idx < 1 || idx > len(summaries) {
			return &CommandResult{Err: fmt.Errorf("session index %d out of range (1–%d)", idx, len(summaries))}
		}
		sess := summaries[idx-1].Session
		targetSession = &sess
	} else if a.dbSession != nil {
		targetSession = a.dbSession
	} else {
		sessions, _ := a.store.ListSessions(ctx, p.ID, nil)
		if len(sessions) == 0 {
			return &CommandResult{Err: fmt.Errorf("no sessions found — run /session start")}
		}
		targetSession = &sessions[0]
	}

	cp, err := a.store.GetLatestCheckpoint(ctx, targetSession.ID)
	if err != nil {
		return &CommandResult{Err: fmt.Errorf("get checkpoint: %w", err)}
	}
	if cp == nil {
		return &CommandResult{Err: fmt.Errorf("no checkpoints found for this session")}
	}

	// Return cached summary if available.
	if cp.Summary.Valid && cp.Summary.String != "" {
		return a.formatRecapResult(cp.Summary.String, targetSession)
	}

	// AI client required for generating a new recap.
	if a.aiClient == nil || a.activeModel == "" {
		return &CommandResult{Err: fmt.Errorf("no AI provider configured — run /provider <name>")}
	}

	// Launch async AI call. The closure pulls a.bgCtx so quitting the
	// app interrupts the upstream Complete instead of dangling on it.
	client := a.aiClient
	model := a.activeModel
	reasoningEffort := a.activeReasoningEffort
	messages := cp.Messages
	cpID := cp.ID
	productID := targetSession.ProductID
	featureID := ""
	if targetSession.FeatureID.Valid {
		featureID = targetSession.FeatureID.String
	}
	bgCtx := a.bgCtx

	cmd := func() tea.Msg {
		msgs, err := ai.UnmarshalMessages(messages)
		if err != nil {
			return RecapLoadedMsg{Err: err}
		}

		// Build a minimal request with the conversation history and recap prompt.
		var reqMsgs []ai.Message
		for _, m := range msgs {
			reqMsgs = append(reqMsgs, ai.Message{Role: m.Role, Content: m.Content})
		}
		reqMsgs = append(reqMsgs, ai.Message{
			Role:    "user",
			Content: "Please provide a recap of this conversation.",
		})

		req := ai.CompletionRequest{
			ReasoningEffort: reasoningEffort,
			Model:           model,
			MaxTokens:       512,
			System:          recapSystemPrompt,
			Messages:        reqMsgs,
		}

		result, err := client.Complete(bgCtx, req)
		return RecapLoadedMsg{Summary: result, CheckpointID: cpID, ProductID: productID, FeatureID: featureID, Err: err}
	}

	return &CommandResult{
		ChatMessages: []ChatMessage{{Role: RoleSystem, Content: "Generating recap..."}},
		Cmd:          cmd,
	}
}

// formatRecapResult builds the styled recap card.
func (a *App) formatRecapResult(summary string, session *db.Session) *CommandResult {
	var sb strings.Builder
	sb.WriteString("Session recap\n\n")
	sb.WriteString(fmt.Sprintf("  %s · started %s · last active %s\n\n",
		session.Purpose,
		timeAgo(time.Since(session.StartedAt)),
		timeAgo(time.Since(session.LastActive))))
	sb.WriteString("  " + strings.ReplaceAll(strings.TrimSpace(summary), "\n", "\n  "))
	featureID := ""
	if session.FeatureID.Valid {
		featureID = session.FeatureID.String
	}
	sb.WriteString(a.savedLoopContext(context.Background(), session.ProductID, featureID))
	sb.WriteString("\n\n  Pick up here → /session resume")
	return sysMsg(sb.String())
}

// handleResetCmd handles /reset with confirmation via the "confirm" keyword.
func (a *App) handleResetCmd(ctx context.Context, args []string) *CommandResult {
	// Determine the target and whether this is a confirmed action.
	confirmed := len(args) > 0 && args[len(args)-1] == "confirm"
	target := args
	if confirmed {
		target = args[:len(args)-1]
	}

	switch len(target) {
	case 0:
		return a.resetAll(ctx, confirmed)
	case 1:
		return a.deleteProduct(ctx, target[0], confirmed, "/reset")
	case 2:
		return a.resetFeature(ctx, target[0], target[1], confirmed)
	default:
		return &CommandResult{Err: fmt.Errorf("usage: /reset [product] [feature] [confirm]")}
	}
}

func (a *App) resetAll(ctx context.Context, confirmed bool) *CommandResult {
	products, err := a.store.ListProducts(ctx)
	if err != nil {
		return &CommandResult{Err: err}
	}
	history, err := a.store.ListInputHistory(ctx)
	if err != nil {
		return &CommandResult{Err: err}
	}
	if len(products) == 0 && len(history) == 0 {
		return sysMsg("Nothing to reset.")
	}

	if !confirmed {
		return sysMsg(fmt.Sprintf(
			"WARNING: This will permanently delete all %d product(s), sessions, generated artifacts, and input history. "+
				"Configuration files and project-level files are not affected.\n\n"+
				"Type /reset confirm to proceed.",
			len(products)))
	}

	files, err := a.store.ListGeneratedFiles(ctx, "", "")
	if err != nil {
		return &CommandResult{Err: err}
	}
	if err := a.store.DeleteAll(ctx); err != nil {
		return &CommandResult{Err: fmt.Errorf("reset: %w", err)}
	}
	a.prompt.history = nil
	a.prompt.historyIndex = 0
	a.prompt.draft = ""
	removed, cleanupErr := artifactfs.RemoveVerifiedFiles(files)

	a.session = nil
	a.dbSession = nil
	a.streamBuf.Reset()

	empty := ""
	result := &CommandResult{
		ChatMessages: []ChatMessage{{Role: RoleSystem, Content: formatResetMsg("Deleted all data", removed, cleanupErr)}},
		SetProduct:   &empty,
	}
	return result
}

func (a *App) deleteProduct(ctx context.Context, slug string, confirmed bool, command string) *CommandResult {
	p, err := a.store.GetProduct(ctx, slug)
	if err != nil {
		return &CommandResult{Err: err}
	}
	if p == nil {
		return &CommandResult{Err: fmt.Errorf("product %q not found", slug)}
	}

	if !confirmed {
		return sysMsg(fmt.Sprintf(
			"WARNING: This will permanently delete product %q and all its features, sessions, and generated artifacts. "+
				"Configuration files and project-level files are not affected.\n\n"+
				"Type %s %s confirm to proceed.",
			p.Name, command, slug))
	}

	files, err := a.store.ListGeneratedFiles(ctx, p.ID, "")
	if err != nil {
		return &CommandResult{Err: err}
	}
	if err := a.store.DeleteProduct(ctx, slug); err != nil {
		return &CommandResult{Err: fmt.Errorf("delete product: %w", err)}
	}
	removed, cleanupErr := artifactfs.RemoveVerifiedFiles(files)

	// Clear session state if this was the active product.
	if a.ctx != nil && a.ctx.ProductSlug == slug {
		a.session = nil
		a.dbSession = nil
		a.streamBuf.Reset()

		empty := ""
		return &CommandResult{
			ChatMessages: []ChatMessage{{Role: RoleSystem, Content: formatResetMsg(fmt.Sprintf("Deleted product %q", p.Name), removed, cleanupErr)}},
			SetProduct:   &empty,
		}
	}

	return sysMsg(formatResetMsg(fmt.Sprintf("Deleted product %q", p.Name), removed, cleanupErr))
}

func (a *App) resetFeature(ctx context.Context, productSlug, featureSlug string, confirmed bool) *CommandResult {
	p, err := a.store.GetProduct(ctx, productSlug)
	if err != nil {
		return &CommandResult{Err: err}
	}
	if p == nil {
		return &CommandResult{Err: fmt.Errorf("product %q not found", productSlug)}
	}

	f, err := a.store.GetFeature(ctx, p.ID, featureSlug)
	if err != nil {
		return &CommandResult{Err: err}
	}
	if f == nil {
		return &CommandResult{Err: fmt.Errorf("feature %q not found in product %q", featureSlug, productSlug)}
	}

	if !confirmed {
		return sysMsg(fmt.Sprintf(
			"WARNING: This will permanently delete feature %q and all its sessions and generated artifacts. "+
				"Configuration files and project-level files are not affected.\n\n"+
				"Type /reset %s %s confirm to proceed.",
			f.Name, productSlug, featureSlug))
	}

	files, err := a.store.ListGeneratedFiles(ctx, p.ID, f.ID)
	if err != nil {
		return &CommandResult{Err: err}
	}
	if err := a.store.DeleteFeature(ctx, p.ID, featureSlug); err != nil {
		return &CommandResult{Err: fmt.Errorf("delete feature: %w", err)}
	}
	removed, cleanupErr := artifactfs.RemoveVerifiedFiles(files)

	// Clear feature context if this was the active feature.
	if a.ctx != nil && a.ctx.FeatureSlug == featureSlug {
		a.session = nil
		a.dbSession = nil

		empty := ""
		return &CommandResult{
			ChatMessages: []ChatMessage{{Role: RoleSystem, Content: formatResetMsg(fmt.Sprintf("Deleted feature %q", f.Name), removed, cleanupErr)}},
			SetFeature:   &empty,
		}
	}

	return sysMsg(formatResetMsg(fmt.Sprintf("Deleted feature %q", f.Name), removed, cleanupErr))
}

func formatResetMsg(action string, filesRemoved int, cleanupErr error) string {
	msg := action + "."
	if filesRemoved > 0 {
		msg += fmt.Sprintf(" Removed %d artifact file(s).", filesRemoved)
	}
	if cleanupErr != nil {
		msg += "\n" + cleanupErr.Error()
	}
	return msg
}

// handleModelCmd dispatches /model subcommands.
func (a *App) handleModelCmd(_ context.Context, args []string) *CommandResult {
	if a.aiClient == nil {
		return &CommandResult{Err: fmt.Errorf("no AI provider configured — run 'skycap setup'")}
	}

	provider := a.activeProvider
	if provider == "" {
		provider = "anthropic"
	}

	// /model (no args) — show current model.
	if len(args) == 0 {
		model := a.activeModel
		if model == "" {
			model = "(none)"
		}
		status := fmt.Sprintf("Provider: %s\nModel:    %s", provider, model)
		if a.activeReasoningEffort != "" {
			status += "\nReasoning effort: " + a.activeReasoningEffort
		}
		return sysMsg(status)
	}

	// /model list — fetch models and open the interactive picker.
	if args[0] == "list" {
		return &CommandResult{
			ChatMessages: []ChatMessage{{Role: RoleSystem, Content: "Loading models..."}},
			Cmd:          fetchModelsCmd(a.bgCtx, a.aiClient, a.activeProvider),
		}
	}

	// /model <name> — switch model directly.
	newModel := args[0]
	a.activeModel = newModel
	a.activeReasoningEffort = ""
	if a.globalCfg != nil && newModel == a.globalCfg.ResolveModelForProvider(provider) {
		a.activeReasoningEffort = a.globalCfg.ResolveReasoningEffortForProvider(provider)
	}
	label := modelLabel(newModel, a.activeReasoningEffort)
	a.contextBar.SetModel(label)
	return sysMsg(fmt.Sprintf("Switched to model: %s", label))
}

// handleProviderCmd switches the active AI provider.
func (a *App) handleProviderCmd(_ context.Context, args []string) *CommandResult {
	if a.globalCfg == nil {
		return &CommandResult{Err: fmt.Errorf("no global config — run 'skycap setup'")}
	}

	// /provider (no args) — show all providers with availability.
	if len(args) == 0 {
		current := a.activeProvider
		if current == "" {
			current = a.globalCfg.ResolveProvider()
		}
		var lines []string
		for _, p := range config.SupportedProviders() {
			marker := "  "
			if p == current {
				marker = "▸ "
			}
			status := "available"
			if p == "codex" {
				status = "ChatGPT sign-in: /login"
			}
			if p != "ollama" && p != "codex" && a.globalCfg.ResolveAPIKeyForProvider(p) == "" {
				status = "no API key"
			}
			lines = append(lines, fmt.Sprintf("  %s%-10s  %s", marker, p, status))
		}
		return sysMsg("Providers:\n" + strings.Join(lines, "\n") + "\n\nUsage: /provider <name>")
	}

	name := strings.ToLower(args[0])

	// Validate provider name.
	valid := false
	for _, p := range config.SupportedProviders() {
		if p == name {
			valid = true
			break
		}
	}
	if !valid {
		return &CommandResult{Err: fmt.Errorf("unknown provider %q — supported: anthropic, codex, gemini, ollama", name)}
	}

	// Codex manages sign-in; Ollama needs no API key.
	if name != "ollama" && name != "codex" && a.globalCfg.ResolveAPIKeyForProvider(name) == "" {
		return &CommandResult{Err: fmt.Errorf("no API key configured for %s. Add it to config.toml or set the SKYCAP_%s_API_KEY environment variable",
			name, strings.ToUpper(name))}
	}

	// Create a new AI client for the selected provider.
	client := newAIProviderForName(a.globalCfg, name)
	if client == nil {
		return &CommandResult{Err: fmt.Errorf("failed to create %s client — check your configuration", name)}
	}

	a.cancelLogin()
	a.aiClient = client
	a.activeProvider = name
	a.activeReasoningEffort = ""

	// Check for a per-provider default model.
	defaultModel := a.globalCfg.ResolveModelForProvider(name)
	if defaultModel != "" {
		a.activeModel = defaultModel
		a.activeReasoningEffort = a.globalCfg.ResolveReasoningEffortForProvider(name)
		label := modelLabel(defaultModel, a.activeReasoningEffort)
		a.contextBar.SetModel(label)
		return sysMsg(fmt.Sprintf("Switched to provider: %s (model: %s)", name, label))
	}

	// No default model — fetch models and open the picker.
	a.activeModel = ""
	a.contextBar.SetModel("")
	return &CommandResult{
		ChatMessages: []ChatMessage{{Role: RoleSystem, Content: fmt.Sprintf("Switched to provider: %s. Loading models...", name)}},
		Cmd:          fetchModelsCmd(a.bgCtx, client, name),
	}
}

// handleHelpCmd shows help text.
func (a *App) handleHelpCmd(args []string) *CommandResult {
	help := `Available commands:
  /product <new|open|list|info|delete>
                                  Manage products (delete requires confirm)
  /feature <new|open|list|info>   Manage features
  /evidence <paste|file|url|...>  Import and review evidence
  /research <plan|observe|review|history|show>
                                  Plan and review feature research
  /decision <create|option|choose|link|show|history>
                                  Compare alternatives and record scope
  /outcome <plan|baseline|observe|review|show>
                                  Define and review feature outcomes
  /next <set|show|clear>          Save the next consequential action
  /roadmap <context|add|move|remove|show>
                                  Set product direction and priorities
  /launch <create|draft|check|update|status|show>
                                  Review launch readiness and adoption
  /artifact <open|revise|diff|apply|history|discard|import|sync|delete|register|show|source|review|update|resolve>
                                  Track document authority and changes
  /provider [<name>]              Switch AI provider
  /login [open|device|cancel]     Sign in to ChatGPT for Codex
  /model [list|<name>]            Show, list, or switch models
  /session <start|list|recap|checkpoint|resume|delete|history|reset>
  /reset [product] [feature]      Delete data (requires confirm)
  /generate <prd|competitive|glossary|spec|stories|decision-brief|deep-dive>
	 /export <jira|markdown|brief> [path]
  /init <name>                    Link directory to a product (creates if needed)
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

func formatArtifactReviews(artifacts []db.Artifact) string {
	var sb strings.Builder
	sb.WriteString("Artifacts\n")
	for _, artifact := range artifacts {
		sb.WriteString(fmt.Sprintf("\n  %s [%s]\n  ID: %s\n  Path: %s\n", artifact.Title, artifact.Type, artifact.ID, artifact.FilePath))
		if artifact.FileOwned {
			sb.WriteString("  Ownership: Skycap\n")
		} else {
			sb.WriteString("  Ownership: external reference\n")
		}
		if artifact.SourceOfTruth {
			sb.WriteString("  Source of truth: yes\n")
		}
		sb.WriteString("  Review: " + artifact.ReviewStatus + "\n")
		if artifact.ReviewReason.Valid {
			sb.WriteString("  Reason: " + artifact.ReviewReason.String + "\n")
		}
		if artifact.ProposedRevision.Valid {
			sb.WriteString("  Proposed revision: " + artifact.ProposedRevision.String + "\n")
		}
		if artifact.StakeholderUpdate.Valid {
			sb.WriteString("  Stakeholder update: " + artifact.StakeholderUpdate.String + "\n")
		}
	}
	return strings.TrimRight(sb.String(), "\n")
}

func formatArtifactStatus(artifacts []db.Artifact) string {
	var source string
	var reviews []string
	for _, artifact := range artifacts {
		if artifact.SourceOfTruth {
			source = fmt.Sprintf("  Source of truth: %s (%s)\n", artifact.Title, artifact.FilePath)
		}
		if artifact.ReviewStatus == "needs-review" {
			reviews = append(reviews, artifact.Title)
		}
	}
	if source == "" && len(reviews) == 0 {
		return ""
	}
	var sb strings.Builder
	if source != "" {
		sb.WriteString(source)
	}
	if len(reviews) > 0 {
		sb.WriteString(fmt.Sprintf("  Documents needing review: %s → /artifact show\n", strings.Join(reviews, ", ")))
	}
	return sb.String()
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
// Returns a tea.Cmd if streaming needs to start.
func (a *App) applyCommandResult(result *CommandResult) tea.Cmd {
	if result == nil {
		return nil
	}

	if result.Err != nil {
		if a.loginCancel != nil {
			a.loginBrowserErr = result.Err.Error()
		}
		a.chatView.AddMessage(ChatMessage{
			Role:    RoleSystem,
			Content: "✗ " + result.Err.Error(),
			Time:    time.Now(),
		})
		return nil
	}

	for _, msg := range result.ChatMessages {
		a.chatView.AddMessage(msg)
	}

	// Apply context changes before starting any stream — handlers like
	// /product new return both SetProduct and StreamRequest, and the
	// stream's intake tool callbacks read a.ctx.ProductSlug at fire time.
	if result.SetProduct != nil {
		a.documentID = ""
		a.ctx.ProductSlug = *result.SetProduct
		if *result.SetProduct == "" {
			a.ctx.SessionID = ""
			a.pendingEvidence = nil
			a.contextBar.SetProduct("")
			a.prompt.SetProduct("")
		}
		if p, err := a.store.GetProduct(context.Background(), *result.SetProduct); err == nil && p != nil {
			a.contextBar.SetProduct(p.Name)
			a.prompt.SetProduct(p.Name)
		}
		a.ctx.FeatureSlug = ""
		a.contextBar.ClearFeature()
		a.prompt.ClearFeature()
		a.chatView.SetFeatureMode(false)
		a.hintBar.SetFeatureMode(false)
		a.refreshContextBarTag()
		if err := config.SaveContext(a.ctx); err != nil {
			a.chatView.AddMessage(ChatMessage{Role: RoleSystem, Content: fmt.Sprintf("⚠ save context: %v", err)})
		}
	}

	if result.SetFeature != nil {
		a.documentID = ""
		slug := *result.SetFeature
		if slug == "" {
			a.ctx.FeatureSlug = ""
			a.contextBar.ClearFeature()
			a.prompt.ClearFeature()
			a.chatView.SetFeatureMode(false)
			a.hintBar.SetFeatureMode(false)
		} else {
			a.ctx.FeatureSlug = slug
			if p, err := a.store.GetProduct(context.Background(), a.ctx.ProductSlug); err == nil && p != nil {
				if f, err := a.store.GetFeature(context.Background(), p.ID, slug); err == nil && f != nil {
					a.contextBar.SetFeature(f.Name)
					a.prompt.SetFeature(f.Name)
				}
			}
			a.chatView.SetFeatureMode(true)
			a.hintBar.SetFeatureMode(true)
		}
		a.refreshContextBarTag()
		if err := config.SaveContext(a.ctx); err != nil {
			a.chatView.AddMessage(ChatMessage{Role: RoleSystem, Content: fmt.Sprintf("⚠ save context: %v", err)})
		}
	}

	// Start streaming if there's a generation request. Set state
	// synchronously so the next render shows the placeholder and the
	// streaming flag gates input, then defer StreamWithRetry to a Cmd
	// so the provider's first-byte latency does not block the Update
	// loop — same pattern as handleSubmit and the follow-up branch.
	if result.StreamRequest != nil && a.aiClient != nil {
		if result.StreamRequest.Model == "" {
			result.StreamRequest.Model = a.activeModel
		}
		result.StreamRequest.ReasoningEffort = a.activeReasoningEffort

		a.streaming = true
		a.streamBuf.Reset()
		a.generation = result.Generation
		a.evidenceExtraction = result.EvidenceExtraction
		a.chatView.AddMessage(ChatMessage{Role: RoleAI, Content: "..."})

		client := a.aiClient
		ctx := a.startStream()
		req := *result.StreamRequest
		return func() tea.Msg {
			ch, err := client.StreamWithRetry(ctx, req)
			return streamReadyMsg{Ch: ch, Err: err}
		}
	}

	return result.Cmd
}

func sysMsg(content string) *CommandResult {
	return &CommandResult{
		ChatMessages: []ChatMessage{{Role: RoleSystem, Content: content}},
	}
}

package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/mwistrand/skycap/ai"
	"github.com/mwistrand/skycap/config"
	"github.com/mwistrand/skycap/db"
)

// buildStartupBriefing generates a welcome-back card from local data.
// The card content varies based on product context, session history, and time since last activity.
func buildStartupBriefing(ctx context.Context, store db.Store, appCtx *config.AppContext) []ChatMessage {
	if appCtx == nil || appCtx.ProductSlug == "" {
		return noProductBriefing()
	}

	p, err := store.GetProduct(ctx, appCtx.ProductSlug)
	if err != nil || p == nil {
		return noProductBriefing()
	}

	var feature *db.Feature
	var featureID *string
	var outcome *db.OutcomeMeasure
	var nextAction *db.NextAction
	var launch *db.LaunchReview
	roadmap, _ := store.GetRoadmap(ctx, p.ID)
	if appCtx.FeatureSlug != "" {
		f, _ := store.GetFeature(ctx, p.ID, appCtx.FeatureSlug)
		if f != nil {
			feature = f
			featureID = &f.ID
			outcome, _ = store.GetOutcomeMeasure(ctx, f.ID)
			nextAction, _ = store.GetNextAction(ctx, f.ID)
			launch, _ = store.GetLatestLaunchReview(ctx, f.ID)
		}
	}
	artifacts, _ := store.ListArtifacts(ctx, p.ID, nil)
	if featureID != nil {
		featureArtifacts, _ := store.ListArtifacts(ctx, p.ID, featureID)
		artifacts = append(artifacts, featureArtifacts...)
	}

	// Find the most recent session.
	sessions, _ := store.ListSessions(ctx, p.ID, featureID)
	if len(sessions) == 0 {
		// Product exists but no sessions — show minimal briefing.
		return minimalBriefing(p, feature, roadmap, outcome, nextAction, launch, artifacts)
	}

	latestSession := sessions[0]
	gap := time.Since(latestSession.LastActive)

	// Load checkpoint for last exchange.
	cp, _ := store.GetLatestCheckpoint(ctx, latestSession.ID)

	var msgCount int
	var lastUser, lastAssistant string
	if cp != nil {
		msgs, err := ai.UnmarshalMessages(cp.Messages)
		if err == nil {
			msgCount = len(msgs)
			lastUser, lastAssistant = extractLastExchange(msgs)
		}
	}

	// Build the card.
	var sb strings.Builder

	sb.WriteString("Welcome back\n\n")

	// Product / feature line.
	sb.WriteString(fmt.Sprintf("  Product: %s\n", p.Name))
	if feature != nil {
		status := "in progress"
		if feature.IntakeComplete {
			status = "intake complete"
		}
		sb.WriteString(fmt.Sprintf("  Feature: %s (%s)\n", feature.Name, status))
	}
	sb.WriteString(fmt.Sprintf("  Last active: %s\n", timeAgo(gap)))

	// Last exchange (only for standard/extended gaps).
	if gap >= time.Hour && msgCount > 0 {
		sb.WriteString(fmt.Sprintf("\n  Last exchange (%d messages):\n", msgCount))
		if lastUser != "" {
			sb.WriteString(fmt.Sprintf("    You: %q\n", truncate(lastUser, 120)))
		}
		if lastAssistant != "" {
			sb.WriteString(fmt.Sprintf("    Skycap: %q\n", truncate(lastAssistant, 120)))
		}
	}

	// Intake progress.
	intakeData := p.IntakeData
	isFeature := false
	if feature != nil {
		intakeData = feature.IntakeData
		isFeature = true
	}
	sb.WriteString("\n  Intake progress:\n")
	sb.WriteString(formatIntakeProgress(intakeData, isFeature))
	sb.WriteString("\n")
	artifactStatus := formatArtifactStatus(artifacts)
	if roadmap != nil || outcome != nil || nextAction != nil || launch != nil || artifactStatus != "" {
		sb.WriteString("\n  Product loop:\n")
		if roadmap != nil {
			sb.WriteString("    ▸ Roadmap saved; review priorities with /roadmap show\n")
		}
		if outcome != nil {
			sb.WriteString(fmt.Sprintf("    ▸ Outcome: %s; review %s", outcome.Status, outcome.ReviewAt.UTC().Format("2006-01-02")))
			if strings.TrimSpace(outcome.Baseline) == "" {
				sb.WriteString(fmt.Sprintf(" — baseline missing (owner: %s)", outcome.Owner))
			}
			if !outcome.ReviewAt.After(time.Now().UTC()) && outcome.Status == "planned" {
				sb.WriteString(" — due now")
			}
			sb.WriteByte('\n')
		}
		if nextAction != nil {
			sb.WriteString(fmt.Sprintf("    ▸ Next action: %s (%s), review %s", nextAction.Action, nextAction.Owner, nextAction.ReviewAt.UTC().Format("2006-01-02")))
			if !nextAction.ReviewAt.After(time.Now().UTC()) {
				sb.WriteString(" — due now")
			}
			sb.WriteByte('\n')
		}
		if launch != nil {
			sb.WriteString(fmt.Sprintf("    ▸ Launch: %s; review %s", launch.Status, launch.FollowUpAt.UTC().Format("2006-01-02")))
			if !launch.FollowUpAt.After(time.Now().UTC()) && launch.Status != "reviewed" {
				sb.WriteString(" — due now")
			}
			sb.WriteByte('\n')
		}
		if artifactStatus != "" {
			sb.WriteString(artifactStatus)
		}
	}

	// Extended briefing: include all features for gaps > 7 days.
	if gap > 7*24*time.Hour {
		features, _ := store.ListFeatures(ctx, p.ID)
		if len(features) > 0 {
			sb.WriteString("\n  Features:\n")
			for _, f := range features {
				status := "intake in progress"
				if f.IntakeComplete {
					status = "intake complete"
				}
				sb.WriteString(fmt.Sprintf("    • %s (%s)\n", f.Name, status))
			}
		}
	}

	// Next steps.
	sb.WriteString("\n  Next steps:\n")
	if gap < time.Hour {
		// Brief mode: just one action.
		sb.WriteString("    ▸ Resume conversation → /session resume\n")
	} else {
		sb.WriteString("    ▸ Resume conversation → /session resume\n")
		sb.WriteString("    ▸ Start fresh → /session start\n")
	}

	return []ChatMessage{{Role: RoleSystem, Content: sb.String()}}
}

// noProductBriefing returns a welcome message when no product is active.
func noProductBriefing() []ChatMessage {
	return []ChatMessage{{
		Role:    RoleSystem,
		Content: "Welcome to Skycap.\n\n  Get started:\n    ▸ /product new <name> — create a new product\n    ▸ /product list — see existing products\n    ▸ /product open <name> — switch to a product",
	}}
}

// minimalBriefing returns a card for a product with no sessions yet.
func minimalBriefing(p *db.Product, feature *db.Feature, roadmap *db.Roadmap, outcome *db.OutcomeMeasure, nextAction *db.NextAction, launch *db.LaunchReview, artifacts []db.Artifact) []ChatMessage {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Welcome back — %s\n\n", p.Name))
	if feature != nil {
		sb.WriteString(fmt.Sprintf("  Feature: %s\n", feature.Name))
	}
	artifactStatus := formatArtifactStatus(artifacts)
	if roadmap != nil || outcome != nil || nextAction != nil || launch != nil || artifactStatus != "" {
		sb.WriteString("\n  Product loop:\n")
		if roadmap != nil {
			sb.WriteString("    ▸ Roadmap saved; review priorities with /roadmap show\n")
		}
		if outcome != nil {
			sb.WriteString(fmt.Sprintf("    ▸ Outcome: %s; review %s", outcome.Status, outcome.ReviewAt.UTC().Format("2006-01-02")))
			if strings.TrimSpace(outcome.Baseline) == "" {
				sb.WriteString(fmt.Sprintf(" — baseline missing (owner: %s)", outcome.Owner))
			}
			if !outcome.ReviewAt.After(time.Now().UTC()) && outcome.Status == "planned" {
				sb.WriteString(" — due now")
			}
			sb.WriteByte('\n')
		}
		if nextAction != nil {
			sb.WriteString(fmt.Sprintf("    ▸ Next action: %s (%s), review %s", nextAction.Action, nextAction.Owner, nextAction.ReviewAt.UTC().Format("2006-01-02")))
			if !nextAction.ReviewAt.After(time.Now().UTC()) {
				sb.WriteString(" — due now")
			}
			sb.WriteByte('\n')
		}
		if launch != nil {
			sb.WriteString(fmt.Sprintf("    ▸ Launch: %s; review %s\n", launch.Status, launch.FollowUpAt.UTC().Format("2006-01-02")))
		}
		if artifactStatus != "" {
			sb.WriteString(artifactStatus)
		}
	}
	sb.WriteString("  No sessions yet.\n\n")
	sb.WriteString("  Get started:\n")
	sb.WriteString("    ▸ /session start — begin intake conversation\n")
	return []ChatMessage{{Role: RoleSystem, Content: sb.String()}}
}

// savedLoopContext keeps recap output useful after the conversation itself is
// stale: the persisted decision, evidence state, outcome, and next action are
// the current product context.
func (a *App) savedLoopContext(ctx context.Context, productID, featureID string) string {
	if productID == "" || featureID == "" {
		return ""
	}
	features, err := a.store.ListFeatures(ctx, productID)
	if err != nil {
		return ""
	}
	var f *db.Feature
	for i := range features {
		if features[i].ID == featureID {
			f = &features[i]
			break
		}
	}
	if f == nil {
		return ""
	}
	decision, _ := a.store.GetLatestDecisionBrief(ctx, f.ID)
	outcome, _ := a.store.GetOutcomeMeasure(ctx, f.ID)
	nextAction, _ := a.store.GetNextAction(ctx, f.ID)
	if decision == nil && outcome == nil && nextAction == nil {
		return ""
	}

	var sb strings.Builder
	sb.WriteString("\n\n  Saved product loop:\n")
	if decision != nil {
		fmt.Fprintf(&sb, "    ▸ Decision: %s", decision.Status)
		if decision.ChosenOption.Valid {
			fmt.Fprintf(&sb, " — %s", decision.ChosenOption.String)
		}
		sb.WriteByte('\n')
		findings, findingsErr := a.listDecisionFindings(ctx, productID, &f.ID)
		sources, sourcesErr := a.listDecisionSources(ctx, productID, &f.ID)
		links, linksErr := a.store.ListEvidenceLinksForTarget(ctx, "decision", decision.ID)
		if findingsErr == nil && sourcesErr == nil && linksErr == nil {
			linked := decisionFindingLinks(links, findings, sources)
			accepted := 0
			for _, link := range linked {
				if link.Finding.Accepted {
					accepted++
				}
			}
			fmt.Fprintf(&sb, "    ▸ Evidence: %d accepted finding(s)", accepted)
			if gap := decisionEvidenceGap(linked); gap != "" {
				fmt.Fprintf(&sb, "; %s", gap)
			}
			sb.WriteByte('\n')
		}
	}
	if outcome != nil {
		fmt.Fprintf(&sb, "    ▸ Outcome: %s; review %s", outcome.Status, outcome.ReviewAt.UTC().Format("2006-01-02"))
		if strings.TrimSpace(outcome.Baseline) == "" {
			sb.WriteString("; baseline not recorded")
		}
		sb.WriteByte('\n')
	}
	if nextAction != nil {
		fmt.Fprintf(&sb, "    ▸ Next action: %s (%s), review %s", nextAction.Action, nextAction.Owner, nextAction.ReviewAt.UTC().Format("2006-01-02"))
		if !nextAction.ReviewAt.After(time.Now().UTC()) {
			sb.WriteString(" — due now")
		}
		if nextAction.Reason.Valid {
			fmt.Fprintf(&sb, "; why: %s", nextAction.Reason.String)
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

// extractLastExchange returns the final user and assistant messages from a conversation.
func extractLastExchange(msgs []ai.Message) (lastUser, lastAssistant string) {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" && lastUser == "" {
			lastUser = msgs[i].Content
		}
		if msgs[i].Role == "assistant" && lastAssistant == "" {
			lastAssistant = msgs[i].Content
		}
		if lastUser != "" && lastAssistant != "" {
			break
		}
	}
	return
}

// truncate shortens a string to maxLen runes, adding "..." if truncated.
func truncate(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "..."
}

// timeAgo formats a duration as a human-readable relative time string.
func timeAgo(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		m := int(d.Minutes())
		if m == 1 {
			return "1 minute ago"
		}
		return fmt.Sprintf("%d minutes ago", m)
	case d < 24*time.Hour:
		h := int(d.Hours())
		if h == 1 {
			return "1 hour ago"
		}
		return fmt.Sprintf("%d hours ago", h)
	case d < 30*24*time.Hour:
		days := int(d.Hours() / 24)
		if days == 1 {
			return "1 day ago"
		}
		return fmt.Sprintf("%d days ago", days)
	default:
		months := int(d.Hours() / 24 / 30)
		if months == 1 {
			return "1 month ago"
		}
		return fmt.Sprintf("%d months ago", months)
	}
}

// buildResumeGapMessage returns a system-prompt addition that nudges the AI
// to acknowledge a time gap when resuming a conversation. Returns "" if the
// gap is too short to warrant a nudge.
func buildResumeGapMessage(gap time.Duration) string {
	switch {
	case gap < time.Hour:
		return ""
	case gap < 7*24*time.Hour:
		return fmt.Sprintf(
			"This conversation is being resumed after a gap of %s. "+
				"The user may need a brief reminder of where things stand. "+
				"When you respond, naturally acknowledge the gap and briefly "+
				"recap what was being discussed, then continue with your next "+
				"question or action.", timeAgo(gap))
	default:
		return fmt.Sprintf(
			"This conversation is being resumed after a long gap of %s. "+
				"The user likely needs a thorough recap before continuing. "+
				"When you respond, acknowledge that it's been a while, provide "+
				"a clear summary of what was covered and what's still open, "+
				"and suggest a concrete next step.", timeAgo(gap))
	}
}

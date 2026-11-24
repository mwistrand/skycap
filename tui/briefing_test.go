package tui

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mwistrand/skycap/ai"
	"github.com/mwistrand/skycap/config"
)

func TestBuildStartupBriefing_NoProduct(t *testing.T) {
	app := newTestApp(t)
	msgs := buildStartupBriefing(ctx(), app.store, nil)
	if len(msgs) == 0 {
		t.Fatal("expected at least one message")
	}
	if !strings.Contains(msgs[0].Content, "/product new") {
		t.Errorf("expected product guidance, got: %s", msgs[0].Content)
	}
}

func TestBuildStartupBriefing_EmptyProductSlug(t *testing.T) {
	app := newTestApp(t)
	msgs := buildStartupBriefing(ctx(), app.store, &config.AppContext{ProductSlug: ""})
	if len(msgs) == 0 {
		t.Fatal("expected at least one message")
	}
	if !strings.Contains(msgs[0].Content, "/product new") {
		t.Errorf("expected product guidance, got: %s", msgs[0].Content)
	}
}

func TestBuildStartupBriefing_NonexistentProduct(t *testing.T) {
	app := newTestApp(t)
	msgs := buildStartupBriefing(ctx(), app.store, &config.AppContext{ProductSlug: "nonexistent"})
	if len(msgs) == 0 {
		t.Fatal("expected at least one message")
	}
	if !strings.Contains(msgs[0].Content, "/product new") {
		t.Errorf("expected product guidance for missing product, got: %s", msgs[0].Content)
	}
}

func TestBuildStartupBriefing_NoSessions(t *testing.T) {
	app := newTestApp(t)
	if _, err := app.store.CreateProduct(ctx(), "demo", "Demo", ""); err != nil {
		t.Fatal(err)
	}
	appCtx := &config.AppContext{ProductSlug: "demo"}

	msgs := buildStartupBriefing(ctx(), app.store, appCtx)
	if len(msgs) == 0 {
		t.Fatal("expected at least one message")
	}
	if !strings.Contains(msgs[0].Content, "No sessions yet") {
		t.Errorf("expected 'No sessions yet', got: %s", msgs[0].Content)
	}
}

func TestBuildStartupBriefing_NoSessionsWithFeature(t *testing.T) {
	app := newTestApp(t)
	p, err := app.store.CreateProduct(ctx(), "demo", "Demo", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.CreateFeature(ctx(), p.ID, "auth", "Auth", ""); err != nil {
		t.Fatal(err)
	}
	appCtx := &config.AppContext{ProductSlug: "demo", FeatureSlug: "auth"}

	msgs := buildStartupBriefing(ctx(), app.store, appCtx)
	if len(msgs) == 0 {
		t.Fatal("expected at least one message")
	}
	content := msgs[0].Content
	if !strings.Contains(content, "Auth") {
		t.Errorf("expected feature name in minimal briefing, got: %s", content)
	}
	if !strings.Contains(content, "No sessions yet") {
		t.Errorf("expected 'No sessions yet', got: %s", content)
	}
}

func TestBuildStartupBriefing_NoSessionShowsOutcomeTasks(t *testing.T) {
	app := newTestApp(t)
	p, err := app.store.CreateProduct(ctx(), "demo", "Demo", "")
	if err != nil {
		t.Fatal(err)
	}
	f, err := app.store.CreateFeature(ctx(), p.ID, "export", "Export", "")
	if err != nil {
		t.Fatal(err)
	}
	past := time.Now().UTC().Add(-time.Hour)
	if _, err := app.store.CreateOutcomeMeasure(ctx(), p.ID, f.ID, "weekly completion", "exporters", "", "80%", "four weeks", "analytics", "team lead", "failed exports below 5%", past); err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.SetNextAction(ctx(), p.ID, f.ID, "Measure the baseline", "team lead", past, "The baseline is still unknown"); err != nil {
		t.Fatal(err)
	}

	msgs := buildStartupBriefing(ctx(), app.store, &config.AppContext{ProductSlug: p.Slug, FeatureSlug: f.Slug})
	content := msgs[0].Content
	for _, want := range []string{"baseline missing (owner: team lead)", "Next action: Measure the baseline", "due now"} {
		if !strings.Contains(content, want) {
			t.Errorf("briefing missing %q: %s", want, content)
		}
	}
}

func TestBuildStartupBriefing_WithSession(t *testing.T) {
	app := newTestApp(t)
	p, err := app.store.CreateProduct(ctx(), "demo", "Demo", "")
	if err != nil {
		t.Fatal(err)
	}
	sess, err := app.store.CreateSession(ctx(), p.ID, nil, "intake")
	if err != nil {
		t.Fatal(err)
	}

	chatMsgs := []ai.Message{
		{Role: "user", Content: "I'm building a task manager"},
		{Role: "assistant", Content: "Great, tell me more about the target users"},
		{Role: "user", Content: "Solo developers who want something simple"},
		{Role: "assistant", Content: "Got it. What are the core jobs to be done?"},
	}
	data, _ := json.Marshal(chatMsgs)
	if _, err := app.store.SaveCheckpoint(ctx(), sess.ID, "", data); err != nil {
		t.Fatal(err)
	}

	appCtx := &config.AppContext{ProductSlug: "demo"}
	msgs := buildStartupBriefing(ctx(), app.store, appCtx)
	if len(msgs) == 0 {
		t.Fatal("expected at least one message")
	}
	content := msgs[0].Content
	if !strings.Contains(content, "Demo") {
		t.Errorf("expected product name in briefing, got: %s", content)
	}
	if !strings.Contains(content, "Intake progress") {
		t.Errorf("expected 'Intake progress', got: %s", content)
	}
	if !strings.Contains(content, "/session resume") {
		t.Errorf("expected resume suggestion, got: %s", content)
	}
}

func TestBuildStartupBriefing_WithFeatureContext(t *testing.T) {
	app := newTestApp(t)
	p, err := app.store.CreateProduct(ctx(), "demo", "Demo", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.CreateFeature(ctx(), p.ID, "auth", "Auth", ""); err != nil {
		t.Fatal(err)
	}
	fid := ""
	// Look up the feature to get its ID for session scoping.
	f, _ := app.store.GetFeature(ctx(), p.ID, "auth")
	if f != nil {
		fid = f.ID
	}
	sess, err := app.store.CreateSession(ctx(), p.ID, &fid, "intake")
	if err != nil {
		t.Fatal(err)
	}

	chatMsgs := []ai.Message{
		{Role: "user", Content: "Auth should support SSO"},
		{Role: "assistant", Content: "Got it, what identity providers?"},
	}
	data, _ := json.Marshal(chatMsgs)
	if _, err := app.store.SaveCheckpoint(ctx(), sess.ID, "", data); err != nil {
		t.Fatal(err)
	}

	appCtx := &config.AppContext{ProductSlug: "demo", FeatureSlug: "auth"}
	msgs := buildStartupBriefing(ctx(), app.store, appCtx)
	if len(msgs) == 0 {
		t.Fatal("expected at least one message")
	}
	content := msgs[0].Content
	if !strings.Contains(content, "Auth") {
		t.Errorf("expected feature name in briefing, got: %s", content)
	}
	if !strings.Contains(content, "in progress") {
		t.Errorf("expected feature status in briefing, got: %s", content)
	}
}

func TestExtractLastExchange(t *testing.T) {
	msgs := []ai.Message{
		{Role: "user", Content: "first user message"},
		{Role: "assistant", Content: "first assistant reply"},
		{Role: "user", Content: "second user message"},
		{Role: "assistant", Content: "second assistant reply"},
	}
	u, a := extractLastExchange(msgs)
	if u != "second user message" {
		t.Errorf("expected last user message, got %q", u)
	}
	if a != "second assistant reply" {
		t.Errorf("expected last assistant message, got %q", a)
	}
}

func TestExtractLastExchange_Empty(t *testing.T) {
	u, a := extractLastExchange(nil)
	if u != "" || a != "" {
		t.Errorf("expected empty, got %q %q", u, a)
	}
}

func TestExtractLastExchange_OnlyUser(t *testing.T) {
	msgs := []ai.Message{
		{Role: "user", Content: "hello"},
	}
	u, a := extractLastExchange(msgs)
	if u != "hello" {
		t.Errorf("expected user message, got %q", u)
	}
	if a != "" {
		t.Errorf("expected empty assistant, got %q", a)
	}
}

func TestExtractLastExchange_OnlyAssistant(t *testing.T) {
	msgs := []ai.Message{
		{Role: "assistant", Content: "hi there"},
	}
	u, a := extractLastExchange(msgs)
	if u != "" {
		t.Errorf("expected empty user, got %q", u)
	}
	if a != "hi there" {
		t.Errorf("expected assistant message, got %q", a)
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("hello", 10); got != "hello" {
		t.Errorf("expected 'hello', got %q", got)
	}
	if got := truncate("hello world", 5); got != "hello..." {
		t.Errorf("expected 'hello...', got %q", got)
	}
}

func TestTruncate_Unicode(t *testing.T) {
	// 5 runes, not 5 bytes.
	if got := truncate("日本語テスト", 5); got != "日本語テス..." {
		t.Errorf("expected 5-rune truncation, got %q", got)
	}
	if got := truncate("café", 10); got != "café" {
		t.Errorf("expected no truncation, got %q", got)
	}
}

func TestTimeAgo(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{30 * time.Second, "just now"},
		{5 * time.Minute, "5 minutes ago"},
		{1 * time.Minute, "1 minute ago"},
		{3 * time.Hour, "3 hours ago"},
		{1 * time.Hour, "1 hour ago"},
		{2 * 24 * time.Hour, "2 days ago"},
		{1 * 24 * time.Hour, "1 day ago"},
		{31 * 24 * time.Hour, "1 month ago"},
		{60 * 24 * time.Hour, "2 months ago"},
	}
	for _, tt := range tests {
		got := timeAgo(tt.d)
		if got != tt.want {
			t.Errorf("timeAgo(%v) = %q, want %q", tt.d, got, tt.want)
		}
	}
}

func TestBuildResumeGapMessage(t *testing.T) {
	tests := []struct {
		gap       time.Duration
		wantEmpty bool
		contains  string
	}{
		{30 * time.Minute, true, ""},
		{1 * time.Hour, false, "brief reminder"},
		{3 * time.Hour, false, "brief reminder"},
		{5 * 24 * time.Hour, false, "brief reminder"},
		{7 * 24 * time.Hour, false, "thorough recap"},
		{14 * 24 * time.Hour, false, "thorough recap"},
		{60 * 24 * time.Hour, false, "thorough recap"},
	}
	for _, tt := range tests {
		t.Run(tt.gap.String(), func(t *testing.T) {
			got := buildResumeGapMessage(tt.gap)
			if tt.wantEmpty && got != "" {
				t.Errorf("expected empty, got %q", got)
			}
			if !tt.wantEmpty && got == "" {
				t.Error("expected non-empty message")
			}
			if tt.contains != "" && !strings.Contains(got, tt.contains) {
				t.Errorf("expected %q in message, got %q", tt.contains, got)
			}
		})
	}
}

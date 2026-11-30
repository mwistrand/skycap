package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mwistrand/skycap/ai"
	"github.com/mwistrand/skycap/config"
	"github.com/mwistrand/skycap/db"
)

// stubProvider is a no-op ai.Provider used to drive applyCommandResult's
// StreamRequest branch in tests without hitting a real API.
type stubProvider struct{}

func (stubProvider) Complete(context.Context, ai.CompletionRequest) (string, error) {
	return "", nil
}
func (stubProvider) Stream(context.Context, ai.CompletionRequest) (<-chan ai.StreamChunk, error) {
	ch := make(chan ai.StreamChunk)
	close(ch)
	return ch, nil
}
func (stubProvider) StreamWithRetry(ctx context.Context, req ai.CompletionRequest) (<-chan ai.StreamChunk, error) {
	return stubProvider{}.Stream(ctx, req)
}
func (stubProvider) Validate(context.Context) error                     { return nil }
func (stubProvider) ListModels(context.Context) ([]ai.ModelInfo, error) { return nil, nil }

func ctx() context.Context { return context.Background() }

func newTestApp(t *testing.T) *App {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	database, err := db.OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	if err := db.Migrate(database); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	store := db.NewSQLiteStore(database)
	appCtx := &config.AppContext{}

	// Pass nil for globalCfg to prevent AI client creation from picking up
	// API keys from env/keychain. Tests can set app.globalCfg and app.aiClient
	// explicitly if needed.
	app := NewApp(context.Background(), appCtx, store, nil, nil)
	app.width = 80
	app.height = 24
	app.layout()
	return app
}

func TestParseCommand(t *testing.T) {
	app := newTestApp(t)

	tests := []struct {
		input     string
		isCommand bool
	}{
		{"/product list", true},
		{"/generate deep-dive authentication", true},
		{"hello world", false},
		{"/help", true},
		{"just text", false},
	}

	for _, tt := range tests {
		_, handled := app.tryDispatchCommand(tt.input)
		if handled != tt.isCommand {
			t.Errorf("tryDispatchCommand(%q): handled = %v, want %v", tt.input, handled, tt.isCommand)
		}
	}
}

// TestSplitCommandArgs verifies quoted args survive tokenisation so
// `/product new "Foo Bar"` produces a single Name argument instead of
// leaking literal quote characters to handlers.
func TestSplitCommandArgs(t *testing.T) {
	tests := []struct {
		input string
		want  []string
	}{
		{`/product list`, []string{"/product", "list"}},
		{`/product new "Foo Bar"`, []string{"/product", "new", "Foo Bar"}},
		{`/feature new "Auth Flow" with-options`, []string{"/feature", "new", "Auth Flow", "with-options"}},
		{`/generate deep-dive "edge cases"`, []string{"/generate", "deep-dive", "edge cases"}},
		// Unterminated quote: take the rest as one arg rather than reject.
		{`/x "still typing`, []string{"/x", "still typing"}},
		// Tabs and runs of whitespace collapse outside quotes.
		{"  /x\t\ta\t b", []string{"/x", "a", "b"}},
		// An empty quoted token is preserved as an empty arg.
		{`/x "" foo`, []string{"/x", "", "foo"}},
		// Quotes glued to a word toggle quoting in place rather than split.
		{`/x a"b c"d`, []string{"/x", "ab cd"}},
		// Empty input.
		{"", nil},
	}
	for _, tt := range tests {
		got := splitCommandArgs(tt.input)
		if !equalStringSlices(got, tt.want) {
			t.Errorf("splitCommandArgs(%q) = %#v, want %#v", tt.input, got, tt.want)
		}
	}
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestProductListEmpty(t *testing.T) {
	app := newTestApp(t)

	result, handled := app.tryDispatchCommand("/product list")
	if !handled {
		t.Fatal("expected command to be handled")
	}
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if len(result.ChatMessages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(result.ChatMessages))
	}
	if result.ChatMessages[0].Content != "No products yet. Run /product new <name> to create one." {
		t.Errorf("unexpected message: %q", result.ChatMessages[0].Content)
	}
}

func TestProductListWithProducts(t *testing.T) {
	app := newTestApp(t)

	if _, err := app.store.CreateProduct(ctx(), "alpha", "Alpha", ""); err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}
	if _, err := app.store.CreateProduct(ctx(), "beta", "Beta", ""); err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}

	result, _ := app.tryDispatchCommand("/product list")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	msg := result.ChatMessages[0].Content
	if !strings.Contains(msg, "Alpha") || !strings.Contains(msg, "Beta") {
		t.Errorf("expected both products in output: %q", msg)
	}
}

func TestProductOpen(t *testing.T) {
	app := newTestApp(t)

	if _, err := app.store.CreateProduct(ctx(), "skycap", "Skycap", ""); err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}

	result, _ := app.tryDispatchCommand("/product open skycap")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if result.SetProduct == nil || *result.SetProduct != "skycap" {
		t.Error("expected SetProduct = 'skycap'")
	}
}

func TestProductOpenNotFound(t *testing.T) {
	app := newTestApp(t)

	result, _ := app.tryDispatchCommand("/product open nonexistent")
	if result.Err == nil {
		t.Fatal("expected error for nonexistent product")
	}
}

func TestProductSelectionSurvivesRestart(t *testing.T) {
	for _, command := range []string{"/product open selected", "/product new Selected"} {
		t.Run(command, func(t *testing.T) {
			t.Chdir(t.TempDir())
			app := newTestApp(t)
			if _, err := app.store.CreateProduct(ctx(), "default", "Default", ""); err != nil {
				t.Fatal(err)
			}
			if command == "/product open selected" {
				if _, err := app.store.CreateProduct(ctx(), "selected", "Selected", ""); err != nil {
					t.Fatal(err)
				}
			}
			if err := config.WriteProjectConfig(".", &config.ProjectConfig{Product: "default"}); err != nil {
				t.Fatal(err)
			}
			initial, err := config.ResolveContext()
			if err != nil {
				t.Fatal(err)
			}
			app.ctx = initial
			if initial.ProductSlug != "default" {
				t.Fatalf("initial product = %q, want default", initial.ProductSlug)
			}

			result, _ := app.tryDispatchCommand(command)
			if result.Err != nil {
				t.Fatal(result.Err)
			}
			app.applyCommandResult(result)

			restored, err := config.ResolveContext()
			if err != nil {
				t.Fatal(err)
			}
			if restored.ProductSlug != "selected" {
				t.Fatalf("restored product = %q, want selected", restored.ProductSlug)
			}
			reopened := NewApp(ctx(), restored, app.store, nil, nil)
			if reopened.contextBar.productName != "Selected" {
				t.Errorf("displayed product = %q, want Selected", reopened.contextBar.productName)
			}
		})
	}
}

func TestFeatureRequiresProduct(t *testing.T) {
	app := newTestApp(t)

	result, _ := app.tryDispatchCommand("/feature list")
	if result.Err == nil {
		t.Fatal("expected error when no product active")
	}
}

func TestFeatureListWithProduct(t *testing.T) {
	app := newTestApp(t)

	p, err := app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	if err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}
	app.ctx.ProductSlug = "skycap"
	if _, err := app.store.CreateFeature(ctx(), p.ID, "auth", "Auth", ""); err != nil {
		t.Fatalf("CreateFeature: %v", err)
	}

	result, _ := app.tryDispatchCommand("/feature list")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if !strings.Contains(result.ChatMessages[0].Content, "Auth") {
		t.Errorf("expected 'Auth' in output: %q", result.ChatMessages[0].Content)
	}
}

func TestFeatureOpen(t *testing.T) {
	app := newTestApp(t)

	p, err := app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	if err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}
	app.ctx.ProductSlug = "skycap"
	if _, err := app.store.CreateFeature(ctx(), p.ID, "auth", "Auth", ""); err != nil {
		t.Fatalf("CreateFeature: %v", err)
	}

	result, _ := app.tryDispatchCommand("/feature open auth")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if result.SetFeature == nil || *result.SetFeature != "auth" {
		t.Error("expected SetFeature = 'auth'")
	}
}

func TestStatusRequiresProduct(t *testing.T) {
	app := newTestApp(t)

	result, _ := app.tryDispatchCommand("/status")
	if result.Err == nil {
		t.Fatal("expected error when no product active")
	}
}

func TestStatusOutput(t *testing.T) {
	app := newTestApp(t)

	if _, err := app.store.CreateProduct(ctx(), "skycap", "Skycap", ""); err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}
	app.ctx.ProductSlug = "skycap"

	result, _ := app.tryDispatchCommand("/status")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	msg := result.ChatMessages[0].Content
	if !strings.Contains(msg, "Skycap") {
		t.Errorf("expected 'Skycap' in status output: %q", msg)
	}
	if !strings.Contains(msg, "Product intake") {
		t.Errorf("expected 'Product intake' in status output: %q", msg)
	}
	if !strings.Contains(msg, "Artifacts") {
		t.Errorf("expected 'Artifacts' in status output: %q", msg)
	}
	if !strings.Contains(msg, "Suggested next step") {
		t.Errorf("expected 'Suggested next step' in status output: %q", msg)
	}
}

func TestUnknownCommand(t *testing.T) {
	app := newTestApp(t)

	result, handled := app.tryDispatchCommand("/foobar")
	if !handled {
		t.Fatal("expected command to be handled (as unknown)")
	}
	if result.Err == nil {
		t.Fatal("expected error for unknown command")
	}
}

func TestHelpCommand(t *testing.T) {
	app := newTestApp(t)

	result, _ := app.tryDispatchCommand("/help")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if !strings.Contains(result.ChatMessages[0].Content, "/product") {
		t.Error("help output should mention /product")
	}
}

func TestClearCommand(t *testing.T) {
	app := newTestApp(t)

	app.chatView.AddMessage(ChatMessage{Role: RoleUser, Content: "hello"})
	result, handled := app.tryDispatchCommand("/clear")
	if !handled {
		t.Fatal("expected command to be handled")
	}
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	// After clear, messages should be empty.
	if len(app.chatView.messages) != 0 {
		t.Errorf("expected 0 messages after clear, got %d", len(app.chatView.messages))
	}
}

func TestExitCommand(t *testing.T) {
	app := newTestApp(t)

	result, handled := app.tryDispatchCommand("/exit")
	if !handled {
		t.Fatal("expected command to be handled")
	}
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if !result.Quit {
		t.Error("expected Quit = true")
	}
}

func TestInitWithActiveProduct(t *testing.T) {
	app := newTestApp(t)

	if _, err := app.store.CreateProduct(ctx(), "skycap", "Skycap", ""); err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}
	app.ctx.ProductSlug = "skycap"

	dir := t.TempDir()
	t.Chdir(dir)

	result, handled := app.tryDispatchCommand("/init")
	if !handled {
		t.Fatal("expected command to be handled")
	}
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}

	if _, err := os.Stat(filepath.Join(dir, ".skycaprc")); err != nil {
		t.Fatalf(".skycaprc not created: %v", err)
	}
}

func TestInitWithExplicitSlug(t *testing.T) {
	app := newTestApp(t)
	app.globalCfg = &config.GlobalConfig{Defaults: config.DefaultsConfig{OutputDir: t.TempDir()}}

	if _, err := app.store.CreateProduct(ctx(), "myapp", "My App", ""); err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}

	dir := t.TempDir()
	t.Chdir(dir)

	result, handled := app.tryDispatchCommand("/init myapp")
	if !handled {
		t.Fatal("expected command to be handled")
	}
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}

	cfg, _, err := config.FindProjectConfig(dir)
	if err != nil {
		t.Fatalf("FindProjectConfig: %v", err)
	}
	if cfg == nil {
		t.Fatal("expected .skycaprc to exist")
	}
	if app.projectCfg == nil || *app.projectCfg != *cfg {
		t.Fatalf("active config after /init: %+v, want %+v", app.projectCfg, cfg)
	}
	if cfg.Product != "myapp" {
		t.Errorf("Product = %q, want %q", cfg.Product, "myapp")
	}
	if cfg.Output.Docs != "" || cfg.Output.Stories != "" {
		t.Fatalf("/init should inherit output defaults: %+v", cfg.Output)
	}
}

func TestInitAlreadyInitialized(t *testing.T) {
	app := newTestApp(t)

	if _, err := app.store.CreateProduct(ctx(), "existing", "Existing", ""); err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}

	dir := t.TempDir()
	t.Chdir(dir)

	if err := config.WriteProjectConfig(dir, &config.ProjectConfig{Product: "existing"}); err != nil {
		t.Fatalf("WriteProjectConfig: %v", err)
	}

	result, _ := app.tryDispatchCommand("/init")
	if result.Err == nil {
		t.Fatal("expected error for already-initialized directory")
	}
}

func TestInitAfterReset(t *testing.T) {
	app := newTestApp(t)

	dir := t.TempDir()
	t.Chdir(dir)

	// Write a .skycaprc referencing a product that doesn't exist (simulates post-reset).
	if err := config.WriteProjectConfig(dir, &config.ProjectConfig{Product: "deleted-product"}); err != nil {
		t.Fatalf("WriteProjectConfig: %v", err)
	}

	// Create a new product to init with.
	app.store.CreateProduct(ctx(), "newapp", "New App", "")

	result, _ := app.tryDispatchCommand("/init newapp")
	if result.Err != nil {
		t.Fatalf("expected re-init to succeed after reset, got: %v", result.Err)
	}

	cfg, _, err := config.FindProjectConfig(dir)
	if err != nil {
		t.Fatalf("FindProjectConfig: %v", err)
	}
	if cfg == nil {
		t.Fatal("expected .skycaprc to exist")
	}
	if cfg.Product != "newapp" {
		t.Errorf("Product = %q, want %q", cfg.Product, "newapp")
	}
}

func TestInitNoProduct(t *testing.T) {
	app := newTestApp(t)

	result, _ := app.tryDispatchCommand("/init")
	if result.Err == nil {
		t.Fatal("expected error when no product active and no slug provided")
	}
}

func TestInitCreatesProduct(t *testing.T) {
	app := newTestApp(t)

	dir := t.TempDir()
	t.Chdir(dir)

	result, _ := app.tryDispatchCommand("/init My New App")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}

	// Product should be created with the slugified name.
	p, err := app.store.GetProduct(ctx(), "my-new-app")
	if err != nil {
		t.Fatalf("GetProduct: %v", err)
	}
	if p == nil {
		t.Fatal("expected product to be auto-created")
	}
	if p.Name != "My New App" {
		t.Errorf("Name = %q, want %q", p.Name, "My New App")
	}

	// .skycaprc should reference the slug.
	cfg, _, err := config.FindProjectConfig(dir)
	if err != nil {
		t.Fatalf("FindProjectConfig: %v", err)
	}
	if cfg.Product != "my-new-app" {
		t.Errorf("Product = %q, want %q", cfg.Product, "my-new-app")
	}

	// Context should be set.
	if result.SetProduct == nil || *result.SetProduct != "my-new-app" {
		t.Error("expected product context to be set")
	}
}

func TestSessionStart(t *testing.T) {
	app := newTestApp(t)

	if _, err := app.store.CreateProduct(ctx(), "skycap", "Skycap", ""); err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}
	app.ctx.ProductSlug = "skycap"

	result, _ := app.tryDispatchCommand("/session start")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if app.session == nil {
		t.Error("expected session to be created")
	}
	if app.dbSession == nil {
		t.Error("expected DB session to be created")
	}
}

func TestSessionCheckpoint(t *testing.T) {
	app := newTestApp(t)

	p, _ := app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	app.ctx.ProductSlug = "skycap"

	// Start a session first.
	app.tryDispatchCommand("/session start")

	// Add some messages to the session.
	app.session.AddUser("hello")
	app.session.AddAssistant("hi there")

	result, _ := app.tryDispatchCommand("/session checkpoint midpoint")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if !strings.Contains(result.ChatMessages[0].Content, "Checkpoint saved") {
		t.Errorf("unexpected message: %q", result.ChatMessages[0].Content)
	}

	// Verify checkpoint exists in DB.
	sessions, _ := app.store.ListSessions(ctx(), p.ID, nil)
	if len(sessions) == 0 {
		t.Fatal("expected at least one session")
	}
	cp, _ := app.store.GetLatestCheckpoint(ctx(), sessions[0].ID)
	if cp == nil {
		t.Fatal("expected checkpoint to exist")
	}
	if !cp.Note.Valid || cp.Note.String != "midpoint" {
		t.Errorf("note = %v, want 'midpoint'", cp.Note)
	}
}

func TestSessionReset(t *testing.T) {
	app := newTestApp(t)

	app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	app.ctx.ProductSlug = "skycap"

	app.tryDispatchCommand("/session start")
	if app.session == nil {
		t.Fatal("expected session")
	}

	result, _ := app.tryDispatchCommand("/session reset")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if app.session != nil {
		t.Error("expected session to be nil after reset")
	}
}

func TestSessionRequiresProduct(t *testing.T) {
	app := newTestApp(t)

	result, _ := app.tryDispatchCommand("/session start")
	if result.Err == nil {
		t.Fatal("expected error when no product active")
	}
}

func TestProductNew(t *testing.T) {
	app := newTestApp(t)

	result, _ := app.tryDispatchCommand("/product new MyApp")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if result.SetProduct == nil {
		t.Fatal("expected SetProduct")
	}
	if !strings.Contains(result.ChatMessages[0].Content, "Created product") {
		t.Errorf("unexpected message: %q", result.ChatMessages[0].Content)
	}
	if app.session == nil {
		t.Error("expected intake session to be started")
	}
	if result.StreamRequest == nil {
		t.Fatal("expected StreamRequest for auto-streaming opening")
	}
	// The seeded message should reference the product name.
	if len(app.session.Messages) == 0 {
		t.Fatal("expected session to have a seeded user message")
	}
	if !strings.Contains(app.session.Messages[0].Content, "MyApp") {
		t.Errorf("seeded message should contain product name, got: %q", app.session.Messages[0].Content)
	}
}

func TestFeatureNew(t *testing.T) {
	app := newTestApp(t)

	p, _ := app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	app.ctx.ProductSlug = "skycap"
	_ = p

	result, _ := app.tryDispatchCommand("/feature new Auth Flow")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if result.SetFeature == nil {
		t.Fatal("expected SetFeature")
	}
	if !strings.Contains(result.ChatMessages[0].Content, "Created feature") {
		t.Errorf("unexpected message: %q", result.ChatMessages[0].Content)
	}
}

func TestProductNewRequiresName(t *testing.T) {
	app := newTestApp(t)
	result, _ := app.tryDispatchCommand("/product new")
	if result.Err == nil {
		t.Fatal("expected error when no name given")
	}
}

func TestSessionResumeNoSessions(t *testing.T) {
	app := newTestApp(t)
	app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	app.ctx.ProductSlug = "skycap"

	result, _ := app.tryDispatchCommand("/session resume")
	if result.Err == nil {
		t.Fatal("expected error when no sessions exist")
	}
}

func TestSessionCheckpointWithoutSession(t *testing.T) {
	app := newTestApp(t)
	app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	app.ctx.ProductSlug = "skycap"

	result, _ := app.tryDispatchCommand("/session checkpoint")
	if result.Err == nil {
		t.Fatal("expected error when no active session")
	}
}

func TestResetAllRequiresConfirm(t *testing.T) {
	app := newTestApp(t)
	app.store.CreateProduct(ctx(), "skycap", "Skycap", "")

	result, _ := app.tryDispatchCommand("/reset")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	msg := result.ChatMessages[0].Content
	if !strings.Contains(msg, "WARNING") {
		t.Errorf("expected warning, got: %q", msg)
	}
	if !strings.Contains(msg, "/reset confirm") {
		t.Errorf("expected confirm instruction, got: %q", msg)
	}

	// Data should still exist.
	products, _ := app.store.ListProducts(ctx())
	if len(products) != 1 {
		t.Errorf("products = %d, want 1 (should not delete without confirm)", len(products))
	}
}

func TestResetAllConfirmed(t *testing.T) {
	app := newTestApp(t)
	app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	app.store.CreateProduct(ctx(), "other", "Other", "")
	app.ctx.ProductSlug = "skycap"

	result, _ := app.tryDispatchCommand("/reset confirm")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if !strings.Contains(result.ChatMessages[0].Content, "Deleted all data") {
		t.Errorf("unexpected message: %q", result.ChatMessages[0].Content)
	}

	products, _ := app.store.ListProducts(ctx())
	if len(products) != 0 {
		t.Errorf("products = %d, want 0", len(products))
	}

	// Context should be cleared.
	if result.SetProduct == nil || *result.SetProduct != "" {
		t.Error("expected product context to be cleared")
	}
}

func TestResetProductRequiresConfirm(t *testing.T) {
	app := newTestApp(t)
	app.store.CreateProduct(ctx(), "skycap", "Skycap", "")

	result, _ := app.tryDispatchCommand("/reset skycap")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	msg := result.ChatMessages[0].Content
	if !strings.Contains(msg, "WARNING") {
		t.Errorf("expected warning, got: %q", msg)
	}
	if !strings.Contains(msg, "/reset skycap confirm") {
		t.Errorf("expected confirm instruction, got: %q", msg)
	}
}

func TestResetProductConfirmed(t *testing.T) {
	app := newTestApp(t)
	app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	app.store.CreateProduct(ctx(), "other", "Other", "")
	app.ctx.ProductSlug = "skycap"

	result, _ := app.tryDispatchCommand("/reset skycap confirm")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if !strings.Contains(result.ChatMessages[0].Content, "Deleted product") {
		t.Errorf("unexpected message: %q", result.ChatMessages[0].Content)
	}

	// Skycap deleted, Other still exists.
	products, _ := app.store.ListProducts(ctx())
	if len(products) != 1 {
		t.Fatalf("products = %d, want 1", len(products))
	}
	if products[0].Slug != "other" {
		t.Errorf("remaining = %q, want %q", products[0].Slug, "other")
	}
}

func TestResetProductNotFound(t *testing.T) {
	app := newTestApp(t)

	result, _ := app.tryDispatchCommand("/reset nonexistent confirm")
	if result.Err == nil {
		t.Fatal("expected error for nonexistent product")
	}
}

func TestResetFeatureRequiresConfirm(t *testing.T) {
	app := newTestApp(t)
	p, _ := app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	app.store.CreateFeature(ctx(), p.ID, "auth", "Auth", "")

	result, _ := app.tryDispatchCommand("/reset skycap auth")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	msg := result.ChatMessages[0].Content
	if !strings.Contains(msg, "WARNING") {
		t.Errorf("expected warning, got: %q", msg)
	}
	if !strings.Contains(msg, "/reset skycap auth confirm") {
		t.Errorf("expected confirm instruction, got: %q", msg)
	}
}

func TestResetFeatureConfirmed(t *testing.T) {
	app := newTestApp(t)
	p, _ := app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	app.store.CreateFeature(ctx(), p.ID, "auth", "Auth", "")
	app.ctx.ProductSlug = "skycap"
	app.ctx.FeatureSlug = "auth"

	result, _ := app.tryDispatchCommand("/reset skycap auth confirm")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if !strings.Contains(result.ChatMessages[0].Content, "Deleted feature") {
		t.Errorf("unexpected message: %q", result.ChatMessages[0].Content)
	}

	// Feature deleted, product still exists.
	prod, _ := app.store.GetProduct(ctx(), "skycap")
	if prod == nil {
		t.Error("expected product to still exist")
	}
	features, _ := app.store.ListFeatures(ctx(), p.ID)
	if len(features) != 0 {
		t.Errorf("features = %d, want 0", len(features))
	}

	// Feature context should be cleared.
	if result.SetFeature == nil || *result.SetFeature != "" {
		t.Error("expected feature context to be cleared")
	}
}

func TestResetEmptyDatabase(t *testing.T) {
	app := newTestApp(t)

	result, _ := app.tryDispatchCommand("/reset")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if !strings.Contains(result.ChatMessages[0].Content, "Nothing to reset") {
		t.Errorf("unexpected message: %q", result.ChatMessages[0].Content)
	}
}

func TestProviderNoArgs(t *testing.T) {
	app := newTestApp(t)
	app.globalCfg = &config.GlobalConfig{}
	app.globalCfg.Anthropic.APIKey = "test-key"

	result, handled := app.tryDispatchCommand("/provider")
	if !handled {
		t.Fatal("expected command to be handled")
	}
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	msg := result.ChatMessages[0].Content
	if !strings.Contains(msg, "anthropic") {
		t.Errorf("expected anthropic in output: %q", msg)
	}
	if !strings.Contains(msg, "codex") {
		t.Errorf("expected codex in output: %q", msg)
	}
}

func TestProviderUnknown(t *testing.T) {
	app := newTestApp(t)
	app.globalCfg = &config.GlobalConfig{}

	result, _ := app.tryDispatchCommand("/provider foobar")
	if result.Err == nil {
		t.Fatal("expected error for unknown provider")
	}
	if !strings.Contains(result.Err.Error(), "unknown provider") {
		t.Errorf("unexpected error: %v", result.Err)
	}
}

func TestProviderNoAPIKey(t *testing.T) {
	t.Setenv("SKYCAP_GEMINI_API_KEY", "")

	app := newTestApp(t)
	app.globalCfg = &config.GlobalConfig{}

	result, _ := app.tryDispatchCommand("/provider gemini")
	if result.Err == nil {
		t.Fatal("expected error for missing API key")
	}
	if !strings.Contains(result.Err.Error(), "no API key") {
		t.Errorf("unexpected error: %v", result.Err)
	}
}

func TestProviderSwitchWithDefaultModel(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	app := newTestApp(t)
	app.globalCfg = &config.GlobalConfig{}
	app.globalCfg.Codex.Model = "codex-test-model"

	result, _ := app.tryDispatchCommand("/provider codex")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if app.activeProvider != "codex" {
		t.Errorf("activeProvider = %q, want codex", app.activeProvider)
	}
	if app.activeModel != "codex-test-model" {
		t.Errorf("activeModel = %q, want codex-test-model", app.activeModel)
	}
	if !strings.Contains(result.ChatMessages[0].Content, "codex-test-model") {
		t.Errorf("expected model in message: %q", result.ChatMessages[0].Content)
	}
}

func TestProviderSwitchWithoutDefaultModel(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	app := newTestApp(t)
	app.globalCfg = &config.GlobalConfig{}
	// No default model for Codex.

	result, _ := app.tryDispatchCommand("/provider codex")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if app.activeProvider != "codex" {
		t.Errorf("activeProvider = %q, want codex", app.activeProvider)
	}
	if app.activeModel != "" {
		t.Errorf("activeModel = %q, want empty (should trigger model picker)", app.activeModel)
	}
	if result.Cmd == nil {
		t.Error("expected Cmd to be set (for fetching models)")
	}
}

func TestProviderSwitchOllama(t *testing.T) {
	app := newTestApp(t)
	app.globalCfg = &config.GlobalConfig{}
	app.globalCfg.Ollama.Model = "llama3.2"

	result, _ := app.tryDispatchCommand("/provider ollama")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if app.activeProvider != "ollama" {
		t.Errorf("activeProvider = %q, want ollama", app.activeProvider)
	}
	if app.activeModel != "llama3.2" {
		t.Errorf("activeModel = %q, want llama3.2", app.activeModel)
	}
}

func TestProviderNoConfig(t *testing.T) {
	app := newTestApp(t)
	app.globalCfg = nil

	result, _ := app.tryDispatchCommand("/provider codex")
	if result.Err == nil {
		t.Fatal("expected error when no global config")
	}
}

func TestSessionList(t *testing.T) {
	app := newTestApp(t)

	p, err := app.store.CreateProduct(ctx(), "demo", "Demo", "")
	if err != nil {
		t.Fatal(err)
	}
	app.ctx.ProductSlug = "demo"

	// Create two sessions with checkpoints.
	s1, _ := app.store.CreateSession(ctx(), p.ID, nil, "intake")
	msgs1, _ := json.Marshal([]map[string]string{
		{"role": "user", "content": "hello"},
		{"role": "assistant", "content": "hi"},
	})
	app.store.SaveCheckpoint(ctx(), s1.ID, "", msgs1)

	s2, _ := app.store.CreateSession(ctx(), p.ID, nil, "intake")
	msgs2, _ := json.Marshal([]map[string]string{
		{"role": "user", "content": "one"},
	})
	app.store.SaveCheckpoint(ctx(), s2.ID, "", msgs2)

	result, _ := app.tryDispatchCommand("/session list")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	content := result.ChatMessages[0].Content
	if !strings.Contains(content, "Sessions for Demo") {
		t.Errorf("expected header, got: %s", content)
	}
	if !strings.Contains(content, "1.") || !strings.Contains(content, "2.") {
		t.Errorf("expected numbered list, got: %s", content)
	}
}

func TestSessionListEmpty(t *testing.T) {
	app := newTestApp(t)

	if _, err := app.store.CreateProduct(ctx(), "demo", "Demo", ""); err != nil {
		t.Fatal(err)
	}
	app.ctx.ProductSlug = "demo"

	result, _ := app.tryDispatchCommand("/session list")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if !strings.Contains(result.ChatMessages[0].Content, "No sessions") {
		t.Errorf("expected empty message, got: %s", result.ChatMessages[0].Content)
	}
}

func TestSessionResumeByIndex(t *testing.T) {
	app := newTestApp(t)

	p, err := app.store.CreateProduct(ctx(), "demo", "Demo", "")
	if err != nil {
		t.Fatal(err)
	}
	app.ctx.ProductSlug = "demo"

	// Create two sessions.
	s1, _ := app.store.CreateSession(ctx(), p.ID, nil, "intake")
	msgs1, _ := json.Marshal([]map[string]string{
		{"role": "user", "content": "first session"},
		{"role": "assistant", "content": "ok"},
	})
	app.store.SaveCheckpoint(ctx(), s1.ID, "", msgs1)

	s2, _ := app.store.CreateSession(ctx(), p.ID, nil, "intake")
	msgs2, _ := json.Marshal([]map[string]string{
		{"role": "user", "content": "second session"},
		{"role": "assistant", "content": "got it"},
	})
	app.store.SaveCheckpoint(ctx(), s2.ID, "", msgs2)

	// Resume session #2 (which is s1 since list is ordered by last_active DESC).
	result, _ := app.tryDispatchCommand("/session resume 2")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if !strings.Contains(result.ChatMessages[0].Content, "Resumed from checkpoint") {
		t.Errorf("expected resume message, got: %s", result.ChatMessages[0].Content)
	}
}

func TestSessionResumeByIndexOutOfRange(t *testing.T) {
	app := newTestApp(t)

	p, err := app.store.CreateProduct(ctx(), "demo", "Demo", "")
	if err != nil {
		t.Fatal(err)
	}
	app.ctx.ProductSlug = "demo"
	app.store.CreateSession(ctx(), p.ID, nil, "intake")

	result, _ := app.tryDispatchCommand("/session resume 99")
	if result.Err == nil {
		t.Fatal("expected error for out-of-range index")
	}
}

func TestSessionDeleteConfirm(t *testing.T) {
	app := newTestApp(t)

	p, err := app.store.CreateProduct(ctx(), "demo", "Demo", "")
	if err != nil {
		t.Fatal(err)
	}
	app.ctx.ProductSlug = "demo"

	s, _ := app.store.CreateSession(ctx(), p.ID, nil, "intake")
	msgs, _ := json.Marshal([]map[string]string{
		{"role": "user", "content": "test"},
	})
	app.store.SaveCheckpoint(ctx(), s.ID, "", msgs)

	// First call should show confirmation prompt.
	result, _ := app.tryDispatchCommand("/session delete 1")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if !strings.Contains(result.ChatMessages[0].Content, "confirm") {
		t.Errorf("expected confirmation prompt, got: %s", result.ChatMessages[0].Content)
	}

	// Second call with confirm should delete.
	result, _ = app.tryDispatchCommand("/session delete 1 confirm")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if !strings.Contains(result.ChatMessages[0].Content, "Deleted") {
		t.Errorf("expected deletion confirmation, got: %s", result.ChatMessages[0].Content)
	}

	// Verify session is gone.
	sessions, _ := app.store.ListSessionsWithSummary(ctx(), p.ID)
	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions, got %d", len(sessions))
	}
}

func TestSessionDeleteClearsActiveSession(t *testing.T) {
	app := newTestApp(t)

	p, err := app.store.CreateProduct(ctx(), "demo", "Demo", "")
	if err != nil {
		t.Fatal(err)
	}
	app.ctx.ProductSlug = "demo"

	s, _ := app.store.CreateSession(ctx(), p.ID, nil, "intake")
	msgs, _ := json.Marshal([]map[string]string{
		{"role": "user", "content": "test"},
	})
	app.store.SaveCheckpoint(ctx(), s.ID, "", msgs)

	// Set as active session.
	app.dbSession = s

	result, _ := app.tryDispatchCommand("/session delete 1 confirm")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}

	if app.dbSession != nil {
		t.Error("expected active session to be cleared after deletion")
	}
}

func TestSessionDeleteNoIndex(t *testing.T) {
	app := newTestApp(t)

	if _, err := app.store.CreateProduct(ctx(), "demo", "Demo", ""); err != nil {
		t.Fatal(err)
	}
	app.ctx.ProductSlug = "demo"

	result, _ := app.tryDispatchCommand("/session delete")
	if result.Err == nil {
		t.Fatal("expected error for missing index")
	}
	if !strings.Contains(result.Err.Error(), "usage") {
		t.Errorf("expected usage message, got: %v", result.Err)
	}
}

func TestSessionDeleteOutOfRange(t *testing.T) {
	app := newTestApp(t)

	p, err := app.store.CreateProduct(ctx(), "demo", "Demo", "")
	if err != nil {
		t.Fatal(err)
	}
	app.ctx.ProductSlug = "demo"
	app.store.CreateSession(ctx(), p.ID, nil, "intake")

	result, _ := app.tryDispatchCommand("/session delete 99")
	if result.Err == nil {
		t.Fatal("expected error for out-of-range index")
	}
}

func TestSessionDeleteInvalidIndex(t *testing.T) {
	app := newTestApp(t)

	if _, err := app.store.CreateProduct(ctx(), "demo", "Demo", ""); err != nil {
		t.Fatal(err)
	}
	app.ctx.ProductSlug = "demo"

	result, _ := app.tryDispatchCommand("/session delete abc")
	if result.Err == nil {
		t.Fatal("expected error for non-numeric index")
	}
	if !strings.Contains(result.Err.Error(), "invalid session index") {
		t.Errorf("expected invalid index message, got: %v", result.Err)
	}
}

func TestSessionListWithFeature(t *testing.T) {
	app := newTestApp(t)

	p, err := app.store.CreateProduct(ctx(), "demo", "Demo", "")
	if err != nil {
		t.Fatal(err)
	}
	app.ctx.ProductSlug = "demo"

	f, _ := app.store.CreateFeature(ctx(), p.ID, "auth", "Auth", "")
	fid := f.ID
	app.store.CreateSession(ctx(), p.ID, &fid, "intake")

	result, _ := app.tryDispatchCommand("/session list")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if !strings.Contains(result.ChatMessages[0].Content, "Auth") {
		t.Errorf("expected feature name in output, got: %s", result.ChatMessages[0].Content)
	}
}

func TestSessionRecapCached(t *testing.T) {
	app := newTestApp(t)

	p, err := app.store.CreateProduct(ctx(), "demo", "Demo", "")
	if err != nil {
		t.Fatal(err)
	}
	app.ctx.ProductSlug = "demo"

	sess, _ := app.store.CreateSession(ctx(), p.ID, nil, "intake")
	msgs, _ := json.Marshal([]map[string]string{
		{"role": "user", "content": "hello"},
		{"role": "assistant", "content": "hi there"},
	})
	cp, _ := app.store.SaveCheckpoint(ctx(), sess.ID, "", msgs)

	// Pre-populate the cached summary.
	app.store.UpdateCheckpointSummary(ctx(), cp.ID, "This is a cached recap about task management.")

	app.dbSession = sess

	app.activeModel = "test-model"

	result, _ := app.tryDispatchCommand("/session recap")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	content := result.ChatMessages[0].Content
	if !strings.Contains(content, "Session recap") {
		t.Errorf("expected 'Session recap' header, got: %s", content)
	}
	if !strings.Contains(content, "cached recap") {
		t.Errorf("expected cached summary content, got: %s", content)
	}
}

func TestSessionRecapNoProvider(t *testing.T) {
	app := newTestApp(t)

	p, err := app.store.CreateProduct(ctx(), "demo", "Demo", "")
	if err != nil {
		t.Fatal(err)
	}
	app.ctx.ProductSlug = "demo"
	sess, _ := app.store.CreateSession(ctx(), p.ID, nil, "intake")
	msgs, _ := json.Marshal([]map[string]string{{"role": "user", "content": "hi"}})
	app.store.SaveCheckpoint(ctx(), sess.ID, "", msgs)

	result, _ := app.tryDispatchCommand("/session recap")
	if result.Err == nil {
		t.Fatal("expected error when no AI provider configured")
	}
	if !strings.Contains(result.Err.Error(), "no AI provider") {
		t.Errorf("expected provider error, got: %v", result.Err)
	}
}

func TestSessionRecapByIndex(t *testing.T) {
	app := newTestApp(t)

	p, err := app.store.CreateProduct(ctx(), "demo", "Demo", "")
	if err != nil {
		t.Fatal(err)
	}
	app.ctx.ProductSlug = "demo"
	app.activeModel = "test-model"

	// Create two sessions.
	s1, _ := app.store.CreateSession(ctx(), p.ID, nil, "intake")
	msgs1, _ := json.Marshal([]map[string]string{{"role": "user", "content": "first"}})
	cp1, _ := app.store.SaveCheckpoint(ctx(), s1.ID, "", msgs1)
	app.store.UpdateCheckpointSummary(ctx(), cp1.ID, "First session summary.")

	s2, _ := app.store.CreateSession(ctx(), p.ID, nil, "intake")
	msgs2, _ := json.Marshal([]map[string]string{{"role": "user", "content": "second"}})
	cp, _ := app.store.SaveCheckpoint(ctx(), s2.ID, "", msgs2)
	app.store.UpdateCheckpointSummary(ctx(), cp.ID, "Second session summary.")

	// Index 2 is s1 (list is ordered by last_active DESC).
	result, _ := app.tryDispatchCommand("/session recap 2")
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	content := result.ChatMessages[0].Content
	if !strings.Contains(content, "First session summary") {
		t.Errorf("expected first session summary, got: %s", content)
	}
}

func TestSessionRecapUsesSelectedFeatureContext(t *testing.T) {
	app := newTestApp(t)
	p, err := app.store.CreateProduct(ctx(), "demo", "Demo", "")
	if err != nil {
		t.Fatal(err)
	}
	exportFeature, _ := app.store.CreateFeature(ctx(), p.ID, "export", "Export", "")
	authFeature, _ := app.store.CreateFeature(ctx(), p.ID, "auth", "Auth", "")
	app.ctx.ProductSlug = "demo"
	app.ctx.FeatureSlug = authFeature.Slug
	if _, err := app.store.SetNextAction(ctx(), p.ID, exportFeature.ID, "Interview exporters", "team lead", time.Now().Add(time.Hour), "Test export demand"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.SetNextAction(ctx(), p.ID, authFeature.ID, "Check SSO errors", "team lead", time.Now().Add(time.Hour), "Verify login flow"); err != nil {
		t.Fatal(err)
	}
	exportID := exportFeature.ID
	exportSession, _ := app.store.CreateSession(ctx(), p.ID, &exportID, "research")
	exportMessages, _ := json.Marshal([]map[string]string{{"role": "user", "content": "export"}})
	exportCheckpoint, _ := app.store.SaveCheckpoint(ctx(), exportSession.ID, "", exportMessages)
	app.store.UpdateCheckpointSummary(ctx(), exportCheckpoint.ID, "Export session summary.")
	authID := authFeature.ID
	authSession, _ := app.store.CreateSession(ctx(), p.ID, &authID, "intake")
	authMessages, _ := json.Marshal([]map[string]string{{"role": "user", "content": "auth"}})
	authCheckpoint, _ := app.store.SaveCheckpoint(ctx(), authSession.ID, "", authMessages)
	app.store.UpdateCheckpointSummary(ctx(), authCheckpoint.ID, "Auth session summary.")

	summaries, err := app.store.ListSessionsWithSummary(ctx(), p.ID)
	if err != nil {
		t.Fatal(err)
	}
	exportIndex := 0
	for i, summary := range summaries {
		if summary.FeatureID.Valid && summary.FeatureID.String == exportFeature.ID {
			exportIndex = i + 1
		}
	}
	if exportIndex == 0 {
		t.Fatal("export session was not listed")
	}
	result, _ := app.tryDispatchCommand(fmt.Sprintf("/session recap %d", exportIndex))
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	content := result.ChatMessages[0].Content
	if !strings.Contains(content, "Interview exporters") || strings.Contains(content, "Check SSO errors") {
		t.Fatalf("recap context = %s", content)
	}

	// Repeat through the asynchronous path, which must carry the same session identity.
	asyncSession, _ := app.store.CreateSession(ctx(), p.ID, &exportID, "research")
	asyncMessages, _ := json.Marshal([]map[string]string{{"role": "user", "content": "async export"}})
	app.store.SaveCheckpoint(ctx(), asyncSession.ID, "", asyncMessages)
	summaries, _ = app.store.ListSessionsWithSummary(ctx(), p.ID)
	asyncIndex := 0
	for i, summary := range summaries {
		if summary.ID == asyncSession.ID {
			asyncIndex = i + 1
		}
	}
	provider := &reasoningProvider{}
	app.aiClient = provider
	app.activeModel = "test-model"
	app.activeReasoningEffort = "high"
	result, _ = app.tryDispatchCommand(fmt.Sprintf("/session recap %d", asyncIndex))
	if result.Err != nil || result.Cmd == nil {
		t.Fatalf("async recap result = %+v, err = %v", result, result.Err)
	}
	msg, ok := result.Cmd().(RecapLoadedMsg)
	if !ok || msg.FeatureID != exportFeature.ID {
		t.Fatalf("recap message = %+v, ok = %v", msg, ok)
	}
	if provider.request.ReasoningEffort != "high" {
		t.Fatalf("recap effort = %q, want high", provider.request.ReasoningEffort)
	}
}

func TestSessionRecapInvalidIndex(t *testing.T) {
	app := newTestApp(t)

	if _, err := app.store.CreateProduct(ctx(), "demo", "Demo", ""); err != nil {
		t.Fatal(err)
	}
	app.ctx.ProductSlug = "demo"
	app.activeModel = "test-model"

	result, _ := app.tryDispatchCommand("/session recap abc")
	if result.Err == nil {
		t.Fatal("expected error for non-numeric index")
	}
	if !strings.Contains(result.Err.Error(), "invalid session index") {
		t.Errorf("expected invalid index error, got: %v", result.Err)
	}
}

func TestSessionRecapOutOfRange(t *testing.T) {
	app := newTestApp(t)

	p, err := app.store.CreateProduct(ctx(), "demo", "Demo", "")
	if err != nil {
		t.Fatal(err)
	}
	app.ctx.ProductSlug = "demo"
	app.activeModel = "test-model"

	s, _ := app.store.CreateSession(ctx(), p.ID, nil, "intake")
	msgs, _ := json.Marshal([]map[string]string{{"role": "user", "content": "hi"}})
	cp, _ := app.store.SaveCheckpoint(ctx(), s.ID, "", msgs)
	app.store.UpdateCheckpointSummary(ctx(), cp.ID, "Summary.")

	result, _ := app.tryDispatchCommand("/session recap 99")
	if result.Err == nil {
		t.Fatal("expected error for out-of-range index")
	}
	if !strings.Contains(result.Err.Error(), "out of range") {
		t.Errorf("expected out of range error, got: %v", result.Err)
	}
}

func TestSessionRecapNoCheckpoint(t *testing.T) {
	app := newTestApp(t)

	p, err := app.store.CreateProduct(ctx(), "demo", "Demo", "")
	if err != nil {
		t.Fatal(err)
	}
	app.ctx.ProductSlug = "demo"
	app.activeModel = "test-model"

	sess, _ := app.store.CreateSession(ctx(), p.ID, nil, "intake")
	app.dbSession = sess

	result, _ := app.tryDispatchCommand("/session recap")
	if result.Err == nil {
		t.Fatal("expected error for session with no checkpoints")
	}
	if !strings.Contains(result.Err.Error(), "no checkpoints") {
		t.Errorf("expected no checkpoints error, got: %v", result.Err)
	}
}

// TestApplyCommandResult_StreamAndContextBothApplied guards a regression:
// /product new returns a CommandResult with both SetProduct AND
// StreamRequest. A prior applyCommandResult ordering returned early on
// StreamRequest and silently dropped SetProduct, so the intake tool
// callbacks fired against an empty a.ctx.ProductSlug and every intake
// update was discarded.
func TestApplyCommandResult_StreamAndContextBothApplied(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	app := newTestApp(t)
	app.aiClient = stubProvider{}
	app.activeModel = "stub-model"

	result, handled := app.tryDispatchCommand("/product new MyApp")
	if !handled {
		t.Fatal("expected /product new to be handled")
	}
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	if result.SetProduct == nil {
		t.Fatal("expected SetProduct in result")
	}
	if result.StreamRequest == nil {
		t.Fatal("expected StreamRequest in result (this test only exercises the dual-effect path)")
	}

	app.applyCommandResult(result)

	if app.ctx.ProductSlug != "myapp" {
		t.Errorf("ProductSlug = %q, want %q — SetProduct was dropped when StreamRequest was also set", app.ctx.ProductSlug, "myapp")
	}
}

// TestAutoCheckpointCmd_RunsAsyncAndReturnsResult guards C2: the
// auto-checkpoint write used to run inline on the Bubble Tea Update
// goroutine, freezing the TUI for the duration of a slow fsync. The
// helper must now return a tea.Cmd that performs the I/O off-loop and
// surfaces success/failure via checkpointSavedMsg.
func TestAutoCheckpointCmd_RunsAsyncAndReturnsResult(t *testing.T) {
	app := newTestApp(t)

	p, _ := app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	app.ctx.ProductSlug = "skycap"
	sess, err := app.store.CreateSession(ctx(), p.ID, nil, "intake")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	app.dbSession = sess
	app.session = &ai.ConversationSession{
		SystemPrompt: "test",
		Messages:     []ai.Message{{Role: "user", Content: "hi"}},
	}

	cmd := app.autoCheckpointCmd()
	if cmd == nil {
		t.Fatal("autoCheckpointCmd returned nil despite session+dbSession being set")
	}
	out, ok := cmd().(checkpointSavedMsg)
	if !ok {
		t.Fatalf("cmd returned %T, want checkpointSavedMsg", cmd())
	}
	if out.err != nil {
		t.Fatalf("checkpoint save returned error: %v", out.err)
	}

	cp, err := app.store.GetLatestCheckpoint(ctx(), sess.ID)
	if err != nil {
		t.Fatalf("GetLatestCheckpoint: %v", err)
	}
	if cp == nil {
		t.Fatal("expected a checkpoint row after the cmd ran")
	}
}

// TestProcessIntakeToolUseCmd_RunsAsyncAndReturnsResult guards the same
// principle for the intake-tool merge. Previously the 2 reads + 1 write
// per tool call ran inline on every conversation turn that emitted one.
func TestProcessIntakeToolUseCmd_RunsAsyncAndReturnsResult(t *testing.T) {
	app := newTestApp(t)
	app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	app.ctx.ProductSlug = "skycap"

	// A non-completing update: one field set, others still missing.
	toolInput := `{"problem_statement": "P"}`
	cmd := app.processIntakeToolUseCmd(toolInput)
	if cmd == nil {
		t.Fatal("processIntakeToolUseCmd returned nil despite valid preconditions")
	}
	out, ok := cmd().(intakeToolProcessedMsg)
	if !ok {
		t.Fatalf("cmd returned %T, want intakeToolProcessedMsg", cmd())
	}
	if out.err != nil {
		t.Fatalf("intake processing returned error: %v", out.err)
	}
	if out.justCompleted {
		t.Error("justCompleted = true on a partial update")
	}

	// Confirm the write actually landed.
	p, _ := app.store.GetProduct(ctx(), "skycap")
	if !strings.Contains(string(p.IntakeData), `"problem_statement":"P"`) {
		t.Errorf("intake_data not persisted; got %s", string(p.IntakeData))
	}
}

// TestCompleteGenerationCmd_RunsAsyncAndReturnsResult guards the same
// for /generate artifact writes — used to run filesystem fsync + DB
// write inline on every completed generation.
func TestCompleteGenerationCmd_RunsAsyncAndReturnsResult(t *testing.T) {
	app := newTestApp(t)
	p, _ := app.store.CreateProduct(ctx(), "skycap", "Skycap", "")
	app.ctx.ProductSlug = "skycap"

	tmp := t.TempDir()
	app.generation = &GenerationMeta{
		ArtifactType: "prd",
		BasePath:     tmp,
		Directory:    testOutput(t, tmp),
		RelativePath: "product.prd.md",
		Title:        "PRD",
		ProductID:    p.ID,
	}

	cmd := app.completeGenerationCmd("# PRD\n\nhello")
	if cmd == nil {
		t.Fatal("completeGenerationCmd returned nil")
	}
	out, ok := cmd().(generationCompletedMsg)
	if !ok {
		t.Fatalf("cmd returned %T, want generationCompletedMsg", cmd())
	}
	if out.failedAt != "" || out.err != nil {
		t.Fatalf("generation failed: stage=%q err=%v", out.failedAt, out.err)
	}
	if out.wordCount == 0 {
		t.Error("wordCount should be > 0 for non-empty content")
	}

	// File and DB row both present.
	if _, err := os.Stat(filepath.Join(tmp, "product.prd.md")); err != nil {
		t.Errorf("artifact file not written: %v", err)
	}
	arts, _ := app.store.ListArtifacts(ctx(), p.ID, nil)
	if len(arts) != 1 || arts[0].Type != "prd" {
		t.Errorf("expected 1 prd artifact, got %d (%+v)", len(arts), arts)
	}
}

func TestCompleteGenerationCmdPersistsDraftStatus(t *testing.T) {
	app := newTestApp(t)
	p, _ := app.store.CreateProduct(ctx(), "skycap", "Skycap", "")

	app.generation = &GenerationMeta{
		ArtifactType: "stories",
		Directory:    testOutput(t, t.TempDir()),
		RelativePath: "features/auth/stories.draft.md",
		Title:        "Draft Stories",
		Draft:        true,
		ProductID:    p.ID,
	}

	cmd := app.completeGenerationCmd("## Story: As a user, I want a draft")
	if cmd == nil {
		t.Fatal("completeGenerationCmd returned nil")
	}
	if msg, ok := cmd().(generationCompletedMsg); !ok || msg.err != nil || msg.failedAt != "" {
		t.Fatalf("draft generation failed: %+v", msg)
	}

	artifacts, err := app.store.ListArtifacts(ctx(), p.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(artifacts) != 1 || !artifacts[0].Draft {
		t.Fatalf("artifacts = %+v, want one draft artifact", artifacts)
	}
}

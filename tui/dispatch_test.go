package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mwistrand/skycap/config"
	"github.com/mwistrand/skycap/db"
)

func ctx() context.Context { return context.Background() }

func newTestApp(t *testing.T) *App {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	if err := db.Migrate(database); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	store := db.NewSQLiteStore(database)
	appCtx := &config.AppContext{}

	app := NewApp(appCtx, store, &config.GlobalConfig{}, nil)
	app.width = 80
	app.height = 24
	app.layout()
	return &app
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
	if !strings.Contains(msg, "Sessions") {
		t.Errorf("expected 'Sessions' in status output: %q", msg)
	}
	if !strings.Contains(msg, "Artifacts") {
		t.Errorf("expected 'Artifacts' in status output: %q", msg)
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
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("Chdir: %v", err)
	}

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

	if _, err := app.store.CreateProduct(ctx(), "myapp", "My App", ""); err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}

	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("Chdir: %v", err)
	}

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
	if cfg.Product != "myapp" {
		t.Errorf("Product = %q, want %q", cfg.Product, "myapp")
	}
}

func TestInitAlreadyInitialized(t *testing.T) {
	app := newTestApp(t)

	if _, err := app.store.CreateProduct(ctx(), "skycap", "Skycap", ""); err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}
	app.ctx.ProductSlug = "skycap"

	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("Chdir: %v", err)
	}

	if err := config.WriteProjectConfig(dir, &config.ProjectConfig{Product: "existing"}); err != nil {
		t.Fatalf("WriteProjectConfig: %v", err)
	}

	result, _ := app.tryDispatchCommand("/init")
	if result.Err == nil {
		t.Fatal("expected error for already-initialized directory")
	}
}

func TestInitNoProduct(t *testing.T) {
	app := newTestApp(t)

	result, _ := app.tryDispatchCommand("/init")
	if result.Err == nil {
		t.Fatal("expected error when no product active and no slug provided")
	}
}

func TestInitProductNotFound(t *testing.T) {
	app := newTestApp(t)

	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("Chdir: %v", err)
	}

	result, _ := app.tryDispatchCommand("/init nonexistent")
	if result.Err == nil {
		t.Fatal("expected error for nonexistent product")
	}
}


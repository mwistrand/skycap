package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadGlobalDefault(t *testing.T) {
	dir := t.TempDir()

	cfg, err := loadGlobalFrom(dir)
	if err != nil {
		t.Fatalf("loadGlobalFrom: %v", err)
	}

	if cfg.Defaults.Model != "" {
		t.Errorf("Model = %q, want empty (no default model — user must select one)", cfg.Defaults.Model)
	}
	if cfg.Defaults.OutputDir != "~/Documents/skycap" {
		t.Errorf("OutputDir = %q, want %q", cfg.Defaults.OutputDir, "~/Documents/skycap")
	}
	if cfg.Anthropic.APIKey != "" {
		t.Errorf("APIKey = %q, want empty", cfg.Anthropic.APIKey)
	}
}

func TestSaveAndLoadGlobal(t *testing.T) {
	dir := t.TempDir()

	cfg, _ := loadGlobalFrom(dir)
	cfg.Anthropic.APIKey = "sk-ant-test123"
	cfg.Defaults.Model = "claude-sonnet-4-6"
	cfg.Defaults.OutputDir = "/custom/path"

	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Verify file exists.
	if _, err := os.Stat(filepath.Join(dir, "config.toml")); err != nil {
		t.Fatalf("config file not found: %v", err)
	}

	// Load it back.
	loaded, err := loadGlobalFrom(dir)
	if err != nil {
		t.Fatalf("loadGlobalFrom: %v", err)
	}

	if loaded.Anthropic.APIKey != "sk-ant-test123" {
		t.Errorf("APIKey = %q, want %q", loaded.Anthropic.APIKey, "sk-ant-test123")
	}
	if loaded.Defaults.Model != "claude-sonnet-4-6" {
		t.Errorf("Model = %q, want %q", loaded.Defaults.Model, "claude-sonnet-4-6")
	}
	if loaded.Defaults.OutputDir != "/custom/path" {
		t.Errorf("OutputDir = %q, want %q", loaded.Defaults.OutputDir, "/custom/path")
	}
}

func TestResolveAPIKeyEnvVar(t *testing.T) {
	dir := t.TempDir()

	cfg, _ := loadGlobalFrom(dir)
	cfg.Anthropic.APIKey = "from-file"

	// Env var takes precedence.
	t.Setenv("SKYCAP_ANTHROPIC_API_KEY", "from-env")

	if got := cfg.ResolveAPIKey(); got != "from-env" {
		t.Errorf("ResolveAPIKey = %q, want %q", got, "from-env")
	}
}

func TestJiraConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()

	cfg, _ := loadGlobalFrom(dir)
	cfg.Integrations.Jira = JiraConfig{
		BaseURL:  "https://myorg.atlassian.net",
		APIToken: "secret-token",
		Email:    "dev@myorg.com",
	}

	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	loaded, err := loadGlobalFrom(dir)
	if err != nil {
		t.Fatalf("loadGlobalFrom: %v", err)
	}

	if loaded.Integrations.Jira.BaseURL != "https://myorg.atlassian.net" {
		t.Errorf("BaseURL = %q", loaded.Integrations.Jira.BaseURL)
	}
	if loaded.Integrations.Jira.APIToken != "secret-token" {
		t.Errorf("APIToken = %q", loaded.Integrations.Jira.APIToken)
	}
	if loaded.Integrations.Jira.Email != "dev@myorg.com" {
		t.Errorf("Email = %q", loaded.Integrations.Jira.Email)
	}
}

func TestResolveProviderDefault(t *testing.T) {
	dir := t.TempDir()
	cfg, _ := loadGlobalFrom(dir)

	if got := cfg.ResolveProvider(); got != "anthropic" {
		t.Errorf("ResolveProvider = %q, want anthropic", got)
	}
}

func TestResolveProviderFromConfig(t *testing.T) {
	dir := t.TempDir()
	cfg, _ := loadGlobalFrom(dir)
	cfg.Defaults.Provider = "openai"

	if got := cfg.ResolveProvider(); got != "openai" {
		t.Errorf("ResolveProvider = %q, want openai", got)
	}
}

func TestResolveProviderEnvVar(t *testing.T) {
	dir := t.TempDir()
	cfg, _ := loadGlobalFrom(dir)
	cfg.Defaults.Provider = "anthropic"

	t.Setenv("SKYCAP_PROVIDER", "openai")
	if got := cfg.ResolveProvider(); got != "openai" {
		t.Errorf("ResolveProvider = %q, want openai (env var should take precedence)", got)
	}
}

func TestResolveOpenAIAPIKey(t *testing.T) {
	dir := t.TempDir()
	cfg, _ := loadGlobalFrom(dir)
	cfg.OpenAI.APIKey = "sk-from-file"

	if got := cfg.ResolveOpenAIAPIKey(); got != "sk-from-file" {
		t.Errorf("ResolveOpenAIAPIKey = %q, want sk-from-file", got)
	}

	t.Setenv("SKYCAP_OPENAI_API_KEY", "sk-from-env")
	if got := cfg.ResolveOpenAIAPIKey(); got != "sk-from-env" {
		t.Errorf("ResolveOpenAIAPIKey = %q, want sk-from-env", got)
	}
}

func TestOpenAIConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfg, _ := loadGlobalFrom(dir)
	cfg.Defaults.Provider = "openai"
	cfg.Defaults.Model = "gpt-4o"
	cfg.OpenAI.APIKey = "sk-test-openai"

	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	loaded, err := loadGlobalFrom(dir)
	if err != nil {
		t.Fatalf("loadGlobalFrom: %v", err)
	}

	if loaded.Defaults.Provider != "openai" {
		t.Errorf("Provider = %q, want openai", loaded.Defaults.Provider)
	}
	if loaded.OpenAI.APIKey != "sk-test-openai" {
		t.Errorf("OpenAI.APIKey = %q, want sk-test-openai", loaded.OpenAI.APIKey)
	}
}

func TestResolveGeminiAPIKey(t *testing.T) {
	dir := t.TempDir()
	cfg, _ := loadGlobalFrom(dir)
	cfg.Gemini.APIKey = "gem-from-file"

	if got := cfg.ResolveGeminiAPIKey(); got != "gem-from-file" {
		t.Errorf("ResolveGeminiAPIKey = %q, want gem-from-file", got)
	}

	t.Setenv("SKYCAP_GEMINI_API_KEY", "gem-from-env")
	if got := cfg.ResolveGeminiAPIKey(); got != "gem-from-env" {
		t.Errorf("ResolveGeminiAPIKey = %q, want gem-from-env", got)
	}
}

func TestResolveOllamaBaseURL(t *testing.T) {
	dir := t.TempDir()
	cfg, _ := loadGlobalFrom(dir)

	// Default value.
	if got := cfg.ResolveOllamaBaseURL(); got != "http://localhost:11434" {
		t.Errorf("ResolveOllamaBaseURL = %q, want http://localhost:11434", got)
	}

	// Config file value.
	cfg.Ollama.BaseURL = "http://myserver:11434"
	if got := cfg.ResolveOllamaBaseURL(); got != "http://myserver:11434" {
		t.Errorf("ResolveOllamaBaseURL = %q, want http://myserver:11434", got)
	}

	// Env var takes precedence.
	t.Setenv("SKYCAP_OLLAMA_BASE_URL", "http://envserver:11434")
	if got := cfg.ResolveOllamaBaseURL(); got != "http://envserver:11434" {
		t.Errorf("ResolveOllamaBaseURL = %q, want http://envserver:11434", got)
	}
}

func TestGeminiConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfg, _ := loadGlobalFrom(dir)
	cfg.Defaults.Provider = "gemini"
	cfg.Defaults.Model = "gemini-2.5-flash"
	cfg.Gemini.APIKey = "gem-test-key"

	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	loaded, err := loadGlobalFrom(dir)
	if err != nil {
		t.Fatalf("loadGlobalFrom: %v", err)
	}

	if loaded.Defaults.Provider != "gemini" {
		t.Errorf("Provider = %q, want gemini", loaded.Defaults.Provider)
	}
	if loaded.Gemini.APIKey != "gem-test-key" {
		t.Errorf("Gemini.APIKey = %q, want gem-test-key", loaded.Gemini.APIKey)
	}
}

func TestOllamaConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfg, _ := loadGlobalFrom(dir)
	cfg.Defaults.Provider = "ollama"
	cfg.Defaults.Model = "llama3.2"
	cfg.Ollama.BaseURL = "http://myserver:11434"

	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	loaded, err := loadGlobalFrom(dir)
	if err != nil {
		t.Fatalf("loadGlobalFrom: %v", err)
	}

	if loaded.Defaults.Provider != "ollama" {
		t.Errorf("Provider = %q, want ollama", loaded.Defaults.Provider)
	}
	if loaded.Ollama.BaseURL != "http://myserver:11434" {
		t.Errorf("Ollama.BaseURL = %q, want http://myserver:11434", loaded.Ollama.BaseURL)
	}
}

func TestResolveAPIKeyFallsBackToFile(t *testing.T) {
	dir := t.TempDir()

	cfg, _ := loadGlobalFrom(dir)
	cfg.Anthropic.APIKey = "from-file"

	// Ensure env var is not set.
	t.Setenv("SKYCAP_ANTHROPIC_API_KEY", "")

	if got := cfg.ResolveAPIKey(); got != "from-file" {
		t.Errorf("ResolveAPIKey = %q, want %q", got, "from-file")
	}
}

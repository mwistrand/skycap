package config

import (
	"os"
	"path/filepath"
	"runtime"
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

func TestProviderReasoningEffortConfig(t *testing.T) {
	dir := t.TempDir()
	contents := `[defaults]
provider = "codex"
model = "default-model"

[anthropic]
model = "claude-test"
reasoning_effort = "max"

[codex]
reasoning_effort = "xhigh"

[gemini]
model = "gemini-test"
reasoning_effort = "low"

[ollama]
model = "local-test"
reasoning_effort = "custom"
`
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadGlobalFrom(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, roundTrip := range []bool{false, true} {
		if roundTrip {
			if err := cfg.Save(); err != nil {
				t.Fatal(err)
			}
			cfg, err = loadGlobalFrom(dir)
			if err != nil {
				t.Fatal(err)
			}
		}
		for provider, want := range map[string]string{"anthropic": "max", "codex": "xhigh", "gemini": "low", "ollama": "custom", "unknown": ""} {
			if got := cfg.ResolveReasoningEffortForProvider(provider); got != want {
				t.Errorf("roundTrip=%t provider=%s effort=%q, want %q", roundTrip, provider, got, want)
			}
		}
		if got := cfg.ResolveModelForProvider("codex"); got != "default-model" {
			t.Errorf("model = %q, want default-model", got)
		}
	}
}

func TestMissingReasoningEffortConfigUsesProviderDefault(t *testing.T) {
	cfg, err := loadGlobalFrom(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, provider := range SupportedProviders() {
		if got := cfg.ResolveReasoningEffortForProvider(provider); got != "" {
			t.Errorf("%s effort = %q, want empty", provider, got)
		}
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
	cfg.Defaults.Provider = "codex"

	if got := cfg.ResolveProvider(); got != "codex" {
		t.Errorf("ResolveProvider = %q, want codex", got)
	}
}

func TestResolveProviderEnvVar(t *testing.T) {
	dir := t.TempDir()
	cfg, _ := loadGlobalFrom(dir)
	cfg.Defaults.Provider = "anthropic"

	t.Setenv("SKYCAP_PROVIDER", "codex")
	if got := cfg.ResolveProvider(); got != "codex" {
		t.Errorf("ResolveProvider = %q, want codex (env var should take precedence)", got)
	}
}

func TestCodexConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfg, _ := loadGlobalFrom(dir)
	cfg.Defaults.Provider = "codex"
	cfg.Codex.Model = "codex-test"
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadGlobalFrom(dir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ResolveProvider() != "codex" || loaded.Codex.Model != "codex-test" {
		t.Fatalf("unexpected config: %+v", loaded)
	}
	if got := loaded.ResolveAPIKeyForProvider("codex"); got != "" {
		t.Fatalf("Codex must not use an API key: %q", got)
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

func TestSupportedProviders(t *testing.T) {
	providers := SupportedProviders()
	if len(providers) != 4 {
		t.Fatalf("expected 4 providers, got %d", len(providers))
	}
	expected := map[string]bool{"anthropic": true, "codex": true, "gemini": true, "ollama": true}
	for _, p := range providers {
		if !expected[p] {
			t.Errorf("unexpected provider: %q", p)
		}
	}
}

func TestResolveAPIKeyForProvider(t *testing.T) {
	dir := t.TempDir()
	cfg, _ := loadGlobalFrom(dir)
	cfg.Anthropic.APIKey = "ant-key"
	cfg.Gemini.APIKey = "gem-key"

	tests := []struct {
		provider string
		want     string
	}{
		{"anthropic", "ant-key"},
		{"codex", ""},
		{"gemini", "gem-key"},
		{"ollama", ""},
		{"unknown", ""},
	}

	for _, tt := range tests {
		if got := cfg.ResolveAPIKeyForProvider(tt.provider); got != tt.want {
			t.Errorf("ResolveAPIKeyForProvider(%q) = %q, want %q", tt.provider, got, tt.want)
		}
	}
}

func TestResolveModelForProvider(t *testing.T) {
	dir := t.TempDir()
	cfg, _ := loadGlobalFrom(dir)
	cfg.Defaults.Provider = "anthropic"
	cfg.Defaults.Model = "claude-sonnet-4-6"
	cfg.Anthropic.Model = "claude-opus-4-6"
	cfg.Codex.Model = "codex-test"

	// Per-provider model takes precedence.
	if got := cfg.ResolveModelForProvider("anthropic"); got != "claude-opus-4-6" {
		t.Errorf("anthropic model = %q, want claude-opus-4-6", got)
	}
	if got := cfg.ResolveModelForProvider("codex"); got != "codex-test" {
		t.Errorf("codex model = %q, want codex-test", got)
	}

	// Gemini has no per-provider model and is not the default provider.
	if got := cfg.ResolveModelForProvider("gemini"); got != "" {
		t.Errorf("gemini model = %q, want empty", got)
	}

	// Ollama has no per-provider model and is not the default provider.
	if got := cfg.ResolveModelForProvider("ollama"); got != "" {
		t.Errorf("ollama model = %q, want empty", got)
	}
}

func TestResolveModelForProviderFallsBackToDefault(t *testing.T) {
	dir := t.TempDir()
	cfg, _ := loadGlobalFrom(dir)
	cfg.Defaults.Provider = "codex"
	cfg.Defaults.Model = "codex-small"

	// Codex is the default provider with no per-provider model; should fall back.
	if got := cfg.ResolveModelForProvider("codex"); got != "codex-small" {
		t.Errorf("codex model = %q, want codex-small (fallback to defaults.model)", got)
	}

	// Anthropic is NOT the default provider; should not fall back.
	if got := cfg.ResolveModelForProvider("anthropic"); got != "" {
		t.Errorf("anthropic model = %q, want empty (not default provider)", got)
	}
}

func TestResolveModelForProviderUnknown(t *testing.T) {
	dir := t.TempDir()
	cfg, _ := loadGlobalFrom(dir)
	cfg.Defaults.Model = "some-model"

	if got := cfg.ResolveModelForProvider("unknown"); got != "" {
		t.Errorf("ResolveModelForProvider(unknown) = %q, want empty", got)
	}
}

func TestPerProviderModelRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfg, _ := loadGlobalFrom(dir)
	cfg.Anthropic.Model = "claude-opus-4-6"
	cfg.Codex.Model = "codex-test"
	cfg.Gemini.Model = "gemini-2.5-pro"
	cfg.Ollama.Model = "llama3.2"

	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	loaded, err := loadGlobalFrom(dir)
	if err != nil {
		t.Fatalf("loadGlobalFrom: %v", err)
	}

	if loaded.Anthropic.Model != "claude-opus-4-6" {
		t.Errorf("Anthropic.Model = %q", loaded.Anthropic.Model)
	}
	if loaded.Codex.Model != "codex-test" {
		t.Errorf("Codex.Model = %q", loaded.Codex.Model)
	}
	if loaded.Gemini.Model != "gemini-2.5-pro" {
		t.Errorf("Gemini.Model = %q", loaded.Gemini.Model)
	}
	if loaded.Ollama.Model != "llama3.2" {
		t.Errorf("Ollama.Model = %q", loaded.Ollama.Model)
	}
}

func TestResolveStorageBackendDefault(t *testing.T) {
	dir := t.TempDir()
	cfg, _ := loadGlobalFrom(dir)

	if got := cfg.ResolveStorageBackend(); got != "sqlcipher" {
		t.Errorf("ResolveStorageBackend = %q, want sqlcipher", got)
	}
}

func TestResolveStorageBackendFromConfig(t *testing.T) {
	dir := t.TempDir()
	cfg, _ := loadGlobalFrom(dir)
	cfg.Storage.Backend = "sqlite"

	if got := cfg.ResolveStorageBackend(); got != "sqlite" {
		t.Errorf("ResolveStorageBackend = %q, want sqlite", got)
	}
}

func TestResolveStorageBackendEnvVar(t *testing.T) {
	dir := t.TempDir()
	cfg, _ := loadGlobalFrom(dir)
	cfg.Storage.Backend = "sqlcipher"

	t.Setenv("SKYCAP_STORAGE_BACKEND", "sqlite")
	if got := cfg.ResolveStorageBackend(); got != "sqlite" {
		t.Errorf("ResolveStorageBackend = %q, want sqlite (env var should win)", got)
	}
}

func TestResolveStorageBackendNormalizes(t *testing.T) {
	dir := t.TempDir()
	cfg, _ := loadGlobalFrom(dir)

	cases := []struct{ in, want string }{
		{"  SQLite  ", "sqlite"},
		{"SQLCIPHER", "sqlcipher"},
		{"\tsqlite\n", "sqlite"},
	}
	for _, tc := range cases {
		cfg.Storage.Backend = tc.in
		if got := cfg.ResolveStorageBackend(); got != tc.want {
			t.Errorf("ResolveStorageBackend(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestLegacySecretPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permissions")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[anthropic]\napi_key='example'\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadGlobalFrom(dir)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("config must be private: %v, %v", info, err)
		}
		if i == 0 {
			if err := cfg.Save(); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestConfigPermissionsBeforeDecoding(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix access modes")
	}
	for _, tc := range []struct {
		name, content string
		malformed     bool
	}{
		{"legacy", "[openai]\napi_key='legacy'", false},
		{"malformed", "[anthropic]\napi_key='example'\n[broken", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.toml")
			if err := os.WriteFile(path, []byte(tc.content), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, 0640); err != nil {
				t.Fatal(err)
			}
			if _, err := loadGlobalFrom(dir); (err != nil) != tc.malformed {
				t.Fatalf("load: %v", err)
			}
			if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
				t.Fatalf("permissions: %v, %v", info, err)
			}
		})
	}
}

func TestSavePreservesDanglingGlobalConfigLink(t *testing.T) {
	dir := t.TempDir()
	cfg, err := loadGlobalFrom(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("dotfiles.toml", cfg.Path()); err != nil {
		t.Skip(err)
	}
	if _, err := loadGlobalFrom(dir); err == nil {
		t.Fatal("treated a dangling config link as absent")
	}
	if err := cfg.Save(); err == nil {
		t.Fatal("saved over a dangling config link")
	}
	if target, err := os.Readlink(cfg.Path()); err != nil || target != "dotfiles.toml" {
		t.Fatalf("config link: %q, %v", target, err)
	}
}

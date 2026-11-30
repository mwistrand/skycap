package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/BurntSushi/toml"
)

// GlobalConfig represents the global skycap configuration file.
type GlobalConfig struct {
	Anthropic    AnthropicConfig    `toml:"anthropic"`
	Codex        CodexConfig        `toml:"codex"`
	Gemini       GeminiConfig       `toml:"gemini"`
	Ollama       OllamaConfig       `toml:"ollama"`
	Defaults     DefaultsConfig     `toml:"defaults"`
	Storage      StorageConfig      `toml:"storage"`
	Integrations IntegrationsConfig `toml:"integrations"`

	// path is the resolved file path, set after Load.
	path string
}

// StorageConfig controls which database backend Skycap uses for its
// local data store. Default is "sqlcipher" (encrypted at rest); set to
// "sqlite" to opt out of encryption.
type StorageConfig struct {
	Backend string `toml:"backend"`
}

// AnthropicConfig holds Anthropic API credentials. APIKey is a legacy
// on-disk fallback only — new keys live in the OS keychain via
// WriteSecret. omitempty so cleared values disappear from the file
// after migration rather than lingering as `api_key = ""`.
type AnthropicConfig struct {
	APIKey          string `toml:"api_key,omitempty"`
	Model           string `toml:"model,omitempty"`
	ReasoningEffort string `toml:"reasoning_effort,omitempty"`
}

// CodexConfig holds Codex defaults; Codex manages its own credentials.
type CodexConfig struct {
	Model           string `toml:"model,omitempty"`
	ReasoningEffort string `toml:"reasoning_effort,omitempty"`
}

// DefaultsConfig holds default preferences for new projects.
type DefaultsConfig struct {
	Provider  string `toml:"provider"`
	Model     string `toml:"model"`
	OutputDir string `toml:"output_dir"`
}

// GeminiConfig holds Google Gemini API credentials. See AnthropicConfig
// for the keychain migration policy on APIKey.
type GeminiConfig struct {
	APIKey          string `toml:"api_key,omitempty"`
	Model           string `toml:"model,omitempty"`
	ReasoningEffort string `toml:"reasoning_effort,omitempty"`
}

// OllamaConfig holds Ollama connection settings.
type OllamaConfig struct {
	BaseURL         string `toml:"base_url"`
	Model           string `toml:"model,omitempty"`
	ReasoningEffort string `toml:"reasoning_effort,omitempty"`
}

// IntegrationsConfig holds third-party integration credentials.
type IntegrationsConfig struct {
	Jira JiraConfig `toml:"jira"`
}

// JiraConfig holds Jira API credentials. APIToken is a legacy on-disk
// fallback only — new tokens live in the OS keychain.
type JiraConfig struct {
	BaseURL  string `toml:"base_url"`
	APIToken string `toml:"api_token,omitempty"`
	Email    string `toml:"email"`
}

// ConfigDir returns the config directory for skycap, creating it if necessary.
// Uses $XDG_CONFIG_HOME/skycap if set, otherwise ~/.config/skycap.
func ConfigDir() (string, error) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("get home dir: %w", err)
		}
		base = filepath.Join(home, ".config")
	}
	dir := filepath.Join(base, "skycap")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("create config dir: %w", err)
	}
	return dir, nil
}

// DataDir returns the data directory for skycap, creating it if necessary.
// Uses $XDG_DATA_HOME/skycap if set, otherwise ~/.local/share/skycap.
func DataDir() (string, error) {
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("get home dir: %w", err)
		}
		base = filepath.Join(home, ".local", "share")
	}
	dir := filepath.Join(base, "skycap")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("create data dir: %w", err)
	}
	return dir, nil
}

// SkycapDir returns the data directory. Use DataDir directly for new code.
func SkycapDir() (string, error) {
	return DataDir()
}

// LoadGlobal reads the global config. If the file doesn't exist,
// it returns a default config.
func LoadGlobal() (*GlobalConfig, error) {
	return loadGlobalFrom("")
}

// loadGlobalFrom loads from a specific directory, or the config dir if empty.
func loadGlobalFrom(dir string) (*GlobalConfig, error) {
	if dir == "" {
		var err error
		dir, err = ConfigDir()
		if err != nil {
			return nil, err
		}
	}

	cfg := &GlobalConfig{
		Defaults: DefaultsConfig{
			Provider:  "anthropic",
			OutputDir: "~/Documents/skycap",
		},
		Storage: StorageConfig{
			Backend: "sqlcipher",
		},
	}
	cfg.path = filepath.Join(dir, "config.toml")

	file, err := os.Open(cfg.path)
	if os.IsNotExist(err) {
		if _, entryErr := os.Lstat(cfg.path); os.IsNotExist(entryErr) {
			return cfg, nil
		}
	}
	if err != nil {
		return nil, fmt.Errorf("open global config: %w", err)
	}
	defer file.Close()
	if runtime.GOOS != "windows" {
		info, err := file.Stat()
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("expected a regular global config at %s", cfg.path)
		}
		if info.Mode().Perm()&0077 != 0 {
			if err := file.Chmod(info.Mode().Perm() & 0700); err != nil {
				return nil, fmt.Errorf("restrict permissions on global config: %w", err)
			}
		}
	}

	if _, err := toml.NewDecoder(file).Decode(cfg); err != nil {
		var syntax toml.ParseError
		if errors.As(err, &syntax) {
			return nil, fmt.Errorf("invalid TOML in %s at line %d", cfg.path, syntax.Position.Line)
		}
		return nil, fmt.Errorf("invalid settings in global config %s", cfg.path)
	}
	return cfg, nil
}

// Path returns the resolved config file path.
func (c *GlobalConfig) Path() string {
	return c.path
}

// Save writes the config back to disk.
func (c *GlobalConfig) Save() error {
	if err := os.MkdirAll(filepath.Dir(c.path), 0700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	if _, err := os.Lstat(c.path); os.IsNotExist(err) {
		return writeConfig(c.path, c)
	} else if err != nil {
		return err
	}
	path, err := filepath.EvalSymlinks(c.path)
	if err != nil {
		return fmt.Errorf("resolve global config: %w", err)
	}
	return writeConfig(path, c)
}

// ResolveProvider returns the configured AI provider ("anthropic", "codex", "gemini", or "ollama").
// Defaults to "anthropic" if not set.
func (c *GlobalConfig) ResolveProvider() string {
	if p := os.Getenv("SKYCAP_PROVIDER"); p != "" {
		return p
	}
	if c.Defaults.Provider != "" {
		return c.Defaults.Provider
	}
	return "anthropic"
}

// ResolveAPIKey returns the Anthropic API key. Resolution order is
// env var → OS keychain → config.toml. The keychain check guards
// against a config.toml that may have been wiped by MigrateSecrets but
// also keeps Skycap working immediately after an in-place upgrade.
func (c *GlobalConfig) ResolveAPIKey() string {
	if key := os.Getenv("SKYCAP_ANTHROPIC_API_KEY"); key != "" {
		return key
	}
	if key, _ := ReadSecret("anthropic"); key != "" {
		return key
	}
	return c.Anthropic.APIKey
}

// ResolveGeminiAPIKey returns the Gemini API key (env → keychain → toml).
func (c *GlobalConfig) ResolveGeminiAPIKey() string {
	if key := os.Getenv("SKYCAP_GEMINI_API_KEY"); key != "" {
		return key
	}
	if key, _ := ReadSecret("gemini"); key != "" {
		return key
	}
	return c.Gemini.APIKey
}

// ResolveJiraAPIToken returns the Jira API token, preferring the OS
// keychain over the legacy on-disk config.
func (c *GlobalConfig) ResolveJiraAPIToken() string {
	if tok, _ := ReadSecret("jira"); tok != "" {
		return tok
	}
	return c.Integrations.Jira.APIToken
}

// MigrateSecrets moves any plaintext provider/integration keys still
// living in config.toml into the OS keychain, then clears those fields
// so the next Save persists the cleared state. Safe to call on every
// startup: providers that already have a keychain entry are left alone,
// and keychain failures leave the toml fallback in place (Skycap stays
// functional, just not yet hardened).
//
// Returns the list of providers whose plaintext key was cleared from
// config.toml — whether freshly moved to the keychain or already present
// there — so the caller knows the config changed and must be saved.
// Also returns any keychain error encountered. Migration stops at the
// first error for the affected provider but continues with the others,
// so a transient libsecret hiccup doesn't strand multiple keys.
func (c *GlobalConfig) MigrateSecrets() ([]string, error) {
	type entry struct {
		provider string
		current  string
		clear    func()
	}
	entries := []entry{
		{"anthropic", c.Anthropic.APIKey, func() { c.Anthropic.APIKey = "" }},
		{"gemini", c.Gemini.APIKey, func() { c.Gemini.APIKey = "" }},
		{"jira", c.Integrations.Jira.APIToken, func() { c.Integrations.Jira.APIToken = "" }},
	}

	var migrated []string
	var firstErr error
	for _, e := range entries {
		if e.current == "" {
			continue
		}
		existing, err := ReadSecret(e.provider)
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: read existing secret: %w", e.provider, err)
			}
			continue
		}
		if existing != "" {
			// Keychain already has a key; assume it is authoritative
			// and clear the (now-redundant) plaintext copy. Report it
			// so the caller persists the cleared state to disk.
			e.clear()
			migrated = append(migrated, e.provider)
			continue
		}
		if err := WriteSecret(e.provider, e.current); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: store secret: %w", e.provider, err)
			}
			continue
		}
		e.clear()
		migrated = append(migrated, e.provider)
	}

	return migrated, firstErr
}

// SupportedProviders returns the list of all supported provider names.
func SupportedProviders() []string {
	return []string{"anthropic", "codex", "gemini", "ollama"}
}

// ResolveAPIKeyForProvider returns the API key for the given provider,
// preferring environment variables over config values.
func (c *GlobalConfig) ResolveAPIKeyForProvider(provider string) string {
	switch provider {
	case "anthropic":
		return c.ResolveAPIKey()
	case "codex":
		return "" // Codex manages ChatGPT authentication
	case "gemini":
		return c.ResolveGeminiAPIKey()
	case "ollama":
		return "" // Ollama doesn't use API keys
	default:
		return ""
	}
}

// ResolveModelForProvider returns the configured default model for the given
// provider. It checks the provider-specific model field first, then falls
// back to defaults.model only if the provider matches the default provider.
func (c *GlobalConfig) ResolveModelForProvider(provider string) string {
	switch provider {
	case "anthropic":
		if c.Anthropic.Model != "" {
			return c.Anthropic.Model
		}
	case "codex":
		if c.Codex.Model != "" {
			return c.Codex.Model
		}
	case "gemini":
		if c.Gemini.Model != "" {
			return c.Gemini.Model
		}
	case "ollama":
		if c.Ollama.Model != "" {
			return c.Ollama.Model
		}
	}
	// Fall back to defaults.model only if this is the default provider.
	if c.ResolveProvider() == provider && c.Defaults.Model != "" {
		return c.Defaults.Model
	}
	return ""
}

// ResolveReasoningEffortForProvider returns the provider's configured effort.
// An empty value leaves effort selection to the provider.
func (c *GlobalConfig) ResolveReasoningEffortForProvider(provider string) string {
	switch provider {
	case "anthropic":
		return c.Anthropic.ReasoningEffort
	case "codex":
		return c.Codex.ReasoningEffort
	case "gemini":
		return c.Gemini.ReasoningEffort
	case "ollama":
		return c.Ollama.ReasoningEffort
	default:
		return ""
	}
}

// ResolveStorageBackend returns the configured storage backend, defaulting
// to "sqlcipher" when unset. Environment variable SKYCAP_STORAGE_BACKEND
// takes precedence so CI and tests can override. The result is trimmed
// and lowercased so cosmetic differences (whitespace, case) don't reach
// the factory and surface as cryptic "unknown backend" errors.
func (c *GlobalConfig) ResolveStorageBackend() string {
	b := os.Getenv("SKYCAP_STORAGE_BACKEND")
	if b == "" {
		b = c.Storage.Backend
	}
	b = strings.ToLower(strings.TrimSpace(b))
	if b == "" {
		return "sqlcipher"
	}
	return b
}

// SupportedBackends returns the list of all valid storage backend names.
func SupportedBackends() []string {
	return []string{"sqlite", "sqlcipher"}
}

// ResolveOllamaBaseURL returns the Ollama base URL, preferring the environment variable
// SKYCAP_OLLAMA_BASE_URL over the config file value. Defaults to http://localhost:11434.
func (c *GlobalConfig) ResolveOllamaBaseURL() string {
	if url := os.Getenv("SKYCAP_OLLAMA_BASE_URL"); url != "" {
		return url
	}
	if c.Ollama.BaseURL != "" {
		return c.Ollama.BaseURL
	}
	return "http://localhost:11434"
}

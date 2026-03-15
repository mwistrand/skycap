package config

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

// GlobalConfig represents ~/.skycap/config.toml.
type GlobalConfig struct {
	Anthropic AnthropicConfig `toml:"anthropic"`
	Defaults  DefaultsConfig  `toml:"defaults"`

	// path is the resolved file path, set after Load.
	path string
}

// AnthropicConfig holds Anthropic API credentials.
type AnthropicConfig struct {
	APIKey string `toml:"api_key"`
}

// DefaultsConfig holds default preferences for new projects.
type DefaultsConfig struct {
	Model     string `toml:"model"`
	OutputDir string `toml:"output_dir"`
}

// SkycapDir returns the path to ~/.skycap/, creating it if necessary.
func SkycapDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("get home dir: %w", err)
	}
	dir := filepath.Join(home, ".skycap")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("create ~/.skycap: %w", err)
	}
	return dir, nil
}

// LoadGlobal reads ~/.skycap/config.toml. If the file doesn't exist,
// it returns a default config (and creates the directory).
func LoadGlobal() (*GlobalConfig, error) {
	return loadGlobalFrom("")
}

// loadGlobalFrom loads from a specific directory, or ~/.skycap if dir is empty.
func loadGlobalFrom(dir string) (*GlobalConfig, error) {
	if dir == "" {
		var err error
		dir, err = SkycapDir()
		if err != nil {
			return nil, err
		}
	}

	cfg := &GlobalConfig{
		Defaults: DefaultsConfig{
			Model:     "claude-opus-4-6",
			OutputDir: "~/Documents/skycap",
		},
	}
	cfg.path = filepath.Join(dir, "config.toml")

	if _, err := os.Stat(cfg.path); os.IsNotExist(err) {
		return cfg, nil
	}

	if _, err := toml.DecodeFile(cfg.path, cfg); err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	return cfg, nil
}

// Save writes the config back to disk.
func (c *GlobalConfig) Save() error {
	if err := os.MkdirAll(filepath.Dir(c.path), 0700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	f, err := os.Create(c.path)
	if err != nil {
		return fmt.Errorf("create config file: %w", err)
	}
	defer f.Close()

	enc := toml.NewEncoder(f)
	if err := enc.Encode(c); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

// ResolveAPIKey returns the API key, preferring the environment variable
// SKYCAP_ANTHROPIC_API_KEY over the config file value.
func (c *GlobalConfig) ResolveAPIKey() string {
	if key := os.Getenv("SKYCAP_ANTHROPIC_API_KEY"); key != "" {
		return key
	}
	return c.Anthropic.APIKey
}

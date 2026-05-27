package config

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

const skycaprcFile = ".skycaprc"

// ProjectConfig represents a .skycaprc file in a project directory.
type ProjectConfig struct {
	Product      string              `toml:"product"` // product slug
	Output       ProjectOutputConfig `toml:"output"`
	Integrations ProjectIntegrations `toml:"integrations"`
}

// ProjectOutputConfig specifies where generated artifacts are written.
type ProjectOutputConfig struct {
	Docs    string `toml:"docs"`
	Stories string `toml:"stories"`
}

// ProjectIntegrations holds optional third-party integration settings.
type ProjectIntegrations struct {
	JiraProjectKey string `toml:"jira_project_key,omitempty"`
}

// FindProjectConfig walks up from startDir (or cwd if empty) looking for
// .skycaprc. Returns the parsed config and the directory it was found in.
// Returns (nil, "", nil) if no .skycaprc is found.
func FindProjectConfig(startDir string) (*ProjectConfig, string, error) {
	if startDir == "" {
		var err error
		startDir, err = os.Getwd()
		if err != nil {
			return nil, "", fmt.Errorf("get working directory: %w", err)
		}
	}

	dir := startDir
	for {
		path := filepath.Join(dir, skycaprcFile)
		if _, err := os.Stat(path); err == nil {
			cfg := &ProjectConfig{}
			if _, err := toml.DecodeFile(path, cfg); err != nil {
				return nil, "", fmt.Errorf("parse %s: %w", path, err)
			}
			return cfg, dir, nil
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			// Reached filesystem root.
			return nil, "", nil
		}
		dir = parent
	}
}

// WriteProjectConfig writes a .skycaprc file to the given directory.
// Mode 0600 (not os.Create's 0644) because the file lives in the user's
// project tree and may carry low-grade secrets such as Jira project keys
// that shouldn't be group- or world-readable.
func WriteProjectConfig(dir string, cfg *ProjectConfig) error {
	path := filepath.Join(dir, skycaprcFile)

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	defer f.Close()

	enc := toml.NewEncoder(f)
	if err := enc.Encode(cfg); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

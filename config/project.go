package config

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

const skycaprcFile = ".skycaprc"

// ProjectConfig represents a .skycaprc file in a project directory.
type ProjectConfig struct {
	Directory    string              `toml:"-"`       // directory containing the discovered .skycaprc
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
		if _, err := os.Lstat(path); err == nil {
			cfg, err := readProjectConfig(dir)
			if err != nil {
				return nil, "", fmt.Errorf("read %s: %w", path, err)
			}
			return cfg, dir, nil
		} else if !os.IsNotExist(err) {
			return nil, "", err
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			// Reached filesystem root.
			return nil, "", nil
		}
		dir = parent
	}
}

func readProjectConfig(dir string) (*ProjectConfig, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Stat(skycaprcFile)
	if err != nil {
		return nil, err
	}
	const limit = 1 << 20
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fmt.Errorf("expected a regular project config of at most %d bytes", limit)
	}
	file, err := root.Open(skycaprcFile)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, fmt.Errorf("project config exceeds %d bytes", limit)
	}
	var cfg ProjectConfig
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if filepath.IsAbs(cfg.Output.Docs) {
		if rel, err := LocalOutputDir(abs, cfg.Output.Docs); err == nil {
			cfg.Output.Docs = rel
		}
	}
	cfg.Directory, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, err
	}
	entry, err := os.Stat(cfg.Directory)
	if err != nil {
		return nil, err
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(entry, opened) {
		return nil, fmt.Errorf("project directory changed while loading config")
	}
	return &cfg, nil
}

// WriteProjectConfig writes a .skycaprc file to the given directory.
// Mode 0600 (not os.Create's 0644) because the file lives in the user's
// project tree and may carry low-grade secrets such as Jira project keys
// that shouldn't be group- or world-readable.
func WriteProjectConfig(dir string, cfg *ProjectConfig) error {
	if cfg.Output.Docs != "" {
		if _, err := LocalOutputDir(dir, cfg.Output.Docs); err != nil {
			return err
		}
	}
	path := filepath.Join(dir, skycaprcFile)

	return writeConfig(path, cfg)
}

// LocalOutputDir resolves an output setting relative to the project containing .skycaprc.
func LocalOutputDir(project, base string) (string, error) {
	if filepath.IsAbs(base) {
		var err error
		base, err = filepath.Rel(project, base)
		if err != nil {
			return "", err
		}
	}
	if !filepath.IsLocal(base) {
		return "", fmt.Errorf("artifact output %q must be inside project %q", base, project)
	}
	return filepath.Clean(base), nil
}

func writeConfig(path string, cfg any) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".skycap-config-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	encodeErr := toml.NewEncoder(f).Encode(cfg)
	closeErr := f.Close()
	if encodeErr != nil {
		return encodeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

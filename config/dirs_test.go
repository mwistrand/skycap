package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigDirDefault(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "")
	dir, err := ConfigDir()
	if err != nil {
		t.Fatalf("ConfigDir: %v", err)
	}

	home, _ := os.UserHomeDir()
	want := filepath.Join(home, ".config", "skycap")
	if dir != want {
		t.Errorf("ConfigDir() = %q, want %q", dir, want)
	}
}

func TestConfigDirXDG(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)

	dir, err := ConfigDir()
	if err != nil {
		t.Fatalf("ConfigDir: %v", err)
	}

	want := filepath.Join(tmp, "skycap")
	if dir != want {
		t.Errorf("ConfigDir() = %q, want %q", dir, want)
	}

	// Directory should be created.
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("directory not created: %v", err)
	}
}

func TestDataDirDefault(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "")
	dir, err := DataDir()
	if err != nil {
		t.Fatalf("DataDir: %v", err)
	}

	home, _ := os.UserHomeDir()
	want := filepath.Join(home, ".local", "share", "skycap")
	if dir != want {
		t.Errorf("DataDir() = %q, want %q", dir, want)
	}
}

func TestDataDirXDG(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_DATA_HOME", tmp)

	dir, err := DataDir()
	if err != nil {
		t.Fatalf("DataDir: %v", err)
	}

	want := filepath.Join(tmp, "skycap")
	if dir != want {
		t.Errorf("DataDir() = %q, want %q", dir, want)
	}
}

func TestConfigPathReturned(t *testing.T) {
	dir := t.TempDir()
	cfg, err := loadGlobalFrom(dir)
	if err != nil {
		t.Fatalf("loadGlobalFrom: %v", err)
	}
	want := filepath.Join(dir, "config.toml")
	if cfg.Path() != want {
		t.Errorf("Path() = %q, want %q", cfg.Path(), want)
	}
}

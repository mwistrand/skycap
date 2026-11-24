package cmd

import (
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/mwistrand/skycap/config"
	"github.com/spf13/cobra"
)

func TestSetupCodexReplacesOldProvider(t *testing.T) {
	for _, provider := range []string{"anthropic", "openai"} {
		t.Run(provider, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Setenv("SKYCAP_PROVIDER", "")
			cfg, err := config.LoadGlobal()
			if err != nil {
				t.Fatal(err)
			}
			cfg.Defaults.Provider = provider
			cfg.Defaults.Model = "old-api-model"
			if err := cfg.Save(); err != nil {
				t.Fatal(err)
			}
			withSetupInput(t, "codex\n\n")
			if err := runSetup(&cobra.Command{}, nil); err != nil {
				t.Fatal(err)
			}
			loaded, err := config.LoadGlobal()
			if err != nil {
				t.Fatal(err)
			}
			if loaded.Defaults.Provider != "codex" || loaded.Defaults.Model != "" {
				t.Fatalf("setup carried over the previous model: %+v", loaded.Defaults)
			}
		})
	}
}

func TestSetupRejectsOpenAI(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("SKYCAP_PROVIDER", "")
	withSetupInput(t, "openai\n")
	if err := runSetup(&cobra.Command{}, nil); err == nil || !strings.Contains(err.Error(), "unsupported provider") {
		t.Fatalf("error = %v", err)
	}
}

func withSetupInput(t *testing.T, input string) {
	t.Helper()
	previousLogger := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previousLogger) })
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(input); err != nil {
		t.Fatal(err)
	}
	w.Close()
	previous := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = previous; r.Close() })
}

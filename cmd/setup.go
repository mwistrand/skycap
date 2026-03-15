package cmd

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/mwistrand/skycap/ai"
	"github.com/mwistrand/skycap/config"
	"github.com/spf13/cobra"
)

func newSetupCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "setup",
		Short: "Initialize global configuration",
		Long:  "Creates the skycap config file and prompts for your AI provider, API key, and model.",
		RunE:  runSetup,
	}
}

func runSetup(cmd *cobra.Command, args []string) error {
	cfg, err := config.LoadGlobal()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	reader := bufio.NewReader(os.Stdin)

	// Provider selection.
	currentProvider := cfg.ResolveProvider()
	fmt.Printf("AI provider (anthropic, openai) [%s]: ", currentProvider)
	line, err := reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("read input: %w", err)
	}
	line = strings.TrimSpace(line)
	if line != "" {
		switch strings.ToLower(line) {
		case "anthropic", "openai":
			cfg.Defaults.Provider = strings.ToLower(line)
		default:
			return fmt.Errorf("unsupported provider %q; use 'anthropic' or 'openai'", line)
		}
	}

	provider := cfg.ResolveProvider()

	// API key based on provider.
	switch provider {
	case "openai":
		promptAPIKey(reader, "OpenAI", cfg.OpenAI.APIKey, func(key string) {
			cfg.OpenAI.APIKey = key
		})
	default:
		promptAPIKey(reader, "Anthropic", cfg.Anthropic.APIKey, func(key string) {
			cfg.Anthropic.APIKey = key
		})
	}

	// Model.
	defaultModel := cfg.Defaults.Model
	if defaultModel == "" {
		if provider == "openai" {
			defaultModel = ai.DefaultOpenAIModel
		} else {
			defaultModel = ai.DefaultModel
		}
	}
	fmt.Printf("Default model [%s]: ", defaultModel)
	line, err = reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("read input: %w", err)
	}
	line = strings.TrimSpace(line)
	if line != "" {
		cfg.Defaults.Model = line
	} else if cfg.Defaults.Model == "" {
		cfg.Defaults.Model = defaultModel
	}

	if err := cfg.Save(); err != nil {
		return fmt.Errorf("save config: %w", err)
	}

	fmt.Printf("Config saved to %s\n", cfg.Path())
	return nil
}

func promptAPIKey(reader *bufio.Reader, name, current string, set func(string)) {
	if current != "" && len(current) > 11 {
		masked := current[:7] + "..." + current[len(current)-4:]
		fmt.Printf("%s API key [%s]: ", name, masked)
	} else if current != "" {
		fmt.Printf("%s API key [****]: ", name)
	} else {
		fmt.Printf("%s API key: ", name)
	}

	line, err := reader.ReadString('\n')
	if err != nil {
		return
	}
	line = strings.TrimSpace(line)
	if line != "" {
		set(line)
	}
}

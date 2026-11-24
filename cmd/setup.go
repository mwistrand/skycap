package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/x/term"
	"github.com/mwistrand/skycap/ai"
	"github.com/mwistrand/skycap/config"
	"github.com/spf13/cobra"
)

func newSetupCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "setup",
		Short: "Initialize global configuration",
		Long:  "Creates the skycap config file and prompts for your AI provider, authentication settings, and model.",
		RunE:  runSetup,
	}
}

func runSetup(cmd *cobra.Command, args []string) error {
	closeLog := initLogging(false)
	defer closeLog()

	cfg, err := config.LoadGlobal()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	reader := bufio.NewReader(os.Stdin)

	// Provider selection.
	currentProvider := cfg.ResolveProvider()
	fmt.Printf("AI provider (anthropic, codex, gemini, ollama) [%s]: ", currentProvider)
	line, err := reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("read input: %w", err)
	}
	line = strings.TrimSpace(line)
	if line != "" {
		switch strings.ToLower(line) {
		case "anthropic", "codex", "gemini", "ollama":
			cfg.Defaults.Provider = strings.ToLower(line)
		default:
			return fmt.Errorf("unsupported provider %q; use 'anthropic', 'codex', 'gemini', or 'ollama'", line)
		}
	}

	provider := cfg.ResolveProvider()
	if provider == "openai" {
		return fmt.Errorf("the OpenAI API-key provider was removed; rerun setup and choose codex for ChatGPT sign-in")
	}

	// API key / connection settings based on provider.
	switch provider {
	case "codex":
		fmt.Println("In Skycap, use /login to sign in to ChatGPT. Requires the Codex CLI on PATH.")
	case "gemini":
		if err := promptAndStoreSecret(reader, "Gemini", "gemini", cfg.ResolveGeminiAPIKey()); err != nil {
			return err
		}
	case "ollama":
		currentURL := cfg.Ollama.BaseURL
		if currentURL == "" {
			currentURL = ai.DefaultOllamaBaseURL
		}
		fmt.Printf("Ollama base URL [%s]: ", currentURL)
		urlLine, err := reader.ReadString('\n')
		if err == nil {
			urlLine = strings.TrimSpace(urlLine)
			if urlLine != "" {
				cfg.Ollama.BaseURL = urlLine
			}
		}
	default:
		if err := promptAndStoreSecret(reader, "Anthropic", "anthropic", cfg.ResolveAPIKey()); err != nil {
			return err
		}
	}

	// Any plaintext keys still lingering in config.toml get moved to
	// the keychain too. Best-effort: a keychain failure leaves the
	// existing toml fallback in place rather than wedging setup, but we
	// warn so the failure isn't silent.
	if _, err := cfg.MigrateSecrets(); err != nil {
		fmt.Fprintf(os.Stderr, "warning: could not migrate all API keys to the OS keychain: %v\n", err)
	}

	// Model.
	if provider != currentProvider {
		cfg.Defaults.Model = ""
	}
	defaultModel := cfg.ResolveModelForProvider(provider)
	if defaultModel == "" {
		switch provider {
		case "codex":
			// Leave blank to discover models after ChatGPT sign-in.
		case "gemini":
			defaultModel = ai.DefaultGeminiModel
		case "ollama":
			defaultModel = ai.DefaultOllamaModel
		default:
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
	} else {
		cfg.Defaults.Model = defaultModel
	}

	if err := cfg.Save(); err != nil {
		return fmt.Errorf("save config: %w", err)
	}

	fmt.Printf("Config saved to %s\n", cfg.Path())
	return nil
}

// promptAndStoreSecret prompts for a secret with terminal echo
// disabled and stores the entered value in the OS keychain. A masked
// preview of any existing key is shown so the user can confirm whether
// they need to enter a new one; pressing Enter without input keeps the
// existing key.
func promptAndStoreSecret(reader *bufio.Reader, displayName, provider, current string) error {
	if current != "" && len(current) > 11 {
		masked := current[:7] + "..." + current[len(current)-4:]
		fmt.Printf("%s API key [%s, press Enter to keep]: ", displayName, masked)
	} else if current != "" {
		fmt.Printf("%s API key [****, press Enter to keep]: ", displayName)
	} else {
		fmt.Printf("%s API key: ", displayName)
	}

	value, err := readSecretFromTerminal(reader)
	if err != nil {
		return fmt.Errorf("read API key: %w", err)
	}
	// Newline after echo-off input so the next prompt isn't glued to
	// the same line.
	fmt.Println()

	if value == "" {
		return nil // keep existing
	}

	if err := config.WriteSecret(provider, value); err != nil {
		return fmt.Errorf("store API key in keychain: %w", err)
	}
	return nil
}

// readSecretFromTerminal reads a single line with echo disabled. Falls
// back to a plain read from the shared reader (with a warning) when
// stdin is not a terminal — pipes/non-interactive runs can't toggle
// echo, and failing here would break scripted setup. The fallback uses
// the caller's reader rather than a fresh one so it picks up any bytes
// already buffered from earlier prompts on the same stdin.
func readSecretFromTerminal(reader *bufio.Reader) (string, error) {
	fd := os.Stdin.Fd()
	if !term.IsTerminal(fd) {
		fmt.Fprintln(os.Stderr, "warning: stdin is not a terminal; API key will be visible in input.")
		line, err := reader.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		return strings.TrimSpace(line), nil
	}
	raw, err := term.ReadPassword(fd)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(raw)), nil
}

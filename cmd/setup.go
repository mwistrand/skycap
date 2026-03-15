package cmd

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/mwistrand/skycap/config"
	"github.com/spf13/cobra"
)

func newSetupCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "setup",
		Short: "Initialize global configuration",
		Long:  "Creates the skycap config file and prompts for your Anthropic API key.",
		RunE:  runSetup,
	}
}

func runSetup(cmd *cobra.Command, args []string) error {
	cfg, err := config.LoadGlobal()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	reader := bufio.NewReader(os.Stdin)

	// API key.
	current := cfg.Anthropic.APIKey
	if current != "" && len(current) > 11 {
		masked := current[:7] + "..." + current[len(current)-4:]
		fmt.Printf("Anthropic API key [%s]: ", masked)
	} else if current != "" {
		fmt.Printf("Anthropic API key [****]: ")
	} else {
		fmt.Print("Anthropic API key: ")
	}

	line, err := reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("read input: %w", err)
	}
	line = strings.TrimSpace(line)
	if line != "" {
		cfg.Anthropic.APIKey = line
	}

	// Model.
	fmt.Printf("Default model [%s]: ", cfg.Defaults.Model)
	line, err = reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("read input: %w", err)
	}
	line = strings.TrimSpace(line)
	if line != "" {
		cfg.Defaults.Model = line
	}

	if err := cfg.Save(); err != nil {
		return fmt.Errorf("save config: %w", err)
	}

	fmt.Printf("Config saved to %s\n", cfg.Path())
	return nil
}

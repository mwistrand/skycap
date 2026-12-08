package cmd

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mwistrand/skycap/config"
	"github.com/mwistrand/skycap/db"
	"github.com/mwistrand/skycap/internal/terminal"
	"github.com/mwistrand/skycap/tui"
	"github.com/spf13/cobra"
)

var version = "0.0.1"

// NewRootCmd builds the top-level cobra command for skycap.
func NewRootCmd() *cobra.Command {
	root := &cobra.Command{
		SilenceErrors: true,
		Use:           "skycap",
		Short:         "Terminal-based product management assistant",
		Long:          "Skycap guides developers from hazy product ideas to actionable artifacts.",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTUI()
		},
	}

	root.AddCommand(newVersionCmd())
	root.AddCommand(newInitCmd())
	root.AddCommand(newSetupCmd())
	root.AddCommand(newResetCmd())

	return root
}

func runTUI() error {
	closeLog := initLogging(true)
	defer closeLog()

	globalCfg, err := config.LoadGlobal()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	// Migrate any plaintext provider keys lingering in config.toml to the
	// OS keychain. Failures don't block startup: ResolveX falls back to
	// the toml field, so the user keeps working (just not yet hardened)
	// until keychain access is fixed — but we warn so the failure isn't
	// silent.
	migrated, err := globalCfg.MigrateSecrets()
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: could not migrate all API keys to the OS keychain: %v\n", err)
	}
	if len(migrated) > 0 {
		if err := globalCfg.Save(); err != nil {
			fmt.Fprintf(os.Stderr, "warning: keys moved to keychain but config could not be updated: %v\n", err)
		}
	}

	database, store, err := openStore(globalCfg)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer database.Close()

	appCtx, err := config.ResolveContext()
	if err != nil {
		return fmt.Errorf("resolve context: %w", err)
	}

	projectCfg, _, err := config.FindProjectConfig("")
	if err != nil {
		return err
	}

	// bgCtx scopes background AI/DB calls the TUI kicks off (recap,
	// auto-checkpoint, async summary persist). Cancelling on return
	// from Program.Run interrupts any in-flight upstream call so quit
	// doesn't dangle.
	bgCtx, cancelBg := context.WithCancel(context.Background())
	defer cancelBg()

	app := tui.NewApp(bgCtx, appCtx, store, globalCfg, projectCfg)
	p := tea.NewProgram(app, tea.WithAltScreen(), tea.WithMouseCellMotion())

	// Enable the Kitty keyboard protocol (flags=1: disambiguate escape
	// codes) so terminals like Ghostty send distinct sequences for
	// modified keys such as Shift+Enter. Some legacy terminals don't
	// honour CSI-u and render the literal escape on the prompt line, so
	// gate on a TTY plus a $TERM_PROGRAM the protocol is known to
	// support. Anything else falls back to the standard ANSI key codes
	// — bubbletea still works, the user just loses Shift+Enter.
	if kittySupported() {
		os.Stdout.WriteString("\x1b[>1u")
		defer os.Stdout.WriteString("\x1b[<u")
	}

	// Handle OS signals for graceful shutdown.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	errCh := make(chan error, 1)
	go func() {
		_, err := p.Run()
		errCh <- err
	}()

	select {
	case err := <-errCh:
		return err
	case <-sigCh:
		p.Quit()
		select {
		case err := <-errCh:
			return err
		case <-time.After(3 * time.Second):
			return nil
		}
	}
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Printf("skycap v%s\n", version)
		},
	}
}

func newInitCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "Link this directory to a Skycap product",
		Long:  "Creates a .skycaprc file in the current directory, linking it to a product.",
		RunE:  runInit,
	}
}

func runInit(cmd *cobra.Command, args []string) error {
	closeLog := initLogging(false)
	defer closeLog()

	existing, dir, err := config.FindProjectConfig("")
	if err != nil {
		return err
	}

	globalCfg, err := config.LoadGlobal()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	database, store, err := openStore(globalCfg)
	if err != nil {
		return err
	}
	defer database.Close()

	// Allow re-init if the .skycaprc references a product that no longer exists.
	if existing != nil {
		p, _ := store.GetProduct(cmd.Context(), existing.Product)
		if p != nil {
			return fmt.Errorf("already initialized at %s", dir)
		}
		fmt.Printf("Previous product %q no longer exists. Re-initializing.\n", existing.Product)
	}

	products, err := store.ListProducts(cmd.Context())
	if err != nil {
		return err
	}

	// One stdin reader for the whole flow: fmt.Scan and fmt.Scanln
	// leave the trailing newline on the buffer, so following calls
	// would silently consume an empty token. Reading whole lines with
	// bufio.NewReader is consistent and avoids the leftover-newline
	// bug in the previous implementation.
	stdin := bufio.NewReader(os.Stdin)

	var slug string
	if len(products) > 0 {
		fmt.Println("Existing products:")
		for i, p := range products {
			fmt.Printf("  %d. %s (%s)\n", i+1, terminal.Text(p.Name), terminal.Text(p.Slug))
		}
		fmt.Printf("  %d. Create new\n", len(products)+1)
		fmt.Print("\nChoice: ")

		choiceStr, _ := stdin.ReadString('\n')
		choiceStr = strings.TrimSpace(choiceStr)
		choice, err := strconv.Atoi(choiceStr)
		if err != nil {
			return fmt.Errorf("invalid input %q: %w", choiceStr, err)
		}

		if choice >= 1 && choice <= len(products) {
			slug = products[choice-1].Slug
		} else if choice == len(products)+1 {
			slug, err = promptNewProduct(stdin, store, cmd)
			if err != nil {
				return err
			}
		} else {
			return fmt.Errorf("invalid choice: %d", choice)
		}
	} else {
		slug, err = promptNewProduct(stdin, store, cmd)
		if err != nil {
			return err
		}
	}

	defaultDocs := fmt.Sprintf("./docs/%s", slug)
	if globalCfg.Defaults.OutputDir != "" {
		defaultDocs = ""
		fmt.Printf("Project output directory [inherit %s]: ", filepath.Join(globalCfg.Defaults.OutputDir, slug))
	} else {
		fmt.Printf("Output directory [%s]: ", defaultDocs)
	}

	docsDir, _ := stdin.ReadString('\n')
	docsDir = strings.TrimSpace(docsDir)
	if docsDir == "" {
		docsDir = defaultDocs
	}

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}

	cfg := &config.ProjectConfig{
		Product: slug,
		Output: config.ProjectOutputConfig{
			Docs: docsDir,
		},
	}
	if docsDir != "" {
		cfg.Output.Stories = filepath.Join(docsDir, "stories")
	}

	if err := config.WriteProjectConfig(cwd, cfg); err != nil {
		return err
	}
	if err := config.SaveContext(&config.AppContext{ProductSlug: slug}); err != nil {
		return fmt.Errorf("save context: %w", err)
	}

	fmt.Println("Created .skycaprc — add it to version control.")
	return nil
}

func promptNewProduct(stdin *bufio.Reader, store db.Store, cmd *cobra.Command) (string, error) {
	fmt.Print("Product name: ")
	// ReadString returns io.EOF alongside the data when input lacks a
	// trailing newline (piped input, heredoc, Ctrl+D), so don't treat
	// the error as fatal — the empty-name check below is the real guard.
	nameLine, _ := stdin.ReadString('\n')
	name := strings.TrimSpace(nameLine)
	if name == "" {
		return "", fmt.Errorf("product name is required")
	}

	slug := config.Slugify(name)
	fmt.Printf("Slug [%s]: ", slug)
	customLine, _ := stdin.ReadString('\n')
	customSlug := strings.TrimSpace(customLine)
	if customSlug != "" {
		slug = config.Slugify(customSlug)
	}

	if _, err := store.CreateProduct(cmd.Context(), slug, name, ""); err != nil {
		return "", err
	}

	return slug, nil
}

// kittySupported reports whether the current stdout is a TTY whose
// terminal is on a hand-maintained allow-list of programs known to
// support the Kitty keyboard protocol's CSI-u sequences. The list is
// intentionally conservative: a terminal not listed here falls back to
// standard ANSI keys (losing only Shift+Enter) rather than risk a
// terminal echoing the raw escape onto the prompt line.
func kittySupported() bool {
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	if fi.Mode()&os.ModeCharDevice == 0 {
		return false // not a tty (pipe, redirect, etc.)
	}
	switch os.Getenv("TERM_PROGRAM") {
	case "ghostty", "WezTerm", "kitty":
		return true
	}
	// Some terminals advertise via $TERM rather than $TERM_PROGRAM.
	switch os.Getenv("TERM") {
	case "xterm-kitty", "wezterm":
		return true
	}
	return false
}

func dbPath() (string, error) {
	dir, err := config.DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "skycap.db"), nil
}

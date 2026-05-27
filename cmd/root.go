package cmd

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mwistrand/skycap/config"
	"github.com/mwistrand/skycap/db"
	"github.com/mwistrand/skycap/tui"
	"github.com/spf13/cobra"
)

var version = "0.0.1"

// NewRootCmd builds the top-level cobra command for skycap.
func NewRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "skycap",
		Short: "Terminal-based product management assistant",
		Long:  "Skycap guides developers from hazy product ideas to actionable artifacts.",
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

	projectCfg, _, _ := config.FindProjectConfig("")

	app := tui.NewApp(appCtx, store, globalCfg, projectCfg)
	p := tea.NewProgram(app, tea.WithAltScreen())

	// Enable the Kitty keyboard protocol (flags=1: disambiguate escape
	// codes) so terminals like Ghostty send distinct sequences for
	// modified keys such as Shift+Enter.
	os.Stdout.WriteString("\x1b[>1u")
	defer os.Stdout.WriteString("\x1b[<u")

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

	var slug string
	if len(products) > 0 {
		fmt.Println("Existing products:")
		for i, p := range products {
			fmt.Printf("  %d. %s (%s)\n", i+1, p.Name, p.Slug)
		}
		fmt.Printf("  %d. Create new\n", len(products)+1)
		fmt.Print("\nChoice: ")

		var choice int
		if _, err := fmt.Scan(&choice); err != nil {
			return fmt.Errorf("invalid input: %w", err)
		}

		if choice >= 1 && choice <= len(products) {
			slug = products[choice-1].Slug
		} else if choice == len(products)+1 {
			slug, err = promptNewProduct(store, cmd)
			if err != nil {
				return err
			}
		} else {
			return fmt.Errorf("invalid choice: %d", choice)
		}
	} else {
		slug, err = promptNewProduct(store, cmd)
		if err != nil {
			return err
		}
	}

	defaultDocs := fmt.Sprintf("./docs/%s", slug)
	fmt.Printf("Output directory [%s]: ", defaultDocs)

	var docsDir string
	if _, err := fmt.Scanln(&docsDir); err != nil {
		docsDir = ""
	}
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
			Docs:    docsDir,
			Stories: docsDir + "/stories",
		},
	}

	if err := config.WriteProjectConfig(cwd, cfg); err != nil {
		return err
	}

	fmt.Println("Created .skycaprc — add it to version control.")
	return nil
}

func promptNewProduct(store db.Store, cmd *cobra.Command) (string, error) {
	fmt.Print("Product name: ")
	var name string
	if _, err := fmt.Scanln(&name); err != nil {
		return "", fmt.Errorf("reading product name: %w", err)
	}
	if name == "" {
		return "", fmt.Errorf("product name is required")
	}

	slug := config.Slugify(name)
	fmt.Printf("Slug [%s]: ", slug)
	var customSlug string
	if _, err := fmt.Scanln(&customSlug); err != nil {
		customSlug = ""
	}
	if customSlug != "" {
		slug = config.Slugify(customSlug)
	}

	_, err := store.CreateProduct(cmd.Context(), slug, name, "")
	if err != nil {
		return "", err
	}

	return slug, nil
}

func dbPath() (string, error) {
	dir, err := config.DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "skycap.db"), nil
}

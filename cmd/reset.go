package cmd

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/mwistrand/skycap/artifactfs"
	"github.com/mwistrand/skycap/config"
	"github.com/mwistrand/skycap/db"
	"github.com/spf13/cobra"
)

func newResetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "reset [product] [feature]",
		Short: "Clear data from the database",
		Long: `Remove data from the Skycap database.

  skycap reset                  Clear all products, sessions, artifacts, and input history
  skycap reset <product>        Clear a specific product and its data
  skycap reset <product> <feat> Clear a specific feature and its data

This removes database records and generated artifact files.
Configuration files and project-level files (.skycaprc) are not affected.`,
		RunE: runReset,
	}
}

func runReset(cmd *cobra.Command, args []string) error {
	closeLog := initLogging(false)
	defer closeLog()

	globalCfg, err := config.LoadGlobal()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	database, store, err := openStore(globalCfg)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer database.Close()

	ctx := context.Background()

	switch len(args) {
	case 0:
		return resetAll(ctx, store)
	case 1:
		return resetProduct(ctx, store, args[0])
	case 2:
		return resetFeature(ctx, store, args[0], args[1])
	default:
		return fmt.Errorf("usage: skycap reset [product] [feature]")
	}
}

func resetAll(ctx context.Context, store db.Store) error {
	products, err := store.ListProducts(ctx)
	if err != nil {
		return err
	}
	history, err := store.ListInputHistory(ctx)
	if err != nil {
		return err
	}
	if len(products) == 0 && len(history) == 0 {
		fmt.Println("Nothing to reset.")
		return nil
	}

	fmt.Printf("This will permanently delete all %d product(s), their data, and input history.\n", len(products))
	if !confirmAction() {
		fmt.Println("Aborted.")
		return nil
	}

	files, err := store.ListGeneratedFiles(ctx, "", "")
	if err != nil {
		return err
	}
	if err := store.DeleteAll(ctx); err != nil {
		return fmt.Errorf("reset: %w", err)
	}

	removed, cleanupErr := artifactfs.RemoveVerifiedFiles(files)

	// Clear persisted context since it may reference deleted data.
	if err := config.SaveContext(&config.AppContext{}); err != nil {
		fmt.Fprintf(os.Stderr, "warning: clear context: %v\n", err)
	}

	fmt.Printf("Deleted all data.")
	if removed > 0 {
		fmt.Printf(" Removed %d artifact file(s).", removed)
	}
	fmt.Println()
	return cleanupErr
}

func resetProduct(ctx context.Context, store db.Store, slug string) error {
	p, err := store.GetProduct(ctx, slug)
	if err != nil {
		return err
	}
	if p == nil {
		return fmt.Errorf("product %q not found", slug)
	}

	fmt.Printf("This will permanently delete product %q and all its data.\n", p.Name)
	if !confirmAction() {
		fmt.Println("Aborted.")
		return nil
	}

	files, err := store.ListGeneratedFiles(ctx, p.ID, "")
	if err != nil {
		return err
	}
	if err := store.DeleteProduct(ctx, slug); err != nil {
		return fmt.Errorf("delete product: %w", err)
	}

	removed, cleanupErr := artifactfs.RemoveVerifiedFiles(files)

	// Clear context if the deleted product was the active one.
	savedCtx, _ := config.ResolveContext()
	if savedCtx != nil && savedCtx.ProductSlug == slug {
		if err := config.SaveContext(&config.AppContext{}); err != nil {
			fmt.Fprintf(os.Stderr, "warning: clear context: %v\n", err)
		}
	}

	fmt.Printf("Deleted product %q.", p.Name)
	if removed > 0 {
		fmt.Printf(" Removed %d artifact file(s).", removed)
	}
	fmt.Println()
	return cleanupErr
}

func resetFeature(ctx context.Context, store db.Store, productSlug, featureSlug string) error {
	p, err := store.GetProduct(ctx, productSlug)
	if err != nil {
		return err
	}
	if p == nil {
		return fmt.Errorf("product %q not found", productSlug)
	}

	f, err := store.GetFeature(ctx, p.ID, featureSlug)
	if err != nil {
		return err
	}
	if f == nil {
		return fmt.Errorf("feature %q not found in product %q", featureSlug, productSlug)
	}

	fmt.Printf("This will permanently delete feature %q and all its data.\n", f.Name)
	if !confirmAction() {
		fmt.Println("Aborted.")
		return nil
	}

	files, err := store.ListGeneratedFiles(ctx, p.ID, f.ID)
	if err != nil {
		return err
	}
	if err := store.DeleteFeature(ctx, p.ID, featureSlug); err != nil {
		return fmt.Errorf("delete feature: %w", err)
	}

	removed, cleanupErr := artifactfs.RemoveVerifiedFiles(files)

	// Clear feature from context if it was the active one.
	savedCtx, _ := config.ResolveContext()
	if savedCtx != nil && savedCtx.FeatureSlug == featureSlug {
		savedCtx.FeatureSlug = ""
		savedCtx.SessionID = ""
		if err := config.SaveContext(savedCtx); err != nil {
			fmt.Fprintf(os.Stderr, "warning: clear feature from context: %v\n", err)
		}
	}

	fmt.Printf("Deleted feature %q.", f.Name)
	if removed > 0 {
		fmt.Printf(" Removed %d artifact file(s).", removed)
	}
	fmt.Println()
	return cleanupErr
}

func confirmAction() bool {
	fmt.Print("Are you sure? (y/N): ")
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil {
		return false
	}
	return strings.TrimSpace(strings.ToLower(line)) == "y"
}

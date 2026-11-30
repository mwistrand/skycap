package cmd

import (
	"bufio"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mwistrand/skycap/config"
	"github.com/mwistrand/skycap/db"
	"github.com/spf13/cobra"
)

func newCmdTestStore(t *testing.T) db.Store {
	t.Helper()
	d, err := db.OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	if err := db.Migrate(d); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return db.NewSQLiteStore(d)
}

func TestInitPersistsSelectedProduct(t *testing.T) {
	for _, tc := range []struct {
		name            string
		existingProduct bool
		globalOutput    string
		inputOutput     string
		wantDocs        string
		wantStories     string
	}{
		{"select existing product", true, "~/Documents/skycap", "", "", ""},
		{"create new product", false, "~/Documents/skycap", "", "", ""},
		{"project override", true, "~/Documents/skycap", "./custom", "./custom", filepath.Join("custom", "stories")},
		{"local fallback", true, "", "", "./docs/product-b", filepath.Join("docs", "product-b", "stories")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Setenv("XDG_DATA_HOME", t.TempDir())
			t.Setenv("SKYCAP_STORAGE_BACKEND", "sqlite")
			cfg, err := config.LoadGlobal()
			if err != nil {
				t.Fatal(err)
			}
			cfg.Defaults.OutputDir = tc.globalOutput
			if err := cfg.Save(); err != nil {
				t.Fatal(err)
			}
			database, store, err := openStore(cfg)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { database.Close() })
			if _, err := store.CreateProduct(context.Background(), "product-a", "Product A", ""); err != nil {
				t.Fatal(err)
			}
			if tc.existingProduct {
				if _, err := store.CreateProduct(context.Background(), "product-b", "Product B", ""); err != nil {
					t.Fatal(err)
				}
			}
			if err := config.SaveContext(&config.AppContext{
				ProductSlug: "product-a",
				FeatureSlug: "previous-feature",
				SessionID:   "previous-session",
			}); err != nil {
				t.Fatal(err)
			}

			input := "2\n" + tc.inputOutput + "\n"
			if !tc.existingProduct {
				input = "2\nProduct B\n\n" + tc.inputOutput + "\n"
			}
			withSetupInput(t, input)
			cmd := NewRootCmd()
			cmd.SetArgs([]string{"init"})
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}

			project, _, err := config.FindProjectConfig("")
			if err != nil {
				t.Fatal(err)
			}
			if project == nil || project.Product != "product-b" {
				t.Fatalf("project config = %+v, want product-b", project)
			}
			if project.Output.Docs != tc.wantDocs || project.Output.Stories != tc.wantStories {
				t.Fatalf("output = %+v, want docs %q, stories %q", project.Output, tc.wantDocs, tc.wantStories)
			}
			restored, err := config.ResolveContext()
			if err != nil {
				t.Fatal(err)
			}
			want := config.AppContext{ProductSlug: "product-b"}
			if *restored != want {
				t.Errorf("restored context = %+v, want %+v", *restored, want)
			}
		})
	}
}

// TestPromptNewProduct exercises the bufio stdin parsing, including the
// regression where input without a trailing newline (piped input,
// heredoc, Ctrl+D) makes ReadString return io.EOF alongside the data
// and must not be treated as a failure.
func TestPromptNewProduct(t *testing.T) {
	cases := []struct {
		name     string
		input    string
		wantSlug string
		wantErr  bool
	}{
		{"name and empty slug line", "My Product\n\n", "my-product", false},
		{"name without trailing newline", "My Product", "my-product", false},
		{"custom slug override", "My Product\nother-slug\n", "other-slug", false},
		{"empty name", "\n", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newCmdTestStore(t)
			cmd := &cobra.Command{}
			cmd.SetContext(context.Background())

			stdin := bufio.NewReader(strings.NewReader(tc.input))
			slug, err := promptNewProduct(stdin, store, cmd)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got slug %q", slug)
				}
				return
			}
			if err != nil {
				t.Fatalf("promptNewProduct: %v", err)
			}
			if slug != tc.wantSlug {
				t.Errorf("slug = %q, want %q", slug, tc.wantSlug)
			}
		})
	}
}

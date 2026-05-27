package cmd

import (
	"bufio"
	"context"
	"strings"
	"testing"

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

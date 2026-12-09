package cmd

import "testing"

func TestResetAllClearsHistoryWithoutProducts(t *testing.T) {
	for _, confirm := range []bool{false, true} {
		name, input, want := "aborted", "n\n", 1
		if confirm {
			name, input, want = "confirmed", "y\n", 0
		}
		t.Run(name, func(t *testing.T) {
			t.Setenv("XDG_DATA_HOME", t.TempDir())
			s := newCmdTestStore(t)
			if err := s.RecordInputHistory(t.Context(), "previous chat"); err != nil {
				t.Fatal(err)
			}
			withSetupInput(t, input)
			if err := resetAll(t.Context(), s); err != nil {
				t.Fatal(err)
			}
			if entries, err := s.ListInputHistory(t.Context()); err != nil || len(entries) != want {
				t.Fatalf("history after reset = %q, %v; want %d entries", entries, err, want)
			}
		})
	}
}

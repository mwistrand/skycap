package cmd

import (
	"context"
	"log/slog"
	"testing"
)

// TestInitLoggingDebugGate locks in the env gate: without SKYCAP_DEBUG the
// default logger must not be enabled at Debug level (everything skycap logs
// is Debug, so this keeps telemetry off stderr and out of the TUI screen);
// with SKYCAP_DEBUG set, Debug logging turns on.
func TestInitLoggingDebugGate(t *testing.T) {
	cases := []struct {
		name      string
		debug     string
		wantDebug bool
	}{
		{"off by default", "", false},
		{"enabled with SKYCAP_DEBUG", "1", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prev := slog.Default()
			t.Cleanup(func() { slog.SetDefault(prev) })
			t.Setenv("SKYCAP_DEBUG", tc.debug)

			closeLog := initLogging(false)
			t.Cleanup(closeLog)

			got := slog.Default().Enabled(context.Background(), slog.LevelDebug)
			if got != tc.wantDebug {
				t.Errorf("Debug enabled = %v, want %v", got, tc.wantDebug)
			}
		})
	}
}

package cmd

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/mwistrand/skycap/config"
)

// initLogging configures slog.Default() for this skycap process. Off
// by default — every slog call drops to io.Discard so package-internal
// telemetry never pollutes stderr or the TUI screen. SKYCAP_DEBUG=1
// turns logging on at LevelDebug; the destination depends on caller
// context:
//
//   - forTUI=true: write JSON to <data dir>/skycap.log so the alt-screen
//     terminal isn't corrupted by stderr writes. The file is opened
//     append-only at 0600 to mirror the rest of skycap's on-disk
//     permissions.
//   - forTUI=false: write JSON to stderr so a non-interactive run
//     (skycap setup, skycap reset, scripted invocations) surfaces
//     diagnostics inline.
//
// Returns a close function the caller must defer; it flushes the log
// file when one was opened.
func initLogging(forTUI bool) func() {
	if os.Getenv("SKYCAP_DEBUG") == "" {
		slog.SetDefault(slog.New(slog.NewJSONHandler(io.Discard, nil)))
		return func() {}
	}

	opts := &slog.HandlerOptions{Level: slog.LevelDebug}

	if !forTUI {
		slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, opts)))
		return func() {}
	}

	dir, err := config.DataDir()
	if err != nil {
		// Falling back to stderr is wrong while the TUI owns the
		// terminal; better to silently disable logging than to corrupt
		// the screen. The next non-TUI run will surface the dir error.
		slog.SetDefault(slog.New(slog.NewJSONHandler(io.Discard, nil)))
		return func() {}
	}
	path := filepath.Join(dir, "skycap.log")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		slog.SetDefault(slog.New(slog.NewJSONHandler(io.Discard, nil)))
		return func() {}
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(f, opts)))
	return func() { _ = f.Close() }
}

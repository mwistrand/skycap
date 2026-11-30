//go:build unix

package artifactfs

import (
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestOutputComponentFIFOIsRejectedPromptly(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(filepath.Join(dir, "docs"), 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		root, err := (Directory{Project: dir, Docs: "docs"}).Open(true)
		if root != nil {
			root.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("opened FIFO as output directory")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("opening a FIFO as a directory blocked")
	}
}

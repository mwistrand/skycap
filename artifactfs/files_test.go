package artifactfs

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestOpenRegularVerifiesGenerationIdentity(t *testing.T) {
	project, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file := File{Directory: Directory{Project: project, Docs: "docs"}, Path: "stories.md"}
	root, err := file.Directory.Open(true)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	file.Identity, err = WriteGenerated(root, file.Path, "original")
	if err != nil {
		t.Fatal(err)
	}
	if file.Identity == "" {
		t.Skip("filesystem does not supply a durable identity")
	}
	original, err := file.OpenRegular()
	if err != nil {
		t.Fatal(err)
	}
	defer original.Close()
	if _, err := WriteGenerated(root, file.Path, "replacement"); err != nil {
		t.Fatal(err)
	}
	if replaced, err := file.OpenRegular(); err == nil {
		replaced.Close()
		t.Fatal("opened a different generation using the original identity")
	}
	if data, err := io.ReadAll(original); err != nil || string(data) != "original" {
		t.Fatalf("opened source changed after replacement: %q, %v", data, err)
	}
}

func TestAbsoluteOutputRejectsDirectoryLinks(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(base, "linked")); err != nil {
		t.Skip(err)
	}
	dir := Directory{Project: base, Docs: filepath.Join(base, "linked", "docs")}
	if root, err := dir.Open(true); err == nil {
		root.Close()
		t.Fatal("opened absolute output through a symbolic link")
	}
	if _, err := os.Stat(filepath.Join(outside, "docs")); !os.IsNotExist(err) {
		t.Fatal("modified the link target")
	}
}

func TestSavedProjectRejectsReplacementLink(t *testing.T) {
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(parent, "other")
	if err := os.Mkdir(other, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(parent, "project")
	if err := os.Symlink("other", path); err != nil {
		t.Skip(err)
	}
	dir := Directory{Project: path, Docs: "docs"}
	if root, err := dir.Open(true); err == nil {
		root.Close()
		t.Fatal("followed replacement project link")
	}
	if _, err := os.Stat(filepath.Join(other, "docs")); !os.IsNotExist(err) {
		t.Fatal("modified unrelated project")
	}
}

func TestResetRejectsRelinkedOutputWithinProject(t *testing.T) {
	project, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := Directory{Project: project, Docs: "docs"}
	root, err := dir.Open(true)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	identity, err := WriteGenerated(root, "other/note.md", "keep")
	if err != nil {
		t.Fatal(err)
	}
	if identity == "" {
		t.Skip("filesystem does not supply a durable identity")
	}
	if err := root.Symlink("other", "original"); err != nil {
		t.Skip(err)
	}
	if n := RemoveFiles([]File{{Directory: dir, Path: "original/note.md", Identity: identity}}); n != 0 {
		t.Fatal("removed a file through a replaced directory")
	}
	if data, err := root.ReadFile("other/note.md"); err != nil || string(data) != "keep" {
		t.Fatal("unrelated file was changed")
	}
}

func TestResetVerifiesOriginalFileIdentity(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	checkout := filepath.Join(base, "checkout")
	if err := os.Mkdir(checkout, 0700); err != nil {
		t.Fatal(err)
	}
	file := File{Directory: Directory{Project: checkout, Docs: "docs"}, Path: "note.md"}
	root, err := file.Directory.Open(true)
	if err != nil {
		t.Fatal(err)
	}
	file.Identity, err = WriteGenerated(root, file.Path, "same content")
	root.Close()
	if err != nil {
		t.Fatal(err)
	}
	if file.Identity == "" {
		t.Skip("filesystem does not supply a durable identity")
	}
	if err := os.Rename(checkout, filepath.Join(base, "moved")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(checkout, 0700); err != nil {
		t.Fatal(err)
	}
	root, err = file.Directory.Open(true)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := Write(root, file.Path, "same content"); err != nil {
		t.Fatal(err)
	}
	if n := RemoveFiles([]File{file}); n != 0 {
		t.Fatal("removed a replacement checkout's file")
	}
	if data, err := root.ReadFile(file.Path); err != nil || string(data) != "same content" {
		t.Fatalf("replacement file changed: %q, %v", data, err)
	}
	file.Identity = ""
	if n := RemoveFiles([]File{file}); n != 0 {
		t.Fatal("removed an unverified schema 14 file")
	}
}

func TestWritePreservesExistingMarkdownMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix access modes")
	}
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.WriteFile("team.md", []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := root.Chmod("team.md", 0664); err != nil {
		t.Fatal(err)
	}
	if err := Write(root, "team.md", "new"); err != nil {
		t.Fatal(err)
	}
	info, err := root.Stat("team.md")
	if err != nil || info.Mode().Perm() != 0664 {
		t.Fatalf("export permissions: %v, %v", info, err)
	}
}

func TestResetRestoresClaimedReplacementWithoutClobberingNewSave(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, occupied := range []bool{false, true} {
		const claimed = ".skycap-reset-test"
		if err := Write(root, claimed, "replacement"); err != nil {
			t.Fatal(err)
		}
		if occupied {
			if err := Write(root, "note.md", "latest save"); err != nil {
				t.Fatal(err)
			}
		}
		removed, err := removeClaimed(root, claimed, "note.md", "previous file identity")
		if occupied && (err == nil || !strings.Contains(err.Error(), claimed)) || !occupied && err != nil {
			t.Fatalf("unexpected recovery message: %v", err)
		}
		if removed {
			t.Fatal("reset counted a replacement file as removed")
		}
		recovered := "note.md"
		if occupied {
			recovered = claimed
			if data, err := root.ReadFile("note.md"); err != nil || string(data) != "latest save" {
				t.Fatalf("overwrote concurrent save: %q, %v", data, err)
			}
		}
		if data, err := root.ReadFile(recovered); err != nil || string(data) != "replacement" {
			t.Fatalf("lost raced replacement: %q, %v", data, err)
		}
	}
}

func TestWriteDocumentPreservesOpenEditorHandle(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err = root.WriteFile("prd.md", []byte("checked content"), 0600); err != nil {
		t.Fatal(err)
	}
	editor, err := root.OpenFile("prd.md", os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer editor.Close()
	identity, recovery, err := WriteDocument(root, "prd.md", "accepted proposal")
	if err != nil {
		t.Fatal(err)
	}
	if identity != "" && identityAt(root, "prd.md") != identity {
		t.Fatal("recorded identity does not match published file")
	}
	// An editor can still save to the displaced inode after publication.
	if err = editor.Truncate(0); err != nil {
		t.Fatal(err)
	}
	if _, err = editor.WriteString("late in-place editor save"); err != nil {
		t.Fatal(err)
	}
	if content, err := os.ReadFile(recovery); err != nil || string(content) != "late in-place editor save" {
		t.Fatalf("lost editor save: %q, %v", content, err)
	}
	if content, err := root.ReadFile("prd.md"); err != nil || string(content) != "accepted proposal" {
		t.Fatalf("published document: %q, %v", content, err)
	}
}

func TestPublishDocumentPreservesSaveAfterClaim(t *testing.T) {
	for _, occupied := range []bool{false, true} {
		t.Run(fmt.Sprint(occupied), func(t *testing.T) {
			root, err := os.OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			for name, content := range map[string]string{"staged": "proposal", "backup": "displaced editor save"} {
				if err = root.WriteFile(name, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if occupied {
				if err = root.WriteFile("prd.md", []byte("newer atomic editor save"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			err = publishDocument(root, "staged", "prd.md", "backup")
			if occupied && !os.IsExist(err) || !occupied && err != nil {
				t.Fatalf("publish error: %v", err)
			}
			want := "proposal"
			if occupied {
				want = "newer atomic editor save"
			}
			if content, err := root.ReadFile("prd.md"); err != nil || string(content) != want {
				t.Fatalf("current document: %q, %v", content, err)
			}
			if content, err := root.ReadFile("backup"); err != nil || string(content) != "displaced editor save" {
				t.Fatalf("backup: %q, %v", content, err)
			}
		})
	}
}

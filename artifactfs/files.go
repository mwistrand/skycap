package artifactfs

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Directory identifies a checkout and its output independently of the launch directory.
type Directory struct {
	Project string
	Docs    string // project-relative output, or an absolute global output path
}

func (d Directory) BasePath() string {
	if filepath.IsAbs(d.Docs) {
		return d.Docs
	}
	return filepath.Join(d.Project, d.Docs)
}

func (d Directory) Open(create bool) (*os.Root, error) {
	if !filepath.IsAbs(d.Project) || (!filepath.IsLocal(d.Docs) && !filepath.IsAbs(d.Docs)) {
		return nil, fmt.Errorf("invalid artifact output directory")
	}
	volume := filepath.VolumeName(d.BasePath()) + string(filepath.Separator)
	root, err := os.OpenRoot(volume)
	if err != nil {
		return nil, err
	}
	if filepath.IsAbs(d.Docs) {
		return openDirs(root, strings.TrimPrefix(filepath.Clean(d.Docs), volume), create)
	}
	project, err := openDirs(root, strings.TrimPrefix(filepath.Clean(d.Project), volume), false)
	if err != nil {
		return nil, err
	}
	return openDirs(project, d.Docs, create)
}

// openDirs consumes root. A stored path must still identify real directories
// when a later export or reset reopens it, including inside the project.
func openDirs(root *os.Root, path string, create bool) (*os.Root, error) {
	for part := range strings.SplitSeq(filepath.Clean(path), string(filepath.Separator)) {
		if part == "." || part == "" {
			continue
		}
		// Keep part intermediate so Unix opens it with O_DIRECTORY, even if
		// the entry changes into a FIFO during traversal.
		dir := part + "/."
		child, err := root.OpenRoot(dir)
		if create && os.IsNotExist(err) {
			err = root.Mkdir(part, 0755)
			if err == nil || os.IsExist(err) {
				child, err = root.OpenRoot(dir)
			}
		}
		if err != nil {
			root.Close()
			return nil, err
		}
		entry, err := root.Lstat(part)
		root.Close()
		actual, statErr := child.Stat(".")
		if err != nil || statErr != nil || !os.SameFile(entry, actual) {
			child.Close()
			return nil, fmt.Errorf("artifact directory %q changed or is a symbolic link", path)
		}
		root = child
	}
	return root, nil
}

// Write replaces the directory entry so existing links cannot redirect the write.
func Write(root *os.Root, name string, content string) error {
	_, err := WriteGenerated(root, name, content)
	return err
}

// WriteGenerated returns the identity of the file it publishes, captured from
// the open temporary file. An unsupported filesystem returns an empty identity.
func WriteGenerated(root *os.Root, name, content string) (string, error) {
	return write(root, name, strings.NewReader(content), nil, nil)
}

// WriteDocument preserves the displaced entry, including later saves through
// open editor handles, and reports its recovery path even if publication fails.
func WriteDocument(root *os.Root, name, content string) (identity, recovery string, err error) {
	identity, err = write(root, name, strings.NewReader(content), nil, &recovery)
	return
}

// Copy copies an open artifact, preserving its identity when exported onto itself.
func Copy(root *os.Root, name string, src *os.File) error {
	info, err := src.Stat()
	if err != nil {
		return err
	}
	_, err = write(root, name, src, info, nil)
	return err
}

func write(root *os.Root, name string, content io.Reader, source os.FileInfo, recovery *string) (string, error) {
	if !filepath.IsLocal(name) || filepath.Clean(name) == "." {
		return "", fmt.Errorf("invalid artifact path %q", name)
	}
	base, err := root.OpenRoot(".")
	if err != nil {
		return "", err
	}
	parent, err := openDirs(base, filepath.Dir(name), true)
	if err != nil {
		return "", err
	}
	defer parent.Close()
	name = filepath.Base(name)
	entry, err := parent.Lstat(name)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if source != nil && os.SameFile(source, entry) {
		return "", nil
	}

	tmp := ".skycap-" + rand.Text()
	f, err := parent.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	defer parent.Remove(tmp)
	defer f.Close()
	if _, err := io.Copy(f, content); err != nil {
		return "", err
	}
	if entry != nil && entry.Mode().IsRegular() {
		if err := f.Chmod(entry.Mode().Perm()); err != nil {
			return "", err
		}
	}
	id := fileIdentity(f)
	if err := f.Close(); err != nil {
		return "", err
	}
	if recovery != nil {
		backup := ".skycap-document-" + rand.Text() + ".bak"
		if err := parent.Rename(name, backup); err != nil && !os.IsNotExist(err) {
			return "", err
		} else if err == nil {
			*recovery = filepath.Join(parent.Name(), backup)
		}
		if err := publishDocument(parent, tmp, name, backup); err != nil {
			return "", err
		}
		return id, nil
	}
	if err := parent.Rename(tmp, name); err != nil {
		return "", err
	}
	return id, nil
}

func publishDocument(parent *os.Root, tmp, name, backup string) error {
	// Link publishes only if the destination is free, preserving any newer save.
	if err := parent.Link(tmp, name); err != nil {
		// Restore the previous entry only if the destination is still free.
		_ = parent.Link(backup, name)
		return err
	}
	return nil
}

type File struct {
	Directory
	Path     string
	Identity string
}

// OpenParent pins the generated file's original parent for a read or reset.
func (f File) OpenParent() (*os.Root, error) {
	if !filepath.IsLocal(f.Path) || filepath.Clean(f.Path) == "." {
		return nil, fmt.Errorf("invalid artifact path %q", f.Path)
	}
	base, err := f.Directory.Open(false)
	if err != nil {
		return nil, err
	}
	return openDirs(base, filepath.Dir(f.Path), false)
}

// OpenRegular opens the recorded location for reading and checks the opened
// file against the directory entry and any supplied identity without following links.
func (f File) OpenRegular() (*os.File, error) {
	parent, err := f.OpenParent()
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	file, err := openRegular(parent, filepath.Base(f.Path))
	if err != nil {
		return nil, err
	}
	if f.Identity != "" && fileIdentity(file) != f.Identity {
		file.Close()
		return nil, fmt.Errorf("artifact file %q no longer matches the recorded generation — regenerate it before exporting", f.Path)
	}
	return file, nil
}

func openRegular(parent *os.Root, name string) (*os.File, error) {
	entry, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !entry.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular artifact file at %q", name)
	}
	f, err := parent.OpenFile(name, os.O_RDONLY|nonblock, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if !os.SameFile(entry, info) {
		f.Close()
		return nil, fmt.Errorf("artifact file changed while opening %q", name)
	}
	return f, nil
}

// CurrentIdentity identifies the file currently at this location, including
// when another record names it through a different checkout or spelling.
func (f File) CurrentIdentity() string {
	parent, err := f.OpenParent()
	if err != nil {
		return ""
	}
	defer parent.Close()
	return identityAt(parent, filepath.Base(f.Path))
}

func identityAt(parent *os.Root, name string) string {
	f, err := openRegular(parent, name)
	if err != nil {
		return ""
	}
	defer f.Close()
	return fileIdentity(f)
}

func RemoveFiles(files []File) int {
	removed, _ := RemoveVerifiedFiles(files)
	return removed
}

// RemoveVerifiedFiles returns recovery paths in an error when a concurrent
// save prevents a displaced entry from returning to its original name.
func RemoveVerifiedFiles(files []File) (int, error) {
	removed := 0
	var failures []error
	for _, file := range files {
		ok, err := file.remove()
		if err != nil {
			failures = append(failures, err)
		}
		if ok {
			removed++
		}
	}
	return removed, errors.Join(failures...)
}

func (file File) remove() (bool, error) {
	if file.Identity == "" {
		return false, nil
	}
	parent, err := file.OpenParent()
	if err != nil {
		return false, nil
	}
	defer parent.Close()
	name := filepath.Base(file.Path)
	if identityAt(parent, name) != file.Identity {
		return false, nil
	}
	// Claim the entry before unlinking. A concurrent save can now publish
	// a new file at name without reset removing it.
	claimed := ".skycap-reset-" + rand.Text()
	if err := parent.Rename(name, claimed); err != nil {
		return false, nil
	}
	return removeClaimed(parent, claimed, name, file.Identity)
}

func removeClaimed(parent *os.Root, claimed, name, identity string) (bool, error) {
	if identityAt(parent, claimed) == identity && parent.Remove(claimed) == nil {
		return true, nil
	}

	// Restore a raced replacement only if the original name is still free.
	if err := parent.Link(claimed, name); err == nil {
		if parent.Remove(claimed) == nil {
			return false, nil
		}
	}
	return false, fmt.Errorf("reset preserved a copy of %q at %q", name, filepath.Join(parent.Name(), claimed))
}

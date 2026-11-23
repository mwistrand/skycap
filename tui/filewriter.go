package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mwistrand/skycap/config"
)

// ResolveArtifactPath builds the relative file path for an artifact.
//
// Product-level: product.{type}.md (or product.deep-dive.{topic}.md)
// Feature-level: features/{slug}/{type}.md (or features/{slug}/deep-dive.{topic}.md)
// The optional draft flag gives feature drafts a separate durable file.
func ResolveArtifactPath(cfg *config.ProjectConfig, artifactType string, featureSlug string, topic string, draft ...bool) string {
	safeTopic := config.Slugify(topic)

	if featureSlug != "" {
		if artifactType == "deep-dive" && safeTopic != "" {
			return fmt.Sprintf("features/%s/deep-dive.%s.md", featureSlug, safeTopic)
		}
		if len(draft) > 0 && draft[0] {
			return fmt.Sprintf("features/%s/%s.draft.md", featureSlug, artifactType)
		}
		return fmt.Sprintf("features/%s/%s.md", featureSlug, artifactType)
	}

	if artifactType == "deep-dive" && safeTopic != "" {
		return fmt.Sprintf("product.deep-dive.%s.md", safeTopic)
	}
	return fmt.Sprintf("product.%s.md", artifactType)
}

// ResolveArtifactBasePath returns the base directory for artifact output.
// Uses the project config's output.docs path, or a default based on the product slug.
func ResolveArtifactBasePath(cfg *config.ProjectConfig, productSlug string) string {
	if cfg != nil && cfg.Output.Docs != "" {
		return cfg.Output.Docs
	}
	return fmt.Sprintf("./docs/%s", productSlug)
}

// WriteArtifact writes content to the given path, creating directories as needed.
// Returns the word count.
//
// relativePath is validated to stay inside basePath: ResolveArtifactPath
// only produces Slugify'd names today, but the same writer also serves
// /export markdown, which copies whatever artifact.FilePath the store
// has on file. If a future code path (import, sync from a remote) ever
// inserts a row with `..` segments or an absolute path, the check below
// keeps the write contained instead of silently traversing.
func WriteArtifact(basePath string, relativePath string, content string) (int, error) {
	fullPath, err := safeJoin(basePath, relativePath)
	if err != nil {
		return 0, err
	}

	dir := filepath.Dir(fullPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return 0, fmt.Errorf("create directory %s: %w", dir, err)
	}

	if err := os.WriteFile(fullPath, []byte(content), 0644); err != nil {
		return 0, fmt.Errorf("write file %s: %w", fullPath, err)
	}

	wordCount := len(strings.Fields(content))
	return wordCount, nil
}

// safeJoin returns filepath.Join(base, rel) only when the result is
// strictly under base. Rejects absolute relative paths and paths that
// escape via `..`. Both inputs are resolved to absolute form via
// filepath.Abs so a symlink-free in-tree path passes the prefix check
// even when callers hand us relative bases (the default ./docs/<slug>
// shape).
func safeJoin(base, rel string) (string, error) {
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("artifact path %q must be relative, not absolute", rel)
	}
	absBase, err := filepath.Abs(base)
	if err != nil {
		return "", fmt.Errorf("resolve base path: %w", err)
	}
	cleaned := filepath.Join(absBase, rel)
	// Compare against the base with a trailing separator so a sibling
	// directory like "<base>-evil" isn't accepted as "under base".
	prefix := absBase + string(filepath.Separator)
	if cleaned != absBase && !strings.HasPrefix(cleaned, prefix) {
		return "", fmt.Errorf("artifact path %q escapes base %q", rel, base)
	}
	return cleaned, nil
}

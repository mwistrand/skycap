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
func ResolveArtifactPath(cfg *config.ProjectConfig, artifactType string, featureSlug string, topic string) string {
	safeTopic := slugify(topic)

	if featureSlug != "" {
		if artifactType == "deep-dive" && safeTopic != "" {
			return fmt.Sprintf("features/%s/deep-dive.%s.md", featureSlug, safeTopic)
		}
		return fmt.Sprintf("features/%s/%s.md", featureSlug, artifactType)
	}

	if artifactType == "deep-dive" && safeTopic != "" {
		return fmt.Sprintf("product.deep-dive.%s.md", safeTopic)
	}
	return fmt.Sprintf("product.%s.md", artifactType)
}

// slugify converts a string to a filesystem-safe slug.
func slugify(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, " ", "-")
	var result strings.Builder
	for _, c := range s {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' {
			result.WriteRune(c)
		}
	}
	return strings.Trim(result.String(), "-")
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
func WriteArtifact(basePath string, relativePath string, content string) (int, error) {
	fullPath := filepath.Join(basePath, relativePath)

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

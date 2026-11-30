package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mwistrand/skycap/artifactfs"
	"github.com/mwistrand/skycap/config"
	"github.com/mwistrand/skycap/db"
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

func (a *App) artifactOutput() (artifactfs.Directory, error) {
	cfg := a.projectCfg
	if cfg != nil && cfg.Product != a.ctx.ProductSlug {
		cfg = nil
	}
	if cfg != nil && cfg.Output.Docs != "" {
		return projectOutput(cfg, cfg.Output.Docs)
	}
	if a.globalCfg == nil || a.globalCfg.Defaults.OutputDir == "" {
		return projectOutput(cfg, ResolveArtifactBasePath(cfg, a.ctx.ProductSlug))
	}
	if slug := a.ctx.ProductSlug; !filepath.IsLocal(slug) || filepath.Base(slug) != slug || slug == "." {
		return artifactfs.Directory{}, fmt.Errorf("invalid product slug %q", slug)
	}
	base := a.globalCfg.Defaults.OutputDir
	if base == "~" || strings.HasPrefix(base, "~/") || strings.HasPrefix(base, "~"+string(filepath.Separator)) {
		home, err := os.UserHomeDir()
		if err != nil {
			return artifactfs.Directory{}, fmt.Errorf("resolve global output directory: %w", err)
		}
		base = filepath.Join(home, strings.TrimPrefix(base[1:], string(filepath.Separator)))
	}
	output, err := projectOutput(cfg, ".")
	if err != nil {
		return artifactfs.Directory{}, err
	}
	if !filepath.IsAbs(base) {
		base = filepath.Join(output.Project, base)
	}
	output.Docs = filepath.Join(base, a.ctx.ProductSlug)
	return output, nil
}

// WriteArtifact writes content to the given path, creating directories as needed.
// Returns the word count.
func WriteArtifact(basePath, relativePath, content string) (int, error) {
	root, err := openExportDir(basePath)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	if err := artifactfs.Write(root, relativePath, content); err != nil {
		return 0, err
	}
	return len(strings.Fields(content)), nil
}

func openExportDir(path string) (*os.Root, error) {
	if err := os.MkdirAll(path, 0755); err != nil {
		return nil, err
	}
	return os.OpenRoot(path + string(filepath.Separator) + ".")
}

func projectOutput(cfg *config.ProjectConfig, base string) (artifactfs.Directory, error) {
	var project string
	if cfg != nil {
		project = cfg.Directory
	}
	if project == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return artifactfs.Directory{}, err
		}
		project, err = filepath.EvalSymlinks(cwd)
		if err != nil {
			return artifactfs.Directory{}, err
		}
	}
	docs, err := config.LocalOutputDir(project, base)
	return artifactfs.Directory{Project: project, Docs: docs}, err
}

func openArtifact(artifact *db.Artifact) (*os.File, error) {
	if artifact.Directory.Project == "" {
		return nil, fmt.Errorf("source directory for %s was never recorded — regenerate it before exporting", artifact.FilePath)
	}
	return (artifactfs.File{Directory: artifact.Directory, Path: artifact.FilePath}).OpenRegular()
}

func copyArtifact(target string, artifact *db.Artifact) error {
	src, err := openArtifact(artifact)
	if err != nil {
		return err
	}
	defer src.Close()
	dest, err := openExportDir(target)
	if err != nil {
		return err
	}
	defer dest.Close()
	return artifactfs.Copy(dest, artifact.FilePath, src)
}

package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// AppContext holds the resolved product/feature/session context.
type AppContext struct {
	ProductSlug string `json:"product_slug"`
	FeatureSlug string `json:"feature_slug,omitempty"`
	SessionID   string `json:"session_id,omitempty"`
}

// ResolveContext determines the active context using the priority order:
//  1. .skycaprc in cwd or ancestor directory → product slug
//  2. ~/.skycap/context.json → product slug, feature slug, session ID
//  3. Empty context (callers check what's set)
func ResolveContext() (*AppContext, error) {
	return resolveContextFrom("", "")
}

// resolveContextFrom is the testable version of ResolveContext.
// If startDir is empty, uses cwd. If globalDir is empty, uses ~/.skycap.
func resolveContextFrom(startDir, globalDir string) (*AppContext, error) {
	ctx := &AppContext{}

	// 1. Check .skycaprc
	projectCfg, _, err := FindProjectConfig(startDir)
	if err != nil {
		return nil, err
	}
	if projectCfg != nil {
		ctx.ProductSlug = projectCfg.Product
	}

	// 2. Fall back to context.json for anything not set by .skycaprc
	saved, err := loadContextJSON(globalDir)
	if err != nil {
		return nil, err
	}
	if saved != nil {
		if ctx.ProductSlug == "" {
			ctx.ProductSlug = saved.ProductSlug
		}
		// Feature and session always come from context.json
		ctx.FeatureSlug = saved.FeatureSlug
		ctx.SessionID = saved.SessionID
	}

	return ctx, nil
}

// SaveContext writes the current context to ~/.skycap/context.json.
func SaveContext(ctx *AppContext) error {
	return saveContextTo(ctx, "")
}

func saveContextTo(ctx *AppContext, globalDir string) error {
	if globalDir == "" {
		var err error
		globalDir, err = SkycapDir()
		if err != nil {
			return err
		}
	}

	path := filepath.Join(globalDir, "context.json")
	data, err := json.MarshalIndent(ctx, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal context: %w", err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		return fmt.Errorf("write context: %w", err)
	}
	return nil
}

func loadContextJSON(globalDir string) (*AppContext, error) {
	if globalDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, nil // can't find home, skip
		}
		globalDir = filepath.Join(home, ".skycap")
	}

	path := filepath.Join(globalDir, "context.json")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read context.json: %w", err)
	}

	ctx := &AppContext{}
	if err := json.Unmarshal(data, ctx); err != nil {
		return nil, fmt.Errorf("parse context.json: %w", err)
	}
	return ctx, nil
}

package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mwistrand/skycap/artifactfs"
	"github.com/mwistrand/skycap/config"
	"github.com/mwistrand/skycap/db"
)

func TestProductDeleteRequiresConfirmation(t *testing.T) {
	a, id, path := generatedDocument(t)
	session, dbSession, appCtx := a.session, a.dbSession, *a.ctx
	r := documentCommand(t, a, "/product delete skycap")
	preview := r.ChatMessages[0].Content
	if !strings.Contains(preview, "WARNING") || !strings.Contains(preview, "/product delete skycap confirm") {
		t.Fatalf("missing deletion warning or confirmation command: %s", preview)
	}
	a.applyCommandResult(r)
	if a.session != session || a.dbSession != dbSession || *a.ctx != appCtx || a.documentID != id {
		t.Fatal("preview changed active context")
	}
	if p, err := a.store.GetProduct(ctx(), "skycap"); err != nil || p == nil {
		t.Fatalf("preview removed product: %+v %v", p, err)
	}
	if h, err := a.store.DocumentHistory(ctx(), id); err != nil || len(h) != 1 {
		t.Fatalf("preview changed document history: %+v %v", h, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestProductDeleteConfirmedClearsActiveContext(t *testing.T) {
	for _, command := range []string{"/product delete skycap confirm", "/reset skycap confirm"} {
		t.Run(command, func(t *testing.T) {
			t.Chdir(t.TempDir())
			a, id, path := generatedDocument(t)
			p, err := a.store.GetProduct(ctx(), "skycap")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := a.store.CreateFeature(ctx(), p.ID, "auth", "Auth", ""); err != nil {
				t.Fatal(err)
			}
			if _, err := a.store.CreateProduct(ctx(), "other", "Other", ""); err != nil {
				t.Fatal(err)
			}
			a.ctx.FeatureSlug = "auth"
			a.contextBar.SetProduct(p.Name)
			a.prompt.SetProduct(p.Name)
			dbSession := a.dbSession
			r := documentCommand(t, a, command)
			a.applyCommandResult(r)
			if !strings.Contains(r.ChatMessages[0].Content, "Deleted product") {
				t.Fatal(r.ChatMessages)
			}
			if a.documentID != "" || a.session != nil || a.dbSession != nil || *a.ctx != (config.AppContext{}) {
				t.Fatalf("deleted product is still active: %+v", a.ctx)
			}
			if a.contextBar.productName != "" || a.prompt.productName != "" {
				t.Fatal("deleted product is still displayed")
			}
			saved, err := config.ResolveContext()
			if err != nil || *saved != (config.AppContext{}) {
				t.Fatalf("deleted context persisted: %+v %v", saved, err)
			}
			products, err := a.store.ListProducts(ctx())
			if err != nil || len(products) != 1 || products[0].Slug != "other" {
				t.Fatalf("remaining products: %+v %v", products, err)
			}
			if f, err := a.store.ListFeatures(ctx(), p.ID); err != nil || len(f) != 0 {
				t.Fatalf("orphaned features: %+v %v", f, err)
			}
			if h, err := a.store.DocumentHistory(ctx(), id); err != nil || len(h) != 0 {
				t.Fatalf("orphaned document history: %+v %v", h, err)
			}
			if cp, err := a.store.GetLatestCheckpoint(ctx(), dbSession.ID); err != nil || cp != nil {
				t.Fatalf("orphaned checkpoint: %+v %v", cp, err)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("generated file survived deletion: %v", err)
			}
		})
	}
}

func TestProductDeleteOtherPreservesActiveContext(t *testing.T) {
	a, id, path := generatedDocument(t)
	if _, err := a.store.CreateProduct(ctx(), "other", "Other", ""); err != nil {
		t.Fatal(err)
	}
	session, dbSession, appCtx := a.session, a.dbSession, *a.ctx
	a.applyCommandResult(documentCommand(t, a, "/product delete other confirm"))
	if a.session != session || a.dbSession != dbSession || *a.ctx != appCtx || a.documentID != id {
		t.Fatal("deleting another product changed active context")
	}
	if p, err := a.store.GetProduct(ctx(), "other"); err != nil || p != nil {
		t.Fatalf("other product survived deletion: %+v %v", p, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("active document removed: %v", err)
	}
}

func TestProductDeletePreservesProtectedFiles(t *testing.T) {
	for _, kind := range []string{"shared", "replaced", "external", "legacy"} {
		t.Run(kind, func(t *testing.T) {
			a, id, path := generatedDocument(t)
			d, err := a.findDocument(ctx(), id)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "shared":
				p, err := a.store.CreateProduct(ctx(), "other", "Other", "")
				if err != nil {
					t.Fatal(err)
				}
				file := artifactfs.File{Directory: d.Directory, Path: d.FilePath}
				_, err = a.store.RecordGeneratedArtifact(ctx(), p.ID, nil, "prd", "Shared PRD", file, false)
				if err != nil {
					t.Fatal(err)
				}
			case "replaced":
				if err := os.WriteFile(path+".edit", []byte("# Replacement"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(path+".edit", path); err != nil {
					t.Fatal(err)
				}
			case "external", "legacy":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				path = filepath.Join(a.projectCfg.Directory, kind+".md")
				if err := os.WriteFile(path, []byte("# Existing file"), 0600); err != nil {
					t.Fatal(err)
				}
				if kind == "external" {
					_, err = a.store.RecordExternalArtifact(ctx(), d.ProductID, nil, "design", "Design", path)
				} else {
					_, err = a.store.RecordArtifact(ctx(), d.ProductID, nil, "prd", "Legacy PRD", path)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := config.WriteProjectConfig(a.projectCfg.Directory, a.projectCfg); err != nil {
				t.Fatal(err)
			}
			a.applyCommandResult(documentCommand(t, a, "/product delete skycap confirm"))
			for _, preserved := range []string{path, filepath.Join(a.projectCfg.Directory, ".skycaprc")} {
				if _, err := os.Stat(preserved); err != nil {
					t.Fatalf("removed protected file %s: %v", preserved, err)
				}
			}
		})
	}
}

type failedProductDeleteStore struct{ db.Store }

func (s failedProductDeleteStore) DeleteProduct(context.Context, string) error {
	return fmt.Errorf("deletion failed")
}

func TestProductDeleteRejectsInvalidInputAndPreservesDataOnFailure(t *testing.T) {
	a, id, path := generatedDocument(t)
	for _, command := range []string{
		"/product delete", "/product delete confirm", `/product delete "" confirm`, "/product delete skycap yes",
		"/product delete skycap extra confirm", "/product delete unknown confirm",
	} {
		r, _ := a.tryDispatchCommand(command)
		if r.Err == nil {
			t.Fatalf("%s should fail", command)
		}
	}
	a.store = failedProductDeleteStore{a.store}
	r, _ := a.tryDispatchCommand("/product delete skycap confirm")
	if r.Err == nil || !strings.Contains(r.Err.Error(), "deletion failed") {
		t.Fatalf("missing database failure: %+v", r)
	}
	a.applyCommandResult(r)
	if a.documentID != id || a.session == nil || a.dbSession == nil || a.ctx.ProductSlug != "skycap" {
		t.Fatal("failed deletion changed active context")
	}
	if p, err := a.store.GetProduct(ctx(), "skycap"); err != nil || p == nil {
		t.Fatalf("failed deletion removed product: %+v %v", p, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("failed deletion removed file: %v", err)
	}
}

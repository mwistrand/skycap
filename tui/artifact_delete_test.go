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

func TestArtifactDeleteRequiresConfirmationAndClearsActiveDocument(t *testing.T) {
	a, id, path := generatedDocument(t)
	session, dbSession := a.session, a.dbSession
	preview := documentCommand(t, a, "/artifact delete prd").ChatMessages[0].Content
	if !strings.Contains(preview, "/artifact delete "+id+" confirm") || a.session != session || a.documentID != id {
		t.Fatalf("confirmation changed context or missed stable ID: %s", preview)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if h, err := a.store.DocumentHistory(ctx(), id); err != nil || len(h) != 1 {
		t.Fatalf("preview changed history: %+v %v", h, err)
	}
	documentCommand(t, a, "/artifact delete confirm")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("generated file still exists: %v", err)
	}
	if a.documentID != "" || a.session != nil || a.dbSession != nil || a.ctx.SessionID != "" {
		t.Fatal("deleted document is still active")
	}
	saved, err := config.ResolveContext()
	if err != nil || saved.SessionID != "" {
		t.Fatalf("deleted session persisted in context: %+v %v", saved, err)
	}
	if cp, err := a.store.GetLatestCheckpoint(ctx(), dbSession.ID); err != nil || cp != nil {
		t.Fatalf("orphaned discussion: %+v %v", cp, err)
	}
	if _, err := a.findDocument(ctx(), id); err == nil {
		t.Fatal("deleted document still resolves")
	}
}

func TestArtifactDeletePreservesOtherFilesAndActiveConversation(t *testing.T) {
	for _, kind := range []string{"shared", "replaced", "external", "legacy", "missing"} {
		t.Run(kind, func(t *testing.T) {
			a, id, path := generatedDocument(t)
			d, err := a.findDocument(ctx(), id)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "shared":
				// Another record owns the same file through an equivalent directory.
				file := artifactfs.File{Directory: artifactfs.Directory{Project: d.Directory.BasePath(), Docs: "."}, Path: d.FilePath}
				if _, err = a.store.RecordGeneratedArtifact(ctx(), d.ProductID, nil, "prd", "Shared PRD", file, false); err != nil {
					t.Fatal(err)
				}
			case "replaced":
				if err = os.WriteFile(path+".edit", []byte("# Editor replacement"), 0600); err != nil {
					t.Fatal(err)
				}
				if err = os.Rename(path+".edit", path); err != nil {
					t.Fatal(err)
				}
			case "external":
				d, err = a.store.RecordExternalArtifact(ctx(), d.ProductID, nil, "design", "Design", path)
				if err != nil {
					t.Fatal(err)
				}
			case "legacy":
				d, err = a.store.RecordArtifact(ctx(), d.ProductID, nil, "prd", "Legacy PRD", path)
				if err != nil {
					t.Fatal(err)
				}
			case "missing":
				if err = os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			backup := filepath.Join(filepath.Dir(path), ".skycap-document-test.bak")
			if err = os.WriteFile(backup, []byte("# Recovery"), 0600); err != nil {
				t.Fatal(err)
			}
			documentCommand(t, a, "/session start")
			session, dbSession := a.session, a.dbSession
			result := documentCommand(t, a, "/artifact delete "+d.ID+" confirm")
			if !strings.Contains(result.ChatMessages[0].Content, "No file was removed") {
				t.Fatal(result.ChatMessages)
			}
			if a.session != session || a.dbSession != dbSession {
				t.Fatal("deleting another document changed the active conversation")
			}
			if kind != "missing" {
				if _, err = os.Stat(path); err != nil {
					t.Fatalf("deleted protected file: %v", err)
				}
			}
			if _, err = os.Stat(backup); err != nil {
				t.Fatalf("deleted recovery backup: %v", err)
			}
			if _, err = a.findArtifact(ctx(), d.ID); err == nil {
				t.Fatal("artifact registration still exists")
			}
		})
	}
}

type failedArtifactDeleteStore struct{ db.Store }

func (s failedArtifactDeleteStore) DeleteArtifact(context.Context, string, string) ([]artifactfs.File, error) {
	return nil, fmt.Errorf("deletion failed")
}

func TestArtifactDeleteFailurePreservesDocument(t *testing.T) {
	a, id, path := generatedDocument(t)
	session, dbSession := a.session, a.dbSession
	a.store = failedArtifactDeleteStore{a.store}
	for _, command := range []string{"/artifact delete prd extra confirm", "/artifact delete unknown confirm", "/artifact delete prd confirm"} {
		r, _ := a.tryDispatchCommand(command)
		if r.Err == nil {
			t.Fatalf("%s should fail", command)
		}
		if a.documentID != id || a.session != session || a.dbSession != dbSession {
			t.Fatalf("%s changed active document/session", command)
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("%s removed the file: %v", command, err)
		}
	}
}

func TestArtifactDeleteSourceInvalidatesPendingOnlyDependency(t *testing.T) {
	a, sourceID, _ := generatedDocument(t)
	r := documentCommand(t, a, "/generate competitive")
	r.Generation.DocumentInputs = nil // The dependency exists only in the pending revision.
	a.generation = r.Generation
	m := a.completeGenerationCmd("# Competitive analysis")().(generationCompletedMsg)
	if m.err != nil {
		t.Fatal(m.err)
	}
	a.Update(m)
	targetID := m.documentID
	r = documentCommand(t, a, "/artifact revise")
	a.generation = r.Generation
	m = a.completeGenerationCmd("# Proposed analysis")().(generationCompletedMsg)
	if m.err != nil {
		t.Fatal(m.err)
	}
	documentCommand(t, a, "/artifact delete "+sourceID+" confirm")
	r, _ = a.tryDispatchCommand("/artifact apply")
	if r.Err == nil || !strings.Contains(r.Err.Error(), "/artifact revise") || strings.Contains(r.Err.Error(), "FOREIGN KEY") {
		t.Fatalf("apply should guide a new revision: %+v", r)
	}
	if diff := documentCommand(t, a, "/artifact diff").ChatMessages[0].Content; !strings.Contains(diff, "No pending proposal") {
		t.Fatal(diff)
	}
	show := documentCommand(t, a, "/artifact show").ChatMessages[0].Content
	if !strings.Contains(show, "needs-review") || !strings.Contains(show, "/artifact revise") {
		t.Fatalf("missing review guidance: %s", show)
	}
	r = documentCommand(t, a, "/artifact revise")
	if len(r.Generation.DocumentInputs) != 0 {
		t.Fatalf("revision still references deleted source: %+v", r.Generation)
	}
	a.generation = r.Generation
	m = a.completeGenerationCmd("# Revised analysis")().(generationCompletedMsg)
	if m.err != nil {
		t.Fatal(m.err)
	}
	documentCommand(t, a, "/artifact apply")
	h, err := a.store.DocumentHistory(ctx(), targetID)
	if err != nil || len(h) != 2 || h[1].Content != "# Revised analysis" {
		t.Fatalf("could not apply fresh proposal: %+v %v", h, err)
	}
}

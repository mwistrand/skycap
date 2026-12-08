package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mwistrand/skycap/artifactfs"
	"github.com/mwistrand/skycap/config"
)

func documentCommand(t *testing.T, a *App, command string) *CommandResult {
	t.Helper()
	r, ok := a.tryDispatchCommand(command)
	if !ok || r.Err != nil {
		t.Fatalf("%s: %+v", command, r.Err)
	}
	return r
}

func generatedDocument(t *testing.T) (*App, string, string) {
	t.Helper()
	a := newTestApp(t)
	setupCompleteProduct(t, a)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.projectCfg = &config.ProjectConfig{Product: "skycap", Directory: dir, Output: config.ProjectOutputConfig{Docs: "docs"}}
	r := documentCommand(t, a, "/generate prd")
	a.generation = r.Generation
	m := a.completeGenerationCmd("# PRD\n\n## Open Questions\nShared workspaces?\n")().(generationCompletedMsg)
	if m.err != nil {
		t.Fatal(m.err)
	}
	a.Update(m)
	if a.documentID == "" || a.session == nil {
		t.Fatal("generation did not open document conversation")
	}
	return a, m.documentID, m.path
}

func TestDocumentIterationAndResume(t *testing.T) {
	a, id, path := generatedDocument(t)
	a.session.AddUser("Personal workspaces only. Sharing is out of scope.")
	a.session.AddAssistant("Agreed. Viewer invitations remain open.")
	bytes, err := a.session.MarshalMessages()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.store.SaveCheckpoint(ctx(), a.dbSession.ID, "discussion", bytes); err != nil {
		t.Fatal(err)
	}
	r := documentCommand(t, a, "/artifact revise")
	if !strings.Contains(r.StreamRequest.System, "Shared workspaces?") || !strings.Contains(r.StreamRequest.Messages[0].Content, "Personal workspaces") {
		t.Fatalf("missing revision context: %+v", r.StreamRequest)
	}
	a.generation = r.Generation
	proposed := "# PRD\n\nPersonal workspaces only. Sharing is out of scope.\n\n## Open Questions\nViewer invitations?\n"
	m := a.completeGenerationCmd(proposed)().(generationCompletedMsg)
	if m.err != nil || !m.proposal {
		t.Fatalf("proposal=%+v", m)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "Personal workspaces") {
		t.Fatal("proposal overwrote saved file")
	}
	reopened := newTestApp(t)
	reopened.store = a.store
	reopened.ctx = a.ctx
	reopened.projectCfg = a.projectCfg
	a = reopened
	documentCommand(t, a, "/artifact open prd")
	if len(a.session.Messages) != 2 {
		t.Fatalf("lost conversation: %+v", a.session.Messages)
	}
	diff := documentCommand(t, a, "/artifact diff").ChatMessages[0].Content
	if !strings.Contains(diff, "-Shared workspaces?") || !strings.Contains(diff, "+Viewer invitations?") {
		t.Fatal(diff)
	}
	documentCommand(t, a, "/artifact apply")
	if b, _ := os.ReadFile(path); string(b) != proposed {
		t.Fatalf("file=%s", b)
	}
	h, err := a.store.DocumentHistory(ctx(), id)
	if err != nil || len(h) != 2 {
		t.Fatalf("history=%+v err=%v", h, err)
	}
	resolved, err := a.resolveDocumentReferences(ctx(), "Compare @prd:v1 and @prd")
	if err != nil || !strings.Contains(resolved, "Shared workspaces?") || !strings.Contains(resolved, "Viewer invitations?") {
		t.Fatalf("references=%s err=%v", resolved, err)
	}
	if _, err = a.resolveDocumentReferences(ctx(), "@prd:v99"); err == nil {
		t.Fatal("missing revision accepted")
	}
	r = documentCommand(t, a, "/generate prd")
	if r.Generation.DocumentID != id || r.Generation.DocumentBase != 2 {
		t.Fatalf("regeneration lost identity: %+v", r.Generation)
	}
}

func TestDocumentExternalEditConflictImportAndDiscard(t *testing.T) {
	a, id, path := generatedDocument(t)
	w, err := a.store.DocumentWork(ctx(), id)
	if err != nil {
		t.Fatal(err)
	}
	w.Base = 1
	w.Proposal = "# Proposed"
	if err = a.store.SaveDocumentWork(ctx(), id, w); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path+".edited", []byte("# Edited externally"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(path+".edited", path); err != nil {
		t.Fatal(err)
	}
	r, _ := a.tryDispatchCommand("/artifact apply")
	if r.Err == nil || !strings.Contains(r.Err.Error(), "externally") {
		t.Fatalf("conflict=%+v", r)
	}
	documentCommand(t, a, "/artifact import")
	h, err := a.store.DocumentHistory(ctx(), id)
	if err != nil || len(h) != 2 || h[1].Content != "# Edited externally" {
		t.Fatalf("history=%+v err=%v", h, err)
	}
	w, err = a.store.DocumentWork(ctx(), id)
	if err != nil {
		t.Fatal(err)
	}
	w.Proposal = "# New"
	w.Base = 2
	if err = a.store.SaveDocumentWork(ctx(), id, w); err != nil {
		t.Fatal(err)
	}
	documentCommand(t, a, "/artifact discard")
	if b, _ := os.ReadFile(path); string(b) != "# Edited externally" {
		t.Fatal("discard changed file")
	}
	p, err := a.store.CreateProduct(ctx(), "other", "Other", "")
	if err != nil {
		t.Fatal(err)
	}
	a.ctx.ProductSlug = p.Slug
	r, _ = a.tryDispatchCommand("/artifact open " + id)
	if r.Err == nil {
		t.Fatal("cross-product document opened")
	}
}

func TestDocumentDiffUnchanged(t *testing.T) {
	if got := documentDiff("same\n", "same\n"); got != "No changes." {
		t.Fatal(got)
	}
	if got := documentDiff("a\nb\nc", "a\nd\nc"); !strings.Contains(got, "-b\n+d\n") || strings.Contains(got, "-a") {
		t.Fatal(got)
	}
}

func TestDocumentGenerationUsesPinnedPRD(t *testing.T) {
	a, id, _ := generatedDocument(t)
	r := documentCommand(t, a, "/generate competitive")
	if !strings.Contains(r.StreamRequest.System, "@prd:v1") || len(r.Generation.DocumentInputs) != 1 || r.Generation.DocumentInputs[0].SourceID != id {
		t.Fatalf("missing PRD context: %+v", r.Generation)
	}
}

func TestDocumentStaleProposalAndSync(t *testing.T) {
	a, id, _ := generatedDocument(t)
	w, err := a.store.DocumentWork(ctx(), id)
	if err != nil {
		t.Fatal(err)
	}
	w.Base = 1
	w.Proposal = "# Old proposal"
	if err = a.store.SaveDocumentRevision(ctx(), id, 1, "# Newer revision", "Another session"); err != nil {
		t.Fatal(err)
	}
	if err = a.store.SaveDocumentWork(ctx(), id, w); err != nil {
		t.Fatal(err)
	}
	r, _ := a.tryDispatchCommand("/artifact apply")
	if r.Err == nil {
		t.Fatal("stale proposal accepted")
	}
	// Restoring a committed snapshot after a failed file projection is explicit.
	documentCommand(t, a, "/artifact sync")
	h, err := a.store.DocumentHistory(ctx(), id)
	if err != nil || len(h) != 2 {
		t.Fatalf("sync created extra revisions: %+v %v", h, err)
	}
}

func TestDocumentLegacyAdoption(t *testing.T) {
	a := newTestApp(t)
	setupCompleteProduct(t, a)
	dir := testOutput(t, t.TempDir())
	path := "product.prd.md"
	if _, err := WriteArtifact(dir.BasePath(), path, "# Existing PRD"); err != nil {
		t.Fatal(err)
	}
	p, err := a.store.GetProduct(ctx(), a.ctx.ProductSlug)
	if err != nil {
		t.Fatal(err)
	}
	d, err := a.store.RecordGeneratedArtifact(ctx(), p.ID, nil, "prd", "PRD", artifactfs.File{Directory: dir, Path: path}, false)
	if err != nil {
		t.Fatal(err)
	}
	documentCommand(t, a, "/artifact open prd")
	h, err := a.store.DocumentHistory(ctx(), d.ID)
	if err != nil || len(h) != 1 || h[0].Content != "# Existing PRD" {
		t.Fatalf("legacy history=%+v err=%v", h, err)
	}
	documentCommand(t, a, "/artifact open prd")
	h, err = a.store.DocumentHistory(ctx(), d.ID)
	if err != nil || len(h) != 1 {
		t.Fatalf("duplicated legacy revision: %+v %v", h, err)
	}
}

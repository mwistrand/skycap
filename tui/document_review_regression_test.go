package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mwistrand/skycap/ai"
	"github.com/mwistrand/skycap/db"
)

type editorSaveStore struct {
	db.Store
	save func() error
}

func (s editorSaveStore) SaveDocumentRevision(ctx context.Context, id string, base int, content, summary string, inputs ...db.DocumentInput) error {
	if err := s.Store.SaveDocumentRevision(ctx, id, base, content, summary, inputs...); err != nil {
		return err
	}
	return s.save()
}

func TestDocumentApplyPreservesEditorSaveDuringCommit(t *testing.T) {
	for _, atomic := range []bool{false, true} {
		t.Run(fmt.Sprint(atomic), func(t *testing.T) {
			a, id, path := generatedDocument(t)
			w, err := a.store.DocumentWork(ctx(), id)
			if err != nil {
				t.Fatal(err)
			}
			w.Base = 1
			w.Proposal = "# Accepted proposal"
			if err = a.store.SaveDocumentWork(ctx(), id, w); err != nil {
				t.Fatal(err)
			}
			a.store = editorSaveStore{Store: a.store, save: func() error {
				if atomic {
					if err := os.WriteFile(path+".edit", []byte("# Concurrent editor save"), 0600); err != nil {
						return err
					}
					return os.Rename(path+".edit", path)
				}
				return os.WriteFile(path, []byte("# Concurrent editor save"), 0600)
			}}
			result := documentCommand(t, a, "/artifact apply")
			backups, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".skycap-document-*.bak"))
			if err != nil || len(backups) != 1 {
				t.Fatalf("backups=%v err=%v", backups, err)
			}
			if !strings.Contains(result.ChatMessages[0].Content, backups[0]) {
				t.Fatalf("recovery path not reported: %+v", result.ChatMessages)
			}
			if content, err := os.ReadFile(backups[0]); err != nil || string(content) != "# Concurrent editor save" {
				t.Fatalf("lost concurrent save: %q %v", content, err)
			}
			if content, err := os.ReadFile(path); err != nil || string(content) != "# Accepted proposal" {
				t.Fatalf("published proposal: %q %v", content, err)
			}
		})
	}
}

func TestDocumentFileCommandsPreserveOutstandingReview(t *testing.T) {
	for _, command := range []string{"sync", "import", "apply"} {
		t.Run(command, func(t *testing.T) {
			a, id, _ := generatedDocument(t)
			if err := a.store.SetArtifactReview(ctx(), a.currentProductID(), id, "Review the evidence change"); err != nil {
				t.Fatal(err)
			}
			if command == "apply" {
				w, err := a.store.DocumentWork(ctx(), id)
				if err != nil {
					t.Fatal(err)
				}
				w.Base = 1
				w.Proposal = "# Revised wording"
				if err = a.store.SaveDocumentWork(ctx(), id, w); err != nil {
					t.Fatal(err)
				}
			}
			documentCommand(t, a, "/artifact "+command)
			d, err := a.findDocument(ctx(), id)
			if err != nil {
				t.Fatal(err)
			}
			if d.ReviewStatus != "needs-review" || d.ProposedRevision.String != "Review the evidence change" {
				t.Fatalf("review was resolved: %+v", d)
			}
		})
	}
}

func TestGenerationCompletionKeepsNewerChatConversation(t *testing.T) {
	for _, finished := range []bool{false, true} {
		t.Run(fmt.Sprint(finished), func(t *testing.T) {
			a, id, _ := generatedDocument(t)
			session, dbSession := a.session, a.dbSession
			result := documentCommand(t, a, "/generate competitive")
			a.generation = result.Generation
			save := a.completeGenerationCmd("# Competitive analysis")
			a.generation = nil
			a.aiClient = stubProvider{}
			a.activeModel = "test-model"
			_, request := a.handleSubmit(SubmitMsg{Text: "A newer user question"})
			if request == nil || !a.streaming {
				t.Fatal("newer chat request did not start")
			}
			if !finished {
				a.Update(save())
			}
			a.handleStreamToken(StreamTokenMsg{Token: "Answer to the newer question"})
			_, checkpoint := a.handleStreamToken(StreamTokenMsg{Done: true})
			if checkpoint == nil {
				t.Fatal("missing response checkpoint")
			}
			messages := collectMsgs(checkpoint)
			if !containsCheckpointMsg(messages) {
				t.Fatalf("checkpoint failed: %+v", messages)
			}
			if finished {
				a.Update(save())
			}
			if a.session != session || a.dbSession != dbSession || a.documentID != id {
				t.Fatal("delayed generation changed the newer chat's session")
			}
			var answerVisible, artifactVisible bool
			for _, message := range a.chatView.messages {
				answerVisible = answerVisible || message.Role == RoleAI && message.Content == "Answer to the newer question"
				artifactVisible = artifactVisible || message.Role == RoleArtifact && strings.Contains(message.Content, "product.competitive.md")
			}
			if !answerVisible || !artifactVisible {
				t.Fatal("stream updates overwrote the artifact notification instead of the assistant message")
			}
			cp, err := a.store.GetLatestCheckpoint(ctx(), dbSession.ID)
			if err != nil || cp == nil {
				t.Fatalf("checkpoint=%+v err=%v", cp, err)
			}
			turns, err := ai.UnmarshalMessages(cp.Messages)
			if err != nil {
				t.Fatal(err)
			}
			if len(turns) != 2 || turns[0].Content != "A newer user question" || turns[1].Content != "Answer to the newer question" {
				t.Fatalf("misrouted response: %+v", turns)
			}
			generated, err := a.store.GetArtifactByType(ctx(), a.currentProductID(), nil, "competitive")
			if err != nil || generated == nil {
				t.Fatalf("generated=%+v err=%v", generated, err)
			}
			work, err := a.store.DocumentWork(ctx(), generated.ID)
			if err != nil || work.SessionID != "" {
				t.Fatalf("created unexpected conversation: %+v %v", work, err)
			}
		})
	}
}

func TestGenerationCompletionKeepsSwitchedDocumentSession(t *testing.T) {
	a, id, _ := generatedDocument(t)
	result := documentCommand(t, a, "/generate competitive")
	a.generation = result.Generation
	save := a.completeGenerationCmd("# Competitive")
	documentCommand(t, a, "/artifact open "+id)
	session, dbSession := a.session, a.dbSession
	a.Update(save())
	if a.session != session || a.dbSession != dbSession || a.documentID != id {
		t.Fatal("completion replaced an explicitly opened conversation")
	}
}

func TestSessionCommandsPreserveDocumentUntilSuccessfulSwitch(t *testing.T) {
	a, id, _ := generatedDocument(t)
	session, dbSession := a.session, a.dbSession
	other, err := a.store.CreateSession(ctx(), a.currentProductID(), nil, "conversation")
	if err != nil {
		t.Fatal(err)
	}
	indexOf := func(id string) int {
		summaries, err := a.store.ListSessionsWithSummary(ctx(), a.currentProductID())
		if err != nil {
			t.Fatal(err)
		}
		for i, s := range summaries {
			if s.ID == id {
				return i + 1
			}
		}
		t.Fatalf("session %s not found", id)
		return 0
	}
	for _, command := range []string{"/session resume 999", "/session resume invalid", fmt.Sprintf("/session resume %d", indexOf(other.ID)), fmt.Sprintf("/session delete %d", indexOf(other.ID)), fmt.Sprintf("/session delete %d", indexOf(dbSession.ID)), fmt.Sprintf("/session delete %d confirm", indexOf(other.ID))} {
		a.tryDispatchCommand(command)
		if a.documentID != id || a.session != session || a.dbSession != dbSession {
			t.Fatalf("%s changed active document/session", command)
		}
		documentCommand(t, a, "/artifact history")
	}
	documentCommand(t, a, fmt.Sprintf("/session delete %d confirm", indexOf(dbSession.ID)))
	if a.documentID != "" || a.session != nil || a.dbSession != nil {
		t.Fatal("deleting active session did not clear document/session")
	}
}

func TestSuccessfulSessionSwitchClearsDocument(t *testing.T) {
	for _, command := range []string{"/session start", "/session resume", "/session reset"} {
		t.Run(command, func(t *testing.T) {
			a, _, _ := generatedDocument(t)
			a.session.AddUser("Saved discussion")
			documentCommand(t, a, "/session checkpoint")
			documentCommand(t, a, command)
			if a.documentID != "" {
				t.Fatal("successful session switch retained document")
			}
		})
	}
}

func TestFailedSessionContextSavePreservesDocument(t *testing.T) {
	for _, command := range []string{"/session start", "/session resume"} {
		t.Run(command, func(t *testing.T) {
			a, id, _ := generatedDocument(t)
			a.session.AddUser("Saved question")
			documentCommand(t, a, "/session checkpoint")
			session, dbSession, sessionID := a.session, a.dbSession, a.ctx.SessionID
			blocked := filepath.Join(t.TempDir(), "not-a-directory")
			if err := os.WriteFile(blocked, []byte("blocked"), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("XDG_DATA_HOME", blocked)
			result, _ := a.tryDispatchCommand(command)
			if result.Err == nil {
				t.Fatal("expected context save failure")
			}
			if a.documentID != id || a.session != session || a.dbSession != dbSession || a.ctx.SessionID != sessionID {
				t.Fatal("failed context save changed the active document/session")
			}
		})
	}
}

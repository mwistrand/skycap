package db

import (
	"testing"
	"time"
)

func TestResearchPlanLifecycle(t *testing.T) {
	store := newTestStore(t)
	p, err := store.CreateProduct(t.Context(), "app", "App", "")
	if err != nil {
		t.Fatal(err)
	}
	f, err := store.CreateFeature(t.Context(), p.ID, "export", "Export", "")
	if err != nil {
		t.Fatal(err)
	}
	followUp := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	plan, err := store.CreateResearchPlan(t.Context(), p.ID, f.ID, "choose an export option", "weekly exporters need a faster path", "interview", "users who exported recently", "ask about the last export and workaround", "three of five describe a recent workaround", "build if three of five describe the workaround", &followUp)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.CreateResearchPlan(t.Context(), p.ID, f.ID, "another", "another", "interview", "users", "ask", "behavior", "rule", nil); err == nil {
		t.Fatal("expected an open plan to block a second plan")
	}
	if _, err := store.RecordResearchObservation(t.Context(), plan.ID, "Participant described exporting last Friday and using a script", "interview-1", followUp); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetLatestResearchPlan(t.Context(), f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "running" {
		t.Fatalf("status = %q, want running", got.Status)
	}
	observations, err := store.ListResearchObservations(t.Context(), plan.ID)
	if err != nil || len(observations) != 1 || observations[0].Source.String != "interview-1" {
		t.Fatalf("observations = %+v, err = %v", observations, err)
	}
	if err := store.ReviewResearchPlan(t.Context(), plan.ID, "inconclusive", "One participant had behavior evidence; sample is too small."); err != nil {
		t.Fatal(err)
	}
	got, err = store.GetLatestResearchPlan(t.Context(), f.ID)
	if err != nil || got.Status != "inconclusive" {
		t.Fatalf("reviewed plan = %+v, err = %v", got, err)
	}
	followUpPlan, err := store.CreateResearchPlan(t.Context(), p.ID, f.ID, "choose an export option", "a prototype task reveals whether the workaround is usable", "prototype-task", "recent exporters", "watch a user complete the export task", "the user completes the task without the script", "continue if three users complete it", nil)
	if err != nil {
		t.Fatalf("inconclusive plan should allow a follow-up activity: %v", err)
	}
	plans, err := store.ListResearchPlans(t.Context(), f.ID)
	if err != nil || len(plans) != 2 || plans[0].ID != followUpPlan.ID {
		t.Fatalf("research history = %+v, err = %v", plans, err)
	}
	previous, err := store.GetResearchPlan(t.Context(), plan.ID)
	if err != nil || previous == nil || previous.Status != "inconclusive" {
		t.Fatalf("previous plan = %+v, err = %v", previous, err)
	}
}

func TestResearchPlanRejectsInvalidMethodAndEmptyObservation(t *testing.T) {
	store := newTestStore(t)
	p, _ := store.CreateProduct(t.Context(), "app", "App", "")
	f, _ := store.CreateFeature(t.Context(), p.ID, "export", "Export", "")
	if _, err := store.CreateResearchPlan(t.Context(), p.ID, f.ID, "decision", "hypothesis", "survey", "users", "ask", "observe", "rule", nil); err == nil {
		t.Fatal("expected invalid method error")
	}
	plan, err := store.CreateResearchPlan(t.Context(), p.ID, f.ID, "decision", "hypothesis", "existing-data", "users", "inspect", "observe", "rule", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordResearchObservation(t.Context(), plan.ID, "", "", time.Time{}); err == nil {
		t.Fatal("expected empty observation error")
	}
}

func TestDeleteFeatureRemovesResearchPlan(t *testing.T) {
	store := newTestStore(t)
	p, _ := store.CreateProduct(t.Context(), "app", "App", "")
	f, _ := store.CreateFeature(t.Context(), p.ID, "export", "Export", "")
	plan, err := store.CreateResearchPlan(t.Context(), p.ID, f.ID, "decision", "hypothesis", "prototype-task", "users", "run task", "complete task", "build if complete", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordResearchObservation(t.Context(), plan.ID, "completed", "task-1", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteFeature(t.Context(), p.ID, f.Slug); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetLatestResearchPlan(t.Context(), f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Fatalf("research plan survived feature deletion: %+v", got)
	}
}

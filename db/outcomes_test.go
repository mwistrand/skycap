package db

import (
	"testing"
	"time"
)

func TestOutcomeAndNextActionLifecycle(t *testing.T) {
	store := newTestStore(t)
	p, err := store.CreateProduct(t.Context(), "app", "App", "")
	if err != nil {
		t.Fatal(err)
	}
	f, err := store.CreateFeature(t.Context(), p.ID, "export", "Export", "")
	if err != nil {
		t.Fatal(err)
	}
	reviewAt := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	measure, err := store.CreateOutcomeMeasure(t.Context(), p.ID, f.ID, "weekly export completion", "weekly exporters", "one script per week", "80% complete without a script", "four weeks", "product analytics", "team lead", "failed export rate stays below 5%", reviewAt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateOutcomeMeasure(t.Context(), p.ID, f.ID, "duplicate", "users", "baseline", "target", "period", "source", "owner", "guardrail", reviewAt); err == nil {
		t.Fatal("expected one outcome measure per feature")
	}

	observation, err := store.RecordOutcomeObservation(t.Context(), measure.ID, "62%", "3%", "analytics-2026-12-10", reviewAt)
	if err != nil {
		t.Fatal(err)
	}
	if observation.ObservedAt != reviewAt {
		t.Fatalf("observed at = %v, want %v", observation.ObservedAt, reviewAt)
	}
	if err := store.ReviewOutcome(t.Context(), measure.ID, "inconclusive", "The result is promising but the observation window is too short."); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetOutcomeMeasure(t.Context(), f.ID)
	if err != nil || got.Status != "inconclusive" || got.Target != "80% complete without a script" {
		t.Fatalf("measure = %+v, err = %v", got, err)
	}
	if _, err := store.RecordOutcomeObservation(t.Context(), measure.ID, "81%", "4%", "analytics-2026-12-15", reviewAt.Add(24*time.Hour)); err != nil {
		t.Fatal("inconclusive outcomes should accept a follow-up observation:", err)
	}
	if err := store.ReviewOutcome(t.Context(), measure.ID, "continue", "The follow-up meets the target and guardrail."); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordOutcomeObservation(t.Context(), measure.ID, "90%", "6%", "analytics-2026-12-20", reviewAt.Add(5*24*time.Hour)); err == nil {
		t.Fatal("decided outcomes must reject new observations")
	}
	observations, err := store.ListOutcomeObservations(t.Context(), measure.ID)
	if err != nil || len(observations) != 2 || observations[0].Source.String != "analytics-2026-12-10" || observations[1].Source.String != "analytics-2026-12-15" {
		t.Fatalf("observations = %+v, err = %v; want the rejected observation excluded", observations, err)
	}

	action, err := store.SetNextAction(t.Context(), p.ID, f.ID, "Run the export task with three more users", "team lead", reviewAt, "Resolve the short observation window")
	if err != nil {
		t.Fatal(err)
	}
	replacement, err := store.SetNextAction(t.Context(), p.ID, f.ID, "Review the updated export result", "team lead", reviewAt, "Compare with the original target")
	if err != nil {
		t.Fatal(err)
	}
	if replacement.ID != action.ID || replacement.Action != "Review the updated export result" {
		t.Fatalf("replacement = %+v, original = %+v", replacement, action)
	}
	if err := store.ClearNextAction(t.Context(), f.ID); err != nil {
		t.Fatal(err)
	}
	action, err = store.GetNextAction(t.Context(), f.ID)
	if err != nil || action != nil {
		t.Fatalf("action after clear = %+v, err = %v", action, err)
	}
}

func TestOutcomeReviewRequiresObservation(t *testing.T) {
	store := newTestStore(t)
	p, _ := store.CreateProduct(t.Context(), "app", "App", "")
	f, _ := store.CreateFeature(t.Context(), p.ID, "export", "Export", "")
	measure, err := store.CreateOutcomeMeasure(t.Context(), p.ID, f.ID, "definition", "users", "baseline", "target", "period", "source", "owner", "guardrail", time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ReviewOutcome(t.Context(), measure.ID, "continue", "No observation yet"); err == nil {
		t.Fatal("expected review without observation to fail")
	}
}

func TestOutcomeAllowsMissingBaseline(t *testing.T) {
	store := newTestStore(t)
	p, _ := store.CreateProduct(t.Context(), "app", "App", "")
	f, _ := store.CreateFeature(t.Context(), p.ID, "export", "Export", "")
	measure, err := store.CreateOutcomeMeasure(t.Context(), p.ID, f.ID, "weekly completion", "exporters", "", "80%", "four weeks", "analytics", "team lead", "failed exports below 5%", time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if measure.Baseline != "" {
		t.Fatalf("baseline = %q, want missing baseline preserved", measure.Baseline)
	}
	if err := store.SetOutcomeBaseline(t.Context(), measure.ID, "12% before release"); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetOutcomeMeasure(t.Context(), f.ID)
	if err != nil || got.Baseline != "12% before release" || got.Target != "80%" {
		t.Fatalf("updated measure = %+v, err = %v", got, err)
	}
	if err := store.SetOutcomeBaseline(t.Context(), measure.ID, "another baseline"); err == nil {
		t.Fatal("expected a recorded baseline to be immutable")
	}
}

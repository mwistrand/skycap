package db

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestInputHistoryDoesNotWaitForWriter(t *testing.T) {
	testInputHistoryDoesNotWaitForWriter(t, OpenSQLite)
}

func testInputHistoryDoesNotWaitForWriter(t *testing.T, open func(string) (*sql.DB, error)) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "contended.db")
	d, err := open(file)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if err := Migrate(d); err != nil {
		t.Fatal(err)
	}
	s := NewSQLiteStore(d)
	if _, err := d.Exec("PRAGMA busy_timeout=1234"); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordInputHistory(t.Context(), "before lock"); err != nil {
		t.Fatal(err)
	}
	writer, err := open(file)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { writer.Close() })
	tx, err := writer.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec("INSERT INTO input_history (text) VALUES ('uncommitted')"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	err = s.RecordInputHistory(t.Context(), "during lock")
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Errorf("history write waited %v for the writer", elapsed)
	}
	if err == nil {
		t.Fatal("expected contention error")
	}
	var timeout int
	if err := d.QueryRow("PRAGMA busy_timeout").Scan(&timeout); err != nil || timeout != 1234 {
		t.Fatalf("busy timeout = %d, %v; want 1234", timeout, err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordInputHistory(t.Context(), "after lock"); err != nil {
		t.Fatal(err)
	}
	want := []string{"before lock", "after lock"}
	if entries, err := s.ListInputHistory(t.Context()); err != nil || !slices.Equal(entries, want) {
		t.Fatalf("history = %q, %v; want %q", entries, err, want)
	}
	if err := d.QueryRow("PRAGMA busy_timeout").Scan(&timeout); err != nil || timeout != 1234 {
		t.Fatalf("busy timeout after success = %d, %v; want 1234", timeout, err)
	}
}

func TestInputHistoryDoesNotWaitForConnection(t *testing.T) {
	s := newTestStore(t)
	conn, err := s.db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	start := time.Now()
	if err := s.RecordInputHistory(ctx, "connection unavailable"); err == nil {
		t.Fatal("expected connection timeout")
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("history write waited %v for the connection", elapsed)
	}
}

func TestInputHistoryRetention(t *testing.T) {
	s := newTestStore(t)
	if entries, err := s.ListInputHistory(t.Context()); err != nil || len(entries) != 0 {
		t.Fatalf("empty history = %q, %v", entries, err)
	}
	for i := 0; i < 105; i++ {
		if err := s.RecordInputHistory(t.Context(), fmt.Sprintf("entry %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.RecordInputHistory(t.Context(), " \t\n "); err != nil {
		t.Fatal(err)
	}
	entries, err := s.ListInputHistory(t.Context())
	if err != nil || len(entries) != 100 {
		t.Fatalf("history has %d entries, %v; want 100", len(entries), err)
	}
	for i, entry := range entries {
		if want := fmt.Sprintf("entry %d", i+5); entry != want {
			t.Fatalf("entry %d = %q, want %q", i, entry, want)
		}
	}
	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM input_history").Scan(&count); err != nil || count != 100 {
		t.Fatalf("stored rows = %d, %v; want 100", count, err)
	}
}

func TestInputHistorySurvivesReopen(t *testing.T) {
	file := filepath.Join(t.TempDir(), "history.db")
	want := []string{"/status", "日本語\nsecond line", "/status"}
	for pass := 0; pass < 2; pass++ {
		d, err := OpenSQLite(file)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { d.Close() })
		if err := Migrate(d); err != nil {
			t.Fatal(err)
		}
		s := NewSQLiteStore(d)
		if pass == 0 {
			for _, entry := range want {
				if err := s.RecordInputHistory(t.Context(), "  "+entry+"  "); err != nil {
					t.Fatal(err)
				}
			}
		} else if got, err := s.ListInputHistory(t.Context()); err != nil || !slices.Equal(got, want) {
			t.Fatalf("reopened history = %q, %v; want %q", got, err, want)
		}
		if err := d.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInputHistoryRecordRollsBackOnPruneFailure(t *testing.T) {
	s := newTestStore(t)
	for i := 0; i < 100; i++ {
		if err := s.RecordInputHistory(t.Context(), "entry"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec(`CREATE TRIGGER fail_history_delete BEFORE DELETE ON input_history
		BEGIN SELECT RAISE(ABORT, 'cannot prune'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordInputHistory(t.Context(), "must roll back"); err == nil {
		t.Fatal("expected prune failure")
	}
	entries, err := s.ListInputHistory(t.Context())
	if err != nil || len(entries) != 100 || slices.Contains(entries, "must roll back") {
		t.Fatalf("failed record changed history: %q, %v", entries, err)
	}
}

func TestInputHistoryMigrationPreservesProducts(t *testing.T) {
	original := migrations
	t.Cleanup(func() { migrations = original })
	migrations = original[:len(original)-1]
	s := newTestStore(t)
	if _, err := s.CreateProduct(t.Context(), "existing", "Existing", ""); err != nil {
		t.Fatal(err)
	}
	migrations = original
	if err := Migrate(s.db); err != nil {
		t.Fatal(err)
	}
	if p, err := s.GetProduct(t.Context(), "existing"); err != nil || p == nil || p.Name != "Existing" {
		t.Fatalf("product after migration = %+v, %v", p, err)
	}
	if err := s.RecordInputHistory(t.Context(), "new history"); err != nil {
		t.Fatal(err)
	}
}

package db

import "testing"

// newTestStore creates an in-memory SQLiteStore with migrations applied.
func newTestStore(t *testing.T) *SQLiteStore {
	t.Helper()
	d, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite failed: %v", err)
	}
	t.Cleanup(func() { d.Close() })

	if err := Migrate(d); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	return NewSQLiteStore(d)
}

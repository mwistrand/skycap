package db

import "testing"

// newTestStore creates an in-memory SQLiteStore with migrations applied.
func newTestStore(t *testing.T) *SQLiteStore {
	t.Helper()
	d, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	t.Cleanup(func() { d.Close() })

	if err := Migrate(d); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	return NewSQLiteStore(d)
}

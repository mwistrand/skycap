package db

import (
	"strings"
	"testing"
)

func TestNew_RequiresPath(t *testing.T) {
	_, _, err := New(Config{Backend: BackendSQLite})
	if err == nil {
		t.Fatal("expected error for missing path, got nil")
	}
	if !strings.Contains(err.Error(), "Path") {
		t.Errorf("error should mention Path, got: %v", err)
	}
}

func TestNew_SQLCipherRequiresKey(t *testing.T) {
	_, _, err := New(Config{Backend: BackendSQLCipher, Path: ":memory:"})
	if err == nil {
		t.Fatal("expected error for missing key, got nil")
	}
	if !strings.Contains(err.Error(), "encryption key") {
		t.Errorf("error should mention encryption key, got: %v", err)
	}
}

func TestNew_RejectsUnknownBackend(t *testing.T) {
	_, _, err := New(Config{Backend: "redis", Path: ":memory:"})
	if err == nil {
		t.Fatal("expected error for unknown backend, got nil")
	}
	if !strings.Contains(err.Error(), "unknown backend") {
		t.Errorf("error should mention unknown backend, got: %v", err)
	}
}

func TestNew_SQLiteHappyPath(t *testing.T) {
	d, store, err := New(Config{Backend: BackendSQLite, Path: ":memory:"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer d.Close()

	if store == nil {
		t.Fatal("expected non-nil store")
	}
	assertTablesExist(t, d)
	assertUserVersion(t, d, schemaVersion)
}

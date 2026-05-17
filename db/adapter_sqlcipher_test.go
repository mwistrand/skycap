//go:build sqlcipher

package db

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

const (
	// testKey is a deterministic 256-bit key (64 hex chars) used in tests.
	testKey       = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testWrongKey  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func TestOpenSQLCipher_RoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "encrypted.db")

	d, err := OpenSQLCipher(path, testKey)
	if err != nil {
		t.Fatalf("OpenSQLCipher: %v", err)
	}
	if err := Migrate(d); err != nil {
		d.Close()
		t.Fatalf("Migrate: %v", err)
	}
	store := NewSQLiteStore(d)

	ctx := context.Background()
	if _, err := store.CreateProduct(ctx, "test-product", "Test Product", "desc"); err != nil {
		d.Close()
		t.Fatalf("CreateProduct: %v", err)
	}
	d.Close()

	// Reopen with the correct key and verify we can read the row back.
	d2, err := OpenSQLCipher(path, testKey)
	if err != nil {
		t.Fatalf("reopen with correct key: %v", err)
	}
	defer d2.Close()

	store2 := NewSQLiteStore(d2)
	p, err := store2.GetProduct(ctx, "test-product")
	if err != nil {
		t.Fatalf("GetProduct: %v", err)
	}
	if p == nil || p.Name != "Test Product" {
		t.Fatalf("expected to read back product, got %+v", p)
	}
}

func TestOpenSQLCipher_WrongKeyRejected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "encrypted.db")

	d, err := OpenSQLCipher(path, testKey)
	if err != nil {
		t.Fatalf("OpenSQLCipher: %v", err)
	}
	if err := Migrate(d); err != nil {
		d.Close()
		t.Fatalf("Migrate: %v", err)
	}
	d.Close()

	// Opening with the wrong key must fail at the probe query.
	if _, err := OpenSQLCipher(path, testWrongKey); err == nil {
		t.Fatal("expected wrong-key open to fail, got nil")
	}
}

func TestSQLCipherEnabledConstant(t *testing.T) {
	if !SQLCipherEnabled {
		t.Fatal("SQLCipherEnabled should be true under the sqlcipher build tag")
	}
}

func TestOpenSQLCipher_RejectsInvalidKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "encrypted.db")

	cases := []struct {
		name string
		key  string
	}{
		{"too short", "deadbeef"},
		{"non-hex", "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz"},
		{"empty", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := OpenSQLCipher(path, tc.key); err == nil {
				t.Fatalf("expected rejection for %s key, got nil", tc.name)
			}
		})
	}
}

func TestOpenSQLCipher_ErrorScrubsKey(t *testing.T) {
	// Open against a directory path so the driver returns an error.
	// The error must not leak the hex key, even if the driver echoes the DSN.
	dir := t.TempDir()
	_, err := OpenSQLCipher(dir, testKey)
	if err == nil {
		t.Fatal("expected error opening a directory as a DB")
	}
	if got := err.Error(); strings.Contains(got, testKey) {
		t.Fatalf("error must not contain raw key: %q", got)
	}
}

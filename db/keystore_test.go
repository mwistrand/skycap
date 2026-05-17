package db

import (
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestEnsureEncryptionKey_GeneratesOnFirstRun(t *testing.T) {
	keyring.MockInit()

	key, err := EnsureEncryptionKey()
	if err != nil {
		t.Fatalf("EnsureEncryptionKey: %v", err)
	}
	if len(key) != 64 {
		t.Fatalf("key length = %d, want 64", len(key))
	}
	if _, err := hex.DecodeString(key); err != nil {
		t.Fatalf("key is not valid hex: %v", err)
	}

	// The newly generated key is persisted under the documented name.
	stored, err := keyring.Get(keyringService, keyringAccount)
	if err != nil {
		t.Fatalf("expected key persisted in keychain: %v", err)
	}
	if stored != key {
		t.Fatalf("stored key (%q) != returned key (%q)", stored, key)
	}
}

func TestEnsureEncryptionKey_RoundTripsExistingKey(t *testing.T) {
	keyring.MockInit()

	first, err := EnsureEncryptionKey()
	if err != nil {
		t.Fatalf("first EnsureEncryptionKey: %v", err)
	}
	second, err := EnsureEncryptionKey()
	if err != nil {
		t.Fatalf("second EnsureEncryptionKey: %v", err)
	}
	if first != second {
		t.Fatalf("key changed across calls: %q vs %q", first, second)
	}
}

func TestEnsureEncryptionKey_RejectsCorruptLength(t *testing.T) {
	keyring.MockInit()
	if err := keyring.Set(keyringService, keyringAccount, "too-short"); err != nil {
		t.Fatalf("seed keychain: %v", err)
	}

	_, err := EnsureEncryptionKey()
	if err == nil {
		t.Fatal("expected error for corrupt-length key, got nil")
	}
	if !strings.Contains(err.Error(), "corrupt") {
		t.Errorf("error should mention corruption, got: %v", err)
	}
}

func TestEnsureEncryptionKey_RejectsNonHex(t *testing.T) {
	keyring.MockInit()
	nonHex := strings.Repeat("z", 64)
	if err := keyring.Set(keyringService, keyringAccount, nonHex); err != nil {
		t.Fatalf("seed keychain: %v", err)
	}

	_, err := EnsureEncryptionKey()
	if err == nil {
		t.Fatal("expected error for non-hex key, got nil")
	}
	if !strings.Contains(err.Error(), "hex") {
		t.Errorf("error should mention hex, got: %v", err)
	}
}

func TestEnsureEncryptionKey_KeychainErrorSurfaces(t *testing.T) {
	wantErr := errors.New("dbus unavailable")
	keyring.MockInitWithError(wantErr)
	t.Cleanup(keyring.MockInit) // reset global so later tests start clean

	_, err := EnsureEncryptionKey()
	if err == nil {
		t.Fatal("expected error from keychain, got nil")
	}
	if !strings.Contains(err.Error(), wantErr.Error()) {
		t.Errorf("error should wrap keychain error %q, got: %v", wantErr, err)
	}
}

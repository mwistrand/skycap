package db

import (
	"encoding/hex"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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

// TestKeyringWedged_LatchesAfterTimeout guards C6. The third-party
// keyring library has no context-aware API, so a single hung Get/Set
// will park a goroutine for the rest of the process. The latch caps the
// damage: after the first timeout, every subsequent call must fail fast
// without spawning a new goroutine. Without this cap, callers that
// retry — or `loadSecretsFromKeychain`'s four sequential reads — would
// multiply the leak on a wedged Secret Service daemon.
func TestKeyringWedged_LatchesAfterTimeout(t *testing.T) {
	origGet := keyringGetFn
	origTimeout := keyringTimeout
	t.Cleanup(func() {
		keyringGetFn = origGet
		keyringTimeout = origTimeout
		keyringWedged.Store(false)
	})

	keyringTimeout = 20 * time.Millisecond

	var callCount atomic.Int32
	hang := make(chan struct{}) // never closed — the stub blocks forever
	t.Cleanup(func() { close(hang) })
	keyringGetFn = func(string, string) (string, error) {
		callCount.Add(1)
		<-hang
		return "", nil
	}

	// First call: should hit the timeout and latch.
	start := time.Now()
	if _, err := keyringGet(keyringService, keyringAccount); err == nil {
		t.Fatal("expected timeout error from first call, got nil")
	}
	first := time.Since(start)
	if first < keyringTimeout {
		t.Errorf("first call returned in %s, less than the timeout %s — did not actually wait", first, keyringTimeout)
	}
	if got := callCount.Load(); got != 1 {
		t.Fatalf("expected 1 keyring goroutine after first call, got %d", got)
	}

	// Second call: must fail fast and must NOT spawn another goroutine.
	start = time.Now()
	if _, err := keyringGet(keyringService, keyringAccount); err == nil {
		t.Fatal("expected timeout error from second call after latch, got nil")
	}
	second := time.Since(start)
	if second >= keyringTimeout {
		t.Errorf("second call took %s, expected fast-fail well under %s — latch is not engaged", second, keyringTimeout)
	}
	if got := callCount.Load(); got != 1 {
		t.Errorf("second call spawned another keyring goroutine (count=%d); the wedge latch must prevent further calls", got)
	}
}

// TestKeyringWedgedSet_LatchesAfterTimeout is the symmetric guard for
// keyringSet — same rationale as TestKeyringWedged_LatchesAfterTimeout.
func TestKeyringWedgedSet_LatchesAfterTimeout(t *testing.T) {
	origSet := keyringSetFn
	origTimeout := keyringTimeout
	t.Cleanup(func() {
		keyringSetFn = origSet
		keyringTimeout = origTimeout
		keyringWedged.Store(false)
	})

	keyringTimeout = 20 * time.Millisecond

	var callCount atomic.Int32
	hang := make(chan struct{})
	t.Cleanup(func() { close(hang) })
	keyringSetFn = func(string, string, string) error {
		callCount.Add(1)
		<-hang
		return nil
	}

	if err := keyringSet(keyringService, keyringAccount, "x"); err == nil {
		t.Fatal("expected timeout error from first Set, got nil")
	}
	if got := callCount.Load(); got != 1 {
		t.Fatalf("first Set: callCount = %d, want 1", got)
	}

	start := time.Now()
	if err := keyringSet(keyringService, keyringAccount, "x"); err == nil {
		t.Fatal("expected timeout error from second Set, got nil")
	}
	if elapsed := time.Since(start); elapsed >= keyringTimeout {
		t.Errorf("second Set took %s, expected fast-fail under %s", elapsed, keyringTimeout)
	}
	if got := callCount.Load(); got != 1 {
		t.Errorf("second Set spawned another goroutine (count=%d); latch is not engaged", got)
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

package config

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zalando/go-keyring"
)

func TestReadSecret(t *testing.T) {
	keyring.MockInit()

	if _, err := ReadSecret("nope"); err == nil {
		t.Error("expected error for unknown provider")
	}

	// Missing entry is not an error.
	got, err := ReadSecret("gemini")
	if err != nil {
		t.Fatalf("ReadSecret(gemini) on empty keychain: %v", err)
	}
	if got != "" {
		t.Errorf("got %q, want empty string for missing entry", got)
	}

	if err := WriteSecret("gemini", "sk-test"); err != nil {
		t.Fatalf("WriteSecret: %v", err)
	}
	got, err = ReadSecret("gemini")
	if err != nil {
		t.Fatalf("ReadSecret after write: %v", err)
	}
	if got != "sk-test" {
		t.Errorf("got %q, want sk-test", got)
	}
}

func TestWriteSecretEmptyDeletes(t *testing.T) {
	keyring.MockInit()

	if err := WriteSecret("gemini", "g-key"); err != nil {
		t.Fatalf("WriteSecret: %v", err)
	}
	// An empty value is the universal "no secret" signal and must clear
	// the entry rather than persist an empty string.
	if err := WriteSecret("gemini", ""); err != nil {
		t.Fatalf("WriteSecret empty: %v", err)
	}
	got, err := ReadSecret("gemini")
	if err != nil {
		t.Fatalf("ReadSecret: %v", err)
	}
	if got != "" {
		t.Errorf("got %q, want empty after delete", got)
	}

	if err := WriteSecret("nope", "x"); err == nil {
		t.Error("expected error for unknown provider")
	}
}

func TestMigrateSecretsMovesPlaintextToKeychain(t *testing.T) {
	keyring.MockInit()

	c := &GlobalConfig{}
	c.Anthropic.APIKey = "sk-ant-plaintext"
	c.Integrations.Jira.APIToken = "jira-plaintext"

	migrated, err := c.MigrateSecrets()
	if err != nil {
		t.Fatalf("MigrateSecrets: %v", err)
	}
	if len(migrated) != 2 {
		t.Fatalf("migrated = %v, want anthropic and jira", migrated)
	}
	if c.Anthropic.APIKey != "" || c.Integrations.Jira.APIToken != "" {
		t.Error("plaintext fields must be cleared after migration")
	}

	if got, _ := ReadSecret("anthropic"); got != "sk-ant-plaintext" {
		t.Errorf("keychain anthropic = %q, want sk-ant-plaintext", got)
	}
	if got := c.ResolveJiraAPIToken(); got != "jira-plaintext" {
		t.Errorf("ResolveJiraAPIToken = %q, want jira-plaintext", got)
	}
}

// TestMigrateSecretsReportsRedundantClear covers the case where the
// keychain already holds the key: the plaintext copy must be cleared AND
// reported, so the caller knows to persist the cleared config rather than
// leaving the redundant plaintext on disk.
func TestMigrateSecretsReportsRedundantClear(t *testing.T) {
	keyring.MockInit()

	if err := WriteSecret("gemini", "sk-keychain"); err != nil {
		t.Fatalf("WriteSecret: %v", err)
	}
	c := &GlobalConfig{}
	c.Gemini.APIKey = "sk-stale-plaintext"

	migrated, err := c.MigrateSecrets()
	if err != nil {
		t.Fatalf("MigrateSecrets: %v", err)
	}
	if len(migrated) != 1 || migrated[0] != "gemini" {
		t.Errorf("migrated = %v, want [gemini] so the caller saves the cleared config", migrated)
	}
	if c.Gemini.APIKey != "" {
		t.Error("redundant plaintext copy must be cleared")
	}
	// The keychain value is authoritative and must be left untouched.
	if got, _ := ReadSecret("gemini"); got != "sk-keychain" {
		t.Errorf("keychain gemini = %q, want unchanged sk-keychain", got)
	}
}

func TestMigrateSecretsNoPlaintextIsNoop(t *testing.T) {
	keyring.MockInit()

	c := &GlobalConfig{}
	migrated, err := c.MigrateSecrets()
	if err != nil {
		t.Fatalf("MigrateSecrets: %v", err)
	}
	if len(migrated) != 0 {
		t.Errorf("migrated = %v, want none", migrated)
	}
}

// TestSecretsKeyringWedged_LatchesAfterTimeout guards C6 in the secrets
// helpers. loadSecretsFromKeychain makes four sequential ReadSecret
// calls per config load — without the latch, a wedged Secret Service
// daemon would leak four goroutines per load (and any retry would
// multiply that further). The latch caps the worst case at one parked
// goroutine for the process lifetime.
func TestSecretsKeyringWedged_LatchesAfterTimeout(t *testing.T) {
	origGet := keyringGetFn
	origTimeout := secretTimeout
	t.Cleanup(func() {
		keyringGetFn = origGet
		secretTimeout = origTimeout
		secretsKeyringWedged.Store(false)
	})

	secretTimeout = 20 * time.Millisecond

	var callCount atomic.Int32
	hang := make(chan struct{})
	t.Cleanup(func() { close(hang) })
	keyringGetFn = func(string, string) (string, error) {
		callCount.Add(1)
		<-hang
		return "", nil
	}

	if _, err := ReadSecret("gemini"); err == nil {
		t.Fatal("expected timeout error from first ReadSecret, got nil")
	}
	if got := callCount.Load(); got != 1 {
		t.Fatalf("after first call: callCount = %d, want 1", got)
	}

	start := time.Now()
	if _, err := ReadSecret("gemini"); err == nil {
		t.Fatal("expected timeout error from second ReadSecret, got nil")
	}
	if elapsed := time.Since(start); elapsed >= secretTimeout {
		t.Errorf("second ReadSecret took %s, expected fast-fail under %s — latch is not engaged", elapsed, secretTimeout)
	}
	if got := callCount.Load(); got != 1 {
		t.Errorf("second ReadSecret spawned another goroutine (count=%d); the wedge latch must prevent further calls", got)
	}
}

// TestMigrateSecretsSurfacesKeychainError verifies a keychain failure is
// returned (so the caller can warn) while leaving the plaintext fallback
// in place rather than dropping the key.
func TestMigrateSecretsSurfacesKeychainError(t *testing.T) {
	keyring.MockInitWithError(errors.New("keychain unavailable"))

	c := &GlobalConfig{}
	c.Gemini.APIKey = "g-plaintext"

	migrated, err := c.MigrateSecrets()
	if err == nil {
		t.Fatal("expected error when keychain is unavailable")
	}
	if len(migrated) != 0 {
		t.Errorf("migrated = %v, want none on failure", migrated)
	}
	if c.Gemini.APIKey != "g-plaintext" {
		t.Error("plaintext fallback must remain when keychain write fails")
	}
}

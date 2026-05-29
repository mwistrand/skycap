package config

import (
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/zalando/go-keyring"
)

// Provider/integration secrets live in the OS keychain rather than the
// on-disk config.toml. macOS Keychain, Linux libsecret/Secret Service,
// and Windows Credential Manager are supported via go-keyring.
//
// Service is namespaced separately from the DB encryption key
// (db.keyringService = "skycap") so that a user listing keychain entries
// can tell at a glance which secret backs which subsystem, and so the
// DB-key entry's recovery semantics aren't conflated with cheap-to-
// rotate provider credentials.
const secretService = "skycap-api"

// secretTimeout bounds keychain operations. On Linux libsecret/dbus has
// no built-in deadline, so a stuck Secret Service daemon could otherwise
// freeze us; on macOS the keychain can prompt for user-presence and we
// don't want to wedge if the user walks away. Declared as a var rather
// than a const only so the wedged-latch test can shorten the wait —
// production callers should not mutate it.
var secretTimeout = 10 * time.Second

// secretAccounts maps provider/integration names to the keychain account
// label used to store their key. Centralised so a typo can't desync the
// reader and writer.
var secretAccounts = map[string]string{
	"anthropic": "anthropic",
	"openai":    "openai",
	"gemini":    "gemini",
	"jira":      "jira",
}

// ReadSecret returns the stored key for the named provider, or an empty
// string if no entry exists. A keychain access error is returned as-is
// so callers can choose to surface or ignore it; a missing entry is not
// an error.
func ReadSecret(provider string) (string, error) {
	account, ok := secretAccounts[provider]
	if !ok {
		return "", fmt.Errorf("unknown provider %q", provider)
	}
	v, err := keyringGetWithTimeout(secretService, account)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	return v, err
}

// WriteSecret persists the key for the named provider. An empty value
// deletes the entry — keeping "" as the universal "no secret" signal
// across config files, env vars, and keychain.
func WriteSecret(provider, value string) error {
	account, ok := secretAccounts[provider]
	if !ok {
		return fmt.Errorf("unknown provider %q", provider)
	}
	if value == "" {
		return deleteSecret(account)
	}
	return keyringSetWithTimeout(secretService, account, value)
}

// Package-level seams that point at go-keyring by default and can be
// overridden in tests to simulate a wedged libsecret/dbus daemon.
var (
	keyringGetFn    = keyring.Get
	keyringSetFn    = keyring.Set
	keyringDeleteFn = keyring.Delete
)

// secretsKeyringWedged latches once any keychain call in this package
// has timed out, so subsequent calls fail fast instead of spawning
// another goroutine. The third-party library has no context-aware API
// and a wedged Secret Service daemon won't release the syscall, so the
// first stuck goroutine is unavoidable — but loadSecretsFromKeychain
// makes four sequential ReadSecret calls per config load, and any
// caller that retries on transient errors would otherwise multiply the
// leak. Capping at one parked goroutine per process is the difference
// between "annoying" and "OOM" for long-lived embeddings.
var secretsKeyringWedged atomic.Bool

func newSecretsTimeoutErr(op string) error {
	return fmt.Errorf("keychain %s timed out after %s", op, secretTimeout)
}

func deleteSecret(account string) error {
	if secretsKeyringWedged.Load() {
		return newSecretsTimeoutErr("delete")
	}
	ch := make(chan error, 1)
	go func() {
		err := keyringDeleteFn(secretService, account)
		if errors.Is(err, keyring.ErrNotFound) {
			err = nil
		}
		ch <- err
	}()
	select {
	case err := <-ch:
		return err
	case <-time.After(secretTimeout):
		secretsKeyringWedged.Store(true)
		slog.Warn("keychain Delete timed out — goroutine may leak; subsequent calls will fail fast",
			"account", account, "timeout", secretTimeout)
		return newSecretsTimeoutErr("delete")
	}
}

func keyringGetWithTimeout(service, account string) (string, error) {
	if secretsKeyringWedged.Load() {
		return "", newSecretsTimeoutErr("read")
	}
	type result struct {
		v   string
		err error
	}
	ch := make(chan result, 1)
	go func() {
		v, err := keyringGetFn(service, account)
		ch <- result{v, err}
	}()
	select {
	case r := <-ch:
		return r.v, r.err
	case <-time.After(secretTimeout):
		secretsKeyringWedged.Store(true)
		slog.Warn("keychain Get timed out — goroutine may leak; subsequent calls will fail fast",
			"service", service, "account", account, "timeout", secretTimeout)
		return "", newSecretsTimeoutErr("read")
	}
}

func keyringSetWithTimeout(service, account, value string) error {
	if secretsKeyringWedged.Load() {
		return newSecretsTimeoutErr("write")
	}
	ch := make(chan error, 1)
	go func() { ch <- keyringSetFn(service, account, value) }()
	select {
	case err := <-ch:
		return err
	case <-time.After(secretTimeout):
		secretsKeyringWedged.Store(true)
		slog.Warn("keychain Set timed out — goroutine may leak; subsequent calls will fail fast",
			"service", service, "account", account, "timeout", secretTimeout)
		return newSecretsTimeoutErr("write")
	}
}

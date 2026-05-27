package config

import (
	"errors"
	"fmt"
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
const (
	secretService = "skycap-api"

	// secretTimeout bounds keychain operations. On Linux libsecret/dbus
	// has no built-in deadline, so a stuck Secret Service daemon could
	// otherwise freeze us; on macOS the keychain can prompt for
	// user-presence and we don't want to wedge if the user walks away.
	secretTimeout = 10 * time.Second
)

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

func deleteSecret(account string) error {
	ch := make(chan error, 1)
	go func() {
		err := keyring.Delete(secretService, account)
		if errors.Is(err, keyring.ErrNotFound) {
			err = nil
		}
		ch <- err
	}()
	select {
	case err := <-ch:
		return err
	case <-time.After(secretTimeout):
		return fmt.Errorf("keychain delete timed out after %s", secretTimeout)
	}
}

func keyringGetWithTimeout(service, account string) (string, error) {
	type result struct {
		v   string
		err error
	}
	ch := make(chan result, 1)
	go func() {
		v, err := keyring.Get(service, account)
		ch <- result{v, err}
	}()
	select {
	case r := <-ch:
		return r.v, r.err
	case <-time.After(secretTimeout):
		return "", fmt.Errorf("keychain read timed out after %s", secretTimeout)
	}
}

func keyringSetWithTimeout(service, account, value string) error {
	ch := make(chan error, 1)
	go func() { ch <- keyring.Set(service, account, value) }()
	select {
	case err := <-ch:
		return err
	case <-time.After(secretTimeout):
		return fmt.Errorf("keychain write timed out after %s", secretTimeout)
	}
}

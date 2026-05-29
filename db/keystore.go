package db

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/zalando/go-keyring"
)

// keyringService and keyringAccount identify Skycap's encryption key in
// the OS keychain. Service is the application name; account namespaces
// the key in case Skycap stores additional secrets later.
const (
	keyringService = "skycap"
	keyringAccount = "db-encryption-key"
)

// keyringTimeout bounds keychain operations. On Linux the underlying
// libsecret/dbus call has no built-in timeout, so a stuck Secret Service
// daemon could otherwise freeze Skycap startup indefinitely. Declared as
// a var rather than a const only so the wedged-latch test can shorten
// the wait — production callers should not mutate it.
var keyringTimeout = 10 * time.Second

// EnsureEncryptionKey returns the database encryption key, generating
// and persisting a new one in the OS keychain on first run. The returned
// value is the hex-encoded 256-bit key SQLCipher expects (64 hex chars).
//
// Backends: macOS Keychain, Linux libsecret (Secret Service), Windows
// Credential Manager. If keychain access fails, the error surfaces
// directly — Skycap will not silently fall back to disk storage for the
// key, since that would weaken the security model the user opted into.
// If the keychain entry is corrupt (wrong length / non-hex), the error
// includes recovery guidance, but deleting the entry only makes sense
// when there is no existing encrypted database; otherwise the data
// becomes unrecoverable.
func EnsureEncryptionKey() (string, error) {
	key, err := keyringGet(keyringService, keyringAccount)
	if err == nil {
		if len(key) != 64 {
			return "", fmt.Errorf("keychain entry %q/%q is corrupt (expected 64 hex chars, got %d); if you have no encrypted Skycap database yet, delete this entry from your OS keychain to regenerate. If you DO have an encrypted DB, restore the entry from backup — regenerating will lose data", keyringService, keyringAccount, len(key))
		}
		if _, err := hex.DecodeString(key); err != nil {
			return "", fmt.Errorf("keychain entry %q/%q is not valid hex: %w", keyringService, keyringAccount, err)
		}
		return key, nil
	}
	if !errors.Is(err, keyring.ErrNotFound) {
		return "", fmt.Errorf("read encryption key from keychain: %w", err)
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate encryption key: %w", err)
	}
	key = hex.EncodeToString(raw)

	if err := keyringSet(keyringService, keyringAccount, key); err != nil {
		return "", fmt.Errorf("store encryption key in keychain: %w", err)
	}

	// Defend against a TOCTOU race: two skycap processes both seeing
	// ErrNotFound, both generating keys, the second Set overwriting the
	// first. If the value read back doesn't match what we wrote, the
	// other process won and our key would unlock nothing — abort before
	// any encrypted DB is created.
	stored, err := keyringGet(keyringService, keyringAccount)
	if err != nil {
		return "", fmt.Errorf("verify stored encryption key: %w", err)
	}
	if stored != key {
		return "", errors.New("encryption key in keychain does not match what we just wrote; another Skycap process likely raced — retry")
	}
	return key, nil
}

// keyringGetFn / keyringSetFn are package-level seams that point at the
// go-keyring library by default and can be overridden in tests to
// simulate a wedged libsecret/dbus daemon.
var (
	keyringGetFn = keyring.Get
	keyringSetFn = keyring.Set
)

// keyringWedged latches once any keychain call in this process has
// timed out. Subsequent calls fail fast instead of spawning another
// goroutine that the third-party keyring library has no way to cancel.
// The first stuck goroutine is unavoidable — go-keyring offers no
// context-aware API and a wedged Secret Service daemon won't release
// the syscall — but capping the leak at one goroutine per process is
// the difference between "annoying" and "OOM" for any caller that
// retries or runs in a long-lived process.
var keyringWedged atomic.Bool

func newKeyringTimeoutErr(op string) error {
	return fmt.Errorf("OS keychain %s timed out after %s; on Linux, ensure a Secret Service provider (gnome-keyring, KWallet, KeePassXC) is running, or set [storage] backend = \"sqlite\"", op, keyringTimeout)
}

// keyringGet wraps keyring.Get with a hard timeout. The third-party
// keyring library does not expose a context, so the first hung call
// parks a goroutine for the rest of the process — once keyringWedged
// latches, every later call returns immediately without spawning more.
func keyringGet(service, user string) (string, error) {
	if keyringWedged.Load() {
		return "", newKeyringTimeoutErr("Get")
	}
	type result struct {
		val string
		err error
	}
	ch := make(chan result, 1)
	go func() {
		v, err := keyringGetFn(service, user)
		ch <- result{v, err}
	}()
	select {
	case r := <-ch:
		return r.val, r.err
	case <-time.After(keyringTimeout):
		keyringWedged.Store(true)
		slog.Warn("keychain Get timed out — goroutine and libsecret call may leak for process lifetime; subsequent calls will fail fast",
			"service", service, "account", user, "timeout", keyringTimeout)
		return "", newKeyringTimeoutErr("Get")
	}
}

func keyringSet(service, user, value string) error {
	if keyringWedged.Load() {
		return newKeyringTimeoutErr("Set")
	}
	ch := make(chan error, 1)
	go func() { ch <- keyringSetFn(service, user, value) }()
	select {
	case err := <-ch:
		return err
	case <-time.After(keyringTimeout):
		keyringWedged.Store(true)
		slog.Warn("keychain Set timed out — goroutine and libsecret call may leak for process lifetime; subsequent calls will fail fast",
			"service", service, "account", user, "timeout", keyringTimeout)
		return newKeyringTimeoutErr("Set")
	}
}

package main

// The cache key in your login Keychain, as DPAPI keeps it on Windows: a
// generic password ("Ona: the key to your mail on this computer"), one per
// data folder. The Keychain opens when you log in, so Ona asks nothing then.
// Ona for Mac is signed ad hoc for now, so after an update macOS may ask
// once whether the new Ona may use it ("Always Allow"). Where no Keychain
// answers, the key is a file only you can read, and Settings says so.

import "fmt"

// What the messages call it
const keyringName = "your Keychain"

// The Keychain item's service; its account is the data folder's
// (keyringAttrs)
const keychainService = "io.github.galetaire.ona"

// The Security framework's statuses Ona tells apart
const (
	errSecItemNotFound      = -25300
	errSecNoDefaultKeychain = -25307
	errSecNotAvailable      = -25291
)

type keyring struct{}

// openKeyring: the Keychain, unless this Mac's account has none to answer
func openKeyring() (*keyring, error) {
	if !haveKeychain {
		return nil, errNoKeyring
	}
	switch _, st := keychainGet(keychainService, "-"); st {
	case errSecNoDefaultKeychain, errSecNotAvailable:
		return nil, errNoKeyring
	}
	return &keyring{}, nil
}

func (*keyring) Close() {}

// get: the item's data; nil if there's none
func (*keyring) get(attrs map[string]string) ([]byte, error) {
	switch v, st := keychainGet(keychainService, attrs["folder"]); st {
	case 0:
		return v, nil
	case errSecItemNotFound:
		return nil, nil
	default:
		return nil, keychainError(st)
	}
}

func (*keyring) put(label string, attrs map[string]string, value []byte) error {
	if st := keychainPut(keychainService, attrs["folder"], label, value); st != 0 {
		return keychainError(st)
	}
	return nil
}

// remove: the item (a test's cleanup)
func (*keyring) remove(attrs map[string]string) error {
	if st := keychainRemove(keychainService, attrs["folder"]); st != 0 {
		return keychainError(st)
	}
	return nil
}

func keychainError(st int) error {
	if m := keychainMessage(st); m != "" {
		return fmt.Errorf("the Keychain: %s (%d)", m, st)
	}
	return fmt.Errorf("the Keychain answered %d", st)
}

package main

// Your secret key (nsec) on this Umbrel, a second way to sign beside Clau.
// It's kept in <data>/key.json, readable only by Ona, as Clau's session is
// (signer.json): anyone who can read the Umbrel's disk or its backups could
// use it. Clau keeps the key apart, so it's still the safer way. Whichever
// you chose last is used: using the key forgets Clau's session, and
// connecting Clau forgets the key. Errors never repeat the key.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/nbd-wtf/go-nostr/nip19"

	"github.com/galetaire/ona/packages/ona-relay/ona"
)

// keySigner signs with your secret key, kept on this Umbrel.
type keySigner struct{ ona.Signer }

func keyPath(dataDir string) string { return filepath.Join(dataDir, "key.json") }

type savedKey struct {
	Nsec string `json:"nsec"`
}

// saveKey writes key.json atomically, readable only by Ona.
func saveKey(dataDir, sk string) error {
	nsec, err := nip19.EncodePrivateKey(sk)
	if err != nil {
		return errors.New("that secret key isn't usable")
	}
	data, _ := json.Marshal(savedKey{nsec})
	tmp := keyPath(dataDir) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("keeping the key: %w", err)
	}
	if err := os.Rename(tmp, keyPath(dataDir)); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("keeping the key: %w", err)
	}
	return nil
}

// loadKey: the key kept here, if there's one.
func loadKey(dataDir string) (*keySigner, error) {
	data, err := os.ReadFile(keyPath(dataDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var k savedKey
	if json.Unmarshal(data, &k) != nil {
		return nil, errors.New("key.json can't be read")
	}
	return newKeySigner(k.Nsec)
}

func newKeySigner(value string) (*keySigner, error) {
	sk, err := ona.ParseSecretKey(value)
	if err != nil {
		return nil, err
	}
	s, err := ona.TestKeySigner(sk) // a local key; sk is checked already
	if err != nil {
		return nil, errors.New("that secret key isn't usable")
	}
	return &keySigner{s}, nil
}

func forgetKey(dataDir string) error {
	err := os.Remove(keyPath(dataDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// useKey: sign with the pasted secret key from now on, instead of Clau.
func (a *Admin) useKey(value string) error {
	if a.inbox.UsesTestKey() {
		return ona.ErrTestKey
	}
	sk, err := ona.ParseSecretKey(value)
	if err != nil {
		return err
	}
	s, err := newKeySigner(sk)
	if err != nil {
		return err
	}
	if err := saveKey(a.dataDir, sk); err != nil {
		return err
	}
	if err := ona.ForgetBunker(a.dataDir); err != nil {
		return err
	}
	a.inbox.UseSigner(s)
	a.inbox.StartRefresh(true)
	return nil
}

// signsWith: how the inbox signs now: "clau", "key", "test" or "" (not yet).
func (a *Admin) signsWith() string {
	switch s := a.inbox.Signer(); {
	case s == nil:
		return ""
	case a.inbox.UsesTestKey():
		return "test"
	default:
		if _, ok := s.(*keySigner); ok {
			return "key"
		}
		return "clau"
	}
}

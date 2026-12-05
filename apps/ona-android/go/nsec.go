package main

// Your secret key (nsec) on this phone, a third way to sign beside Clau and
// a signer app. It's the simplest, and the riskiest: the key lives in Ona.
// It's kept in <data>/key.bin, sealed with AES-GCM under a key derived from
// the app's cache key, which the Android Keystore wraps; copying the app's
// files elsewhere doesn't give it away. Errors never repeat the key.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/galetaire/ona/packages/ona-relay/ona"
	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"
)

// keySigner signs with your secret key, kept on this phone.
type keySigner struct{ ona.Signer }

func keyPath(dataDir string) string { return filepath.Join(dataDir, "key.bin") }

// parseSecretKey reads an nsec, or 64 hex characters, as a hex secret key.
func parseSecretKey(value string) (string, error) {
	value = strings.TrimSpace(value)
	switch {
	case value == "":
		return "", errors.New("paste your secret key (nsec) first")
	case strings.HasPrefix(value, "npub"):
		return "", errors.New("that's your public key (npub): Ona needs the secret one, which starts with nsec")
	case strings.HasPrefix(value, "ncryptsec"):
		return "", errors.New("that key is encrypted with a password (ncryptsec): paste the nsec itself")
	case strings.HasPrefix(value, "nsec"):
		prefix, data, err := nip19.Decode(value)
		if err != nil || prefix != "nsec" {
			return "", errors.New("that isn't a valid nsec: check it was copied whole")
		}
		value = data.(string)
	}
	value = strings.ToLower(value)
	if !nostr.IsValid32ByteHex(value) {
		return "", errors.New("a secret key is an nsec, or 64 hex characters")
	}
	if _, err := nostr.GetPublicKey(value); err != nil {
		return "", errors.New("that secret key isn't usable")
	}
	return value, nil
}

func newKeySigner(sk string) (*keySigner, error) {
	s, err := ona.TestKeySigner(sk) // a local key; sk is checked already
	if err != nil {
		return nil, errors.New("that secret key isn't usable")
	}
	return &keySigner{s}, nil
}

// keySealKey: the key key.bin is sealed with, from the app's cache key.
func keySealKey(cacheKey []byte) ([]byte, error) {
	if len(cacheKey) != 32 {
		return nil, errors.New("a secret key can only be kept from the Ona app")
	}
	return hkdf.Key(sha256.New, cacheKey, nil, "ona: the secret key kept on this phone", 32)
}

// saveKey seals the secret key into key.bin.
func saveKey(dataDir string, cacheKey []byte, sk string) error {
	key, err := keySealKey(cacheKey)
	if err != nil {
		return err
	}
	raw, err := hex.DecodeString(sk)
	if err != nil {
		return err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	sealed := gcm.Seal(nonce, nonce, raw, []byte("key.bin"))
	// Written whole, then moved into place
	tmp := keyPath(dataDir) + ".tmp"
	if err := os.WriteFile(tmp, sealed, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, keyPath(dataDir))
}

// openKey: the secret key in key.bin, as hex.
func openKey(dataDir string, cacheKey []byte) (string, error) {
	sealed, err := os.ReadFile(keyPath(dataDir))
	if err != nil {
		return "", err
	}
	key, err := keySealKey(cacheKey)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(sealed) < gcm.NonceSize() {
		return "", errors.New("key.bin is too short")
	}
	raw, err := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], []byte("key.bin"))
	if err != nil || len(raw) != 32 {
		return "", errors.New("key.bin can't be opened with this app's key")
	}
	return hex.EncodeToString(raw), nil
}

// savedKey: the secret key kept on this phone, or nil if there's none or it
// can't be opened (the app's key changed).
func savedKey(dataDir string, cacheKey []byte) *keySigner {
	sk, err := openKey(dataDir, cacheKey)
	if err != nil {
		return nil
	}
	s, err := newKeySigner(sk)
	if err != nil {
		return nil
	}
	return s
}

// newKeys makes a key pair for someone who has none yet. go-nostr draws it
// from crypto/rand (the kernel's getrandom on Android) and reduces it to a
// valid secp256k1 secret key. Nothing is kept: the page shows the keys, and
// you choose to use them (useKey) once your secret key is safe.
func newKeys() (nsec, npub string, err error) {
	sk := nostr.GeneratePrivateKey()
	if !nostr.IsValid32ByteHex(sk) {
		return "", "", errors.New("Ona couldn't make a key: the phone's random numbers failed")
	}
	pk, err := nostr.GetPublicKey(sk)
	if err != nil {
		return "", "", errors.New("Ona couldn't make a key")
	}
	if nsec, err = nip19.EncodePrivateKey(sk); err != nil {
		return "", "", err
	}
	if npub, err = nip19.EncodePublicKey(pk); err != nil {
		return "", "", err
	}
	return nsec, npub, nil
}

// shownKey: your secret key, as an nsec, so you can keep a copy. Only when
// Ona signs with a key kept on this phone.
func (e *engine) shownKey() (string, error) {
	if _, ok := e.current().Signer().(*keySigner); !ok {
		return "", errors.New("Ona doesn't keep a secret key on this phone")
	}
	sk, err := openKey(e.dataDir, e.cacheKey)
	if err != nil {
		return "", errors.New("the secret key on this phone can't be opened")
	}
	return nip19.EncodePrivateKey(sk)
}

func forgetKey(dataDir string) error {
	err := os.Remove(keyPath(dataDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// savedSigner: the way of signing chosen last, among your key, a signer
// app and Clau (each choice forgets the others, so normally one is left).
func (e *engine) savedSigner() ona.Signer {
	changed := func(name string) time.Time {
		info, err := os.Stat(filepath.Join(e.dataDir, name))
		if err != nil {
			return time.Time{}
		}
		return info.ModTime()
	}
	keyAt, amberAt, clauAt := changed("key.bin"), changed("amber.json"), changed("signer.json")
	if !keyAt.IsZero() && !keyAt.Before(amberAt) && !keyAt.Before(clauAt) {
		if s := savedKey(e.dataDir, e.cacheKey); s != nil {
			return s
		}
	}
	if !amberAt.IsZero() && !amberAt.Before(clauAt) {
		if a := savedAmber(e.bridge, e.dataDir); a != nil {
			return a
		}
	}
	s, err := ona.SavedBunker(e.dataDir, nil)
	if err != nil {
		log.Printf("The saved Clau session couldn't be used: %v", err)
		return nil
	}
	if s == nil {
		return nil
	}
	return s
}

// useKey signs with your secret key from now on, instead of Clau or a
// signer app, and keeps it on this phone.
func (e *engine) useKey(value string) error {
	e.mu.Lock()
	testKey := e.testKey
	e.mu.Unlock()
	if testKey != nil {
		return errors.New("Ona signs with a test key: remove test-key.txt and restart to use your own")
	}
	sk, err := parseSecretKey(value)
	if err != nil {
		return err
	}
	s, err := newKeySigner(sk)
	if err != nil {
		return err
	}
	if err := saveKey(e.dataDir, e.cacheKey, sk); err != nil {
		return err
	}
	if err := ona.ForgetBunker(e.dataDir); err != nil {
		return err
	}
	if err := forgetAmber(e.dataDir); err != nil {
		return err
	}
	in := e.current()
	in.UseSigner(s)
	in.StartRefresh(true)
	return nil
}

// forgetOthers: Clau was chosen, so the key and the signer app are forgotten.
func (e *engine) forgetOthers() error {
	if err := forgetKey(e.dataDir); err != nil {
		return err
	}
	return forgetAmber(e.dataDir)
}

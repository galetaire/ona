//go:build linux || darwin

package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// The cache key (the opened-mail cache and your secret key are sealed under
// it) is kept in the system's keyring: the Secret Service on Linux
// (keyring_linux.go), the Keychain on the Mac (keychain_darwin.go). Ona's
// folder only notes that it is (keyringMark). Where no keyring answers, it's
// a file only you can read (cacheKeyFile).
const (
	cacheKeyFile = "cachekey"
	keyringMark  = "cachekey.keyring"
	keyringLabel = "Ona: the key to your mail on this computer"
)

// errNoKeyring: no keyring answers here, so the key is a file
var errNoKeyring = errors.New("no keyring answers here")

// keyKept: where cacheKey found or put the key, "keyring" or "file"
var keyKept string

// useKeyring: the keyring cacheKey uses (a test goes without)
var useKeyring = openKeyring

// cacheKey opens the key, or makes one the first time.
func cacheKey(dataDir string) ([]byte, error) {
	file := filepath.Join(dataDir, cacheKeyFile)
	if key, err := os.ReadFile(file); err == nil {
		if len(key) != 32 {
			return nil, fmt.Errorf("%s isn't a cache key (%d bytes): Ona leaves it as it is", file, len(key))
		}
		keyKept = "file"
		return key, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	attrs := keyringAttrs(dataDir)
	_, marked := os.Stat(filepath.Join(dataDir, keyringMark))
	k, err := useKeyring()
	if marked == nil {
		if err != nil {
			return nil, fmt.Errorf("Ona's key is in "+keyringName+", which didn't answer (%v): Ona needs it to open the mail it keeps here", err)
		}
		defer k.Close()
		key, err := k.get(attrs)
		switch {
		case err != nil:
			return nil, err
		case key == nil:
			return nil, fmt.Errorf("Ona's key is no longer in "+keyringName+", so the mail kept in %s can't be opened: Ona leaves the folder as it is (moving it aside starts Ona afresh)", dataDir)
		case len(key) != 32:
			return nil, errors.New("the item for Ona in " + keyringName + " isn't a cache key: Ona leaves it as it is")
		}
		keyKept = "keyring"
		return key, nil
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if errors.Is(err, errNoKeyring) {
		if err := writeFileAtomic(file, key); err != nil {
			return nil, err
		}
		keyKept = "file"
		return key, os.Chmod(file, 0o600)
	}
	if err != nil {
		return nil, err
	}
	defer k.Close()
	// A key already there, its note gone: kept, never replaced
	if have, err := k.get(attrs); err != nil {
		return nil, err
	} else if len(have) == 32 {
		key = have
	} else if err := k.put(keyringLabel, attrs, key); err != nil {
		return nil, err
	}
	if err := writeFileAtomic(filepath.Join(dataDir, keyringMark), []byte("Ona's cache key is in "+keyringName+", as \""+keyringLabel+"\".\n")); err != nil {
		return nil, err
	}
	keyKept = "keyring"
	return key, nil
}

// keyringAttrs: the keyring item of this data folder
func keyringAttrs(dataDir string) map[string]string {
	sum := sha256.Sum256([]byte(filepath.Clean(dataDir)))
	return map[string]string{"application": "io.github.galetaire.ona", "folder": hex.EncodeToString(sum[:8])}
}

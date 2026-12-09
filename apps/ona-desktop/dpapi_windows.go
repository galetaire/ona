package main

// The engine's cache key, kept sealed with DPAPI: Windows seals it for your
// account, as the Keystore does on the phone. The opened-mail cache and your
// secret key (key.bin) are sealed under it, so a copy of Ona's folder on
// another PC, or another Windows user, can't open them. A program running
// as you could: nothing on a desktop stops that, as Settings says.

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Where the sealed key is kept, in Ona's data folder
const cacheKeyFile = "cachekey.dpapi"

// Mixed into the seal, so other programs' DPAPI blobs and ours don't mix
var dpapiEntropy = []byte("ona: the cache key")

// cacheKey opens the sealed key, or makes one the first time.
func cacheKey(dataDir string) ([]byte, error) {
	file := filepath.Join(dataDir, cacheKeyFile)
	sealed, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		if sealed, err = dpapiSeal(key); err != nil {
			return nil, fmt.Errorf("Windows couldn't seal Ona's key: %w", err)
		}
		if err := writeFileAtomic(file, sealed); err != nil {
			return nil, err
		}
		return key, nil
	}
	if err != nil {
		return nil, err
	}
	key, err := dpapiOpen(sealed)
	if err != nil || len(key) != 32 {
		// Another Windows user's folder, or copied from another PC: say so
		// rather than start over and lose what it keeps
		return nil, fmt.Errorf("Ona's key in %s was sealed by another Windows account or on another PC, so this account can't open it", file)
	}
	return key, nil
}

func dpapiSeal(plain []byte) ([]byte, error) {
	var out windows.DataBlob
	if err := windows.CryptProtectData(blob(plain), windows.StringToUTF16Ptr("Ona"), blob(dpapiEntropy), 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	return takeBlob(&out), nil
}

func dpapiOpen(sealed []byte) ([]byte, error) {
	if len(sealed) == 0 {
		return nil, errors.New("empty")
	}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(blob(sealed), nil, blob(dpapiEntropy), 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	return takeBlob(&out), nil
}

func blob(b []byte) *windows.DataBlob {
	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}

// takeBlob copies what Windows gave back, wipes and frees its copy
func takeBlob(b *windows.DataBlob) []byte {
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(b.Data)))
	theirs := unsafe.Slice(b.Data, b.Size)
	out := bytes.Clone(theirs)
	clear(theirs)
	return out
}

// writeFileAtomic: the whole file or the old one, never half
func writeFileAtomic(file string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(file), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}

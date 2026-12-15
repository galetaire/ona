package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Against a real keyring: ONA_KEYRING_TEST=1 inside a desktop session, or a
// gnome-keyring started for the test (build/linux/keyring-test.sh). Never on
// your own keyring by accident: it's skipped otherwise.
func TestCacheKeyInKeyring(t *testing.T) {
	if os.Getenv("ONA_KEYRING_TEST") != "1" {
		t.Skip("ONA_KEYRING_TEST=1 runs it against the session's keyring")
	}
	dir := t.TempDir()
	key, err := cacheKey(dir)
	if err != nil || len(key) != 32 || keyKept != "keyring" {
		t.Fatalf("first: %v, kept in %q", err, keyKept)
	}
	if _, err := os.Stat(filepath.Join(dir, cacheKeyFile)); err == nil {
		t.Fatal("the key is in a file too")
	}
	if _, err := os.Stat(filepath.Join(dir, keyringMark)); err != nil {
		t.Fatal("no note that it's in the keyring")
	}
	again, err := cacheKey(dir)
	if err != nil || !bytes.Equal(again, key) {
		t.Fatalf("reopened: %v", err)
	}
	// Its note gone: the keyring's key is kept, not replaced
	os.Remove(filepath.Join(dir, keyringMark))
	if again, err := cacheKey(dir); err != nil || !bytes.Equal(again, key) {
		t.Fatalf("without its note: %v", err)
	}
	// Another folder, another key
	other, err := cacheKey(t.TempDir())
	if err != nil || bytes.Equal(other, key) {
		t.Fatalf("another folder: %v", err)
	}
	// The item gone from the keyring: refused, the folder left as it is
	k, err := openKeyring()
	if err != nil {
		t.Fatal(err)
	}
	paths, err := k.find(keyringAttrs(dir))
	if err != nil || len(paths) != 1 {
		t.Fatalf("finding it: %v %v", paths, err)
	}
	if err := k.conn.Object(secretsName, paths[0]).Call("org.freedesktop.Secret.Item.Delete", 0).Err; err != nil {
		t.Fatal(err)
	}
	k.Close()
	if _, err := cacheKey(dir); err == nil || !strings.Contains(err.Error(), "no longer in your keyring") {
		t.Errorf("gone from the keyring: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, cacheKeyFile)); err == nil {
		t.Error("a new key was made in its place")
	}
}

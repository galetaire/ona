package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseResolvConf(t *testing.T) {
	conf := `# systemd-resolved's stub
nameserver 127.0.0.53
nameserver 192.168.1.1
nameserver   192.168.1.1
nameserver fe80::1%eth0
nameserver 2001:db8::53
search lan
options edns0`
	got := strings.Join(parseResolvConf(strings.NewReader(conf)), " ")
	if want := "192.168.1.1:53 [2001:db8::53]:53"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCacheKeyLinux(t *testing.T) {
	dir := t.TempDir()
	key, err := cacheKey(dir)
	if err != nil || len(key) != 32 {
		t.Fatal(key, err)
	}
	info, err := os.Stat(filepath.Join(dir, cacheKeyFile))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the key's file: %v %v", info, err)
	}
	again, err := cacheKey(dir)
	if err != nil || !bytes.Equal(again, key) {
		t.Fatalf("reopened: %v", err)
	}
	// Something else in its place: refused, and left as it is
	os.WriteFile(filepath.Join(dir, cacheKeyFile), []byte("not a key"), 0o600)
	if _, err := cacheKey(dir); err == nil {
		t.Error("a file that isn't a key was taken")
	}
	if after, _ := os.ReadFile(filepath.Join(dir, cacheKeyFile)); string(after) != "not a key" {
		t.Error("the file was replaced")
	}
}

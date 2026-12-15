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

// Where no keyring answers: a file only you can read
func TestCacheKeyLinux(t *testing.T) {
	was := useKeyring
	useKeyring = func() (*keyring, error) { return nil, errNoKeyring }
	t.Cleanup(func() { useKeyring = was })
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

func TestStartAtSignIn(t *testing.T) {
	dir := t.TempDir()
	was := autostartDir
	autostartDir = func() string { return filepath.Join(dir, "autostart") }
	t.Cleanup(func() { autostartDir = was })
	if startsWithWindows() {
		t.Fatal("on before it was set")
	}
	if err := setStartWithWindows(true); err != nil {
		t.Fatal(err)
	}
	entry, _ := os.ReadFile(filepath.Join(dir, "autostart", autostartFile))
	if !startsWithWindows() || !strings.Contains(string(entry), "\" -tray\n") || !strings.HasPrefix(string(entry), "[Desktop Entry]\n") {
		t.Errorf("on: %v %q", startsWithWindows(), entry)
	}
	if err := setStartWithWindows(false); err != nil || startsWithWindows() {
		t.Errorf("off: %v", err)
	}
	if err := setStartWithWindows(false); err != nil {
		t.Errorf("off twice: %v", err)
	}
	// A path with the characters the spec escapes
	if got, want := desktopQuote("/home/a b/$x`y\"z\\w%"), "\"/home/a b/\\\\$x\\\\`y\\\\\"z\\\\\\\\w%%\""; got != want {
		t.Errorf("desktopQuote: %s, want %s", got, want)
	}
}

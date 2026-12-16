package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

// An update's AppImage takes the old one's place, keeping it runnable
func TestReplaceFile(t *testing.T) {
	dir := t.TempDir()
	target, src := filepath.Join(dir, "Ona.AppImage"), filepath.Join(dir, "new")
	os.WriteFile(target, []byte("old"), 0o750)
	os.WriteFile(src, []byte("new Ona"), 0o600)
	if err := replaceFile(target, src); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(target)
	info, _ := os.Stat(target)
	if string(data) != "new Ona" || info.Mode().Perm() != 0o750 {
		t.Errorf("replaced: %q %v", data, info.Mode())
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".ona-update-*")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
	if err := replaceFile(filepath.Join(dir, "missing"), src); err == nil {
		t.Error("replaced a file that isn't there")
	}
	t.Setenv("APPIMAGE", "")
	if canUpdate() || installUpdate(src, func() {}) == nil {
		t.Error("updates without an AppImage")
	}
}

// The update's AppImage replaces this one, and is started with the data
// folder and the process it waits for; then Ona quits
func TestInstallUpdate(t *testing.T) {
	dir := t.TempDir()
	target, marker := filepath.Join(dir, "Ona.AppImage"), filepath.Join(dir, "started")
	os.WriteFile(target, []byte("#!/bin/sh\nexit 1\n"), 0o755)
	download := filepath.Join(t.TempDir(), "new.AppImage")
	os.WriteFile(download, []byte("#!/bin/sh\necho \"$"+afterEnv+" $*\" > "+marker+"\n"), 0o600)
	t.Setenv("APPIMAGE", target)
	was := dataFlag
	dataFlag = "/some/data"
	t.Cleanup(func() { dataFlag = was })
	quit := make(chan bool, 1)
	if err := installUpdate(download, func() { quit <- true }); err != nil {
		t.Fatal(err)
	}
	select {
	case <-quit:
	case <-time.After(5 * time.Second):
		t.Fatal("Ona didn't quit")
	}
	if _, err := os.Stat(download); err == nil {
		t.Error("the download was left behind")
	}
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if data, err := os.ReadFile(marker); err == nil && len(data) > 0 {
			if want := fmt.Sprintf("%d -data /some/data\n", os.Getpid()); string(data) != want {
				t.Errorf("started with %q, want %q", data, want)
			}
			return
		}
	}
	t.Error("the new AppImage didn't start")
}

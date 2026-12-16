package main

// Ona for Mac (docs/ona-mac.md): what Windows' and Linux's own files do,
// the Mac's way. Phase 1 makes it build and open; some pieces are stand-ins
// until phase 2 (the Keychain, Touch ID before showing your key, the
// clipboard, opening at login), and updates come with phase 3.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	onarelease "github.com/galetaire/ona/apps/ona-desktop/internal/release"
)

// defaultDataDir: ~/Library/Application Support/Ona
func defaultDataDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "ona-data"
	}
	return filepath.Join(home, "Library", "Application Support", "Ona")
}

// showFailure: an alert (through osascript, which every Mac has; the
// message goes as an argument, never into the script), and standard error
func showFailure(message string) {
	fmt.Fprintln(os.Stderr, message)
	exec.Command("osascript", "-e", "on run argv", "-e", `display alert "Ona" message (item 1 of argv) as critical`, "-e", "end run", message).Run()
}

// Updates come with phase 3
func canUpdate() bool { return false }

func installUpdate(string, func()) error {
	return errors.New("Ona for Mac doesn't update itself yet")
}

// The cache key: a file only you can read until the Keychain (phase 2)
const cacheKeyFile = "cachekey"

func cacheKey(dataDir string) ([]byte, error) {
	return fileCacheKey(filepath.Join(dataDir, cacheKeyFile))
}

// Showing your secret key: Touch ID or your password in phase 2; until
// then, no
func askHello(uintptr, string) (int32, error) { return helloNotConfigured, nil }

func helloSays(result int32) string {
	switch result {
	case helloVerified, helloCanceled:
		return ""
	}
	return "Showing your secret key isn't in Ona for Mac yet."
}

// Phase 2: the window's sharing type
func hideFromCapture(uintptr, bool) error { return nil }

func copySecret(uintptr, string, time.Duration) error {
	return errors.New("copying your secret key isn't in Ona for Mac yet")
}

// openURL: the Mac's default app for the link (linkOut checked it)
func openURL(u string) error {
	cmd := exec.Command("open", u)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// Opening at login: phase 2
func startsWithWindows() bool { return false }

func setStartWithWindows(bool) error {
	return errors.New("opening Ona at login isn't in Ona for Mac yet")
}

// The window's saved place: any is taken for now
func onScreen(int, int) bool { return true }

// Windows needs a notifications' icon file; the Mac takes the app's
func toastIcon() {}

// readResolvers: the system's resolvers (scutil --dns), or resolv.conf
func readResolvers() []string {
	if out, err := exec.Command("scutil", "--dns").Output(); err == nil {
		if r := parseScutilDNS(bytes.NewReader(out)); len(r) > 0 {
			return r
		}
	}
	f, err := os.Open("/etc/resolv.conf")
	if err != nil {
		return nil
	}
	defer f.Close()
	return parseResolvConf(f)
}

// The shell vouches for the window's requests itself, as on Linux
// (shell.signIn): it works whether or not WebKit follows the engine's
// redirect and keeps its cookie under Wails' scheme, and only the window
// reaches the shell (no port)
const followsRedirects = false

// The system, as the pages and the offline test's messages name it
const systemName = "Mac"

// Every Mac has a menu bar
func hasTray() bool { return true }

// This system's releases, and another's (a test checks they're left alone)
var thisRelease, otherRelease = onarelease.Mac, onarelease.Windows

func thisSystem() systemInfo {
	return systemInfo{Name: "Mac", Unlock: "Touch ID or your Mac's password",
		Kept:  "a key in a file only your account can read",
		Start: "when you log in", SignIn: "when you log in to your Mac", Tray: true, Updates: canUpdate(),
		Updating: "Ona reopens now with the new version."}
}

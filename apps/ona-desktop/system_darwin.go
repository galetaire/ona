package main

// Ona for Mac (docs/ona-mac.md): what Windows' and Linux's own files do,
// the Mac's way. What it asks of macOS itself is in mac_darwin.go; updates
// come with phase 3.

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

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

// Showing your secret key: Touch ID, or your Mac's password where there's
// none (LocalAuthentication). macOS's dialog reads "Ona is trying to …".
const helloReason = "show your secret key. Anyone who sees it can read your mail and write as you."

func askHello(uintptr, string) (int32, error) {
	code := macAuthenticate(helloReason)
	if code != 0 {
		log.Printf("Touch ID or the password answered %d", code)
	}
	return laResult(code), nil
}

// LAError's codes Ona tells apart
const (
	laAuthenticationFailed = -1
	laUserCancel           = -2
	laUserFallback         = -3
	laSystemCancel         = -4
	laPasscodeNotSet       = -5
	laBiometryNotAvailable = -6
	laBiometryLockout      = -8
	laAppCancel            = -9
)

// laResult: LocalAuthentication's answer as Windows Hello's
func laResult(code int) int32 {
	switch code {
	case 0:
		return helloVerified
	case laUserCancel, laUserFallback, laSystemCancel, laAppCancel:
		return helloCanceled
	case laAuthenticationFailed, laBiometryLockout:
		return helloRetriesExhausted
	case laPasscodeNotSet:
		return helloNotConfigured
	}
	return helloDeviceNotPresent
}

func helloSays(result int32) string {
	switch result {
	case helloVerified, helloCanceled:
		return ""
	case helloRetriesExhausted:
		return "Your Mac didn't recognise you, so Ona didn't show your secret key. Try again: after a few tries with Touch ID, your Mac asks for its password."
	case helloNotConfigured:
		return "Set a password for your account on this Mac first: Ona shows your secret key only after Touch ID or that password."
	}
	return "Your Mac couldn't ask for Touch ID or your password just now, so Ona didn't show your secret key."
}

// hideFromCapture: the window's sharing type, none while your secret key
// shows. Screenshots, recordings and screen sharing leave it out, as far
// as macOS keeps to it for every way of capturing.
func hideFromCapture(window uintptr, on bool) error {
	if window == 0 {
		return errors.New("no window")
	}
	macSetSharing(window, on)
	return nil
}

// copySecret: on this Mac's clipboard only (not your other devices'),
// marked for clipboard managers to leave out of their history, and cleared
// after a while unless something else was copied since
func copySecret(_ uintptr, text string, clearAfter time.Duration) error {
	count := macCopyConcealed(text)
	if count == 0 {
		return errors.New("the clipboard didn't take it")
	}
	time.AfterFunc(clearAfter, func() {
		application.InvokeSync(func() { macClearIfUnchanged(count) })
	})
	return nil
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

// thisSystem: the Mac's words for the pages, once cacheKey has said where
// the key is kept
func thisSystem() systemInfo {
	kept := "a key your Mac's Keychain keeps"
	if keyKept == "file" {
		kept = "a key in a file only your account can read (the Keychain didn't answer)"
	}
	return systemInfo{Name: "Mac", Unlock: "Touch ID or your Mac's password", Kept: kept,
		Start: "when you log in", SignIn: "when you log in to your Mac", Tray: true, TrayName: "the menu bar",
		Updates: canUpdate(), Updating: "Ona reopens now with the new version."}
}

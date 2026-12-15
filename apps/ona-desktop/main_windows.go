package main

import (
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
)

// defaultDataDir: %LOCALAPPDATA%\Ona, per user, not roaming
func defaultDataDir() string { return filepath.Join(os.Getenv("LOCALAPPDATA"), "Ona") }

// showFailure: Windows' own message box
func showFailure(message string) {
	text, _ := windows.UTF16PtrFromString(message)
	title, _ := windows.UTF16PtrFromString("Ona")
	windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONERROR)
}

// Updates install themselves on Windows (update.go)
const canUpdate = true

// installUpdate runs the checked installer, then Ona quits: the installer
// asks it to quit too, and quitting first is kinder
func installUpdate(path string, quit func()) error {
	if err := openURL(path); err != nil {
		return err
	}
	time.AfterFunc(time.Second, quit)
	return nil
}

// Whether the web view follows the engine's redirect on the window's first
// request (shell.signIn)
const followsRedirects = true

// The system, as the offline test's messages name it
const systemName = "Windows"

package main

// Ona for Linux (docs/ona-linux.md): what Windows' own files do
// (*_windows.go), the Linux way. Updates come with the AppImage (phase 3).

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/wailsapp/wails/v3/pkg/application"

	onarelease "github.com/galetaire/ona/apps/ona-desktop/internal/release"
)

// First, an updated Ona waits for the one it replaces. Then, under WSL
// (Windows' Linux), where WebKit's GPU path draws a blank window: drawing in
// software, unless asked otherwise.
func init() {
	waitForPrevious()
	if os.Getenv("WSL_DISTRO_NAME") == "" {
		return
	}
	for k, v := range map[string]string{"WEBKIT_DISABLE_DMABUF_RENDERER": "1", "LIBGL_ALWAYS_SOFTWARE": "1"} {
		if _, set := os.LookupEnv(k); !set {
			os.Setenv(k, v)
		}
	}
}

// defaultDataDir: ~/.local/share/ona ($XDG_DATA_HOME)
func defaultDataDir() string {
	if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "ona")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "ona-data"
	}
	return filepath.Join(home, ".local", "share", "ona")
}

// showFailure: standard error (the log has it too)
func showFailure(message string) { fmt.Fprintln(os.Stderr, message) }

// appImage: the AppImage file this Ona runs from, as its runtime says
// ($APPIMAGE); "" when it runs from a plain file
func appImage() string {
	if p := os.Getenv("APPIMAGE"); filepath.IsAbs(p) {
		return p
	}
	return ""
}

// canUpdate: an AppImage replaces itself; Ona run from a plain file (built
// from source, or a distro's package) is updated the way it came
func canUpdate() bool { return appImage() != "" }

// installUpdate: the checked AppImage takes this one's place, then Ona
// starts it and quits. The new Ona waits for this one to be gone
// (waitForPrevious) before it opens, so the one-copy lock lets it in.
func installUpdate(path string, quit func()) error {
	target := appImage()
	if target == "" {
		return errors.New("this Ona isn't an AppImage, so it can't replace itself")
	}
	if err := replaceFile(target, path); err != nil {
		return fmt.Errorf("Ona couldn't replace %s (%v): download the new AppImage from the release's page instead", target, err)
	}
	os.RemoveAll(filepath.Dir(path))
	var args []string
	if dataFlag != "" {
		args = append(args, "-data", dataFlag)
	}
	cmd := exec.Command(target, args...)
	cmd.Env = append(os.Environ(), fmt.Sprintf("%s=%d", afterEnv, os.Getpid()))
	// Its own session: it outlives this Ona
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("the new Ona is in place but didn't start (%v): open it again yourself", err)
	}
	time.AfterFunc(time.Second, quit)
	return nil
}

// replaceFile: src's bytes in target's place, in one step: written beside
// it first, with its permissions, then renamed over it. The running Ona
// keeps the old file open until it quits.
func replaceFile(target, src string) error {
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(target), ".ona-update-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, in)
	if err == nil {
		err = tmp.Chmod(info.Mode().Perm() | 0o500)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), target)
}

// afterEnv: the process an updated Ona waits for, set by installUpdate
const afterEnv = "ONA_AFTER_PID"

// waitForPrevious: an updated Ona's first step, before the one-copy lock:
// the Ona it replaces quits a second after starting it. At most 30 s.
func waitForPrevious() {
	pid := os.Getenv(afterEnv)
	os.Unsetenv(afterEnv)
	if pid == "" || strings.Trim(pid, "0123456789") != "" {
		return
	}
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if _, err := os.Stat("/proc/" + pid); err != nil {
			return
		}
	}
}

// askHello: Linux has no Windows Hello, and polkit's password prompt needs
// a policy installed as root, which an AppImage can't do (docs/ona-linux.md).
// So a plain question over the window, honest about what it can't stop.
func askHello(_ uintptr, message string) (int32, error) {
	app := application.Get()
	if app == nil {
		return helloDeviceNotPresent, nil
	}
	answer := make(chan int32, 1)
	d := app.Dialog.Question().SetTitle("Show your secret key?").
		SetMessage(message + "\n\nOn Linux any program running as you could read it too, and nothing keeps it out of screenshots.")
	show := d.AddButton("Show")
	show.OnClick(func() { answer <- helloVerified })
	cancel := d.AddButton("Cancel")
	cancel.OnClick(func() { answer <- helloCanceled })
	d.SetDefaultButton(cancel).SetCancelButton(cancel)
	d.Show()
	select {
	case a := <-answer:
		return a, nil
	case <-time.After(promptWait):
		return helloCanceled, nil
	}
}

func helloSays(result int32) string {
	switch result {
	case helloVerified, helloCanceled:
		return ""
	}
	return "Ona couldn't ask you before showing your secret key: try again with its window open."
}

// No system keeps a window out of screenshots on Linux (X11 or Wayland)
func hideFromCapture(uintptr, bool) error { return nil }

// copySecret: the clipboard, cleared after a while unless something else
// was copied since. Linux has no mark that keeps it out of clipboard
// managers' history for every desktop.
func copySecret(_ uintptr, text string, clearAfter time.Duration) error {
	app := application.Get()
	if app == nil || !app.Clipboard.SetText(text) {
		return errors.New("the clipboard didn't take it")
	}
	time.AfterFunc(clearAfter, func() {
		if now, ok := app.Clipboard.Text(); ok && now == text {
			app.Clipboard.SetText("")
		}
	})
	return nil
}

// openURL: the desktop's default app for the link (linkOut checked it)
func openURL(u string) error {
	cmd := exec.Command("xdg-open", u)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// The window's saved place: any is taken for now
func onScreen(int, int) bool { return true }

// Windows needs a notifications' icon file; Linux takes the app's
func toastIcon() {}

// readResolvers: the nameservers in resolv.conf. Behind systemd-resolved's
// stub (127.0.0.53) the real ones are in its own copy.
func readResolvers() []string {
	for _, file := range []string{"/run/systemd/resolve/resolv.conf", "/etc/resolv.conf"} {
		f, err := os.Open(file)
		if err != nil {
			continue
		}
		out := parseResolvConf(f)
		f.Close()
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

// Whether the web view follows the engine's redirect on the window's first
// request (shell.signIn) and keeps its cookie: WebKitGTK does neither for
// Wails' scheme
const followsRedirects = false

// The system, as the offline test's messages name it
const systemName = "Linux"

// hasTray: something shows tray icons (StatusNotifierItem): KDE, Xfce,
// Cinnamon, Ubuntu's GNOME do; plain GNOME needs the AppIndicator extension
func hasTray() bool {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return false
	}
	defer conn.Close()
	var has bool
	conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, "org.kde.StatusNotifierWatcher").Store(&has)
	return has
}

// thisSystem: Linux's words for the pages, once cacheKey has said where the
// key is kept
func thisSystem() systemInfo {
	kept := "a key your desktop's keyring keeps"
	if keyKept == "file" {
		kept = "a key in a file only your account can read (no keyring answered on this desktop)"
	}
	return systemInfo{Name: "Linux", Unlock: "a confirmation", Kept: kept,
		Start: "when you sign in", SignIn: "when you sign in", Tray: hasTray(), TrayName: "the tray", Updates: canUpdate(),
		Updating: "Ona restarts now with the new version."}
}

// This system's releases, and the other's (a test checks they're left alone)
var thisRelease, otherRelease = onarelease.Linux, onarelease.Windows

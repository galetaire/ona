package main

// Ona for Linux (docs/ona-linux.md): what Windows' own files do
// (*_windows.go), the Linux way. Phase 1 makes it run; some pieces are
// stand-ins until phase 2 (the keyring, the confirmation before showing your
// key, the clipboard, starting at sign-in), and updates come with the
// AppImage in phase 3.

import (
	"bufio"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Under WSL (Windows' Linux), WebKit's GPU path draws a blank window: draw
// in software there, unless asked otherwise
func init() {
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

// Updates come with the AppImage (phase 3)
const canUpdate = false

func installUpdate(string, func()) error {
	return errors.New("Ona for Linux doesn't update itself yet")
}

// Where the cache key is kept, in Ona's data folder: for now a file only
// you can read; the keyring in phase 2
const cacheKeyFile = "cachekey"

// cacheKey opens the key, or makes one the first time.
func cacheKey(dataDir string) ([]byte, error) {
	file := filepath.Join(dataDir, cacheKeyFile)
	key, err := os.ReadFile(file)
	if err == nil {
		if len(key) != 32 {
			return nil, fmt.Errorf("%s isn't a cache key (%d bytes): Ona leaves it as it is", file, len(key))
		}
		return key, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	key = make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := writeFileAtomic(file, key); err != nil {
		return nil, err
	}
	return key, os.Chmod(file, 0o600)
}

// Showing your secret key: a confirmation in phase 2; until then, no
func askHello(uintptr, string) (int32, error) { return helloNotConfigured, nil }

func helloSays(result int32) string {
	switch result {
	case helloVerified, helloCanceled:
		return ""
	}
	return "Showing your secret key isn't in Ona for Linux yet."
}

// No system keeps a window out of screenshots on Linux (X11 or Wayland)
func hideFromCapture(uintptr, bool) error { return nil }

func copySecret(uintptr, string, time.Duration) error {
	return errors.New("copying your secret key isn't in Ona for Linux yet")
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

// Starting at sign-in: phase 2 (~/.config/autostart)
func startsWithWindows() bool { return false }

func setStartWithWindows(bool) error {
	return errors.New("starting Ona when you sign in isn't in Ona for Linux yet")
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

func parseResolvConf(r io.Reader) []string {
	var out []string
	seen := map[string]bool{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 || fields[0] != "nameserver" {
			continue
		}
		ip := net.ParseIP(strings.SplitN(fields[1], "%", 2)[0])
		if !usableResolver(ip) {
			continue
		}
		addr := net.JoinHostPort(ip.String(), "53")
		if !seen[addr] {
			seen[addr] = true
			out = append(out, addr)
		}
	}
	return out
}

// Whether the web view follows the engine's redirect on the window's first
// request (shell.signIn) and keeps its cookie: WebKitGTK does neither for
// Wails' scheme
const followsRedirects = false

// The system, as the offline test's messages name it
const systemName = "Linux"

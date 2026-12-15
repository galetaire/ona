package main

// Starting Ona when you sign in to the desktop: Ona's entry in your
// autostart folder (~/.config/autostart, the freedesktop way every desktop
// reads), starting it in the tray. The file is the one record of the
// choice, so Settings shows what the desktop will do.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// autostartDir: ~/.config/autostart ($XDG_CONFIG_HOME); a test sets its own
var autostartDir = func() string {
	if d := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "autostart")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "autostart")
}

const autostartFile = "io.github.galetaire.ona.desktop"

// startsWithWindows: Ona's entry is there, for this copy of Ona (the name
// is Windows', where the choice began)
func startsWithWindows() bool {
	data, err := os.ReadFile(filepath.Join(autostartDir(), autostartFile))
	return err == nil && string(data) == autostartEntry()
}

func setStartWithWindows(on bool) error {
	file := filepath.Join(autostartDir(), autostartFile)
	if !on {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(autostartDir(), 0o755); err != nil {
		return err
	}
	return writeFileAtomic(file, []byte(autostartEntry()))
}

// autostartEntry: this Ona (the AppImage's file when it runs as one), in the
// tray, with its data folder if it's not the usual one
func autostartEntry() string {
	exe := os.Getenv("APPIMAGE")
	if exe == "" {
		exe, _ = os.Executable()
	}
	cmd := desktopQuote(exe) + " -tray"
	if dataFlag != "" {
		cmd += " -data " + desktopQuote(dataFlag)
	}
	return "[Desktop Entry]\nType=Application\nName=Ona\nComment=Private mail between Handshake names\nExec=" + cmd + "\nTerminal=false\nX-GNOME-Autostart-enabled=true\n"
}

// desktopQuote: an argument of a desktop entry's Exec line, quoted as its
// spec says: in double quotes, with ", `, $ and \ escaped, and % doubled
func desktopQuote(s string) string {
	r := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`, "%", "%%")
	return `"` + r.Replace(s) + `"`
}

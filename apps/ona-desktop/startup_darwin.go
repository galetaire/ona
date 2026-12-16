package main

// Opening Ona when you log in: a launch agent of yours
// (~/Library/LaunchAgents), which macOS lists in System Settings, General,
// Login Items as Ona's. It starts this Ona in the menu bar, with its data
// folder if it's not the usual one.

import (
	"encoding/xml"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const launchAgentLabel = "io.github.galetaire.ona"

func launchAgentFile() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", launchAgentLabel+".plist")
}

// startsWithWindows: Ona's launch agent is there, for this copy of Ona (the
// name is Windows', where the choice began)
func startsWithWindows() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	data, err := os.ReadFile(launchAgentFile())
	return err == nil && string(data) == launchAgent(exe, dataFlag)
}

func setStartWithWindows(on bool) error {
	file := launchAgentFile()
	if !on {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// Opened from where it was downloaded, macOS runs Ona from a temporary
	// copy, gone after a restart
	if strings.Contains(exe, "/AppTranslocation/") {
		return errors.New("Move Ona to your Applications folder first, and open it from there: until then macOS runs it from a temporary copy.")
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return writeFileAtomic(file, []byte(launchAgent(exe, dataFlag)))
}

// launchAgent: the agent's plist, starting exe in the menu bar
func launchAgent(exe, dataDir string) string {
	args := []string{exe, "-tray"}
	if dataDir != "" {
		args = append(args, "-data", dataDir)
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + launchAgentLabel + `</string>
	<key>ProgramArguments</key>
	<array>
`)
	for _, a := range args {
		b.WriteString("\t\t<string>")
		xml.EscapeText(&b, []byte(a))
		b.WriteString("</string>\n")
	}
	b.WriteString(`	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>LimitLoadToSessionType</key>
	<string>Aqua</string>
	<key>ProcessType</key>
	<string>Interactive</string>
</dict>
</plist>
`)
	return b.String()
}

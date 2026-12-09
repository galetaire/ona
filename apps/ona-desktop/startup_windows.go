package main

// Start with Windows: Ona's value in your account's Run key, starting it in
// the tray. Windows' key is the one record of the choice, so Settings shows
// what Windows will do.

import (
	"errors"
	"os"

	"golang.org/x/sys/windows/registry"
)

// The Run key, and Ona's value in it (a test uses its own)
var runKey, runValue = `Software\Microsoft\Windows\CurrentVersion\Run`, "Ona"

// startsWithWindows: Ona's value is there, for this copy of Ona
func startsWithWindows() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(runValue)
	return err == nil && v == startCommand()
}

func setStartWithWindows(on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		if err := k.DeleteValue(runValue); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	return k.SetStringValue(runValue, startCommand())
}

// startCommand: this Ona.exe, in the tray, with its data folder if it's
// not the usual one
func startCommand() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	cmd := `"` + exe + `" -tray`
	if dataFlag != "" {
		cmd += ` -data "` + dataFlag + `"`
	}
	return cmd
}

// dataFlag: -data, when given (main sets it)
var dataFlag string

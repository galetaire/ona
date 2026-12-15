package main

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// toastIcon: Ona's wave where Windows looks for the notifications' icon.
// Wails tells Windows a file in Temp and fills it from the .exe's icon,
// which Ona's .exe has none of yet (that's the installer's, phase 6).
func toastIcon() {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Classes\AppUserModelId\Ona`, registry.QUERY_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	path, _, err := k.GetStringValue("IconUri")
	if err != nil || !strings.EqualFold(filepath.Dir(path), filepath.Clean(os.TempDir())) || !strings.HasSuffix(path, ".png") {
		return
	}
	if have, err := os.ReadFile(path); err == nil && bytes.Equal(have, appIcon) {
		return
	}
	if err := os.WriteFile(path, appIcon, 0o644); err != nil {
		log.Printf("The notifications' icon: %v", err)
	}
}

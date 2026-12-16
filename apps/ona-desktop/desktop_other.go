//go:build !darwin

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// Windows' and Linux's windows need no menu bar of their own
func (d *desktop) systemMenus() {}

// The tray's icon, in colour
func setTrayIcon(t *application.SystemTray) { t.SetIcon(trayIcon) }

// Windows and Linux notify without asking
func (d *desktop) allowNotify() {}

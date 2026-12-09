package main

// The desktop around the window: Ona's icon in the tray, closing the window
// keeping it there (Settings' choice), new mail as Windows notifications,
// and Windows' Save dialog for files.

import (
	"bytes"
	_ "embed"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"

	"golang.org/x/sys/windows/registry"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

//go:embed icons/icon32.png
var trayIcon []byte

//go:embed icons/icon256.png
var appIcon []byte

var messageID = regexp.MustCompile(`^[0-9a-f]{64}$`)

type desktop struct {
	app      *application.App
	window   *application.WebviewWindow
	sh       *shell
	toasts   *notifications.NotificationService // nil: no notifications
	quitting atomic.Bool
}

// bringBack: the window, in front
func (d *desktop) bringBack() {
	d.window.Show()
	d.window.Restore()
	d.window.Focus()
}

// goTo: the page writes, or opens a message's conversation (onaGo in
// inbox.html; from Settings, by the inbox's address)
func (d *desktop) goTo(what, id string) {
	if what == "open" && !messageID.MatchString(id) {
		return
	}
	d.bringBack()
	hash := "write"
	if what == "open" {
		hash = "open=" + id
	}
	d.window.ExecJS(`window.onaGo ? window.onaGo('` + what + `', '` + id + `') : location.assign('/#` + hash + `')`)
}

func (d *desktop) quit() {
	d.quitting.Store(true)
	d.app.Quit()
}

// tray: Ona's icon by the clock, and its menu
func (d *desktop) tray() {
	menu := application.NewMenu()
	menu.Add("Open Ona").OnClick(func(*application.Context) { d.bringBack() })
	menu.Add("Write").OnClick(func(*application.Context) { d.goTo("write", "") })
	menu.Add("Check for mail").OnClick(func(*application.Context) { d.sh.engine.Inbox().StartRefresh(true) })
	menu.AddSeparator()
	menu.Add("Quit Ona").OnClick(func(*application.Context) { d.quit() })
	t := d.app.SystemTray.New()
	t.SetIcon(trayIcon)
	t.SetTooltip("Ona")
	t.SetMenu(menu)
	t.OnClick(d.bringBack)
}

// keepOnClose: closing the window hides it while Settings says to keep Ona
// in the tray; otherwise Ona quits
func (d *desktop) keepOnClose() {
	d.window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if d.quitting.Load() || !d.sh.prefs.get().CloseToTray {
			return
		}
		e.Cancel()
		d.window.Hide()
	})
}

// notify: one notification; a click opens its conversation
func (d *desktop) notify(n note) error {
	id := "ona-new"
	if n.From != "" {
		id = "ona-" + n.From[:16]
	}
	toastIcon()
	return d.toasts.SendNotification(notifications.NotificationOptions{
		ID:    id,
		Title: n.Title,
		Body:  n.Body,
		Data:  map[string]any{"message": n.MessageID},
	})
}

func (d *desktop) onToastClick(r notifications.NotificationResult) {
	if r.Error != nil {
		log.Printf("A notification's click: %v", r.Error)
		return
	}
	id, _ := r.Response.UserInfo["message"].(string)
	application.InvokeSync(func() {
		if id != "" {
			d.goTo("open", id)
		} else {
			d.bringBack()
		}
	})
}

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

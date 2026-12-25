package main

// The desktop around the window: Ona's icon in the tray, closing the window
// keeping it there (Settings' choice), new mail as Windows notifications,
// and Windows' Save dialog for files.

import (
	_ "embed"
	"log"
	"regexp"
	"runtime"
	"sync/atomic"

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
	// The new window (-newui), which writes in windows of its own (write.go)
	newUI   bool
	dataDir string
	writers writers
	// Quit once the last write window has kept its draft and closed
	leaving atomic.Bool
}

// bringBack: the window, in front
func (d *desktop) bringBack() {
	d.leaving.Store(false)
	front(d.window)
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

// quit: at once, or once the write windows have kept their drafts. One that
// can't keeps Ona open.
func (d *desktop) quit() {
	if open := d.writers.windows(); len(open) > 0 {
		d.leaving.Store(true)
		for _, w := range open {
			w.Close()
		}
		return
	}
	d.quitting.Store(true)
	d.app.Quit()
}

// tray: Ona's icon by the clock, and its menu
func (d *desktop) tray() {
	menu := application.NewMenu()
	menu.Add("Open Ona").OnClick(func(*application.Context) { d.bringBack() })
	menu.Add("Write").OnClick(func(*application.Context) {
		if !d.newUI {
			d.goTo("write", "")
		} else if err := d.write(writing{What: "new"}); err != nil {
			log.Printf("The write window: %v", err)
		}
	})
	menu.Add("Check for mail").OnClick(func(*application.Context) { d.sh.engine.Inbox().StartRefresh(true) })
	menu.AddSeparator()
	menu.Add("Quit Ona").OnClick(func(*application.Context) { d.quit() })
	t := d.app.SystemTray.New()
	setTrayIcon(t)
	t.SetTooltip("Ona")
	t.SetMenu(menu)
	t.OnClick(d.bringBack)
}

// keepOnClose: closing the window hides it while Settings says to keep Ona
// in the tray, and there is a tray to come back from; otherwise Ona quits,
// once what's being written in other windows is done
func (d *desktop) keepOnClose() {
	d.window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if d.quitting.Load() {
			return
		}
		if !d.sh.prefs.get().CloseToTray || !hasTray() {
			if len(d.writers.windows()) == 0 {
				// The other systems quit with their last window (main.go)
				if d.newUI && runtime.GOOS == "darwin" {
					go func() { application.InvokeSync(d.quit) }()
				}
				return
			}
			d.leaving.Store(true)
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
	d.allowNotify()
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

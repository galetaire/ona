package main

// The Mac's menus: Ona's (About, Hide, Quit), Edit, so ⌘C, ⌘V, ⌘X, ⌘A and
// ⌘Z work in the page, and Window (⌘W closes it, kept in the menu bar as
// Settings says). Clicking Ona in the Dock brings the window back. Ona's
// icon in the menu bar, and macOS's permission to notify.

import (
	_ "embed"
	"log"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// The menu bar's icon: the outline in black, which macOS draws in the menu
// bar's own colour (a template; build/mac/menubar-icon.sh makes it)
//
//go:embed icons/menubar.png
var menubarIcon []byte

func setTrayIcon(t *application.SystemTray) { t.SetTemplateIcon(menubarIcon) }

// allowNotify: macOS asks you once whether Ona may notify; after that it
// answers at once. Asked when Ona opens with notifications on, or before
// the first one.
var notifyAsked sync.Once

func (d *desktop) allowNotify() {
	notifyAsked.Do(func() {
		if ok, err := d.toasts.RequestNotificationAuthorization(); err != nil || !ok {
			log.Printf("Notifications: allowed %v, %v (System Settings, Notifications, Ona)", ok, err)
		}
	})
}

func (d *desktop) systemMenus() {
	menu := application.NewMenu()
	ona := menu.AddSubmenu("Ona")
	ona.AddRole(application.About)
	ona.AddSeparator()
	ona.AddRole(application.Hide)
	ona.AddRole(application.HideOthers)
	ona.AddRole(application.UnHide)
	ona.AddSeparator()
	ona.Add("Quit Ona").SetAccelerator("CmdOrCtrl+Q").OnClick(func(*application.Context) { d.quit() })
	menu.AddRole(application.EditMenu)
	win := menu.AddSubmenu("Window")
	win.AddRole(application.Minimise)
	win.AddRole(application.Zoom)
	win.AddRole(application.CloseWindow)
	win.AddSeparator()
	win.AddRole(application.Front)
	d.app.Menu.SetApplicationMenu(menu)

	d.app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
		if d.window != nil {
			d.bringBack()
		}
	})
	// Quitting from the Dock or at log out: the window closes, not hides
	d.app.Event.OnApplicationEvent(events.Mac.ApplicationWillTerminate, func(*application.ApplicationEvent) {
		d.quitting.Store(true)
	})
	d.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		if d.toasts != nil && d.sh.prefs.get().Notify {
			go d.allowNotify()
		}
	})
}

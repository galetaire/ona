package main

// -offline -tour: the window's main views one after another, each announced
// on standard output ("tour: inbox") and held a few seconds, so a script can
// take a screenshot of each. It's how the Mac's CI shows us a window no
// person watches. With -newui, the new window's views. Then Ona quits.

import (
	"fmt"
	"log"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func (d *desktop) tour(w *world, newUI bool) {
	id := ""
	if _, err := waitFor(w.me, "Hello from pal"); err != nil {
		log.Printf("tour: %v", err)
	}
	for _, m := range w.me.Status().Messages {
		if m.Subject == "Hello from pal" {
			id = m.ID
		}
	}
	type step struct {
		name string
		do   func()
	}
	steps := []step{
		{"inbox", func() {}},
		{"message", func() { d.goTo("open", id) }},
		{"write", func() { d.goTo("write", "") }},
		{"settings", func() { d.window.ExecJS(`location.assign('/setup')`) }},
		{"notifications", func() { d.window.ExecJS(`location.hash = 'notifications'`) }},
		// As while your secret key shows: the screenshot should leave the
		// window out, where the system keeps to it
		{"hidden", func() { hideFromCapture(uintptr(d.window.NativeWindow()), true) }},
	}
	if newUI {
		steps = []step{
			{"new-inbox", func() {}},
			{"new-message", func() { d.goTo("open", id) }},
			{"new-table", func() { d.window.ExecJS(`changeLook({list: 'table', layout: 'below'})`) }},
			{"new-dark", func() { d.window.ExecJS(`localStorage.setItem('ona-theme', 'dark'); applyTheme()`) }},
			// Settings' editors open today's page in a frame
			{"new-signature", func() { d.window.ExecJS(`location.assign('/setup#signature')`) }},
		}
	}
	// The window opens and its page loads
	time.Sleep(6 * time.Second)
	for _, s := range steps {
		application.InvokeSync(s.do)
		time.Sleep(3 * time.Second)
		fmt.Printf("tour: %s\n", s.name)
		time.Sleep(3 * time.Second)
	}
	fmt.Println("tour: done")
	application.InvokeSync(d.quit)
}

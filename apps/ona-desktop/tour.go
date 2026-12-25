package main

// -offline -tour: the window's main views one after another, each announced
// on standard output ("tour: inbox") and held a few seconds, so a script can
// take a screenshot of each. It's how the Mac's CI shows us a window no
// person watches. With -newui=false, the classic interface's views. Then
// Ona quits.

import (
	"fmt"
	"log"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func (d *desktop) tour(w *world) {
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
		// To the new interface, by its button in Settings
		{"appearance", func() { d.window.ExecJS(`location.hash = 'look'`) }},
		{"switched", func() { d.window.ExecJS(`document.getElementById('ui-use').click()`) }},
		// As while your secret key shows: the screenshot should leave the
		// window out, where the system keeps to it
		{"hidden", func() { hideFromCapture(uintptr(d.window.NativeWindow()), true) }},
	}
	if d.sh.showsNew() {
		steps = []step{
			{"new-inbox", func() {}},
			{"new-message", func() { d.goTo("open", id) }},
			{"new-table", func() { d.window.ExecJS(`changeLook({list: 'table', layout: 'below'})`) }},
			{"new-dark", func() { d.window.ExecJS(`localStorage.setItem('ona-theme', 'dark'); applyTheme()`) }},
			// A window of its own to answer in, which keeps the draft as it closes
			{"new-reply", func() {
				if err := d.write(writing{What: "reply", ID: id}); err != nil {
					log.Printf("tour: %v", err)
				}
			}},
			{"new-draft", func() {
				for _, w := range d.writers.windows() {
					w.ExecJS(`(e => { e.focus(); document.execCommand('insertText', false, 'Half a reply'); setTimeout(() => window.onaClose(), 500); })(document.getElementById('w-text').rich)`)
				}
			}},
			{"new-people", func() { d.window.ExecJS(`openPage('people'); stepPerson('Home')`) }},
			// The settings page in a frame, and in it the signature's editor
			{"new-settings", func() { d.window.ExecJS(`onaSettings('settings')`) }},
			{"new-signature", func() { d.window.ExecJS(`onaSettings('signature')`) }},
			// Signing out, there: the first screen
			{"new-welcome", func() {
				d.window.ExecJS(`onaSettings('settings'); setTimeout(() => { const w = document.getElementById('panel').contentWindow; w.confirm = () => true; w.document.getElementById('disconnect').click(); }, 300)`)
			}},
		}
	}
	// The window opens and its page loads
	time.Sleep(6 * time.Second)
	for _, s := range steps {
		application.InvokeSync(s.do)
		time.Sleep(3 * time.Second)
		if s.name == "new-draft" && (len(w.me.Status().Drafts) != 1 || len(d.writers.windows()) != 0) {
			log.Printf("tour: %s: %d drafts kept, %d windows still open", s.name, len(w.me.Status().Drafts), len(d.writers.windows()))
			continue
		}
		if s.name == "switched" && !d.sh.showsNew() {
			log.Printf("tour: %s: still the classic interface", s.name)
			continue
		}
		fmt.Printf("tour: %s\n", s.name)
		time.Sleep(3 * time.Second)
	}
	fmt.Println("tour: done")
	application.InvokeSync(d.quit)
}

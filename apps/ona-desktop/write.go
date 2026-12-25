package main

// The new window's write windows (packages/ona-relay/web/write.js): each a
// second window of Ona's, for one message, on the same engine. The page asks
// for one (/app/write) and says how it's going (/app/wrote). Closing one, or
// quitting Ona, waits for its page to keep the draft first.

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// writing: what a page asks to write (write.js's address)
type writing struct {
	What string `json:"what"` // "new", "draft", "to" with a public key, or "topic", "reply", "all", "forward" with a message
	ID   string `json:"id"`
}

var draftID = regexp.MustCompile(`^[0-9a-f]{8,64}$`)

func (w writing) valid() bool {
	switch w.What {
	case "new":
		return w.ID == ""
	case "draft":
		return draftID.MatchString(w.ID)
	case "to", "topic", "reply", "all", "forward": // 32 bytes in hex, a key too
		return messageID.MatchString(w.ID)
	}
	return false
}

// key: what makes two the same window. New messages never are.
func (w writing) key() string {
	switch w.What {
	case "new":
		return ""
	case "all":
		return "reply " + w.ID
	}
	return w.What + " " + w.ID
}

// address: the page's, for window n
func (w writing) address(n int) string {
	a := "/write#" + w.What
	if w.ID != "" {
		a += "=" + w.ID
	}
	return fmt.Sprintf("%s&w=%d", a, n)
}

// wrote: what a write window's page says it did
type wrote struct {
	Window int    `json:"window"`
	Did    string `json:"did"`
	Title  string `json:"title"`
	Draft  string `json:"draft"`
	To     string `json:"to"`
}

// writer: one write window
type writer struct {
	key    string // what it writes now: its draft's, once it has one
	window *application.WebviewWindow
	// The page is there, so it's asked before the window closes
	ready bool
	// Its page is done: the window may close
	done bool
	// When the page was last asked to close; zero once it has answered
	asked time.Time
}

// A page asked to close that hasn't said a word for this long never will
const closePatience = 3 * time.Second

type writers struct {
	mu   sync.Mutex
	last int
	open map[int]*writer
}

func (ws *writers) add(key string) (int, *writer) {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	if ws.open == nil {
		ws.open = map[int]*writer{}
	}
	ws.last++
	w := &writer{key: key}
	ws.open[ws.last] = w
	return ws.last, w
}

// find: whether key is being written, and its window (nil: opening just now)
func (ws *writers) find(key string) (bool, *application.WebviewWindow) {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	for _, w := range ws.open {
		if key != "" && w.key == key {
			return true, w.window
		}
	}
	return false, nil
}

func (ws *writers) windows() []*application.WebviewWindow {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	var all []*application.WebviewWindow
	for _, w := range ws.open {
		if w.window != nil {
			all = append(all, w.window)
		}
	}
	return all
}

// said: the page of window n did something. Its window, nil if it isn't open.
func (ws *writers) said(m wrote) *application.WebviewWindow {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	w := ws.open[m.Window]
	if w == nil {
		return nil
	}
	w.ready, w.asked = true, time.Time{}
	switch m.Did {
	case "saved":
		w.key = ""
		if draftID.MatchString(m.Draft) {
			w.key = writing{"draft", m.Draft}.key()
		}
	case "close":
		w.done = true
	}
	return w.window
}

// closing: window n is asked to close. ask: its page keeps the draft first,
// and closes it then; otherwise it closes now, and left more are open.
func (ws *writers) closing(n int, now time.Time) (ask bool, left int) {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	w := ws.open[n]
	if w != nil && w.ready && !w.done && (w.asked.IsZero() || now.Sub(w.asked) < closePatience) {
		if w.asked.IsZero() {
			w.asked = now
		}
		return true, len(ws.open)
	}
	delete(ws.open, n)
	return false, len(ws.open)
}

// silent: window n was asked to close and hasn't said a word since
func (ws *writers) silent(n int, now time.Time) bool {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	w := ws.open[n]
	return w != nil && !w.asked.IsZero() && now.Sub(w.asked) >= closePatience
}

const writePlaceFile = "write.json"

// write opens a window to write in, or brings forward the one that already
// has that message or draft
func (d *desktop) write(asked writing) error {
	if !asked.valid() {
		return errors.New("Ona doesn't know what to write.")
	}
	if found, w := d.writers.find(asked.key()); found {
		if w != nil {
			application.InvokeSync(func() { front(w) })
		}
		return nil
	}
	opts := application.WebviewWindowOptions{
		Title: "New message – Ona",
		Width: 780, Height: 680, MinWidth: minWidth, MinHeight: minHeight,
		InitialPosition: application.WindowCentered,
	}
	// As the last one was left; a second one, a little further
	open := len(d.writers.windows())
	start, ok := loadPlace(d.dataDir, writePlaceFile, onScreen)
	if ok {
		start.X, start.Y = start.X+28*open, start.Y+28*open
		applyPlace(&opts, start)
	} else {
		start = place{Width: opts.Width, Height: opts.Height}
	}
	n, w := d.writers.add(asked.key())
	opts.URL = asked.address(n)
	window := d.app.Window.NewWithOptions(opts)
	d.writers.mu.Lock()
	w.window = window
	d.writers.mu.Unlock()
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		ask, left := d.writers.closing(n, time.Now())
		if ask {
			e.Cancel()
			window.ExecJS("window.onaClose && window.onaClose()")
			// Quitting doesn't wait for a page that has stopped answering
			if d.leaving.Load() {
				time.AfterFunc(closePatience, func() {
					if d.leaving.Load() && d.writers.silent(n, time.Now()) {
						window.Close()
					}
				})
			}
			return
		}
		// The last one, and Ona was to quit once it was done
		if left == 0 && d.leaving.Load() {
			go func() { application.InvokeSync(d.quit) }()
		}
	})
	keepPlace(d.dataDir, writePlaceFile, window, start)
	return nil
}

// wrote: a write window's page says what it did
func (d *desktop) wrote(m wrote) error {
	w := d.writers.said(m)
	if w == nil {
		return errors.New("that window isn't open")
	}
	switch m.Did {
	case "title":
		title := strings.Map(func(r rune) rune {
			if r < ' ' {
				return ' '
			}
			return r
		}, m.Title)
		w.SetTitle(title + " – Ona")
	case "saved", "sent":
		b, _ := json.Marshal(map[string]string{"did": m.Did, "to": m.To}) // escapes what would end a script
		d.window.ExecJS("window.onaWrote && window.onaWrote(" + string(b) + ")")
	case "stay":
		// Its draft couldn't be kept: Ona doesn't quit under it. With its main
		// window closed, it still does once this one is
		if d.window.IsVisible() {
			d.leaving.Store(false)
		}
		application.InvokeSync(func() { front(w) })
	case "settings":
		// To add your address, or change it: in the new interface's tab, or on
		// the page itself if today's was chosen since
		d.bringBack()
		d.window.ExecJS("window.onaSettings ? window.onaSettings('settings') : location.assign('/setup')")
	case "close":
		// Once the page has its answer
		time.AfterFunc(50*time.Millisecond, func() { w.Close() })
	}
	return nil
}

func front(w *application.WebviewWindow) {
	w.Show()
	w.Restore()
	w.Focus()
}

package main

// The window opens where you left it: its size and place, or maximised,
// kept in window.json in Ona's data folder (the write window's in
// write.json). A place that's no longer on a
// screen (a monitor unplugged) is forgotten, and the window opens centred.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

type place struct {
	X         int  `json:"x"`
	Y         int  `json:"y"`
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Maximised bool `json:"maximised,omitempty"`
}

const placeFile = "window.json"

// The smallest the inbox is usable at
const minWidth, minHeight = 480, 360

// loadPlace: the saved place, if it's sane and on a screen now
func loadPlace(dataDir, file string, onScreen func(x, y int) bool) (place, bool) {
	data, err := os.ReadFile(filepath.Join(dataDir, file))
	if err != nil {
		return place{}, false
	}
	var p place
	if json.Unmarshal(data, &p) != nil || p.Width < minWidth || p.Height < minHeight || p.Width > 20000 || p.Height > 20000 {
		return place{}, false
	}
	// The title bar must be reachable to move it
	if !onScreen(p.X+p.Width/2, p.Y+15) {
		return place{}, false
	}
	return p, true
}

func savePlace(dataDir, file string, p place) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dataDir, file), data)
}

// applyPlace sets the window's options from the saved place. A maximised
// window is placed first and maximised once shown (keepPlace): Wails
// places a window after maximising it, which would undo it.
func applyPlace(o *application.WebviewWindowOptions, p place) {
	o.Width, o.Height = p.Width, p.Height
	o.InitialPosition, o.X, o.Y = application.WindowXY, p.X, p.Y
}

// keepPlace follows the window's size and place while it's neither
// maximised nor minimised (so a maximised window keeps the place it comes
// back to), and saves it when the window closes.
func keepPlace(dataDir, file string, w *application.WebviewWindow, start place) {
	var mu sync.Mutex
	last := start
	note := func(*application.WindowEvent) {
		if w.IsMaximised() || w.IsMinimised() {
			return
		}
		b := w.Bounds()
		if b.Width < minWidth || b.Height < minHeight {
			return
		}
		mu.Lock()
		last.X, last.Y, last.Width, last.Height = b.X, b.Y, b.Width, b.Height
		mu.Unlock()
	}
	if start.Maximised {
		var once sync.Once
		w.OnWindowEvent(events.Common.WindowShow, func(*application.WindowEvent) { once.Do(func() { w.Maximise() }) })
	}
	w.OnWindowEvent(events.Common.WindowDidMove, note)
	w.OnWindowEvent(events.Common.WindowDidResize, note)
	w.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) {
		note(nil)
		mu.Lock()
		p := last
		mu.Unlock()
		p.Maximised = w.IsMaximised()
		if p.Width >= minWidth {
			savePlace(dataDir, file, p)
		}
	})
}

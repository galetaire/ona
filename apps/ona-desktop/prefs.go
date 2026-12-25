package main

// The app's own choices, from Settings' Notifications and Appearance, kept in
// desktop.json in Ona's data folder. Starting with Windows isn't kept here:
// Windows' Run key is the one record of it.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/galetaire/ona/packages/ona-relay/web"
)

const prefsFile = "desktop.json"

type prefs struct {
	// Closing the window keeps Ona in the tray, so mail arrives at once
	CloseToTray bool `json:"closeToTray"`
	// A notification for new mail
	Notify bool `json:"notify"`
	// It names who wrote and the subject; otherwise only "New mail"
	ShowSender bool `json:"showSender"`
	// Ask GitHub's releases for a newer Ona now and then (update.go)
	CheckUpdates bool `json:"checkUpdates"`
	// Mail up to here has been notified (or was there before): old mail
	// isn't news
	NotifiedUpTo int64 `json:"notifiedUpTo,omitempty"`
	// The interface chosen, web.NewUI or web.ClassicUI; "" until you choose
	Interface string `json:"interface,omitempty"`
	// How the new window looks (packages/ona-relay/web/desktop.js)
	Look look `json:"look"`
}

// look: how you left the new window's panes and list. What's left out is
// the page's to choose.
type look struct {
	Layout      string `json:"layout,omitempty"`  // the message: "side", beside the list, or "below"
	List        string `json:"list,omitempty"`    // "cards" or "table"
	Spacing     string `json:"spacing,omitempty"` // "compact", "default" or "relaxed"
	HideMessage bool   `json:"hideMessage,omitempty"`
	HideFolders bool   `json:"hideFolders,omitempty"`
	HideBoxes   bool   `json:"hideBoxes,omitempty"`  // Archive's folders, shut
	HideFilter  bool   `json:"hideFilter,omitempty"` // the quick filter
	Sort        string `json:"sort,omitempty"`       // "at", "who" or "subject"
	Reverse     bool   `json:"reverse,omitempty"`    // the other way round: oldest first, or Z to A
	// The panes' sizes, in the page's pixels
	FoldersWidth int `json:"foldersWidth,omitempty"`
	ListWidth    int `json:"listWidth,omitempty"`
	ListHeight   int `json:"listHeight,omitempty"`
}

// sane: l without what the page doesn't know
func (l look) sane() look {
	one := func(v *string, of ...string) {
		if !slices.Contains(of, *v) {
			*v = ""
		}
	}
	one(&l.Layout, "side", "below")
	one(&l.List, "cards", "table")
	one(&l.Spacing, "compact", "default", "relaxed")
	one(&l.Sort, "at", "who", "subject")
	for _, n := range []*int{&l.FoldersWidth, &l.ListWidth, &l.ListHeight} {
		if *n < 0 || *n > 10000 {
			*n = 0
		}
	}
	return l
}

// prefStore: the choices, read once, saved on each change
type prefStore struct {
	mu   sync.Mutex
	file string
	p    prefs
}

func openPrefs(dataDir string) *prefStore {
	s := &prefStore{file: filepath.Join(dataDir, prefsFile), p: prefs{CloseToTray: true, Notify: true, ShowSender: true, CheckUpdates: true}}
	if data, err := os.ReadFile(s.file); err == nil {
		json.Unmarshal(data, &s.p)
		s.p.Look = s.p.Look.sane()
		if !isInterface(s.p.Interface) {
			s.p.Interface = ""
		}
	}
	return s
}

func isInterface(name string) bool { return name == web.NewUI || name == web.ClassicUI }

func (s *prefStore) get() prefs {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.p
}

// update changes the choices and saves them
func (s *prefStore) update(f func(*prefs)) (prefs, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(&s.p)
	data, err := json.Marshal(s.p)
	if err != nil {
		return s.p, err
	}
	return s.p, writeFileAtomic(s.file, data)
}

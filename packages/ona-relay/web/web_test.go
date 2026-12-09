package web

import (
	"bytes"
	"testing"
)

// The pages are the Umbrel's as they are, and an app's once marked.
func TestForApp(t *testing.T) {
	for name, page := range map[string][]byte{"inbox": Inbox, "settings": Settings} {
		if bytes.Count(page, []byte(`<html lang="en">`)) != 1 {
			t.Errorf("%s: no unmarked <html> to mark", name)
		}
		if marked := ForApp(page, "desktop"); bytes.Count(marked, []byte(`<html lang="en" data-app="desktop">`)) != 1 {
			t.Errorf("%s: not marked as the desktop's", name)
		}
	}
	// Each flavour hides the others' parts
	for _, rule := range []string{`:root:not([data-app]) [data-only]:not([data-only~="umbrel"])`, `:root[data-app="android"] [data-only]:not([data-only~="android"])`, `:root[data-app="desktop"] [data-only]:not([data-only~="desktop"])`} {
		if !bytes.Contains(Settings, []byte(rule)) {
			t.Errorf("settings.html lacks %s", rule)
		}
	}
}

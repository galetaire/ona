package web

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
)

var inlineScript = regexp.MustCompile(`(?s)<script[^>]*>(.*?)</script>`)

// Every script in the pages is JavaScript a browser can read: one that isn't
// (a stray apostrophe in a message) stops the whole page. Node reads them, so
// the test needs it: on GitHub it must be there, elsewhere it's skipped
// without it, aloud.
func TestScriptsParse(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("Node.js is needed to check the pages' scripts")
		}
		t.Skip("no Node.js here: the pages' scripts are NOT checked")
	}
	for name, page := range map[string][]byte{"inbox.html": Inbox, "settings.html": Settings} {
		scripts := inlineScript.FindAllSubmatchIndex(page, -1)
		if len(scripts) == 0 {
			t.Errorf("%s: no scripts found", name)
		}
		for i, at := range scripts {
			// Blank lines first, so the line node names is the page's
			src := append(bytes.Repeat([]byte("\n"), bytes.Count(page[:at[2]], []byte("\n"))), page[at[2]:at[3]]...)
			file := filepath.Join(t.TempDir(), fmt.Sprintf("%s.%d.js", name, i))
			if err := os.WriteFile(file, src, 0o600); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command(node, "--check", file).CombinedOutput(); err != nil {
				t.Errorf("%s, script %d: %v\n%s", name, i+1, err, out)
			}
		}
	}
}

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

// inbox.html takes shared.js once, and nothing in it ends the page's script.
func TestShared(t *testing.T) {
	if n := bytes.Count(inboxPage, []byte(sharedMark)); n != 1 {
		t.Fatalf("inbox.html has %d places for shared.js, not 1", n)
	}
	if bytes.Contains(Inbox, []byte(sharedMark)) || bytes.Count(Inbox, shared) != 1 {
		t.Error("the inbox page doesn't hold shared.js once")
	}
	for _, s := range []string{"</script", "<!--", sharedMark} {
		if bytes.Contains(bytes.ToLower(shared), []byte(s)) {
			t.Errorf("shared.js has %q, which a page's script can't", s)
		}
	}
}

// What shared.js works out without a page: Markdown to safe HTML,
// conversations, folders, replies (shared_test.js, run by Node).
func TestSharedScript(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("Node.js is needed to test shared.js")
		}
		t.Skip("no Node.js here: shared.js is NOT tested")
	}
	if out, err := exec.Command(node, "--test", "shared_test.js").CombinedOutput(); err != nil {
		t.Errorf("shared.js: %v\n%s", err, out)
	}
}

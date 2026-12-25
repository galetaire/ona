package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/galetaire/ona/packages/ona-relay/web"
)

// The new window's page is whole: its styles and scripts in place, once, and
// JavaScript a browser can read (by Node, as packages/ona-relay/web's test).
func TestDesktopPage(t *testing.T) {
	for _, mark := range []string{cssMark, jsMark, "/* shared.js */"} {
		if n := bytes.Count(desktopHTML, []byte(mark)); n != 1 {
			t.Errorf("desktop.html has %s %d times", mark, n)
		}
		if bytes.Contains(desktopPage, []byte(mark)) {
			t.Errorf("the page still has %s", mark)
		}
	}
	for what, in := range map[string]string{"desktop.css": ".win {", "shared.js": "function md(", "desktop.js": "function drawRows("} {
		if n := bytes.Count(desktopPage, []byte(in)); n != 1 {
			t.Errorf("%s is in the page %d times", what, n)
		}
	}
	// What the engine marks and adds to
	if n := bytes.Count(desktopPage, []byte(`<html lang="en">`)); n != 1 {
		t.Errorf("%d unmarked <html>", n)
	}
	if bytes.Index(desktopPage, []byte("</head>")) > bytes.Index(desktopPage, []byte("<body>")) {
		t.Error("the first </head> isn't the head's")
	}
	if bytes.Contains(desktopJS, []byte("</script")) || bytes.Contains(desktopJS, []byte("<!--")) {
		t.Error("desktop.js would end its own script")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("Node.js is needed to check the page's scripts")
		}
		t.Skip("no Node.js here: the page's scripts are NOT checked")
	}
	scripts := regexp.MustCompile(`(?s)<script>(.*?)</script>`).FindAllSubmatch(desktopPage, -1)
	if len(scripts) != 2 {
		t.Fatalf("%d scripts in the page", len(scripts))
	}
	for i, s := range scripts {
		file := filepath.Join(t.TempDir(), "page.js")
		if err := os.WriteFile(file, s[1], 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(node, "--check", file).CombinedOutput(); err != nil {
			t.Errorf("script %d: %v\n%s", i+1, err, out)
		}
	}
}

// desktop.js and shared.js are one script: a function of the same name in
// both would quietly take the shared one's place, for every use of it.
func TestDesktopNames(t *testing.T) {
	declared := regexp.MustCompile(`(?m)^(?:async )?(?:function|const|let) ([\w$]+)`)
	shared := map[string]bool{}
	all := web.WithShared([]byte("/* shared.js */"))
	for _, m := range declared.FindAllSubmatch(all, -1) {
		shared[string(m[1])] = true
	}
	if len(shared) < 100 {
		t.Fatalf("only %d names found in shared.js", len(shared))
	}
	var both []string
	for _, m := range declared.FindAllSubmatch(append(desktopHTML, desktopJS...), -1) {
		if shared[string(m[1])] {
			both = append(both, string(m[1]))
		}
	}
	if len(both) > 0 {
		t.Errorf("in both scripts: %s", strings.Join(both, ", "))
	}
}

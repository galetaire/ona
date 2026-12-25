package main

// The new window's page (docs/ona-desktop-ui.md), opened with -newui:
// web/desktop.html with its styles, what every inbox page does the same
// (packages/ona-relay/web/shared.js) and its own script put in, so it's one
// file, as inbox.html is.

import (
	"bytes"
	_ "embed"

	"github.com/galetaire/ona/packages/ona-relay/web"
)

//go:embed web/desktop.html
var desktopHTML []byte

//go:embed web/desktop.css
var desktopCSS []byte

//go:embed web/desktop.js
var desktopJS []byte

const cssMark, jsMark = "/* desktop.css */", "/* desktop.js */"

var desktopPage = web.WithShared(bytes.Replace(bytes.Replace(desktopHTML, []byte(cssMark), desktopCSS, 1), []byte(jsMark), desktopJS, 1))

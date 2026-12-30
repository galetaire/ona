// Package web holds the inbox and settings pages, served by Ona on the Umbrel
// and by Ona's apps (packages/ona-app), each over its own copy of the inbox's
// API (ona.Inbox.ServeAPI). An app marks a page as its own with data-app on
// <html> ("android", "desktop"); without it, a page is the Umbrel's.
package web

import (
	"bytes"
	_ "embed"
)

// Inbox is the inbox page (inbox.html, with shared.js in its script). It
// calls the API at api/inbox and links to the settings at setup, both
// relative to where it's served.
var Inbox = WithShared(inboxPage)

//go:embed inbox.html
var inboxPage []byte

// What every inbox page does the same; its first lines say what a page
// gives it.
//
//go:embed shared.js
var shared []byte

// sharedMark is where shared.js goes in a page: the start of its script.
const sharedMark = "/* shared.js */"

// WithShared puts shared.js into an inbox page, in place of its
// "/* shared.js */", so the page is still one file and one script.
func WithShared(page []byte) []byte {
	return bytes.Replace(page, []byte(sharedMark), shared, 1)
}

// Desktop is the new inbox page for computers (docs/ona-desktop-ui.md):
// desktop.html with its styles, shared.js and its own script put in, so it's
// one file too. It calls the same API, opens write, beside it, to write, and
// shows setup in a frame for Settings. A function, so an app that doesn't use
// it (Android's) doesn't carry it.
func Desktop() []byte { return desktopPage(desktopJS) }

// Write is the page of the new inbox's write window, at write beside it:
// the same shell and styles, with write.js as its script.
func Write() []byte { return desktopPage(writeJS) }

func desktopPage(script []byte) []byte {
	page := bytes.Replace(desktopHTML, []byte(cssMark), desktopCSS, 1)
	return WithShared(bytes.Replace(page, []byte(jsMark), script, 1))
}

const cssMark, jsMark = "/* desktop.css */", "/* desktop.js */"

//go:embed desktop.html
var desktopHTML []byte

//go:embed desktop.css
var desktopCSS []byte

//go:embed desktop.js
var desktopJS []byte

//go:embed write.js
var writeJS []byte

// The two interfaces, as Settings' Appearance keeps the choice between them:
// ClassicUI is Inbox, NewUI is Desktop.
const NewUI, ClassicUI = "new", "classic"

// NewByDefault: whoever hasn't chosen sees the new one (since Ona 0.2.62;
// docs/ona-desktop-ui.md). Who has chosen keeps their choice.
const NewByDefault = true

// ShowsNew: whether what was chosen ("" if nothing was) is the new interface.
func ShowsNew(chosen string, byDefault bool) bool {
	return chosen == NewUI || chosen != ClassicUI && byDefault
}

// UIName is the interface shown, as the pages know it.
func UIName(isNew bool) string {
	if isNew {
		return NewUI
	}
	return ClassicUI
}

// Settings is the settings page (settings.html), at setup beside the inbox:
// the Umbrel's relay and signing in, or an app's relay and signer. It calls
// api/status and api/settings on the Umbrel, api/phone in the apps, and
// api/inbox on both.
//
//go:embed settings.html
var Settings []byte

// ForApp marks page as app's (data-app on <html>).
func ForApp(page []byte, app string) []byte {
	return bytes.Replace(page, []byte(`<html lang="en">`), []byte(`<html lang="en" data-app="`+app+`">`), 1)
}

// Relay is what a browser sees at the relay's own address, which is public:
// what this is and where to get Ona, never whose relay it is. The logo is
// drawn in it, so it loads nothing.
//
//go:embed relay.html
var Relay []byte

// Logo is the pages' logo, Windows' drawing (apps/ona-desktop/icons/icon.svg)
// centred in a square. The Umbrel menu's icon, ona-inbox/ona.svg, is the
// Android launcher's instead, on its peach square.
//
//go:embed ona.svg
var Logo []byte

// Clear is the picture on an empty Inbox ("Everything clear!"): Ona's logo
// before 0.2.59, kept for that one place.
//
//go:embed clear.svg
var Clear []byte

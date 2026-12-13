// Package web holds the inbox and settings pages, served by Ona on the Umbrel
// and by Ona's apps (packages/ona-app), each over its own copy of the inbox's
// API (ona.Inbox.ServeAPI). An app marks a page as its own with data-app on
// <html> ("android", "desktop"); without it, a page is the Umbrel's.
package web

import (
	"bytes"
	_ "embed"
)

// Inbox is the inbox page (inbox.html). It calls the API at api/inbox and
// links to the settings at setup, both relative to where it's served.
//
//go:embed inbox.html
var Inbox []byte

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

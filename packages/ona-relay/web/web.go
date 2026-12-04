// Package web holds the inbox page, served by Ona on the Umbrel and by Ona's
// Android app, each over its own copy of the inbox's API (ona.Inbox.ServeAPI).
package web

import _ "embed"

// Inbox is the inbox page (inbox.html). It calls the API at api/inbox and
// links to the settings at setup, both relative to where it's served.
//
//go:embed inbox.html
var Inbox []byte

// Logo is the app's logo, the same file as the store icon (ona-inbox/ona.svg;
// a test checks they match).
//
//go:embed ona.svg
var Logo []byte

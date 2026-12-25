// Package onaapp is Ona's engine for the apps: Ona's inbox with your relay or
// public relays as its home, Handshake names proven on the device
// (ShakePortal's hns), your secret key sealed under the app's cache key, and
// the page and API the app's web view shows. The Android app (onad) and the
// Windows app run it; each brings what only it has: the cache key from the
// Android Keystore or Windows' DPAPI, the unlock before showing your key,
// and on Android a signer app (NIP-55).
package onaapp

import (
	"bytes"
	"errors"

	"github.com/galetaire/ona/packages/ona-relay/ona"
	"github.com/galetaire/ona/packages/ona-relay/web"
)

// Config is what an app gives the engine.
type Config struct {
	// Where the inbox, its cache and your sealed key are kept
	DataDir string
	// _nostr lookups (StartHandshake's)
	Lookup ona.LookupTXT
	// 32 bytes, kept by the device's own key store: the opened-mail cache's
	// key, and the key your secret key is sealed under
	CacheKey []byte
	// Every request must carry it: a cookie for the page (the app opens
	// /?t=<token> once), the X-Ona-Token header for the app
	Token string
	// Known only to the app's own code, sent as X-Ona-Native after the
	// device's unlock: showing your secret key needs it ("" shows nothing)
	NativeToken string
	// The page's data-app: "android" or "desktop"
	App string
	// The app's own inbox page (such as web.Desktop), served in place of
	// web.Inbox, which then stays at /inbox.html: Settings' editors open in
	// it. Empty: web.Inbox
	Page []byte
	// Asked each time the inbox opens: whether to serve Page now, or
	// web.Inbox there too (Settings' choice). nil: always Page
	UsePage func() bool
	// The page of that inbox's write window (web.Write), served at /write.
	// Empty: nothing there
	Write []byte
	// The app's pipes, for a signer app (Android only; nil elsewhere)
	Bridge *AppBridge
	// Put in both pages' <head>: the app's own script for the page (the
	// Windows app's OnaSecret, which the phone's web view gets from Kotlin)
	Head []byte
}

// New opens the engine, with the settings and signer it kept last time.
func New(c Config) (*Engine, error) {
	if len(c.Token) < 32 {
		return nil, errors.New("the engine needs a token of 32 characters or more")
	}
	if len(c.CacheKey) != 32 {
		return nil, errors.New("the engine needs a 32-byte cache key")
	}
	e, err := newEngine(c.DataDir, c.Lookup, c.CacheKey, c.Token, c.Bridge)
	if err != nil {
		return nil, err
	}
	if len(c.NativeToken) >= 32 && c.NativeToken != c.Token {
		e.nativeToken = c.NativeToken
	}
	if c.App != "" {
		e.app = c.App
		e.page, e.setupPage = web.ForApp(web.Inbox, c.App), web.ForApp(web.Settings, c.App)
	}
	if len(c.Page) > 0 {
		e.page, e.inboxPage, e.usePage = web.ForApp(c.Page, e.app), e.page, c.UsePage
	}
	if len(c.Write) > 0 {
		e.writePage = web.ForApp(c.Write, e.app)
	}
	if len(c.Head) > 0 {
		head := func(page []byte) []byte {
			return bytes.Replace(page, []byte("</head>"), append(append([]byte{}, c.Head...), "</head>"...), 1)
		}
		e.page, e.setupPage = head(e.page), head(e.setupPage)
		if e.inboxPage != nil {
			e.inboxPage = head(e.inboxPage)
		}
		if e.writePage != nil {
			e.writePage = head(e.writePage)
		}
	}
	return e, nil
}

// UseTestKey signs with nsec instead of Clau (debug builds only).
func (e *Engine) UseTestKey(nsec string) error { return e.useTestKey(nsec) }

// Inbox is the inbox open now (a change of home opens a new one).
func (e *Engine) Inbox() *ona.Inbox { return e.current() }

// Close closes the connections to your relay or the public relays.
func (e *Engine) Close() { e.close() }

// HandshakeSynced: StartHandshake's engine has synced the chain's headers.
func HandshakeSynced() bool { return handshakeSynced != nil && handshakeSynced() }

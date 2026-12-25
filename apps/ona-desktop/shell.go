package main

// The shell's part of the page: what the phone's web view gets from
// Kotlin (window.OnaSecret), answered here. The page asks; only this code,
// after Windows Hello, asks the engine for your secret key, with the
// native token the page never sees.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	onaapp "github.com/galetaire/ona/packages/ona-app"
	"github.com/galetaire/ona/packages/ona-relay/web"
)

// What the shell needs from Windows: kept apart so the routes can be
// tested without a window or a person at Windows Hello
type system interface {
	// Windows Hello's prompt over the window: UserConsentVerificationResult
	hello(message string) (int32, error)
	// Keep the window out of screenshots and recordings, or not
	protect(on bool) error
	// The clipboard, kept out of the history, cleared a minute later
	copySecret(text string) error
	// A link from the page, in your default browser or mail app
	openURL(url string) error
	// Windows' Save dialog, suggesting name: the path chosen, "" if none
	saveAs(name string) (string, error)
	// Starting with Windows (the Run key)
	startsUp() bool
	setStartUp(on bool) error
}

type shell struct {
	engine *onaapp.Engine
	token  string // the engine's, for the shell's own calls
	native string // shows your secret key; never given to the page
	sys    system
	prefs  *prefStore
	// The new interface for whoever hasn't chosen one in Settings
	newByDefault bool
	// Where files are opened: the engine (a test's stand-in otherwise)
	files http.Handler
	// The new window's write windows (write.go); nil in tests
	write func(writing) error
	wrote func(wrote) error
	// Updates from GitHub's releases; nil offline
	updates *updater
}

// showsNew: the new interface (web.Desktop), or today's (web.Inbox)
func (s *shell) showsNew() bool { return web.ShowsNew(s.prefs.get().Interface, s.newByDefault) }

// pageHead goes in both pages' <head> (onaapp.Config.Head)
const pageHead = `<script>
// Tell Wails the page is ready, as its own runtime would (Ona's pages don't
// load it): until then it holds back the shell's scripts, such as a
// notification's click opening its conversation (desktop.goTo)
(() => {
  const host = window.chrome?.webview || window.webkit?.messageHandlers?.external;
  if (host) host.postMessage('wails:runtime:ready');
})();
// The desktop app (apps/ona-desktop/shell.go): showing, guarding and
// copying your secret key, as the phone's app does
window.OnaSecret = (() => {
  const call = async (path, body) => {
    const res = await fetch(path, {method: 'POST', cache: 'no-store', headers: {'X-Ona': '1', 'Content-Type': 'application/json'}, body: JSON.stringify(body || {})});
    let d = {};
    try { d = await res.json(); } catch (e) {}
    if (!res.ok) throw new Error(d.error || 'Error ' + res.status);
    return d;
  };
  return {
    reveal() { call('/app/key/show').then(d => window.onaKeyShown?.(d.nsec || '', d.error || ''), e => window.onaKeyShown?.('', e.message)); },
    protect(on) { call('/app/protect', {on: !!on}).catch(() => {}); },
    copy(text) { return call('/app/copy', {text}); },
  };
})();
// Files are saved where you choose, with Windows' Save dialog; Settings'
// Settings' Notifications tab reads and changes the app's own choices
window.OnaFiles = {save: (id, name) => fetch('/app/save', {method: 'POST', cache: 'no-store', headers: {'X-Ona': '1', 'Content-Type': 'application/json'}, body: JSON.stringify({id, name})})
  .then(async r => { const d = await r.json().catch(() => ({})); if (!r.ok) throw new Error(d.error || 'Error ' + r.status); return d; })};
window.OnaDesktop = (() => {
  const call = (path, body) => fetch(path, {method: 'POST', cache: 'no-store', headers: {'X-Ona': '1', 'Content-Type': 'application/json'}, body: JSON.stringify(body || {})})
    .then(async r => { const d = await r.json().catch(() => ({})); if (!r.ok) throw new Error(d.error || 'Error ' + r.status); return d; });
  return {prefs: change => call('/app/prefs', change), update: what => call('/app/update', what),
    write: (what, id) => call('/app/write', {what, id}), wrote: did => call('/app/wrote', did)};
})();
// Links out of Ona (in mail, Clau's approval page) open in your browser
// or mail app, never inside Ona's window, which has no Back
(() => {
  const outside = href => {
    try { const u = new URL(href, location.href); return /^(https?|mailto):$/.test(u.protocol) && u.origin !== location.origin ? u.href : ''; }
    catch (e) { return ''; }
  };
  const open = url => fetch('/app/open', {method: 'POST', cache: 'no-store', headers: {'X-Ona': '1', 'Content-Type': 'application/json'}, body: JSON.stringify({url})})
    .then(r => r.ok || r.json().then(d => alert(d.error || 'Ona couldn’t open the link.')), () => {});
  const click = e => {
    const a = e.target.closest?.('a[href]');
    const url = a && outside(a.getAttribute('href'));
    if (!url || e.defaultPrevented) return;
    e.preventDefault();
    if (e.type === 'click' || e.button === 1) open(url);
  };
  addEventListener('click', click, true);
  addEventListener('auxclick', click, true);
  const windowOpen = window.open;
  window.open = (url, ...rest) => { const out = url && outside(String(url)); if (out) { open(out); return null; } return windowOpen.call(window, url, ...rest); };
})();
</script>
`

// systemInfo: what the pages say about the system Ona runs on (SYS in
// settings.html; Windows' words where a field is missing)
type systemInfo struct {
	Name   string `json:"name"`   // "Windows", "Linux"
	Unlock string `json:"unlock"` // what asks before your secret key shows
	Kept   string `json:"kept"`   // what keeps the key your secret key is sealed under
	Start  string `json:"start"`  // "starting …" in the Notifications tab
	SignIn string `json:"signIn"` // "Start Ona …"
	Tray   bool   `json:"tray"`
	// "the tray", "the menu bar"
	TrayName string `json:"trayName"`
	Updates  bool   `json:"updates"`
	// What Settings says once an update is on its way in
	Updating string `json:"updating"`
}

// systemHead: systemInfo for the pages' <head>, after pageHead
func systemHead(s systemInfo) string {
	b, _ := json.Marshal(s) // escapes <, > and &, so it stays inside the script
	return "<script>window.OnaSystem = " + string(b) + ";</script>\n"
}

// What Windows Hello's prompt says
const helloMessage = "Show your secret key in Ona. Anyone who sees it can read your mail and write as you."

func (s *shell) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !followsRedirects {
		// WebKitGTK keeps no cookie from Wails' scheme, so the shell vouches
		// for the windows themselves. Only they reach it: no port is
		// opened, and no other page opens inside it (linkOut).
		r.Header.Set("X-Ona-Token", s.token)
	}
	if !strings.HasPrefix(r.URL.Path, "/app/") {
		if !followsRedirects && r.Method == http.MethodGet && r.URL.Path == "/" && r.URL.Query().Has("t") {
			s.signIn(w, r)
			return
		}
		// A request this slow leaves the page waiting: say which
		start := time.Now()
		s.engine.ServeHTTP(w, r)
		if took := time.Since(start); took > 10*time.Second {
			log.Printf("The page waited %s for %s %s", took.Round(time.Second), r.Method, r.URL.Path)
		}
		return
	}
	// The page's own calls: its cookie, and the header a form can't send
	if r.Method != http.MethodPost || r.Header.Get("X-Ona") != "1" || !s.engine.Allowed(r) {
		reply(w, http.StatusForbidden, map[string]string{"error": "Not allowed"})
		return
	}
	var body struct {
		On   bool   `json:"on"`
		Text string `json:"text"`
		URL  string `json:"url"`
		ID   string `json:"id"`
		Name string `json:"name"`
		// Settings' Notifications tab: what changes
		CloseToTray      *bool `json:"closeToTray"`
		Notify           *bool `json:"notify"`
		ShowSender       *bool `json:"showSender"`
		StartWithWindows *bool `json:"startWithWindows"`
		CheckUpdates     *bool `json:"checkUpdates"`
		// The new window's write windows
		writing
		wrote
		// How the new window looks, all of it
		Look *look `json:"look"`
		// Which interface, web.NewUI or web.ClassicUI. The page opens / again
		Interface string `json:"interface"`
		// Updates: ask GitHub now, or install the newer Ona
		Check   bool `json:"check"`
		Install bool `json:"install"`
	}
	if r.Body != nil {
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body)
	}
	switch r.URL.Path {
	case "/app/key/show":
		result, err := s.sys.hello(helloMessage)
		if err != nil {
			reply(w, http.StatusOK, map[string]string{"error": err.Error()})
			return
		}
		if result != helloVerified {
			reply(w, http.StatusOK, map[string]string{"error": helloSays(result)})
			return
		}
		// Out of screenshots before the key reaches the page
		s.sys.protect(true)
		req := httptest.NewRequest(http.MethodPost, "/api/phone/key/show", nil)
		req.Header.Set("X-Ona", "1")
		req.Header.Set("X-Ona-Token", s.token)
		req.Header.Set("X-Ona-Native", s.native)
		rec := httptest.NewRecorder()
		s.engine.ServeHTTP(rec, req)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(rec.Code)
		w.Write(rec.Body.Bytes())
	case "/app/protect":
		if err := s.sys.protect(body.On); err != nil {
			reply(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		reply(w, http.StatusOK, map[string]bool{"on": body.On})
	case "/app/copy":
		if body.Text == "" {
			reply(w, http.StatusBadRequest, map[string]string{"error": "Nothing to copy"})
			return
		}
		if err := s.sys.copySecret(body.Text); err != nil {
			reply(w, http.StatusInternalServerError, map[string]string{"error": "Couldn't copy it: " + err.Error()})
			return
		}
		reply(w, http.StatusOK, map[string]bool{"copied": true})
	case "/app/open":
		u, ok := linkOut(body.URL)
		if !ok {
			reply(w, http.StatusBadRequest, map[string]string{"error": "Ona opens only web and mail links."})
			return
		}
		if err := s.sys.openURL(u); err != nil {
			reply(w, http.StatusInternalServerError, map[string]string{"error": systemName + " couldn't open the link: " + err.Error()})
			return
		}
		reply(w, http.StatusOK, map[string]bool{"opened": true})
	case "/app/write", "/app/wrote":
		if s.write == nil {
			http.NotFound(w, r)
			return
		}
		var err error
		if r.URL.Path == "/app/write" {
			err = s.write(writing{body.What, body.ID})
		} else {
			err = s.wrote(body.wrote)
		}
		if err != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		reply(w, http.StatusOK, map[string]bool{"done": true})
	case "/app/save":
		s.save(w, body.ID, body.Name)
	case "/app/prefs":
		if body.Interface != "" && !isInterface(body.Interface) {
			reply(w, http.StatusBadRequest, map[string]string{"error": "Ona has no such interface."})
			return
		}
		if body.StartWithWindows != nil && *body.StartWithWindows != s.sys.startsUp() {
			if err := s.sys.setStartUp(*body.StartWithWindows); err != nil {
				reply(w, http.StatusInternalServerError, map[string]string{"error": systemName + " didn't take it: " + err.Error()})
				return
			}
		}
		p, err := s.prefs.update(func(p *prefs) {
			for _, c := range []struct{ to, from *bool }{{&p.CloseToTray, body.CloseToTray}, {&p.Notify, body.Notify}, {&p.ShowSender, body.ShowSender}, {&p.CheckUpdates, body.CheckUpdates}} {
				if c.from != nil {
					*c.to = *c.from
				}
			}
			if body.Look != nil {
				p.Look = body.Look.sane()
			}
			if body.Interface != "" {
				p.Interface = body.Interface
			}
		})
		if err != nil {
			reply(w, http.StatusInternalServerError, map[string]string{"error": "Couldn't keep it: " + err.Error()})
			return
		}
		reply(w, http.StatusOK, map[string]any{"closeToTray": p.CloseToTray, "notify": p.Notify, "showSender": p.ShowSender, "startWithWindows": s.sys.startsUp(), "checkUpdates": p.CheckUpdates, "look": p.Look, "interface": web.UIName(s.showsNew())})
	case "/app/update":
		if s.updates == nil {
			reply(w, http.StatusOK, updateState{Current: version, Error: "This Ona doesn't look for updates (the offline test)."})
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		switch {
		case body.Install:
			if err := s.updates.install(ctx); err != nil {
				reply(w, http.StatusOK, s.updates.get())
				return
			}
		case body.Check:
			s.updates.check(ctx)
		}
		reply(w, http.StatusOK, s.updates.get())
	default:
		http.NotFound(w, r)
	}
}

// save: a file from a message, opened by the engine, written where you
// choose in Windows' Save dialog
func (s *shell) save(w http.ResponseWriter, id, name string) {
	if !messageID.MatchString(id) {
		reply(w, http.StatusBadRequest, map[string]string{"error": "Which file?"})
		return
	}
	req := httptest.NewRequest(http.MethodGet, "/api/inbox/files/"+id, nil)
	req.Header.Set("X-Ona", "1")
	req.Header.Set("X-Ona-Token", s.token)
	rec := httptest.NewRecorder()
	files := s.files
	if files == nil {
		files = s.engine
	}
	files.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(rec.Code)
		io.Copy(w, rec.Body)
		return
	}
	path, err := s.sys.saveAs(fileName(name))
	if err != nil {
		reply(w, http.StatusInternalServerError, map[string]string{"error": "The Save dialog: " + err.Error()})
		return
	}
	if path == "" {
		reply(w, http.StatusOK, map[string]bool{"saved": false})
		return
	}
	if err := os.WriteFile(path, rec.Body.Bytes(), 0o644); err != nil {
		reply(w, http.StatusInternalServerError, map[string]string{"error": fmt.Sprintf("Couldn't save it: %v", err)})
		return
	}
	reply(w, http.StatusOK, map[string]any{"saved": true, "path": path})
}

// fileName: a sender's name for a file, as one Windows takes: no folders,
// no characters it refuses, not one of its device names
func fileName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, filepath.Base(strings.ReplaceAll(name, `\`, "/")))
	name = strings.TrimRight(strings.TrimSpace(name), ". ")
	stem, _, _ := strings.Cut(strings.ToUpper(name), ".")
	switch stem {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		name = "_" + name
	}
	if name == "" || name == "_" {
		return "File"
	}
	if r := []rune(name); len(r) > 200 {
		name = string(r[:200])
	}
	return name
}

// linkOut: a web or mail link, rebuilt by Go's parser, safe to hand to
// Windows (no other schemes, no spaces or control characters)
func linkOut(raw string) (string, bool) {
	if raw == "" || len(raw) > 4096 || strings.ContainsFunc(raw, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		if u.Host == "" {
			return "", false
		}
	case "mailto":
	default:
		return "", false
	}
	return u.String(), true
}

// signIn: the engine answers the window's first request (/?t=<token>) with
// its cookie and a redirect to /. Where the web view doesn't follow
// redirects from the app (WebKitGTK's custom scheme), the shell does: the
// page in the same answer.
func (s *shell) signIn(w http.ResponseWriter, r *http.Request) {
	rec := httptest.NewRecorder()
	s.engine.ServeHTTP(rec, r)
	res := rec.Result()
	if res.StatusCode != http.StatusSeeOther {
		for k, v := range res.Header {
			w.Header()[k] = v
		}
		w.WriteHeader(res.StatusCode)
		w.Write(rec.Body.Bytes())
		return
	}
	page := r.Clone(r.Context())
	page.URL.RawQuery, page.RequestURI = "", "/"
	for _, c := range res.Cookies() {
		page.AddCookie(c)
		http.SetCookie(w, c)
	}
	s.engine.ServeHTTP(w, page)
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// windowSystem: system, for the app's window
type windowSystem struct {
	hwnd func() uintptr
	// Windows' Save dialog over the window
	save func(name string) (string, error)
	// Runs f on the window's thread
	onWindow func(f func() error) error
}

func (s windowSystem) hello(message string) (int32, error) { return askHello(s.hwnd(), message) }

func (s windowSystem) protect(on bool) error {
	return s.onWindow(func() error { return hideFromCapture(s.hwnd(), on) })
}

func (s windowSystem) copySecret(text string) error {
	return s.onWindow(func() error { return copySecret(s.hwnd(), text, time.Minute) })
}

func (s windowSystem) openURL(u string) error { return openURL(u) }

func (s windowSystem) saveAs(name string) (string, error) { return s.save(name) }

func (s windowSystem) startsUp() bool { return startsWithWindows() }

func (s windowSystem) setStartUp(on bool) error { return setStartWithWindows(on) }

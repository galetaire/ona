package main

// The shell's part of the page: what the phone's web view gets from
// Kotlin (window.OnaSecret), answered here. The page asks; only this code,
// after Windows Hello, asks the engine for your secret key, with the
// native token the page never sees.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	onaapp "github.com/galetaire/ona/packages/ona-app"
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
}

type shell struct {
	engine *onaapp.Engine
	token  string // the engine's, for the shell's own calls
	native string // shows your secret key; never given to the page
	sys    system
}

// pageHead goes in both pages' <head> (onaapp.Config.Head)
const pageHead = `<script>
// The Windows app (apps/ona-desktop/shell.go): showing, guarding and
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
</script>
`

// What Windows Hello's prompt says
const helloMessage = "Show your secret key in Ona. Anyone who sees it can read your mail and write as you."

func (s *shell) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.URL.Path, "/app/") {
		s.engine.ServeHTTP(w, r)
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
	default:
		http.NotFound(w, r)
	}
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

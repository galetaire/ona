package onaapp

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/galetaire/ona/packages/ona-relay/ona"
	"github.com/galetaire/ona/packages/ona-relay/web"
)

const cookieName = "ona"

// phoneSettings is <data>/phone.json.
type phoneSettings struct {
	// Your Ona relay: the inbox's home ("" = public relays)
	Relay string `json:"relay"`
	// Public relays chosen in Settings: Ona doesn't look for your relay
	UsePublic bool `json:"usePublic,omitempty"`
	// Without a relay: where your mail is kept and your files go (empty =
	// the defaults, ona/publichome.go)
	PublicRelays []string `json:"publicRelays,omitempty"`
	FileServers  []string `json:"fileServers,omitempty"`
}

func (s phoneSettings) publicRelays() []string {
	if len(s.PublicRelays) > 0 {
		return s.PublicRelays
	}
	return ona.DefaultPublicRelays
}

func (s phoneSettings) fileServers() []string {
	if len(s.FileServers) > 0 {
		return s.FileServers
	}
	return ona.DefaultFileServers
}

type Engine struct {
	dataDir  string
	lookup   ona.LookupTXT
	cacheKey []byte
	token    string
	// Held only by the app's own code, never by the page: showing your
	// secret key needs it, and the app sends it only after the phone's
	// unlock (fingerprint, face, PIN, pattern or password). "" shows nothing.
	nativeToken string
	// Replaceable in tests
	isOnaRelay func(ctx context.Context, url string) bool

	mu       sync.Mutex
	settings phoneSettings
	inbox    *ona.Inbox
	home     interface{ Close() } // your relay, or public relays
	testKey  ona.Signer
	// The app, to ask a signer app such as Amber (nil: no app, as in tests)
	bridge *AppBridge
	// The inbox and settings pages (web.Inbox, web.Settings), marked as the
	// app's: "android" offers a signer app beside Clau, and a phone's layout
	page, setupPage []byte
	// web.Inbox, at /inbox.html, when the app brings a page of its own (nil
	// otherwise)
	inboxPage []byte
	// Whether / is that page now, or web.Inbox (nil: always that page)
	usePage func() bool
	// Its write window's, at /write (nil: none)
	writePage []byte
	// "android" or "desktop": what the engine calls the device in what it says
	app string
}

// device: "phone", or "computer" in the Windows app
func (e *Engine) device() string {
	if e.app == "desktop" {
		return "computer"
	}
	return "phone"
}

func newEngine(dataDir string, lookup ona.LookupTXT, cacheKey []byte, token string, bridge *AppBridge) (*Engine, error) {
	e := &Engine{dataDir: dataDir, lookup: lookup, cacheKey: cacheKey, token: token, isOnaRelay: ona.IsOnaRelay, bridge: bridge, page: web.ForApp(web.Inbox, "android"), setupPage: web.ForApp(web.Settings, "android")}
	data, err := os.ReadFile(e.settingsPath())
	if err == nil {
		if err := json.Unmarshal(data, &e.settings); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return e, e.open(e.settings)
}

func (e *Engine) settingsPath() string { return filepath.Join(e.dataDir, "phone.json") }

// open (re)makes the inbox with your relay, or public relays, as its home,
// keeping the signer.
func (e *Engine) open(s phoneSettings) error {
	var in *ona.Inbox
	signer := func() ona.Signer { return in.Signer() }
	var home interface {
		ona.Home
		Close()
	}
	if s.Relay != "" {
		home = ona.NewRelayHome(s.Relay, signer)
	} else {
		home = ona.NewPublicHome(nil, s.publicRelays(), signer)
	}
	in, err := ona.NewInbox(e.dataDir, e.lookup, home, s.Relay)
	if err != nil {
		return err
	}
	in.SetLookupIP(ona.Net.LookupIP)
	in.HandshakeSynced = handshakeSynced
	if err := in.SetCache(e.cacheKey); err != nil {
		return err
	}
	if s.Relay != "" {
		in.UploadToRelay()
	} else {
		in.UploadTo(s.fileServers()...)
	}

	e.mu.Lock()
	old, oldHome := e.inbox, e.home
	e.inbox, e.home, e.settings = in, home, s
	testKey := e.testKey
	e.mu.Unlock()
	switch {
	case testKey != nil:
		in.UseTestKey(testKey)
	case old != nil:
		if s := old.Signer(); s != nil {
			in.UseSigner(s)
		}
	default:
		// Your key, a signer app or Clau: the one chosen last (nsec.go)
		if s := e.savedSigner(); s != nil {
			in.UseSigner(s)
		}
	}
	if oldHome != nil {
		oldHome.Close()
	}
	return nil
}

func (e *Engine) useTestKey(nsec string) error {
	s, err := ona.TestKeySigner(nsec)
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.testKey = s
	in := e.inbox
	e.mu.Unlock()
	in.UseTestKey(s)
	return nil
}

// useAmber asks the signer app for your key and signs with it from now on,
// instead of Clau.
func (e *Engine) useAmber(ctx context.Context) error {
	e.mu.Lock()
	b, testKey := e.bridge, e.testKey
	e.mu.Unlock()
	switch {
	case b == nil:
		return errors.New("a signer app can only be used from the Ona app")
	case testKey != nil:
		return errors.New("Ona signs with a test key: remove test-key.txt and restart to use a signer app")
	}
	a, err := connectAmber(ctx, b, e.dataDir)
	if err != nil {
		return err
	}
	if err := ona.ForgetBunker(e.dataDir); err != nil {
		return err
	}
	if err := forgetKey(e.dataDir); err != nil {
		return err
	}
	in := e.current()
	in.UseSigner(a)
	in.StartRefresh(true)
	return nil
}

// disconnect forgets the signer: Clau's session, the signer app, or your
// key.
func (e *Engine) disconnect() error {
	if err := e.current().Disconnect(); err != nil {
		return err
	}
	return e.forgetOthers()
}

func (e *Engine) current() *ona.Inbox {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.inbox
}

func (e *Engine) close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.home != nil {
		e.home.Close()
	}
}

// cleanURL: u without spaces or a trailing slash, if its scheme is one of
// schemes and it has a host.
func cleanURL(u string, schemes ...string) (string, bool) {
	u = strings.TrimRight(strings.TrimSpace(u), "/")
	p, err := url.Parse(u)
	if err != nil || p.Host == "" {
		return u, false
	}
	for _, s := range schemes {
		if p.Scheme == s {
			return u, true
		}
	}
	return u, false
}

// setRelay keeps relay as your home ("" means public relays).
func (e *Engine) setRelay(relay string) error {
	relay, ok := cleanURL(relay, "wss", "ws")
	if relay != "" && !ok {
		return errors.New("your relay's address starts with wss://, such as wss://ona.galetaire")
	}
	e.mu.Lock()
	s := e.settings
	s.Relay, s.UsePublic = relay, relay == ""
	e.mu.Unlock()
	return e.apply(s)
}

// usePublic keeps your mail on public relays and your files on public
// Blossom servers (empty lists mean the defaults).
func (e *Engine) usePublic(relays, servers []string) error {
	var s phoneSettings
	e.mu.Lock()
	s = e.settings
	e.mu.Unlock()
	relays, servers, err := ona.CleanPublicLists(relays, servers)
	if err != nil {
		return err
	}
	s.Relay, s.UsePublic, s.PublicRelays, s.FileServers = "", true, relays, servers
	return e.apply(s)
}

// apply saves s and reopens the inbox with it, if it changed.
func (e *Engine) apply(s phoneSettings) error {
	e.mu.Lock()
	old, _ := json.Marshal(e.settings)
	e.mu.Unlock()
	data, _ := json.MarshalIndent(s, "", "  ")
	if now, _ := json.Marshal(s); string(now) == string(old) {
		return nil
	}
	if err := os.WriteFile(e.settingsPath(), data, 0o600); err != nil {
		return err
	}
	return e.open(s)
}

// findRelay: your Ona relay among the inbox relays your address lists.
func (e *Engine) findRelay(ctx context.Context, address string) (string, error) {
	res := ona.Resolve(ctx, e.lookup, address)
	if !res.OK {
		return "", errors.New(res.Reason)
	}
	for _, r := range res.Inbox {
		if e.isOnaRelay(ctx, r) {
			return r, nil
		}
	}
	return "", errors.New(res.Address + " lists no Ona relay among its inbox relays: add yours in Settings")
}

// ---------- HTTP ----------

func (e *Engine) authorized(r *http.Request) bool {
	got := r.Header.Get("X-Ona-Token")
	if c, err := r.Cookie(cookieName); err == nil && got == "" {
		got = c.Value
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(e.token)) == 1
}

// Allowed: the request carries the engine's token, as the page's cookie or
// the app's header. The Windows app's own routes for the page ask it.
func (e *Engine) Allowed(r *http.Request) bool { return e.authorized(r) }

// unlocked: the request comes from the app's own code, after the device's
// unlock (the phone's screen lock, Windows Hello).
func (e *Engine) unlocked(r *http.Request) bool {
	got := r.Header.Get("X-Ona-Native")
	return e.nativeToken != "" && got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(e.nativeToken)) == 1
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store") // secret keys pass through here
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func (e *Engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	// The app opens /?t=<token> once; the page then has the token as a cookie
	if t := r.URL.Query().Get("t"); r.URL.Path == "/" && t != "" {
		if subtle.ConstantTimeCompare([]byte(t), []byte(e.token)) != 1 {
			http.Error(w, "wrong token", http.StatusForbidden)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: cookieName, Value: e.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if !e.authorized(r) {
		http.Error(w, "this is Ona's engine: open the Ona app", http.StatusForbidden)
		return
	}
	switch path := r.URL.Path; {
	case path == "/" && r.Method == http.MethodGet:
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Cache-Control", "no-store")
		if e.inboxPage != nil && e.usePage != nil && !e.usePage() {
			w.Write(e.inboxPage)
			return
		}
		w.Write(e.page)
	case path == "/inbox.html" && e.inboxPage != nil && r.Method == http.MethodGet:
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Cache-Control", "no-store")
		w.Write(e.inboxPage)
	case path == "/write" && e.writePage != nil && r.Method == http.MethodGet:
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Cache-Control", "no-store")
		w.Write(e.writePage)
	case path == "/setup" && r.Method == http.MethodGet:
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Cache-Control", "no-store")
		w.Write(e.setupPage)
	case (path == "/ona.svg" || path == "/favicon.ico") && r.Method == http.MethodGet:
		h.Set("Content-Type", "image/svg+xml")
		w.Write(web.Logo)
	case path == "/clear.svg" && r.Method == http.MethodGet:
		h.Set("Content-Type", "image/svg+xml")
		w.Write(web.Clear)
	case strings.HasPrefix(path, "/api/phone"):
		e.servePhone(w, r)
	case path == "/api/inbox" || strings.HasPrefix(path, "/api/inbox/"):
		e.serveInbox(w, r)
	default:
		http.NotFound(w, r)
	}
}

// serveInbox is the inbox's own API; setting your address also finds your
// relay, if it isn't known yet.
func (e *Engine) serveInbox(w http.ResponseWriter, r *http.Request) {
	in := e.current()
	if r.Method == http.MethodPost && r.URL.Path == "/api/inbox/disconnect" && r.Header.Get("X-Ona") == "1" {
		// The signer app too
		if err := e.disconnect(); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, in.Status())
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == "/api/inbox/check" && r.Header.Get("X-Ona") == "1" {
		// The address check, with the steps a phone has (no Clau to require,
		// no relay of its own to reach from outside)
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		writeJSON(w, http.StatusOK, in.CheckPhone(ctx, e.signedWith(e.status().Signer)))
		return
	}
	connect := r.Method == http.MethodPost && r.URL.Path == "/api/inbox/connect"
	if !connect && (r.Method != http.MethodPut || r.URL.Path != "/api/inbox/address") {
		in.ServeAPI(w, r)
		return
	}
	rec := httptest.NewRecorder()
	in.ServeAPI(rec, r)
	if connect && rec.Code == http.StatusOK {
		// Clau was chosen: your key and the signer app are forgotten
		if err := e.forgetOthers(); err != nil {
			log.Printf("Forgetting the other ways of signing: %v", err)
		}
	}
	e.mu.Lock()
	known := e.settings.Relay != "" || e.settings.UsePublic
	e.mu.Unlock()
	if !connect && rec.Code == http.StatusOK && !known {
		if address := in.Status().Address; address != "" {
			ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
			relay, err := e.findRelay(ctx, address)
			cancel()
			if err == nil {
				err = e.setRelay(relay)
			}
			if err != nil {
				log.Printf("Finding your relay: %v", err)
			} else {
				// The new inbox, with your address and its home
				e.current().StartRefresh(true)
			}
		}
	}
	for k, v := range rec.Header() {
		w.Header()[k] = v
	}
	w.WriteHeader(rec.Code)
	w.Write(rec.Body.Bytes())
}

type phoneStatus struct {
	Relay        string   `json:"relay"`
	UsePublic    bool     `json:"usePublic"`
	PublicRelays []string `json:"publicRelays"`
	FileServers  []string `json:"fileServers"`
	// The lists are the defaults: nothing was given in Settings
	DefaultPublic bool `json:"defaultPublic"`
	Connected     bool `json:"connected"`
	// clau, amber (any signer app), key (your nsec) or test
	Signer  string `json:"signer,omitempty"`
	TestKey bool   `json:"testKey,omitempty"`
	PubKey  string `json:"pubkey,omitempty"`
	Npub    string `json:"npub,omitempty"`
	Address string `json:"address,omitempty"`
	// The Handshake chain's headers on this device (none in tests)
	Handshake *handshakeState `json:"handshake,omitempty"`
}

type handshakeState struct {
	Synced bool `json:"synced"`
	// The verified tip, once synced
	Height int `json:"height,omitempty"`
}

// signedWith: how the address check says the app signs, by phoneStatus.Signer
func (e *Engine) signedWith(signer string) string {
	return map[string]string{"clau": "Clau", "amber": "Amber", "key": "your secret key, kept on this " + e.device()}[signer]
}

func (e *Engine) status() phoneStatus {
	in := e.current()
	s := in.Status()
	signer := ""
	switch in.Signer().(type) {
	case nil:
	case *amberSigner:
		signer = "amber"
	case *keySigner:
		signer = "key"
	default:
		signer = "clau"
	}
	if s.TestKey {
		signer = "test"
	}
	var hns *handshakeState
	if handshakeTip != nil {
		height, synced := handshakeTip()
		hns = &handshakeState{Synced: synced, Height: height}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return phoneStatus{Relay: e.settings.Relay, UsePublic: e.settings.UsePublic, PublicRelays: e.settings.publicRelays(), FileServers: e.settings.fileServers(),
		DefaultPublic: len(e.settings.PublicRelays) == 0 && len(e.settings.FileServers) == 0, Connected: s.Connected, Signer: signer, TestKey: s.TestKey, PubKey: s.PubKey, Npub: s.Npub, Address: s.Address,
		Handshake: hns}
}

// servePhone: the app's own settings (web/settings.html).
func (e *Engine) servePhone(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Ona") != "1" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Missing X-Ona header."})
		return
	}
	var body struct {
		Relay        string   `json:"relay"`
		PublicRelays []string `json:"publicRelays"`
		FileServers  []string `json:"fileServers"`
		Nsec         string   `json:"nsec"`
	}
	if r.Method != http.MethodGet {
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&body)
	}
	fail := func(err error) { writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()}) }
	switch r.Method + " " + r.URL.Path {
	case "GET /api/phone":
		writeJSON(w, http.StatusOK, e.status())
	case "PUT /api/phone/relay":
		if err := e.setRelay(body.Relay); err != nil {
			fail(err)
			return
		}
		e.current().StartRefresh(true)
		writeJSON(w, http.StatusOK, e.status())
	case "PUT /api/phone/public":
		if err := e.usePublic(body.PublicRelays, body.FileServers); err != nil {
			fail(err)
			return
		}
		e.current().StartRefresh(true)
		writeJSON(w, http.StatusOK, e.status())
	case "POST /api/phone/find-relay":
		address := e.current().Status().Address
		if address == "" {
			fail(errors.New("add your address in the inbox first"))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		relay, err := e.findRelay(ctx, address)
		if err == nil {
			err = e.setRelay(relay)
		}
		if err != nil {
			fail(err)
			return
		}
		e.current().StartRefresh(true)
		writeJSON(w, http.StatusOK, e.status())
	case "POST /api/phone/amber":
		// Waits while you approve in the signer app
		if err := e.useAmber(context.Background()); err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, e.status())
	case "POST /api/phone/key":
		if err := e.useKey(body.Nsec); err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, e.status())
	case "POST /api/phone/key/new":
		// Shown once, kept nowhere until you use them
		nsec, npub, err := newKeys()
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"nsec": nsec, "npub": npub})
	case "POST /api/phone/key/show":
		// Not for the page: the app asks, once the phone is unlocked
		if !e.unlocked(r) {
			unlock := "the phone's screen lock"
			if e.app == "desktop" {
				unlock = "Windows Hello"
			}
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Showing your secret key needs " + unlock + ": click Show your secret key in Ona's Settings."})
			return
		}
		nsec, err := e.shownKey()
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"nsec": nsec})
	case "POST /api/phone/disconnect":
		if err := e.disconnect(); err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, e.status())
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Not found."})
	}
}

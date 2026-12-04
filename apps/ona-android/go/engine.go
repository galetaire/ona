package main

import (
	"context"
	"crypto/subtle"
	_ "embed"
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

	"github.com/nbd-wtf/go-nostr"

	"github.com/galetaire/ones/packages/ona-relay/ona"
	"github.com/galetaire/ones/packages/ona-relay/web"
)

//go:embed setup.html
var setupPage []byte

const cookieName = "ona"

// phoneSettings is <data>/phone.json.
type phoneSettings struct {
	// Your Ona relay: the inbox's home
	Relay string `json:"relay"`
}

type engine struct {
	dataDir  string
	lookup   ona.LookupTXT
	cacheKey []byte
	token    string
	// Replaceable in tests
	isOnaRelay func(ctx context.Context, url string) bool

	mu       sync.Mutex
	settings phoneSettings
	inbox    *ona.Inbox
	home     *ona.RelayHome // nil until the relay is known
	testKey  ona.Signer
}

func newEngine(dataDir string, lookup ona.LookupTXT, cacheKey []byte, token string) (*engine, error) {
	e := &engine{dataDir: dataDir, lookup: lookup, cacheKey: cacheKey, token: token, isOnaRelay: ona.IsOnaRelay}
	data, err := os.ReadFile(e.settingsPath())
	if err == nil {
		if err := json.Unmarshal(data, &e.settings); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return e, e.open(e.settings.Relay)
}

func (e *engine) settingsPath() string { return filepath.Join(e.dataDir, "phone.json") }

// open (re)makes the inbox with relay as its home, keeping the signer.
func (e *engine) open(relay string) error {
	var in *ona.Inbox
	var home ona.Home = noHome{}
	var rh *ona.RelayHome
	if relay != "" {
		rh = ona.NewRelayHome(relay, func() ona.Signer { return in.Signer() })
		home = rh
	}
	in, err := ona.NewInbox(e.dataDir, e.lookup, home, relay)
	if err != nil {
		return err
	}
	in.SetLookupIP(ona.Net.LookupIP)
	if err := in.SetCache(e.cacheKey); err != nil {
		return err
	}
	in.UploadToRelay()

	e.mu.Lock()
	old, oldHome := e.inbox, e.home
	e.inbox, e.home, e.settings.Relay = in, rh, relay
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
		if s, err := ona.SavedBunker(e.dataDir, nil); err != nil {
			log.Printf("The saved Clau session couldn't be used: %v", err)
		} else if s != nil {
			in.UseSigner(s)
		}
	}
	if oldHome != nil {
		oldHome.Close()
	}
	return nil
}

func (e *engine) useTestKey(nsec string) error {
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

func (e *engine) current() *ona.Inbox {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.inbox
}

func (e *engine) close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.home != nil {
		e.home.Close()
	}
}

// setRelay keeps relay as your home ("" forgets it).
func (e *engine) setRelay(relay string) error {
	relay = strings.TrimRight(strings.TrimSpace(relay), "/")
	if relay != "" {
		u, err := url.Parse(relay)
		if err != nil || (u.Scheme != "wss" && u.Scheme != "ws") || u.Host == "" {
			return errors.New("your relay's address starts with wss://, such as wss://ona.galetaire")
		}
	}
	e.mu.Lock()
	same := relay == e.settings.Relay
	s := e.settings
	s.Relay = relay
	e.mu.Unlock()
	if same {
		return nil
	}
	data, _ := json.MarshalIndent(s, "", "  ")
	if err := os.WriteFile(e.settingsPath(), data, 0o600); err != nil {
		return err
	}
	return e.open(relay)
}

// findRelay: your Ona relay among the inbox relays your address lists.
func (e *engine) findRelay(ctx context.Context, address string) (string, error) {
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

func (e *engine) authorized(r *http.Request) bool {
	got := r.Header.Get("X-Ona-Token")
	if c, err := r.Cookie(cookieName); err == nil && got == "" {
		got = c.Value
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(e.token)) == 1
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func (e *engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
		w.Write(web.Inbox)
	case path == "/setup" && r.Method == http.MethodGet:
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Cache-Control", "no-store")
		w.Write(setupPage)
	case (path == "/ona.svg" || path == "/favicon.ico") && r.Method == http.MethodGet:
		h.Set("Content-Type", "image/svg+xml")
		w.Write(web.Logo)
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
func (e *engine) serveInbox(w http.ResponseWriter, r *http.Request) {
	in := e.current()
	if r.Method != http.MethodPut || r.URL.Path != "/api/inbox/address" {
		in.ServeAPI(w, r)
		return
	}
	rec := httptest.NewRecorder()
	in.ServeAPI(rec, r)
	e.mu.Lock()
	known := e.settings.Relay != ""
	e.mu.Unlock()
	if rec.Code == http.StatusOK && !known {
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
	Relay     string `json:"relay"`
	Connected bool   `json:"connected"`
	TestKey   bool   `json:"testKey,omitempty"`
	PubKey    string `json:"pubkey,omitempty"`
	Address   string `json:"address,omitempty"`
}

func (e *engine) status() phoneStatus {
	in := e.current()
	s := in.Status()
	e.mu.Lock()
	defer e.mu.Unlock()
	return phoneStatus{Relay: e.settings.Relay, Connected: s.Connected, TestKey: s.TestKey, PubKey: s.PubKey, Address: s.Address}
}

// servePhone: the phone's own settings (setup.html).
func (e *engine) servePhone(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Ona") != "1" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Missing X-Ona header."})
		return
	}
	var body struct {
		Relay string `json:"relay"`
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
	case "POST /api/phone/disconnect":
		if err := e.current().Disconnect(); err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, e.status())
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Not found."})
	}
}

// noHome stands in until your relay is known: nothing is kept.
type noHome struct{}

var errNoRelay = errors.New("Ona doesn't know your relay yet: add your address, or your relay in Settings")

func (noHome) QueryEvents(ctx context.Context, f nostr.Filter) (chan *nostr.Event, error) {
	ch := make(chan *nostr.Event)
	close(ch)
	return ch, nil
}
func (noHome) ReplaceEvent(ctx context.Context, ev *nostr.Event) error { return errNoRelay }
func (noHome) DeleteEvent(ctx context.Context, ev *nostr.Event) error  { return nil }
func (noHome) Deliver(ctx context.Context, ev *nostr.Event) error      { return errNoRelay }

// IsOwner: yes, so the page doesn't ask to add you as an owner (the
// Umbrel's wording); its "add your address" note leads to your relay
func (noHome) IsOwner(pubkey string) bool { return true }

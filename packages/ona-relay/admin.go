package main

// The pages behind the Umbrel login: the inbox (/, inbox.go) and the setup
// page (/setup: owner keys, the relay's public address and proof of work,
// plus how many messages are waiting). They listen on their own port, which
// only Umbrel's app proxy reaches (see source.go).

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"

	"github.com/galetaire/ona/packages/ona-relay/ona"
	"github.com/galetaire/ona/packages/ona-relay/relay"
	"github.com/galetaire/ona/packages/ona-relay/web"
)

// The settings page, shared with the apps; without data-app it's the Umbrel's
var adminPage = web.Settings

// The logo (web/)
var logo = web.Logo

type Admin struct {
	settings *SettingsStore
	rules    *relay.Rules
	source   *SourceCheck
	// The settings Ona started with (main.go): the address sign-in events are
	// checked against, and the inbox's home
	running Settings
	// Counts stored gift wraps for a key; nil when the store can't count
	count func(ctx context.Context, filter nostr.Filter) (int64, error)
	// The host port Castell forwards to, shown in the instructions
	hostPort string
	// Called after a change that needs a restart (the relay address, or
	// public relays)
	restart func()
	// The inbox; nil serves only the setup page
	inbox *ona.Inbox
	// Where your secret key is kept, if you sign with one (key.go)
	dataDir string
	// Which inbox page is at /, web.Desktop or web.Inbox (ui.go). The new
	// one's write window is at /write, and web.Inbox always at /inbox.html
	ui *uiChoice
}

type ownerView struct {
	Hex      string `json:"hex"`
	Npub     string `json:"npub"`
	Messages *int64 `json:"messages,omitempty"`
}

type statusView struct {
	Owners        []ownerView `json:"owners"`
	RelayURL      string      `json:"relayUrl"`
	RunningURL    string      `json:"runningUrl"`
	MinPow        int         `json:"minPow"`
	HostPort      string      `json:"hostPort"`
	RestartNeeded bool        `json:"restartNeeded"`
	// Public relays (settings.go): the lists in use, the defaults when
	// DefaultPublic, and the usual ones, for the page to offer
	UsePublic     bool     `json:"usePublic"`
	PublicRelays  []string `json:"publicRelays"`
	FileServers   []string `json:"fileServers"`
	DefaultPublic bool     `json:"defaultPublic"`
	UsualRelays   []string `json:"usualRelays"`
	UsualServers  []string `json:"usualServers"`
	RunningPublic bool     `json:"runningPublic"`
	// The interface at /, web.NewUI or web.ClassicUI
	Interface string `json:"interface"`
}

func (a *Admin) status(ctx context.Context) statusView {
	s := a.settings.Get()
	view := statusView{Owners: []ownerView{}, RelayURL: s.RelayURL, RunningURL: a.running.RelayURL, MinPow: s.MinPow, HostPort: a.hostPort,
		RestartNeeded: !s.sameHome(a.running), UsePublic: s.UsePublic, PublicRelays: s.publicRelays(), FileServers: s.fileServers(),
		DefaultPublic: len(s.PublicRelays) == 0 && len(s.FileServers) == 0, UsualRelays: ona.DefaultPublicRelays, UsualServers: ona.DefaultFileServers,
		RunningPublic: a.running.UsePublic, Interface: web.UIName(a.ui.isNew())}
	for _, hex := range s.Owners {
		npub, _ := nip19.EncodePublicKey(hex)
		o := ownerView{Hex: hex, Npub: npub}
		if a.count != nil {
			if n, err := a.count(ctx, nostr.Filter{Kinds: []int{ona.KindGiftWrap}, Tags: nostr.TagMap{"p": {hex}}}); err == nil {
				o.Messages = &n
			}
		}
		view.Owners = append(view.Owners, o)
	}
	return view
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func (a *Admin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !a.source.Trusted(r.RemoteAddr) {
		http.Error(w, "Open Ona from your Umbrel's dashboard.", http.StatusForbidden)
		return
	}
	// blob: pictures are ones the page made itself, from what Ona gave it:
	// attachments, custom emoji and people's pictures. Never other hosts'.
	w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob:; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; frame-ancestors 'self'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if strings.HasPrefix(r.URL.Path, "/api/inbox") {
		if a.inbox == nil {
			http.NotFound(w, r)
			return
		}
		if a.signing(w, r) {
			return
		}
		a.inbox.ServeAPI(w, r)
		return
	}
	switch {
	case r.URL.Path == "/" && r.Method == http.MethodGet && a.inbox != nil:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		// Another page once Settings' choice changes
		w.Header().Set("Cache-Control", "no-cache")
		if a.ui.isNew() {
			w.Write(web.Desktop())
			return
		}
		w.Write(web.Inbox)
	case r.URL.Path == "/inbox.html" && r.Method == http.MethodGet && a.inbox != nil:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(web.Inbox)
	case r.URL.Path == "/write" && r.Method == http.MethodGet && a.inbox != nil:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(web.Write())
	case (r.URL.Path == "/ona.svg" || r.URL.Path == "/favicon.ico") && r.Method == http.MethodGet:
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "max-age=3600")
		w.Write(logo)
	case r.URL.Path == "/clear.svg" && r.Method == http.MethodGet:
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "max-age=3600")
		w.Write(web.Clear)
	case (r.URL.Path == "/setup" || r.URL.Path == "/") && r.Method == http.MethodGet:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(adminPage)
	case r.URL.Path == "/api/status" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, a.status(r.Context()))
	case r.URL.Path == "/api/interface" && r.Method == http.MethodPut:
		if r.Header.Get("X-Ona") != "1" {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Missing X-Ona header."})
			return
		}
		var body struct {
			Interface string `json:"interface"`
		}
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body)
		if err := a.ui.choose(body.Interface); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"interface": web.UIName(a.ui.isNew())})
	case r.URL.Path == "/api/settings" && r.Method == http.MethodPut:
		// A header a plain form or another site's page can't send
		if r.Header.Get("X-Ona") != "1" {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Missing X-Ona header."})
			return
		}
		var body struct {
			Owners       string `json:"owners"`
			RelayURL     string `json:"relayUrl"`
			MinPow       int    `json:"minPow"`
			UsePublic    bool   `json:"usePublic"`
			PublicRelays string `json:"publicRelays"`
			FileServers  string `json:"fileServers"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Couldn't read the form."})
			return
		}
		owners, err := ParseOwners(body.Owners)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		saved, err := a.settings.Save(Settings{Owners: owners, RelayURL: body.RelayURL, MinPow: body.MinPow,
			UsePublic: body.UsePublic, PublicRelays: listItems(body.PublicRelays), FileServers: listItems(body.FileServers)})
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		// Owners and proof of work apply at once
		a.rules.Set(saved.Owners, saved.MinPow)
		view := a.status(r.Context())
		writeJSON(w, http.StatusOK, view)
		if view.RestartNeeded && a.restart != nil {
			log.Printf("The relay address or public relays changed: restarting to apply them")
			go func() {
				time.Sleep(500 * time.Millisecond)
				a.restart()
			}()
		}
	default:
		http.NotFound(w, r)
	}
}

// signing answers what's about the key you sign with: your secret key kept
// here (key.go), signing out, and how the inbox signs now. It says whether
// it answered; the rest is the inbox's (ona.ServeAPI).
func (a *Admin) signing(w http.ResponseWriter, r *http.Request) bool {
	route := r.Method + " " + r.URL.Path
	switch route {
	case "POST /api/inbox/key", "POST /api/inbox/disconnect", "GET /api/inbox/signing":
	default:
		return false
	}
	if r.Method != http.MethodGet && r.Header.Get("X-Ona") != "1" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Missing X-Ona header."})
		return true
	}
	fail := func(err error) { writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()}) }
	switch route {
	case "POST /api/inbox/key":
		var body struct {
			Nsec string `json:"nsec"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
			fail(errors.New("Couldn't read the request."))
			return true
		}
		if err := a.useKey(body.Nsec); err != nil {
			fail(err)
			return true
		}
		writeJSON(w, http.StatusOK, a.inbox.Status())
	case "POST /api/inbox/disconnect":
		// Signing out forgets the key kept here too
		if a.inbox.UsesTestKey() {
			fail(ona.ErrTestKey)
			return true
		}
		if err := forgetKey(a.dataDir); err != nil {
			fail(err)
			return true
		}
		if err := a.inbox.Disconnect(); err != nil {
			fail(err)
			return true
		}
		writeJSON(w, http.StatusOK, a.inbox.Status())
	case "GET /api/inbox/signing":
		view := map[string]string{"with": a.signsWith()}
		if s := a.inbox.Signer(); s != nil {
			view["npub"], _ = nip19.EncodePublicKey(s.PublicKey())
		}
		writeJSON(w, http.StatusOK, view)
	}
	return true
}

// listItems: what's typed in a list box, one per line or separated by commas.
func listItems(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
}

// exitForRestart: Docker's restart policy (on-failure) starts the relay again.
func exitForRestart() { os.Exit(3) }

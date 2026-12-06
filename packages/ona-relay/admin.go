package main

// The pages behind the Umbrel login: the inbox (/, inbox.go) and the setup
// page (/setup: owner keys, the relay's public address and proof of work,
// plus how many messages are waiting). They listen on their own port, which
// only Umbrel's app proxy reaches (see source.go).

import (
	"context"
	_ "embed"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"

	"github.com/galetaire/ona/packages/ona-relay/ona"
	"github.com/galetaire/ona/packages/ona-relay/relay"
	"github.com/galetaire/ona/packages/ona-relay/web"
)

//go:embed admin.html
var adminPage []byte

// The inbox page and the logo (web/)
var inboxPage, logo = web.Inbox, web.Logo

type Admin struct {
	settings *SettingsStore
	rules    *relay.Rules
	source   *SourceCheck
	// The address sign-in events are checked against, fixed at start (main.go)
	runningURL string
	// Counts stored gift wraps for a key; nil when the store can't count
	count func(ctx context.Context, filter nostr.Filter) (int64, error)
	// The host port Castell forwards to, shown in the instructions
	hostPort string
	// Called after a change that needs a restart (the relay address)
	restart func()
	// The inbox; nil serves only the setup page
	inbox *ona.Inbox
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
}

func (a *Admin) status(ctx context.Context) statusView {
	s := a.settings.Get()
	view := statusView{Owners: []ownerView{}, RelayURL: s.RelayURL, RunningURL: a.runningURL, MinPow: s.MinPow, HostPort: a.hostPort,
		RestartNeeded: s.RelayURL != a.runningURL}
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
		a.inbox.ServeAPI(w, r)
		return
	}
	switch {
	case r.URL.Path == "/" && r.Method == http.MethodGet && a.inbox != nil:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(inboxPage)
	case (r.URL.Path == "/ona.svg" || r.URL.Path == "/favicon.ico") && r.Method == http.MethodGet:
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "max-age=3600")
		w.Write(logo)
	case (r.URL.Path == "/setup" || r.URL.Path == "/") && r.Method == http.MethodGet:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(adminPage)
	case r.URL.Path == "/api/status" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, a.status(r.Context()))
	case r.URL.Path == "/api/settings" && r.Method == http.MethodPut:
		// A header a plain form or another site's page can't send
		if r.Header.Get("X-Ona") != "1" {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Missing X-Ona header."})
			return
		}
		var body struct {
			Owners   string `json:"owners"`
			RelayURL string `json:"relayUrl"`
			MinPow   int    `json:"minPow"`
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
		saved, err := a.settings.Save(Settings{Owners: owners, RelayURL: body.RelayURL, MinPow: body.MinPow})
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		// Owners and proof of work apply at once
		a.rules.Set(saved.Owners, saved.MinPow)
		view := a.status(r.Context())
		writeJSON(w, http.StatusOK, view)
		if view.RestartNeeded && a.restart != nil {
			log.Printf("The relay address changed to %q: restarting to apply it", saved.RelayURL)
			go func() {
				time.Sleep(500 * time.Millisecond)
				a.restart()
			}()
		}
	default:
		http.NotFound(w, r)
	}
}

// exitForRestart: Docker's restart policy (on-failure) starts the relay again.
func exitForRestart() { os.Exit(3) }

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
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"
)

//go:embed admin.html
var adminPage []byte

//go:embed inbox.html
var inboxPage []byte

// The app's logo, the same file as the store icon (ona-inbox/ona.svg; a test
// checks they match)
//
//go:embed ona.svg
var logo []byte

type Admin struct {
	settings *SettingsStore
	rules    *Rules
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
	inbox *Inbox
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
			if n, err := a.count(ctx, nostr.Filter{Kinds: []int{kindGiftWrap}, Tags: nostr.TagMap{"p": {hex}}}); err == nil {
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
	w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; frame-ancestors 'self'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if strings.HasPrefix(r.URL.Path, "/api/inbox") {
		a.serveInbox(w, r)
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

// serveInbox: the inbox's API. Every call, reads included, needs the X-Ona
// header, which another site's page can't send.
func (a *Admin) serveInbox(w http.ResponseWriter, r *http.Request) {
	if a.inbox == nil {
		http.NotFound(w, r)
		return
	}
	if r.Header.Get("X-Ona") != "1" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Missing X-Ona header."})
		return
	}
	in := a.inbox
	// Files: the upload is the file itself, not JSON
	if r.Method == http.MethodPost && r.URL.Path == "/api/inbox/files" {
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxFileSize))
		if err != nil {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": fmt.Sprintf("The file is larger than %d MB.", maxFileSize>>20)})
			return
		}
		name, _ := url.PathUnescape(r.Header.Get("X-File-Name"))
		att, err := in.Upload(name, r.Header.Get("Content-Type"), data)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, att)
		return
	}
	if id, ok := strings.CutPrefix(r.URL.Path, "/api/inbox/files/"); ok && r.Method == http.MethodGet {
		att, data, err := in.OpenFile(r.Context(), id)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		// The page makes its own link from this; never shown as a page here
		h := w.Header()
		h.Set("Content-Type", "application/octet-stream")
		h.Set("X-File-Type", att.Type)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "sandbox")
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": att.Name}))
		h.Set("Cache-Control", "private, no-store")
		w.Write(data)
		return
	}
	var body struct {
		Link    string `json:"link"`
		Address string `json:"address"`
		PubKey  string `json:"pubkey"`
		SendRequest
		MarkRequest
		SendersRequest
	}
	if r.Method != http.MethodGet {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024)).Decode(&body); err != nil && err.Error() != "EOF" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Couldn't read the request."})
			return
		}
	}
	fail := func(err error) { writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()}) }
	switch route := r.Method + " " + r.URL.Path; route {
	case "GET /api/inbox":
		in.Tick()
		writeJSON(w, http.StatusOK, in.Status())
	case "POST /api/inbox/refresh":
		in.StartRefresh(true)
		writeJSON(w, http.StatusOK, in.Status())
	case "POST /api/inbox/connect":
		if err := in.Connect(body.Link); err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, in.Status())
	case "POST /api/inbox/disconnect":
		if err := in.Disconnect(); err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, in.Status())
	case "PUT /api/inbox/address":
		if _, err := in.SetAddress(r.Context(), body.Address); err != nil {
			fail(err)
			return
		}
		in.StartRefresh(true)
		writeJSON(w, http.StatusOK, in.Status())
	case "POST /api/inbox/contacts":
		if _, err := in.NameContact(r.Context(), body.PubKey, body.Address); err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, in.Status())
	case "POST /api/inbox/marks":
		if err := in.Mark(body.MarkRequest); err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, in.Status())
	case "POST /api/inbox/accept", "POST /api/inbox/block":
		var err error
		if on := body.Accept; route == "POST /api/inbox/accept" && on != nil {
			err = in.Accept(body.Keys, *on)
		} else if on := body.Block; route == "POST /api/inbox/block" && on != nil {
			err = in.Block(body.Keys, *on)
		} else {
			err = errors.New("say accept or block: true or false")
		}
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, in.Status())
	case "POST /api/inbox/check":
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		writeJSON(w, http.StatusOK, in.Check(ctx))
	case "POST /api/inbox/files/forward":
		if len(body.IDs) != 1 {
			fail(errors.New("which message's file? Give one id"))
			return
		}
		att, err := in.ForwardFile(r.Context(), body.IDs[0])
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, att)
	case "POST /api/inbox/empty-trash":
		if _, err := in.EmptyTrash(r.Context()); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, in.Status())
	case "POST /api/inbox/drafts":
		d, err := in.SaveDraft(r.Context(), Draft{ID: body.Draft, To: body.To, Subject: body.Subject, Text: body.Text, ReplyTo: body.ReplyTo, Files: attachments(body.Files)})
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, d)
	case "POST /api/inbox/drafts/delete":
		if err := in.DeleteDraft(r.Context(), body.Draft); err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, in.Status())
	case "POST /api/inbox/send":
		result, err := in.Send(r.Context(), body.SendRequest)
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, result)
	default:
		http.NotFound(w, r)
	}
}

// attachments: the files a draft names, by id
func attachments(ids []string) []Attachment {
	out := make([]Attachment, len(ids))
	for i, id := range ids {
		out[i] = Attachment{ID: id}
	}
	return out
}

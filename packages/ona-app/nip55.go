package onaapp

// Amber, or any NIP-55 signer app, beside Clau. The key stays in the signer
// app on the phone. onad can't call another app itself, so it asks the Ona
// app over its own pipes and the app asks the signer:
//
//   - onad writes a line "@nip55 {request}" on stdout;
//   - the app asks the signer in the background (its content provider),
//     which works for what you told it to remember, or else opens it for you
//     to approve, if Ona is on the screen;
//   - the app writes the answer as a line of JSON on onad's stdin.
//
// Only the app holds those pipes: nothing else on the phone can ask.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"

	"github.com/galetaire/ona/packages/ona-relay/ona"
)

const (
	// Long enough to approve in the signer app; the app gives up first
	nip55Timeout = 3 * time.Minute
	nip55Prefix  = "@nip55 "
)

// What Ona asks a signer for, so you can let it answer from then on without
// asking: relay sign-in, seals, drafts, the synced state, file uploads, and
// encrypting and decrypting.
var nip55Permissions = []map[string]any{
	{"type": "sign_event", "kind": nostr.KindClientAuthentication},
	{"type": "sign_event", "kind": 13},
	{"type": "sign_event", "kind": 31234},
	{"type": "sign_event", "kind": 30078},
	{"type": "sign_event", "kind": ona.KindBlossomAuth},
	{"type": "nip44_encrypt"},
	{"type": "nip44_decrypt"},
}

type nip55Request struct {
	ID          string `json:"id"`
	Type        string `json:"type"` // get_public_key, sign_event, nip44_encrypt, nip44_decrypt
	Payload     string `json:"payload,omitempty"`
	PubKey      string `json:"pubkey,omitempty"` // the other party, for encrypting
	CurrentUser string `json:"currentUser,omitempty"`
	Package     string `json:"package,omitempty"` // the signer app, once known
	Permissions string `json:"permissions,omitempty"`
}

type nip55Reply struct {
	ID       string `json:"id"`
	Result   string `json:"result"`
	Event    string `json:"event,omitempty"`
	Package  string `json:"package,omitempty"`
	Rejected bool   `json:"rejected,omitempty"`
	Error    string `json:"error,omitempty"`
}

// AppBridge sends requests to the app and matches its answers.
type AppBridge struct {
	mu      sync.Mutex
	out     io.Writer
	next    int
	waiting map[string]chan nip55Reply
}

func NewAppBridge(out io.Writer) *AppBridge {
	return &AppBridge{out: out, waiting: map[string]chan nip55Reply{}}
}

// Serve reads the app's answers, a line each, until in ends.
func (b *AppBridge) Serve(in *bufio.Reader) {
	for {
		line, err := in.ReadBytes('\n')
		if len(strings.TrimSpace(string(line))) > 0 {
			var r nip55Reply
			if json.Unmarshal(line, &r) == nil {
				b.mu.Lock()
				ch := b.waiting[r.ID]
				delete(b.waiting, r.ID)
				b.mu.Unlock()
				if ch != nil {
					ch <- r
				}
			}
		}
		if err != nil {
			return
		}
	}
}

// Println writes a line of its own to the app, between requests.
func (b *AppBridge) Println(line string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.out.Write([]byte(line + "\n"))
}

func (b *AppBridge) call(ctx context.Context, req nip55Request) (nip55Reply, error) {
	ctx, cancel := context.WithTimeout(ctx, nip55Timeout)
	defer cancel()
	ch := make(chan nip55Reply, 1)
	b.mu.Lock()
	b.next++
	req.ID = strconv.Itoa(b.next)
	b.waiting[req.ID] = ch
	line, _ := json.Marshal(req)
	_, err := b.out.Write([]byte(nip55Prefix + string(line) + "\n"))
	b.mu.Unlock()
	if err != nil {
		b.forget(req.ID)
		return nip55Reply{}, err
	}
	select {
	case r := <-ch:
		switch {
		case r.Rejected:
			return r, errors.New("the signer app refused")
		case r.Error != "":
			return r, errors.New(r.Error)
		}
		return r, nil
	case <-ctx.Done():
		b.forget(req.ID)
		return nip55Reply{}, errors.New("the signer app didn't answer")
	}
}

func (b *AppBridge) forget(id string) {
	b.mu.Lock()
	delete(b.waiting, id)
	b.mu.Unlock()
}

// ---------- the signer ----------

// amberSigner signs and encrypts through a NIP-55 signer app.
type amberSigner struct {
	bridge *AppBridge
	pubkey string
	pkg    string // the signer app's package, such as com.greenart7c3.nostrsigner
}

func (s *amberSigner) PublicKey() string { return s.pubkey }

func (s *amberSigner) ask(ctx context.Context, kind, payload, peer string) (nip55Reply, error) {
	return s.bridge.call(ctx, nip55Request{Type: kind, Payload: payload, PubKey: peer, CurrentUser: s.pubkey, Package: s.pkg})
}

func (s *amberSigner) Sign(ctx context.Context, ev *nostr.Event) error {
	ev.PubKey = s.pubkey
	ev.ID = ev.GetID()
	data, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	r, err := s.ask(ctx, "sign_event", string(data), "")
	if err != nil {
		return err
	}
	sig := r.Result
	if r.Event != "" {
		var signed nostr.Event
		if json.Unmarshal([]byte(r.Event), &signed) == nil && signed.ID == ev.ID {
			sig = signed.Sig
		}
	}
	ev.Sig = sig
	if ok, _ := ev.CheckSignature(); !ok {
		ev.Sig = ""
		return errors.New("the signer app's signature doesn't check out")
	}
	return nil
}

func (s *amberSigner) Encrypt(ctx context.Context, peer, text string) (string, error) {
	r, err := s.ask(ctx, "nip44_encrypt", text, peer)
	return r.Result, err
}

func (s *amberSigner) Decrypt(ctx context.Context, peer, payload string) (string, error) {
	r, err := s.ask(ctx, "nip44_decrypt", payload, peer)
	return r.Result, err
}

// ---------- connecting, and the saved choice ----------

type amberSession struct {
	PubKey  string `json:"pubkey"`
	Package string `json:"package"`
}

func amberPath(dataDir string) string { return filepath.Join(dataDir, "amber.json") }

// connectAmber asks the signer app for your key; it opens for you to approve.
func connectAmber(ctx context.Context, b *AppBridge, dataDir string) (*amberSigner, error) {
	perms, _ := json.Marshal(nip55Permissions)
	r, err := b.call(ctx, nip55Request{Type: "get_public_key", Permissions: string(perms)})
	if err != nil {
		return nil, err
	}
	pubkey := strings.TrimSpace(r.Result)
	// Older versions of Amber answer with an npub
	if strings.HasPrefix(pubkey, "npub") {
		if prefix, data, err := nip19.Decode(pubkey); err == nil && prefix == "npub" {
			pubkey = data.(string)
		}
	}
	if !nostr.IsValid32ByteHex(pubkey) {
		return nil, fmt.Errorf("the signer app answered with something that isn't a public key")
	}
	if r.Package == "" {
		return nil, errors.New("the signer app didn't say which app it is")
	}
	data, _ := json.Marshal(amberSession{PubKey: pubkey, Package: r.Package})
	if err := os.WriteFile(amberPath(dataDir), data, 0o600); err != nil {
		return nil, err
	}
	return &amberSigner{bridge: b, pubkey: pubkey, pkg: r.Package}, nil
}

// savedAmber: the signer app chosen before, if it was chosen after Clau (the
// newer choice wins). nil if there's none.
func savedAmber(b *AppBridge, dataDir string) *amberSigner {
	if b == nil {
		return nil
	}
	info, err := os.Stat(amberPath(dataDir))
	if err != nil {
		return nil
	}
	// Clau's saved session (ona.SavedBunker's file)
	if clau, err := os.Stat(filepath.Join(dataDir, "signer.json")); err == nil && clau.ModTime().After(info.ModTime()) {
		return nil
	}
	data, err := os.ReadFile(amberPath(dataDir))
	if err != nil {
		return nil
	}
	var s amberSession
	if json.Unmarshal(data, &s) != nil || !nostr.IsValid32ByteHex(s.PubKey) || s.Package == "" {
		return nil
	}
	return &amberSigner{bridge: b, pubkey: s.PubKey, pkg: s.Package}
}

func forgetAmber(dataDir string) error {
	err := os.Remove(amberPath(dataDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

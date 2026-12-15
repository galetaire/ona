package main

// -offline's world: a relay on 127.0.0.1 keeping mail for two throwaway
// keys, and two made-up names for them, so sending and reading can be tried
// without the real network or anyone's real address. me is the app's
// engine, as the window shows it, signing with its throwaway key kept as
// your secret key would be (sealed under the DPAPI cache key).

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"

	onaapp "github.com/galetaire/ona/packages/ona-app"
	"github.com/galetaire/ona/packages/ona-relay/ona"
	"github.com/galetaire/ona/packages/ona-relay/relay"
)

type world struct {
	relayURL string
	server   *http.Server
	// me is the app's engine, as the window shows it; pal is a bare inbox
	engine  *onaapp.Engine
	me, pal *ona.Inbox
}

func newWorld(dataDir string, cfg onaapp.Config) (*world, error) {
	meKey, palKey := nostr.GeneratePrivateKey(), nostr.GeneratePrivateKey()
	meSigner, err := ona.TestKeySigner(meKey)
	if err != nil {
		return nil, err
	}
	palSigner, err := ona.TestKeySigner(palKey)
	if err != nil {
		return nil, err
	}

	// The relay, keeping mail for both
	rules := relay.NewRules([]string{meSigner.PublicKey(), palSigner.PublicKey()}, 0)
	r := relay.Build("", rules, nil)
	relay.AttachStore(r, relay.NewMemoryStore())
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	w := &world{relayURL: "ws://" + l.Addr().String(), server: &http.Server{Handler: r}}
	go w.server.Serve(l)

	// The names, signed as if by DNSSEC
	records := map[string]string{
		"_nostr.me":  "v=nostr1;pk=" + meSigner.PublicKey() + ";inbox=" + w.relayURL,
		"_nostr.pal": "v=nostr1;pk=" + palSigner.PublicKey() + ";inbox=" + w.relayURL,
	}
	lookup := func(ctx context.Context, owner string) (ona.TXTAnswer, error) {
		if v, ok := records[strings.TrimSuffix(strings.ToLower(owner), ".")]; ok {
			return ona.TXTAnswer{Values: []string{v}, Authenticated: true, RCode: "NOERROR"}, nil
		}
		return ona.TXTAnswer{Authenticated: true, RCode: "NXDOMAIN"}, nil
	}

	fresh := func(name string) string {
		dir := filepath.Join(dataDir, name)
		os.RemoveAll(dir) // new keys each run
		os.MkdirAll(dir, 0o700)
		return dir
	}
	address := func(in *ona.Inbox, name string) error {
		if _, err := in.SetAddress(context.Background(), name); err != nil {
			return fmt.Errorf("%s's address: %w", name, err)
		}
		return nil
	}

	// me: the app's engine, with the relay as its home, and its key given
	// as you'd give yours on the welcome screen
	dir := fresh("me")
	if err := os.WriteFile(filepath.Join(dir, "phone.json"), []byte(`{"relay": "`+w.relayURL+`"}`), 0o600); err != nil {
		return nil, err
	}
	cfg.DataDir, cfg.Lookup = dir, lookup
	if w.engine, err = onaapp.New(cfg); err != nil {
		return nil, err
	}
	nsec, err := nip19.EncodePrivateKey(meKey)
	if err != nil {
		return nil, err
	}
	req := httptest.NewRequest(http.MethodPost, "/api/phone/key", strings.NewReader(`{"nsec": "`+nsec+`"}`))
	req.Header.Set("X-Ona", "1")
	req.Header.Set("X-Ona-Token", cfg.Token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	w.engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		return nil, fmt.Errorf("me's key: %d %s", rec.Code, rec.Body)
	}
	w.me = w.engine.Inbox()
	if err := address(w.me, "me"); err != nil {
		return nil, err
	}

	// pal: a bare inbox on the same relay
	dir = fresh("pal")
	if w.pal, err = ona.NewInbox(dir, lookup, ona.NewRelayHome(w.relayURL, func() ona.Signer { return palSigner }), w.relayURL); err != nil {
		return nil, err
	}
	w.pal.UseSigner(palSigner)
	if err := address(w.pal, "pal"); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *world) Close() {
	w.engine.Close()
	w.server.Close()
}

func (w *world) palWrites(ctx context.Context, subject, text string) error {
	_, err := w.pal.Send(ctx, ona.SendRequest{To: "me", Subject: subject, Text: text})
	return err
}

// waitFor refreshes in until it holds a message with this subject.
func waitFor(in *ona.Inbox, subject string) (time.Duration, error) {
	start := time.Now()
	for time.Since(start) < 30*time.Second {
		in.StartRefresh(true)
		for in.Status().Refreshing {
			time.Sleep(20 * time.Millisecond)
		}
		for _, m := range in.Status().Messages {
			if m.Subject == subject {
				return time.Since(start), nil
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return 0, errors.New("never arrived: " + subject)
}

// selftest: me writes to pal, pal reads it and answers, me reads the answer.
func (w *world) selftest(ctx context.Context) error {
	step := func(what string, f func() error) error {
		start := time.Now()
		if err := f(); err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
		log.Printf("%-28s %v", what, time.Since(start).Round(time.Millisecond))
		return nil
	}
	var d ona.Draft
	if err := step("me saves a draft", func() (err error) {
		d, err = w.me.SaveDraft(ctx, ona.Draft{To: "pal", Subject: "Spike", Text: "Hello pal"})
		return err
	}); err != nil {
		return err
	}
	if err := step("me sends it", func() error {
		r, err := w.me.Send(ctx, ona.SendRequest{To: "pal", Subject: "Spike", Text: "Hello pal, from " + systemName + ".", Draft: d.ID})
		if err == nil && !r.Delivered {
			err = errors.New("not delivered")
		}
		return err
	}); err != nil {
		return err
	}
	if err := step("pal reads it", func() error { _, err := waitFor(w.pal, "Spike"); return err }); err != nil {
		return err
	}
	if err := step("pal answers", func() error { return w.palWrites(ctx, "Re: Spike", "Got it.") }); err != nil {
		return err
	}
	if err := step("me reads the answer", func() error { _, err := waitFor(w.me, "Re: Spike"); return err }); err != nil {
		return err
	}
	log.Printf("selftest passed in %v", since())
	return nil
}

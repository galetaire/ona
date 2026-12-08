package main

// Public relays as the inbox's home, for when you have no Ona relay: your
// copies of what you send, your drafts and the state synced between your
// devices are kept on all of them, encrypted to you. Public relays may drop
// old events, so your own relay is safer; this works without one.

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"

	"github.com/nbd-wtf/go-nostr"

	"github.com/galetaire/ona/packages/ona-relay/ona"
)

// The relays and Blossom servers used when you give none. nos.lol and
// relay.primal.net take gift wraps, drafts and app data from anyone, and the
// file servers take encrypted files (checked in December 2026).
// relay.damus.io, which replaced bitcoiner.social in app 0.1.35, wasn't
// written to then: its NIP-11 shows strfry with no auth or payment.
var (
	defaultPublicRelays = []string{"wss://nos.lol", "wss://relay.damus.io", "wss://relay.primal.net"}
	defaultFileServers  = []string{"https://blossom.primal.net", "https://nostr.download"}
)

type publicHome struct {
	relays []*ona.RelayHome
}

func newPublicHome(urls []string, signer func() ona.Signer) *publicHome {
	h := &publicHome{}
	for _, u := range urls {
		h.relays = append(h.relays, ona.NewRelayHome(u, signer))
	}
	return h
}

// each runs f on every relay at once and returns their errors, in order.
func (h *publicHome) each(f func(*ona.RelayHome) error) []error {
	errs := make([]error, len(h.relays))
	var wg sync.WaitGroup
	for i, r := range h.relays {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = f(r)
		}()
	}
	wg.Wait()
	return errs
}

// anyOK: nil if at least one relay managed, else all their reasons.
func (h *publicHome) anyOK(errs []error) error {
	var why []string
	for i, err := range errs {
		if err == nil {
			return nil
		}
		why = append(why, h.relays[i].URL+": "+err.Error())
	}
	if len(why) == 0 {
		return errors.New("no public relays are set")
	}
	return errors.New(strings.Join(why, "; "))
}

// QueryEvents asks every relay and merges what they have: each event once,
// and of a replaceable one (a draft, a piece of the synced state) only the
// newest, since a relay that missed an update still has the old one.
func (h *publicHome) QueryEvents(ctx context.Context, filter nostr.Filter) (chan *nostr.Event, error) {
	var mu sync.Mutex
	byID := map[string]*nostr.Event{}
	newest := map[string]*nostr.Event{}
	errs := h.each(func(r *ona.RelayHome) error {
		ch, err := r.QueryEvents(ctx, filter)
		if err != nil {
			return err
		}
		mu.Lock()
		defer mu.Unlock()
		for ev := range ch {
			if key, ok := replaceKey(ev); ok {
				if old := newest[key]; old == nil || ev.CreatedAt > old.CreatedAt || (ev.CreatedAt == old.CreatedAt && ev.ID < old.ID) {
					newest[key] = ev
				}
				continue
			}
			byID[ev.ID] = ev
		}
		return nil
	})
	if err := h.anyOK(errs); err != nil {
		return nil, err
	}
	ch := make(chan *nostr.Event, len(byID)+len(newest))
	for _, ev := range byID {
		ch <- ev
	}
	for _, ev := range newest {
		ch <- ev
	}
	close(ch)
	return ch, nil
}

// replaceKey: what a replaceable event replaces (NIP-01), if it's one.
func replaceKey(ev *nostr.Event) (string, bool) {
	switch {
	case ev.Kind == 0 || ev.Kind == 3 || (ev.Kind >= 10000 && ev.Kind < 20000):
		return strings.Join([]string{strconv.Itoa(ev.Kind), ev.PubKey}, ":"), true
	case ev.Kind >= 30000 && ev.Kind < 40000:
		return strings.Join([]string{strconv.Itoa(ev.Kind), ev.PubKey, ev.Tags.GetD()}, ":"), true
	}
	return "", false
}

func (h *publicHome) ReplaceEvent(ctx context.Context, ev *nostr.Event) error {
	return h.anyOK(h.each(func(r *ona.RelayHome) error { return r.ReplaceEvent(ctx, ev) }))
}

func (h *publicHome) Deliver(ctx context.Context, wrap *nostr.Event) error {
	return h.anyOK(h.each(func(r *ona.RelayHome) error { return r.Deliver(ctx, wrap) }))
}

// DeleteEvent does nothing: a gift wrap is signed by a one-time key, so no
// one can ask a relay to delete it. The "deleted" mark hides it everywhere.
func (h *publicHome) DeleteEvent(ctx context.Context, ev *nostr.Event) error { return nil }

// IsOwner: yes, so the page doesn't ask to add you as an owner (the
// Umbrel's wording); public relays keep mail for anyone.
func (h *publicHome) IsOwner(pubkey string) bool { return true }

func (h *publicHome) Close() {
	for _, r := range h.relays {
		r.Close()
	}
}

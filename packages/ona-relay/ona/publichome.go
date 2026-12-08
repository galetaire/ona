package ona

// Public relays as the inbox's home, for Ona without a relay that senders
// reach: your copies of what you send, your drafts and the state synced
// between your devices are kept on all of them, encrypted to you. Public
// relays may drop old events, so your own relay is safer; this works
// without one. On the Umbrel, the relay on its own disk is one more of
// them, so nothing depends on the public ones alone.

import (
	"context"
	"errors"
	"log"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

// The relays and Blossom servers used when you give none. nos.lol and
// relay.primal.net take gift wraps, drafts and app data from anyone, and the
// file servers take encrypted files (checked in December 2026).
// relay.snort.social replaced relay.damus.io in 0.2.50 at the user's choice;
// its NIP-11 shows memlay, an in-memory relay without NIP-42, so what it
// holds is gone when it restarts and the other two keep the lasting copies.
var (
	DefaultPublicRelays = []string{"wss://relay.primal.net", "wss://nos.lol", "wss://relay.snort.social"}
	DefaultFileServers  = []string{"https://blossom.primal.net", "https://nostr.download"}
)

type PublicHome struct {
	// The relay on this machine, if there's one (the Umbrel's); nil on a phone
	local  Home
	relays []*RelayHome
}

// NewPublicHome: the public relays at urls, signed in as whoever signer
// returns (Inbox.Signer), plus local if it isn't nil.
func NewPublicHome(local Home, urls []string, signer func() Signer) *PublicHome {
	h := &PublicHome{local: local}
	for _, u := range urls {
		h.relays = append(h.relays, NewRelayHome(u, signer))
	}
	return h
}

// each runs f on every relay at once, the local one first in the results.
func (h *PublicHome) each(f func(Home) error) (names []string, errs []error) {
	var homes []Home
	if h.local != nil {
		homes, names = append(homes, h.local), append(names, "this relay")
	}
	for _, r := range h.relays {
		homes, names = append(homes, r), append(names, r.URL)
	}
	errs = make([]error, len(homes))
	var wg sync.WaitGroup
	for i, r := range homes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = f(r)
		}()
	}
	wg.Wait()
	return names, errs
}

// anyOK: nil if at least one relay managed, else all their reasons. When
// one did, the others' failures are only logged: the next write tries again.
func anyOK(what string, names []string, errs []error) error {
	var why []string
	ok := false
	for i, err := range errs {
		if err == nil {
			ok = true
		} else {
			why = append(why, names[i]+": "+err.Error())
		}
	}
	switch {
	case len(names) == 0:
		return errors.New("no public relays are set")
	case !ok:
		return errors.New(strings.Join(why, "; "))
	case len(why) > 0:
		log.Printf("%s: %s", what, strings.Join(why, "; "))
	}
	return nil
}

// QueryEvents asks every relay and merges what they have: each event once,
// and of a replaceable one (a draft, a piece of the synced state) only the
// newest, since a relay that missed an update still has the old one.
func (h *PublicHome) QueryEvents(ctx context.Context, filter nostr.Filter) (chan *nostr.Event, error) {
	var mu sync.Mutex
	byID := map[string]*nostr.Event{}
	newest := map[string]*nostr.Event{}
	names, errs := h.each(func(r Home) error {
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
	if err := anyOK("Reading", names, errs); err != nil {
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

func (h *PublicHome) ReplaceEvent(ctx context.Context, ev *nostr.Event) error {
	return h.write(ctx, "Saving", func(ctx context.Context, r Home) error { return r.ReplaceEvent(ctx, ev) })
}

func (h *PublicHome) Deliver(ctx context.Context, wrap *nostr.Event) error {
	return h.write(ctx, "Keeping a copy", func(ctx context.Context, r Home) error { return r.Deliver(ctx, wrap) })
}

// writeGrace: how long the other relays get once one has taken a write.
const writeGrace = 300 * time.Millisecond

// write runs f on every relay at once and returns once one has taken it and
// the others have had writeGrace, so a slow relay doesn't hold up saving or
// sending. The rest finish on their own (within relayWait), their failures
// only logged, as when one fails in time: the next write tries again.
func (h *PublicHome) write(ctx context.Context, what string, f func(context.Context, Home) error) error {
	var homes []Home
	var names []string
	if h.local != nil {
		homes, names = append(homes, h.local), append(names, "this relay")
	}
	for _, r := range h.relays {
		homes, names = append(homes, r), append(names, r.URL)
	}
	if len(homes) == 0 {
		return anyOK(what, nil, nil)
	}
	type result struct {
		i   int
		err error
	}
	done := make(chan result, len(homes))
	// Not ended with the request: what's still going carries on after it
	bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), relayWait)
	for i, r := range homes {
		go func() { done <- result{i, f(bg, r)} }()
	}
	errs := make([]error, len(homes))
	got := 0
	var grace <-chan time.Time
	for got < len(homes) {
		select {
		case r := <-done:
			got++
			errs[r.i] = r.err
			if r.err == nil && grace == nil {
				grace = time.After(writeGrace)
			}
			continue
		case <-grace:
		case <-ctx.Done():
		}
		break
	}
	if got == len(homes) {
		cancel()
		return anyOK(what, names, errs)
	}
	go func(left int) {
		defer cancel()
		for ; left > 0; left-- {
			if r := <-done; r.err != nil {
				log.Printf("%s: %s: %v", what, names[r.i], r.err)
			}
		}
	}(len(homes) - got)
	if grace == nil {
		return ctx.Err() // the request ended before any relay took it
	}
	var why []string
	for i, err := range errs {
		if err != nil {
			why = append(why, names[i]+": "+err.Error())
		}
	}
	if len(why) > 0 {
		log.Printf("%s: %s", what, strings.Join(why, "; "))
	}
	return nil
}

// DeleteEvent deletes only from the local relay: a gift wrap is signed by a
// one-time key, so no one can ask a public relay to delete it. The
// "deleted" mark hides it everywhere.
func (h *PublicHome) DeleteEvent(ctx context.Context, ev *nostr.Event) error {
	if h.local != nil {
		return h.local.DeleteEvent(ctx, ev)
	}
	return nil
}

// IsOwner: the local relay's owners; without one, yes, so the page doesn't
// ask to add you as an owner (the Umbrel's wording): public relays keep
// mail for anyone.
func (h *PublicHome) IsOwner(pubkey string) bool {
	if h.local != nil {
		return h.local.IsOwner(pubkey)
	}
	return true
}

func (h *PublicHome) Close() {
	for _, r := range h.relays {
		r.Close()
	}
}

// CleanPublicLists checks lists of relays (wss://) and file servers
// (https://), as typed in Settings: blank lines are skipped, and a trailing
// slash dropped. Empty lists mean the defaults.
func CleanPublicLists(relays, servers []string) ([]string, []string, error) {
	clean := func(list []string, what, example string, schemes ...string) ([]string, error) {
		var out []string
		seen := map[string]bool{}
		for _, item := range list {
			item = strings.TrimRight(strings.TrimSpace(item), "/")
			if item == "" {
				continue
			}
			p, err := url.Parse(item)
			ok := err == nil && p.Host != "" && (p.Scheme == schemes[0] || p.Scheme == schemes[1])
			if !ok {
				return nil, errors.New(item + " isn't " + what + ": they start with " + schemes[0] + "://, such as " + example)
			}
			if !seen[item] {
				seen[item] = true
				out = append(out, item)
			}
		}
		return out, nil
	}
	r, err := clean(relays, "a relay's address", "wss://nos.lol", "wss", "ws")
	if err != nil {
		return nil, nil, err
	}
	s, err := clean(servers, "a file server's address", "https://blossom.primal.net", "https", "http")
	if err != nil {
		return nil, nil, err
	}
	return r, s, nil
}

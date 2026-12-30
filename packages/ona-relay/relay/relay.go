// Package relay is Ona's inbox relay on khatru: the rules (rules.go) and
// the relay built with them. It keeps private messages (NIP-17 gift wraps)
// for its owner keys and hands them only to the owner, signed in with NIP-42.
package relay

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/fiatjaf/eventstore"
	"github.com/fiatjaf/eventstore/slicestore"
	"github.com/fiatjaf/khatru"
	"github.com/fiatjaf/khatru/policies"
	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip11"

	"github.com/galetaire/ona/packages/ona-relay/web"
)

// Build sets up khatru with Ona's rules; relayURL is the address sign-in
// events must name ("" = from each request, only for local testing). serve,
// if not nil, answers other HTTP requests first (files, the address check),
// returning whether it did.
func Build(relayURL string, rules *Rules, serve func(w http.ResponseWriter, r *http.Request) bool) *khatru.Relay {
	relay := khatru.NewRelay()
	// khatru compares sign-in events against this, with http(s) for ws(s)
	relay.ServiceURL = strings.Replace(relayURL, "ws", "http", 1)
	relay.Info.Name = "Ona inbox"
	relay.Info.Description = "Private messages (NIP-17) for this relay's owner. Writes: gift wraps addressed to the owner. Reads: the owner, signed in (NIP-42)."
	relay.Info.SupportedNIPs = []any{1, 11, 13, 17, 37, 42, 59}
	relay.Info.Software = "https://github.com/galetaire/ona"
	relay.Info.Limitation = &nip11.RelayLimitationDocument{RestrictedWrites: true, MinPowDifficulty: rules.state.Load().minPow}

	// Send the NIP-42 challenge on connect, so clients can sign in first
	relay.OnConnect = append(relay.OnConnect, khatru.RequestAuth)

	relay.RejectConnection = append(relay.RejectConnection, policies.ConnectionRateLimiter(1, time.Minute, 30))
	relay.RejectEvent = append(relay.RejectEvent,
		eventRateLimits(rules),
		// Wraps carry random times up to two days back (NIP-59), so only the future is checked
		policies.PreventTimestampsInTheFuture(30*time.Minute),
		rules.RejectEvent,
	)
	relay.RejectFilter = append(relay.RejectFilter,
		policies.FilterIPRateLimiter(20, time.Minute, 100),
		rules.RejectFilter,
	)
	relay.PreventBroadcast = append(relay.PreventBroadcast, rules.PreventBroadcast)

	// Whoever opens the relay's address sees what it is: a browser as a page,
	// anything else in a line of text
	relay.Router().HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if serve != nil && serve(w, r) {
			return
		}
		w.Header().Set("Vary", "Accept")
		if r.URL.Path == "/" && strings.Contains(r.Header.Get("Accept"), "text/html") {
			h := w.Header()
			h.Set("Content-Type", "text/html; charset=utf-8")
			h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Referrer-Policy", "no-referrer")
			w.Write(web.Relay)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte("Ona inbox: a Nostr relay for private messages (NIP-17). Connect with a Nostr client.\n"))
	})
	return relay
}

// eventRateLimits: events are limited by address, and everything that
// comes through a proxy (the Umbrel's, Castell's) shares one, so the limits
// tell apart who writes. What an owner signed (drafts, app data, Clau's
// answers) only an owner could have sent, so it isn't limited; requests to
// an owner's signer get a roomier limit than strangers' mail, since writing
// a message asks Clau twice for each draft saved.
func eventRateLimits(rules *Rules) func(context.Context, *nostr.Event) (bool, string) {
	strangers := policies.EventIPRateLimiter(10, time.Minute, 60)
	signer := policies.EventIPRateLimiter(120, time.Minute, 300)
	return func(ctx context.Context, ev *nostr.Event) (bool, string) {
		switch {
		case rules.IsOwner(ev.PubKey):
			return false, ""
		case ev.Kind == kindNostrConnect:
			return signer(ctx, ev)
		}
		return strangers(ctx, ev)
	}
}

// AttachStore keeps the relay's events in db (Badger in production, memory in tests).
func AttachStore(relay *khatru.Relay, db eventstore.Store) {
	relay.StoreEvent = append(relay.StoreEvent, db.SaveEvent)
	relay.ReplaceEvent = append(relay.ReplaceEvent, db.ReplaceEvent)
	relay.QueryEvents = append(relay.QueryEvents, db.QueryEvents)
	if counter, ok := db.(eventstore.Counter); ok {
		relay.CountEvents = append(relay.CountEvents, counter.CountEvents)
	}
	relay.DeleteEvent = append(relay.DeleteEvent, db.DeleteEvent)
	relay.ReplaceEvent = append(relay.ReplaceEvent, db.ReplaceEvent)
}

// Home is this relay as the inbox's home (ona.Home): its store, and its
// owners.
type Home struct {
	eventstore.Store
	Relay *khatru.Relay
	Rules *Rules
}

// Deliver stores a wrap for an owner and pushes it to them, as if it had
// come over the relay (the inbox sending to this relay's own owners).
func (h Home) Deliver(ctx context.Context, wrap *nostr.Event) error {
	if ps := pTags(wrap); len(ps) != 1 || !h.Rules.IsOwner(ps[0]) {
		return errors.New("blocked: not addressed to an owner of this relay")
	}
	if err := h.SaveEvent(ctx, wrap); err != nil && !errors.Is(err, eventstore.ErrDupEvent) {
		return err
	}
	h.Relay.BroadcastEvent(wrap)
	return nil
}

func (h Home) IsOwner(pubkey string) bool { return h.Rules.IsOwner(pubkey) }

// MemoryStore is an in-memory store for tests: SliceStore with a lock.
// SliceStore itself doesn't lock (a query reads the slice while a save
// changes it), and its ReplaceEvent deletes while its own query is still
// reading. Badger, used for real, does both safely. Here a query reads
// everything it returns under the lock, and a replace reads first.
type MemoryStore struct {
	*slicestore.SliceStore
	mu *sync.RWMutex
}

func NewMemoryStore() MemoryStore {
	s := MemoryStore{&slicestore.SliceStore{}, &sync.RWMutex{}}
	s.Init()
	return s
}

func (s MemoryStore) QueryEvents(ctx context.Context, filter nostr.Filter) (chan *nostr.Event, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	found, err := s.query(ctx, filter)
	if err != nil {
		return nil, err
	}
	ch := make(chan *nostr.Event, len(found))
	for _, e := range found {
		ch <- e
	}
	close(ch)
	return ch, nil
}

// query reads all of a filter's events; the caller holds the lock.
func (s MemoryStore) query(ctx context.Context, filter nostr.Filter) ([]*nostr.Event, error) {
	ch, err := s.SliceStore.QueryEvents(ctx, filter)
	if err != nil {
		return nil, err
	}
	var found []*nostr.Event
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				return found, nil
			}
			found = append(found, e)
		case <-ctx.Done():
			// SliceStore stops without closing the channel
			return found, ctx.Err()
		}
	}
}

func (s MemoryStore) CountEvents(ctx context.Context, filter nostr.Filter) (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.SliceStore.CountEvents(ctx, filter)
}

func (s MemoryStore) SaveEvent(ctx context.Context, evt *nostr.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.SliceStore.SaveEvent(ctx, evt)
}

func (s MemoryStore) DeleteEvent(ctx context.Context, evt *nostr.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.SliceStore.DeleteEvent(ctx, evt)
}

func (s MemoryStore) ReplaceEvent(ctx context.Context, evt *nostr.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	filter := nostr.Filter{Kinds: []int{evt.Kind}, Authors: []string{evt.PubKey}}
	if nostr.IsAddressableKind(evt.Kind) {
		filter.Tags = nostr.TagMap{"d": {evt.Tags.GetD()}}
	}
	older, err := s.query(ctx, filter) // read it all before changing anything
	if err != nil {
		return err
	}
	for _, e := range older {
		if !(e.CreatedAt < evt.CreatedAt || (e.CreatedAt == evt.CreatedAt && e.ID > evt.ID)) {
			return nil // a newer one is stored already
		}
	}
	for _, e := range older {
		if err := s.SliceStore.DeleteEvent(ctx, e); err != nil {
			return err
		}
	}
	return s.SliceStore.SaveEvent(ctx, evt)
}

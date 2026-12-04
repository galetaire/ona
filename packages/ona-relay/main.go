// ona-relay: Ona's inbox relay, built on khatru. It keeps private messages
// (NIP-17 gift wraps) for its owner keys and hands them only to the owner,
// signed in with NIP-42. See README.md and docs/ona-design.md.
//
// Two ports: the relay itself (ONA_LISTEN, public, served by Castell as
// wss://ona.<name>) and the setup page (ONA_ADMIN_LISTEN, behind the Umbrel login).
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fiatjaf/eventstore"
	"github.com/fiatjaf/eventstore/badger"
	"github.com/fiatjaf/khatru"
	"github.com/fiatjaf/khatru/policies"
	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip11"
	"github.com/nbd-wtf/go-nostr/nip19"
)

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

// buildRelay sets up khatru with Ona's rules; relayURL is the address sign-in
// events must name ("" = from each request, only for local testing).
// filesDir holds the encrypted files sent from here ("" = none), served at /<sha256>.
func buildRelay(relayURL string, rules *Rules, filesDir string) *khatru.Relay {
	relay := khatru.NewRelay()
	// khatru compares sign-in events against this, with http(s) for ws(s)
	relay.ServiceURL = strings.Replace(relayURL, "ws", "http", 1)
	relay.Info.Name = "Ona inbox"
	relay.Info.Description = "Private messages (NIP-17) for this relay's owner. Writes: gift wraps addressed to the owner. Reads: the owner, signed in (NIP-42)."
	relay.Info.SupportedNIPs = []any{1, 11, 13, 17, 37, 42, 59}
	relay.Info.Software = "https://github.com/galetaire/ones"
	relay.Info.Limitation = &nip11.RelayLimitationDocument{RestrictedWrites: true, MinPowDifficulty: rules.state.Load().minPow}

	// Send the NIP-42 challenge on connect, so clients can sign in first
	relay.OnConnect = append(relay.OnConnect, khatru.RequestAuth)

	relay.RejectConnection = append(relay.RejectConnection, policies.ConnectionRateLimiter(1, time.Minute, 30))
	relay.RejectEvent = append(relay.RejectEvent,
		policies.EventIPRateLimiter(10, time.Minute, 60),
		// Wraps carry random times up to two days back (NIP-59), so only the future is checked
		policies.PreventTimestampsInTheFuture(30*time.Minute),
		rules.RejectEvent,
	)
	relay.RejectFilter = append(relay.RejectFilter,
		policies.FilterIPRateLimiter(20, time.Minute, 100),
		rules.RejectFilter,
	)
	relay.PreventBroadcast = append(relay.PreventBroadcast, rules.PreventBroadcast)

	// A browser opening the relay's address sees what it is
	relay.Router().HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if serveBlob(filesDir, w, r) || serveProbe(w, r) {
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte("Ona inbox: a Nostr relay for private messages (NIP-17). Connect with a Nostr client.\n"))
	})
	return relay
}

// attachStore keeps the relay's events in db (Badger in production, memory in tests).
func attachStore(relay *khatru.Relay, db eventstore.Store) {
	relay.StoreEvent = append(relay.StoreEvent, db.SaveEvent)
	relay.ReplaceEvent = append(relay.ReplaceEvent, db.ReplaceEvent)
	relay.QueryEvents = append(relay.QueryEvents, db.QueryEvents)
	if counter, ok := db.(eventstore.Counter); ok {
		relay.CountEvents = append(relay.CountEvents, counter.CountEvents)
	}
	relay.DeleteEvent = append(relay.DeleteEvent, db.DeleteEvent)
	relay.ReplaceEvent = append(relay.ReplaceEvent, db.ReplaceEvent)
}

// localDelivery stores a wrap for an owner and pushes it to them, as if it
// had come over the relay (the inbox sending to this relay's own owners).
func localDelivery(relay *khatru.Relay, db eventstore.Store, rules *Rules) func(context.Context, *nostr.Event) error {
	return func(ctx context.Context, wrap *nostr.Event) error {
		if ps := pTags(wrap); len(ps) != 1 || !rules.isOwner(ps[0]) {
			return RelayError{"blocked: not addressed to an owner of this relay"}
		}
		if err := db.SaveEvent(ctx, wrap); err != nil && !errors.Is(err, eventstore.ErrDupEvent) {
			return err
		}
		relay.BroadcastEvent(wrap)
		return nil
	}
}

func main() {
	dataDir := env("ONA_DATA", "data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		log.Fatal(err)
	}
	settings, err := OpenSettings(dataDir)
	if err != nil {
		log.Fatal(err)
	}
	cur := settings.Get()

	db := &badger.BadgerBackend{Path: dataDir + "/events"}
	if err := db.Init(); err != nil {
		log.Fatalf("opening the store in %s: %v", dataDir, err)
	}
	defer db.Close()

	rules := NewRules(cur.Owners, cur.MinPow)
	relay := buildRelay(cur.RelayURL, rules, filepath.Join(dataDir, "files", "sent"))
	attachStore(relay, db)

	resolverAddr, err := dnsServer(env("ONA_RESOLVER", "host.docker.internal:5300"))
	if err != nil {
		log.Fatalf("ONA_RESOLVER: %v", err)
	}
	lookup, err := DNSLookup(resolverAddr)
	if err != nil {
		log.Fatalf("ONA_RESOLVER: %v", err)
	}
	inbox, err := NewInbox(dataDir, lookup, db, rules, cur.RelayURL, localDelivery(relay, db, rules))
	if err != nil {
		log.Fatal(err)
	}
	inbox.resolverAddr = resolverAddr
	if nsec := os.Getenv("ONA_NSEC"); nsec != "" {
		// A test key, for running a second identity; real ones live in Clau
		signer, err := TestKeySigner(nsec)
		if err != nil {
			log.Fatal(err)
		}
		inbox.UseTestKey(signer)
		npub, _ := nip19.EncodePublicKey(signer.PublicKey())
		log.Printf("Signing with the test key in ONA_NSEC (%s), not Clau. Use it for testing only.", npub)
	} else if signer, err := SavedBunker(dataDir, nil); err != nil {
		log.Printf("The saved Clau session couldn't be used: %v", err)
	} else if signer != nil {
		inbox.UseSigner(signer)
	}

	admin := &Admin{
		settings:   settings,
		rules:      rules,
		source:     NewSourceCheck(),
		runningURL: cur.RelayURL,
		count:      db.CountEvents,
		hostPort:   env("ONA_HOST_PORT", "4848"),
		restart:    exitForRestart,
		inbox:      inbox,
	}

	listen, adminListen := env("ONA_LISTEN", ":4848"), env("ONA_ADMIN_LISTEN", ":3000")
	url := cur.RelayURL
	if url == "" {
		url = "not set yet (set it on the setup page)"
	}
	log.Printf("Ona inbox relay on %s (address %s) for %d owner key(s), proof of work %d; inbox and setup page on %s",
		listen, url, len(cur.Owners), cur.MinPow, adminListen)
	go func() { log.Fatal(http.ListenAndServe(adminListen, admin)) }()
	log.Fatal(http.ListenAndServe(listen, relay))
}

// ona-relay: Ona's inbox relay, built on khatru. It keeps private messages
// (NIP-17 gift wraps) for its owner keys and hands them only to the owner,
// signed in with NIP-42. See README.md and docs/ona-design.md.
//
// Two ports: the relay itself (ONA_LISTEN, public, served by Castell as
// wss://ona.<name>) and the setup page (ONA_ADMIN_LISTEN, behind the Umbrel login).
package main

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/fiatjaf/eventstore/badger"
	"github.com/nbd-wtf/go-nostr/nip19"

	"github.com/galetaire/ona/packages/ona-relay/ona"
	"github.com/galetaire/ona/packages/ona-relay/relay"
	"github.com/galetaire/ona/packages/ona-relay/web"
)

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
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

	rules := relay.NewRules(cur.Owners, cur.MinPow)
	filesDir := filepath.Join(dataDir, "files", "sent")
	server := relay.Build(cur.RelayURL, rules, func(w http.ResponseWriter, r *http.Request) bool {
		return ona.ServeBlob(filesDir, w, r) || ona.ServeUpload(filesDir, cur.RelayURL, rules.IsOwner, w, r) || ona.ServeProbe(w, r)
	})
	relay.AttachStore(server, db)

	resolverAddr, err := ona.DNSServer(env("ONA_RESOLVER", "host.docker.internal:5300"))
	if err != nil {
		log.Fatalf("ONA_RESOLVER: %v", err)
	}
	lookup, err := ona.DNSLookup(resolverAddr)
	if err != nil {
		log.Fatalf("ONA_RESOLVER: %v", err)
	}
	// The inbox's home: this relay, or public relays with this one among them
	var inbox *ona.Inbox
	var home ona.Home = relay.Home{Store: db, Relay: server, Rules: rules}
	ownURL := cur.RelayURL
	if cur.UsePublic {
		home = ona.NewPublicHome(home, cur.publicRelays(), func() ona.Signer { return inbox.Signer() })
		ownURL = ""
	}
	inbox, err = ona.NewInbox(dataDir, lookup, home, ownURL)
	if err != nil {
		log.Fatal(err)
	}
	if cur.UsePublic {
		inbox.UploadTo(cur.fileServers()...)
	}
	// Relays and files of Handshake names: addresses and DANE through Dit
	ona.Net = ona.Network{LookupIP: ona.LookupIPThrough(resolverAddr), VerifyTLS: ona.DANEThrough(resolverAddr)}
	inbox.SetLookupIP(ona.Net.LookupIP)
	if nsec := os.Getenv("ONA_NSEC"); nsec != "" {
		// A test key, for running a second identity; real ones live in Clau
		signer, err := ona.TestKeySigner(nsec)
		if err != nil {
			log.Fatal(err)
		}
		inbox.UseTestKey(signer)
		npub, _ := nip19.EncodePublicKey(signer.PublicKey())
		log.Printf("Signing with the test key in ONA_NSEC (%s), not Clau. Use it for testing only.", npub)
	} else if signer, err := loadKey(dataDir); err != nil {
		log.Printf("The secret key kept here couldn't be used: %v", err)
	} else if signer != nil {
		inbox.UseSigner(signer)
	} else if signer, err := ona.SavedBunker(dataDir, nil); err != nil {
		log.Printf("The saved Clau session couldn't be used: %v", err)
	} else if signer != nil {
		inbox.UseSigner(signer)
	}

	admin := &Admin{
		settings: settings,
		rules:    rules,
		source:   NewSourceCheck(),
		running:  cur,
		count:    db.CountEvents,
		hostPort: env("ONA_HOST_PORT", "4848"),
		restart:  exitForRestart,
		inbox:    inbox,
		dataDir:  dataDir,
		ui:       openUI(dataDir, web.NewByDefault || os.Getenv("ONA_NEWUI") == "1"),
	}
	// Connecting Clau replaces your secret key: it isn't kept any more
	inbox.OnClauConnected(func() {
		if err := forgetKey(dataDir); err != nil {
			log.Printf("Forgetting the secret key kept here: %v", err)
		}
	})

	listen, adminListen := env("ONA_LISTEN", ":4848"), env("ONA_ADMIN_LISTEN", ":3000")
	url := cur.RelayURL
	if url == "" {
		url = "not set yet (set it on the setup page)"
	}
	log.Printf("Ona inbox relay on %s (address %s) for %d owner key(s), proof of work %d; inbox and setup page on %s",
		listen, url, len(cur.Owners), cur.MinPow, adminListen)
	if cur.UsePublic {
		log.Printf("Using public relays (%s) and file servers (%s)", strings.Join(cur.publicRelays(), ", "), strings.Join(cur.fileServers(), ", "))
	}
	go func() { log.Fatal(http.ListenAndServe(adminListen, admin)) }()
	log.Fatal(http.ListenAndServe(listen, server))
}

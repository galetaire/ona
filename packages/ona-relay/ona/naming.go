package ona

// Naming senders without being asked. A message from Ona carries its
// sender's address in a "nip05" tag (the rumor is signed into the seal by
// the sender's key, so only they can put it there). A sender using another
// app may name an address in their profile (kind 0, NIP-05's "nip05"
// field), found on ProfileRelays. Either is only a claim: it becomes the
// sender's name once the address's record (with DNSSEC) names that same
// key, the check NameContact does when you name someone by hand. A name you
// gave is never replaced, and naming someone doesn't move them out of
// Requests.

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

// ProfileRelays: where senders' profiles (kind 0) are looked for. Asking
// tells these relays whose profile Ona wants, as asking them for a kind
// 10050 list already does. Empty = profiles aren't looked up.
var ProfileRelays = []string{"wss://nos.lol", "wss://relay.damus.io", "wss://relay.primal.net"}

const (
	addressTag  = "nip05"
	kindProfile = 0
	// A sender still without a name is tried again after this long
	namingRetry = 24 * time.Hour
	// The most senders tried per refresh, so a flood of strangers can't
	// turn into a flood of lookups
	namingPerRefresh = 8
	profileWait      = 8 * time.Second
)

// withAddress adds your address to a message you send.
func withAddress(rumor nostr.Event, address string) nostr.Event {
	if address == "" {
		return rumor
	}
	rumor.Tags = append(rumor.Tags, nostr.Tag{addressTag, address})
	rumor.ID = rumor.GetID()
	return rumor
}

// sendingAddress: your address, to put in what you send, unless its last
// check found it names another key or none.
func (in *Inbox) sendingAddress(me string) string {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.state.Address == "" {
		return ""
	}
	if c := in.selfCheck; c != nil && (!c.OK || c.PubKey != me) {
		return ""
	}
	return in.state.Address
}

func (in *Inbox) namesTriedPath() string { return filepath.Join(in.dataDir, "names-tried.json") }

// nameSenders tries to name the senders who have no name yet: from the
// address in their messages, else from their profile.
func (in *Inbox) nameSenders(ctx context.Context, signer Signer) {
	me := signer.PublicKey()
	type sender struct {
		pubkey  string
		newest  int64
		claims  []string // not tried lately, the newest message's first
		profile bool     // its profile wasn't looked at lately
	}
	in.mu.Lock()
	if in.namesTried == nil {
		in.namesTried = map[string]int64{}
		if data, err := os.ReadFile(in.namesTriedPath()); err == nil {
			json.Unmarshal(data, &in.namesTried)
		}
	}
	now := time.Now()
	recent := func(key string) bool { return now.Sub(time.Unix(in.namesTried[key], 0)) < namingRetry }
	bySender := map[string]*sender{}
	claimAt := map[string]map[string]int64{} // sender -> claim -> its newest message
	for _, m := range in.messages {
		if m.From == me || in.state.Contacts[m.From] != "" || in.state.Blocked[m.From] != 0 {
			continue
		}
		s := bySender[m.From]
		if s == nil {
			s = &sender{pubkey: m.From}
			bySender[m.From], claimAt[m.From] = s, map[string]int64{}
		}
		s.newest = max(s.newest, m.CreatedAt)
		if m.claim != "" && !recent(m.From+" "+m.claim) {
			claimAt[m.From][m.claim] = max(claimAt[m.From][m.claim], m.CreatedAt)
		}
	}
	var todo []*sender
	for _, s := range bySender {
		for c := range claimAt[s.pubkey] {
			s.claims = append(s.claims, c)
		}
		sort.Slice(s.claims, func(i, j int) bool { return claimAt[s.pubkey][s.claims[i]] > claimAt[s.pubkey][s.claims[j]] })
		s.profile = len(ProfileRelays) > 0 && !recent(s.pubkey)
		if len(s.claims) > 0 || s.profile {
			todo = append(todo, s)
		}
	}
	in.mu.Unlock()
	if len(todo) == 0 {
		return
	}
	// The most recent writers first
	sort.Slice(todo, func(i, j int) bool { return todo[i].newest > todo[j].newest })
	if len(todo) > namingPerRefresh {
		todo = todo[:namingPerRefresh]
	}

	tried := map[string]int64{}
	named := map[string]string{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, s := range todo {
		wg.Add(1)
		go func(s *sender) {
			defer wg.Done()
			try := func(key, claim string) bool {
				mu.Lock()
				tried[key] = now.Unix()
				mu.Unlock()
				address, ok := in.confirmAddress(ctx, s.pubkey, claim)
				if ok {
					mu.Lock()
					named[s.pubkey] = address
					mu.Unlock()
				}
				return ok
			}
			for _, c := range s.claims {
				if try(s.pubkey+" "+c, c) {
					return
				}
			}
			if !s.profile {
				return
			}
			claim, err := profileAddress(ctx, s.pubkey, ProfileRelays)
			mu.Lock()
			tried[s.pubkey] = now.Unix()
			mu.Unlock()
			if err == nil && claim != "" {
				try(s.pubkey, claim)
			}
		}(s)
	}
	wg.Wait()

	in.mu.Lock()
	defer in.mu.Unlock()
	for k, at := range tried {
		in.namesTried[k] = at
	}
	// Forget tries long past, so the file doesn't grow for ever
	for k, at := range in.namesTried {
		if now.Sub(time.Unix(at, 0)) > 30*24*time.Hour {
			delete(in.namesTried, k)
		}
	}
	if err := writeJSONFile(in.namesTriedPath(), in.namesTried); err != nil {
		log.Printf("Saving which senders were looked up: %v", err)
	}
	if in.signer != signer {
		return // switched signer meanwhile
	}
	changed := false
	for pubkey, address := range named {
		if in.state.Contacts[pubkey] == "" { // you may have named them meanwhile
			in.state.Contacts[pubkey] = address
			changed = true
		}
	}
	if changed {
		if err := in.saveState(); err != nil {
			log.Printf("Saving senders' names: %v", err)
		}
	}
}

// confirmAddress: does address's record (with DNSSEC) name pubkey? It
// returns the address as Ona writes it.
func (in *Inbox) confirmAddress(ctx context.Context, pubkey, address string) (string, bool) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res := Resolve(ctx, in.lookup, address)
	if !res.OK || res.PubKey != pubkey {
		return "", false
	}
	return res.Address, true
}

// profileAddress: the NIP-05 address in a key's newest profile on relays
// ("" if it has none).
func profileAddress(ctx context.Context, pubkey string, relays []string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, profileWait)
	defer cancel()
	results := make(chan *nostr.Event, len(relays))
	for _, r := range relays {
		go func(r string) {
			conn, err := DialRelay(ctx, r)
			if err != nil {
				results <- nil
				return
			}
			defer conn.Close()
			events, _ := conn.Query(ctx, nostr.Filter{Kinds: []int{kindProfile}, Authors: []string{pubkey}, Limit: 1})
			var best *nostr.Event
			for i := range events {
				ev := &events[i]
				// Relays are only trusted to pass the event on: it must be signed
				if ev.PubKey != pubkey || ev.Kind != kindProfile {
					continue
				}
				if ok, err := ev.CheckSignature(); err != nil || !ok {
					continue
				}
				if best == nil || ev.CreatedAt > best.CreatedAt {
					best = ev
				}
			}
			results <- best
		}(r)
	}
	var newest *nostr.Event
	for range relays {
		if ev := <-results; ev != nil && (newest == nil || ev.CreatedAt > newest.CreatedAt) {
			newest = ev
		}
	}
	if newest == nil {
		return "", errors.New("no profile found")
	}
	var profile struct {
		NIP05 string `json:"nip05"`
	}
	if err := json.Unmarshal([]byte(newest.Content), &profile); err != nil {
		return "", err
	}
	return strings.TrimSpace(profile.NIP05), nil
}

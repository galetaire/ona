package ona

// Ona is mail between Handshake names: a sender counts only with a name
// whose record (with DNSSEC) names their key. A message from Ona carries
// its sender's address in a "nip05" tag (the rumor is signed into the seal
// by the sender's key, so only they can put it there). A sender using
// another app may name an address in their profile (kind 0, NIP-05's
// "nip05" field), found on ProfileRelays. Either is only a claim: it
// becomes the sender's name once the address's record names that same
// key, the check NameContact does when you name someone by hand. Mail from
// a sender without such a name waits in Unverified, and a name is checked
// again every day: when it stops naming the key, the sender's mail goes
// back to Unverified. A lookup that fails (the resolver can't be reached)
// proves nothing either way, and is tried again in a few minutes.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
var ProfileRelays = []string{"wss://relay.primal.net", "wss://nos.lol", "wss://relay.snort.social"}

const (
	addressTag  = "nip05"
	kindProfile = 0
	// A name is checked again after this long, and so is a sender without one
	namingRetry = 24 * time.Hour
	// After a lookup that failed (no answer, or none validated)
	namingSoon = 5 * time.Minute
	// and after the first such, which often is the network just coming up
	namingSooner = 20 * time.Second
	// The most senders checked per refresh, so a flood of strangers can't
	// turn into a flood of lookups
	namingPerRefresh = 16
	// The most of a sender's addresses tried at once, the newest first
	claimsPerSender = 3
	profileWait     = 8 * time.Second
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

// senderCheck: how a sender's name was last checked, in names-checked.json
// (this device's own, not synced: each device checks for itself).
type senderCheck struct {
	At   int64 `json:"at"`   // when
	Next int64 `json:"next"` // when to check again
	// Why they have no name ("" when they have one)
	Why string `json:"why,omitempty"`
	// The lookup failed, so it's tried again soon
	Failed bool `json:"failed,omitempty"`
	// The addresses their messages gave then: a new one is tried at once
	Claims []string `json:"claims,omitempty"`
}

func (in *Inbox) checksPath() string { return filepath.Join(in.dataDir, "names-checked.json") }

// loadChecks reads names-checked.json once. Callers hold mu.
func (in *Inbox) loadChecks() {
	if in.checks != nil {
		return
	}
	in.checks = map[string]senderCheck{}
	if data, err := os.ReadFile(in.checksPath()); err == nil {
		json.Unmarshal(data, &in.checks)
	}
	os.Remove(filepath.Join(in.dataDir, "names-tried.json")) // the file before it
}

// transientLookup: a lookup that proves nothing, so it's tried again soon
func transientLookup(code string) bool {
	return code == "unreachable" || code == "resolver-error" || code == "not-validated"
}

// checkName: does address's record (with DNSSEC) name pubkey? It returns
// the address as Ona writes it, or why not, and whether that's only a
// lookup that failed.
func (in *Inbox) checkName(ctx context.Context, pubkey, address string) (name, why string, transient bool) {
	ctx, cancel := context.WithTimeout(ctx, lookupFor)
	defer cancel()
	res := in.resolve(ctx, address)
	in.noteLookup(pubkey, res)
	switch {
	case res.OK && res.PubKey == pubkey:
		return res.Address, "", false
	case res.OK:
		return "", fmt.Sprintf("%s names another key (%s), not theirs.", res.Address, shortKey(res.PubKey)), false
	case transientLookup(res.Code):
		return "", lookupProblem(strings.TrimSpace(address), res) + " Ona tries again soon.", true
	}
	return "", res.Reason, false
}

// checkSenders names the senders without a name (from the address in their
// messages, else from their profile), and checks again the names that are
// due, so a name that stops naming its key stops counting.
func (in *Inbox) checkSenders(ctx context.Context, signer Signer) {
	me := signer.PublicKey()
	type sender struct {
		pubkey string
		newest int64
		named  string   // their name now, to check again
		claims []string // the addresses their messages give, the newest first
		failed bool     // their last lookup failed
	}
	in.mu.Lock()
	in.loadChecks()
	now := time.Now()
	bySender := map[string]*sender{}
	claimAt := map[string]map[string]int64{} // sender -> claim -> its newest message
	for _, m := range in.messages {
		if m.From == me || in.state.Blocked[m.From] != 0 || in.forgotten(m.From, m) {
			continue
		}
		s := bySender[m.From]
		if s == nil {
			s = &sender{pubkey: m.From, named: in.state.Contacts[m.From]}
			bySender[m.From], claimAt[m.From] = s, map[string]int64{}
		}
		s.newest = max(s.newest, m.CreatedAt)
		if m.claim != "" {
			claimAt[m.From][m.claim] = max(claimAt[m.From][m.claim], m.CreatedAt)
		}
	}
	var todo []*sender
	for _, s := range bySender {
		for c := range claimAt[s.pubkey] {
			s.claims = append(s.claims, c)
		}
		sort.Slice(s.claims, func(i, j int) bool { return claimAt[s.pubkey][s.claims[i]] > claimAt[s.pubkey][s.claims[j]] })
		c := in.checks[s.pubkey]
		s.failed = c.Failed
		due := now.Unix() >= c.Next
		if s.named == "" {
			due = due || c.Why == "" // never checked, or their name was forgotten
			for _, claim := range s.claims {
				due = due || !contains(c.Claims, claim)
			}
		}
		if due {
			todo = append(todo, s)
		}
	}
	in.mu.Unlock()
	if len(todo) == 0 {
		return
	}
	// Those without a name first, then the most recent writers
	sort.Slice(todo, func(i, j int) bool {
		if (todo[i].named == "") != (todo[j].named == "") {
			return todo[i].named == ""
		}
		return todo[i].newest > todo[j].newest
	})
	if len(todo) > namingPerRefresh {
		todo = todo[:namingPerRefresh]
	}

	type outcome struct {
		name string // their name now ("" = none)
		c    senderCheck
	}
	results := map[string]outcome{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, s := range todo {
		wg.Add(1)
		go func(s *sender) {
			defer wg.Done()
			name, why, soon := in.findName(ctx, s.pubkey, s.named, s.claims)
			c := senderCheck{At: now.Unix(), Next: now.Add(namingRetry).Unix(), Why: why, Claims: s.claims}
			if soon {
				c.Failed, c.Next = true, time.Now().Add(namingSoon).Unix()
				if !s.failed {
					c.Next = time.Now().Add(namingSooner).Unix()
				}
			}
			mu.Lock()
			results[s.pubkey] = outcome{name, c}
			mu.Unlock()
		}(s)
	}
	wg.Wait()

	in.mu.Lock()
	defer in.mu.Unlock()
	if in.signer != signer {
		return // switched signer meanwhile
	}
	changed := false
	for pubkey, r := range results {
		// Unless you named them yourself meanwhile
		if old := bySender[pubkey].named; in.state.Contacts[pubkey] == old && r.name != old {
			if r.name == "" {
				delete(in.state.Contacts, pubkey)
			} else {
				in.state.Contacts[pubkey] = r.name
			}
			changed = true
		}
		in.checks[pubkey] = r.c
	}
	// Forget checks long past, so the file doesn't grow for ever
	for k, c := range in.checks {
		if now.Sub(time.Unix(c.At, 0)) > 30*24*time.Hour && bySender[k] == nil {
			delete(in.checks, k)
		}
	}
	if err := writeJSONFile(in.checksPath(), in.checks); err != nil {
		log.Printf("Saving how senders' names were checked: %v", err)
	}
	if changed {
		if err := in.saveState(); err != nil {
			log.Printf("Saving senders' names: %v", err)
		}
	}
}

// findName: a sender's name, checked: the one they have, if it still names
// them, else the newest address their messages give, else their profile's.
// Without one, why not; soon says a lookup failed, so it's worth trying
// again in a few minutes (and a name they have is kept meanwhile).
func (in *Inbox) findName(ctx context.Context, pubkey, named string, claims []string) (name, why string, soon bool) {
	lapsed := ""
	if named != "" {
		name, why, transient := in.checkName(ctx, pubkey, named)
		if name != "" || transient {
			return named, "", transient
		}
		lapsed = why
	}
	tried := []string{named}
	try := func(claim string) bool {
		if contains(tried, claim) {
			return false
		}
		tried = append(tried, claim)
		n, w, transient := in.checkName(ctx, pubkey, claim)
		if n != "" {
			name = n
			return true
		}
		if why == "" {
			why = w
		}
		soon = soon || transient
		return false
	}
	for i, claim := range claims {
		if i == claimsPerSender {
			break
		}
		if try(claim) {
			return name, "", false
		}
	}
	if len(ProfileRelays) > 0 {
		if claim, err := profileAddress(ctx, pubkey, ProfileRelays); err == nil && claim != "" && try(claim) {
			return name, "", false
		}
	}
	if lapsed != "" {
		why = lapsed // what changed comes first
	}
	if why == "" {
		why = "They gave no Handshake name, in their messages or their profile."
	}
	return "", why, soon
}

// unverified: the senders whose mail waits in Unverified, each with why
// ("" while their name is being checked). Callers hold mu.
func (in *Inbox) unverified(me string) map[string]string {
	in.loadChecks()
	out := map[string]string{}
	for _, m := range in.messages {
		if m.From == me || in.state.Contacts[m.From] != "" || in.forgotten(m.From, m) {
			continue
		}
		c, ok := in.checks[m.From]
		switch {
		case !ok || c.Why == "":
			out[m.From] = ""
		case m.claim != "" && !contains(c.Claims, m.claim):
			out[m.From] = "" // a new address, about to be tried
		default:
			if _, seen := out[m.From]; !seen {
				out[m.From] = c.Why
			}
		}
	}
	return out
}

// Recheck checks the senders' names again at the next refresh.
func (in *Inbox) Recheck(keys []string) error {
	if err := checkKeys(keys); err != nil {
		return err
	}
	in.mu.Lock()
	in.loadChecks()
	for _, k := range keys {
		delete(in.checks, k)
	}
	in.mu.Unlock()
	in.StartRefresh(false)
	return nil
}

// noted: a name you confirmed by hand or wrote to counts as just checked.
// Callers hold mu.
func (in *Inbox) noted(pubkey string) {
	in.loadChecks()
	now := time.Now()
	in.checks[pubkey] = senderCheck{At: now.Unix(), Next: now.Add(namingRetry).Unix()}
}

var errNoName = errors.New("set your address first: Ona sends only from a Handshake name whose record has your key")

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

package relay

// Ona's inbox rules (docs/ona-design.md, "The inbox relay"):
//
//   - Who may write: gift wraps (kind 1059) addressed to an owner key, the
//     owners' own inbox lists (kind 10050), drafts (kind 31234, NIP-37) and
//     Ona's synced state (kind 30078, NIP-78, d = ona/...), and NIP-46
//     traffic (kind 24133) to or from an owner key, which is how Clau
//     answers apps. Nothing else.
//   - Who may read: anything that could return gift wraps needs NIP-42
//     sign-in, and may only ask for wraps addressed to the signed-in key.
//     Drafts and the synced state too, and only the signed-in key's own
//     (they're encrypted, but when and how many would show).
//   - Live delivery: a new gift wrap is only pushed to its signed-in
//     recipient. khatru skips the read rule for `limit: 0` subscriptions
//     (they only receive new events), so this closes that gap.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/fiatjaf/khatru"
	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip13"
)

const (
	kindGiftWrap     = 1059
	kindInboxList    = 10050
	kindNostrConnect = 24133
	kindDraft        = 31234 // NIP-37
	kindAppData      = 30078 // NIP-78
	// A gift wrap holds one sealed message: 64 KiB of NIP-44 plaintext, twice
	// encrypted and base64-encoded, stays well under this
	maxWrapContent = 256 * 1024
)

type Rules struct {
	// The owner keys and proof of work, swapped whole when the settings change
	state atomic.Pointer[ruleState]
	// Who the connection signed in as (NIP-42); "" if nobody. khatru.GetAuthed,
	// replaceable in tests.
	authed func(ctx context.Context) string
}

type ruleState struct {
	owners map[string]bool
	// NIP-13 proof of work required on gift wraps; 0 = none
	minPow int
}

func NewRules(owners []string, minPow int) *Rules {
	r := &Rules{authed: khatru.GetAuthed}
	r.Set(owners, minPow)
	return r
}

// Set replaces the owner keys and proof of work, for every request from now on.
func (r *Rules) Set(owners []string, minPow int) {
	set := make(map[string]bool, len(owners))
	for _, o := range owners {
		set[o] = true
	}
	r.state.Store(&ruleState{owners: set, minPow: minPow})
}

// IsOwner: is pubkey one of the keys this relay keeps mail for?
func (r *Rules) IsOwner(pubkey string) bool { return r.state.Load().owners[pubkey] }

// The p tags of an event, in order
func pTags(event *nostr.Event) []string {
	var ps []string
	for _, tag := range event.Tags {
		if len(tag) >= 2 && tag[0] == "p" {
			ps = append(ps, tag[1])
		}
	}
	return ps
}

// RejectEvent decides who may write. Messages follow NIP-01's prefixes.
func (r *Rules) RejectEvent(ctx context.Context, event *nostr.Event) (bool, string) {
	switch event.Kind {
	case kindGiftWrap:
		// The author is a random one-time key, so the check is on the recipient
		ps := pTags(event)
		if len(ps) != 1 {
			return true, "invalid: a gift wrap has exactly one p tag"
		}
		if !r.IsOwner(ps[0]) {
			return true, "blocked: this relay only takes messages for its owner"
		}
		if len(event.Content) > maxWrapContent {
			return true, "invalid: gift wrap too large"
		}
		if minPow := r.state.Load().minPow; minPow > 0 {
			if got := nip13.Difficulty(event.ID); got < minPow {
				return true, fmt.Sprintf("pow: difficulty %d is less than %d", got, minPow)
			}
		}
		return false, ""
	case kindInboxList:
		if !r.IsOwner(event.PubKey) {
			return true, "blocked: only the owner's inbox list is kept here"
		}
		return false, ""
	case kindDraft:
		if !r.IsOwner(event.PubKey) {
			return true, "blocked: only the owner's drafts are kept here"
		}
		if len(event.Content) > maxWrapContent {
			return true, "invalid: draft too large"
		}
		return false, ""
	case kindAppData:
		if !r.IsOwner(event.PubKey) {
			return true, "blocked: only the owner's app data is kept here"
		}
		if !strings.HasPrefix(event.Tags.GetD(), "ona/") {
			return true, "blocked: only Ona's own app data (d = ona/...) is kept here"
		}
		if len(event.Content) > maxWrapContent {
			return true, "invalid: app data too large"
		}
		return false, ""
	case kindNostrConnect:
		if r.IsOwner(event.PubKey) || slices.ContainsFunc(pTags(event), r.IsOwner) {
			return false, ""
		}
		return true, "blocked: only remote-signer traffic for the owner is relayed here"
	default:
		return true, "blocked: this relay only takes private messages (kind 1059) for its owner"
	}
}

// RejectFilter decides who may read.
func (r *Rules) RejectFilter(ctx context.Context, filter nostr.Filter) (bool, string) {
	// A filter without kinds could match gift wraps too (drafts have no p
	// tag, so the #p rule below already keeps them out of it)
	wraps := len(filter.Kinds) == 0 || slices.Contains(filter.Kinds, kindGiftWrap)
	// Drafts and app data: only your own
	drafts := slices.Contains(filter.Kinds, kindDraft) || slices.Contains(filter.Kinds, kindAppData)
	if !wraps && !drafts {
		return false, ""
	}
	me := r.authed(ctx)
	if me == "" {
		return true, "auth-required: sign in to read your messages"
	}
	// Only for the signed-in key: a filter limited to #p = me can only return
	// wraps for me, whatever else it says
	if ps := filter.Tags["p"]; wraps && (len(ps) != 1 || ps[0] != me) {
		return true, "restricted: you can only read messages addressed to you (ask with #p set to your key)"
	}
	if drafts && (len(filter.Authors) != 1 || filter.Authors[0] != me) {
		return true, "restricted: you can only read your own drafts and app data (ask with authors set to your key)"
	}
	return false, ""
}

// PreventBroadcast decides who gets a new event live.
func (r *Rules) PreventBroadcast(ws *khatru.WebSocket, event *nostr.Event) bool {
	if event.Kind == kindDraft || event.Kind == kindAppData {
		return ws.AuthedPublicKey == "" || ws.AuthedPublicKey != event.PubKey
	}
	if event.Kind != kindGiftWrap {
		return false
	}
	ps := pTags(event)
	return ws.AuthedPublicKey == "" || len(ps) != 1 || ws.AuthedPublicKey != ps[0]
}

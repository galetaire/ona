package ona

// How long public relays keep your mail. Each time Ona reads one of your
// inbox relays it notes the sealed envelopes (gift wraps) it found there, by
// id and date, in relays-kept.json (this device's own, like avatars.json).
// The health check asks each relay again for everything it keeps for you,
// and asks by id for any envelope it no longer lists, so a relay that only
// answers with its newest few isn't taken for one that dropped the rest.
// Your own relay isn't followed: emptying Trash deletes there on purpose.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

const (
	// Pages of an answer read at most, and envelopes asked for by id at once
	keptPages = 20
	keptBatch = 200
	keepWait  = 30 * time.Second
)

// keptWraps: your key -> relay -> envelope id -> its date (created_at)
type keptWraps map[string]map[string]map[string]int64

func (in *Inbox) keptPath() string { return filepath.Join(in.dataDir, "relays-kept.json") }

// loadKept reads relays-kept.json once. Callers hold mu.
func (in *Inbox) loadKept() {
	if in.kept != nil {
		return
	}
	in.kept = keptWraps{}
	if data, err := os.ReadFile(in.keptPath()); err == nil {
		json.Unmarshal(data, &in.kept)
	}
}

// noteKept: these envelopes for me were on relay just now.
func (in *Inbox) noteKept(me, relay string, wraps []nostr.Event) {
	if len(wraps) == 0 || in.isOwnRelay(relay) {
		return
	}
	relay = normalizeURL(relay)
	in.mu.Lock()
	defer in.mu.Unlock()
	in.loadKept()
	if in.kept[me] == nil {
		in.kept[me] = map[string]map[string]int64{}
	}
	ids := in.kept[me][relay]
	if ids == nil {
		ids = map[string]int64{}
		in.kept[me][relay] = ids
	}
	for _, w := range wraps {
		if _, ok := ids[w.ID]; !ok {
			ids[w.ID] = int64(w.CreatedAt)
			in.keptDirty = true
		}
	}
}

// saveKept writes relays-kept.json if it changed.
func (in *Inbox) saveKept() {
	in.mu.Lock()
	if !in.keptDirty {
		in.mu.Unlock()
		return
	}
	data, err := json.Marshal(in.kept)
	in.keptDirty = false
	in.mu.Unlock()
	if err == nil {
		err = writeJSONFile(in.keptPath(), json.RawMessage(data))
	}
	if err != nil {
		log.Printf("Saving what each relay keeps: %v", err)
	}
}

// keptBefore: the envelopes seen on relay before, by id.
func (in *Inbox) keptBefore(me, relay string) map[string]int64 {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.loadKept()
	out := map[string]int64{}
	for id, at := range in.kept[me][normalizeURL(relay)] {
		out[id] = at
	}
	return out
}

// relayKeeps: what a relay keeps for you now, and which envelopes it had
// before but has no more (asked for by id first).
type relayKeeps struct {
	Count  int
	Oldest int64 // the oldest envelope's date
	Before int   // envelopes seen there before
	Gone   []int64
}

// allWraps reads every envelope a relay keeps for me, page by page (many
// relays answer with their newest few hundred), signing in when asked.
func allWraps(ctx context.Context, url string, signer Signer, known []string) (map[string]nostr.Event, error) {
	conn, err := DialRelay(ctx, url)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	signedIn := false
	query := func(f nostr.Filter) ([]nostr.Event, error) {
		events, err := conn.Query(ctx, f)
		if !signedIn && (isAuthRequired(err) || (err == nil && len(events) == 0 && conn.Challenged())) {
			if err := conn.SignIn(ctx, signer, 3*time.Second); err != nil {
				return nil, fmt.Errorf("signing in: %w", err)
			}
			signedIn = true
			events, err = conn.Query(ctx, f)
		}
		return events, err
	}
	me := signer.PublicKey()
	seen := map[string]nostr.Event{}
	filter := nostr.Filter{Kinds: []int{kindGiftWrap}, Tags: nostr.TagMap{"p": {me}}}
	for page := 0; page < keptPages; page++ {
		events, err := query(filter)
		if err != nil {
			if page == 0 {
				return nil, err
			}
			break
		}
		added, oldest := 0, nostr.Timestamp(0)
		for _, ev := range events {
			if ev.Kind != kindGiftWrap || !ev.Tags.ContainsAny("p", []string{me}) {
				continue
			}
			if _, ok := seen[ev.ID]; !ok {
				seen[ev.ID] = ev
				added++
			}
			if oldest == 0 || ev.CreatedAt < oldest {
				oldest = ev.CreatedAt
			}
		}
		if added == 0 {
			break
		}
		filter.Until = &oldest // inclusive: ones sharing that second come again, and are skipped
	}
	// The ones it had before and didn't list: asked for by id
	var missing []string
	for _, id := range known {
		if _, ok := seen[id]; !ok {
			missing = append(missing, id)
		}
	}
	for len(missing) > 0 {
		n := min(keptBatch, len(missing))
		// With the kind and your key too: inbox relays answer only reads addressed to you
		events, err := query(nostr.Filter{IDs: missing[:n], Kinds: []int{kindGiftWrap}, Tags: nostr.TagMap{"p": {me}}})
		if err != nil {
			return nil, fmt.Errorf("asking for older mail by id: %w", err)
		}
		for _, ev := range events {
			if ev.Kind == kindGiftWrap && ev.Tags.ContainsAny("p", []string{me}) {
				seen[ev.ID] = ev
			}
		}
		missing = missing[n:]
	}
	return seen, nil
}

// keeps checks what relay keeps for you, and notes it.
func (in *Inbox) keeps(ctx context.Context, relay string, signer Signer) (relayKeeps, error) {
	me := signer.PublicKey()
	before := map[string]int64{}
	if !in.isOwnRelay(relay) {
		before = in.keptBefore(me, relay)
	}
	known := make([]string, 0, len(before))
	for id := range before {
		known = append(known, id)
	}
	sort.Strings(known)
	seen, err := allWraps(ctx, relay, signer, known)
	if err != nil {
		return relayKeeps{}, err
	}
	var k relayKeeps
	var wraps []nostr.Event
	for _, ev := range seen {
		wraps = append(wraps, ev)
		if k.Oldest == 0 || int64(ev.CreatedAt) < k.Oldest {
			k.Oldest = int64(ev.CreatedAt)
		}
	}
	k.Count, k.Before = len(seen), len(before)
	for id, at := range before {
		if _, ok := seen[id]; !ok {
			k.Gone = append(k.Gone, at)
		}
	}
	sort.Slice(k.Gone, func(i, j int) bool { return k.Gone[i] > k.Gone[j] }) // newest first
	in.noteKept(me, relay, wraps)
	in.saveKept()
	return k, nil
}

// keepsDetail says it in a sentence or two. Envelope dates are blurred by
// up to two days (NIP-17), hence "about".
func keepsDetail(k relayKeeps, now time.Time) string {
	day := func(at int64) string { return time.Unix(at, 0).UTC().Format("2 January 2006") }
	if k.Count == 0 && len(k.Gone) == 0 {
		return ""
	}
	s := fmt.Sprintf("It keeps %d sealed envelopes for you (mail, reactions and your own copies)", k.Count)
	if k.Count == 1 {
		s = "It keeps 1 sealed envelope for you"
	}
	if k.Count > 0 {
		s += fmt.Sprintf(", the oldest from about %s.", day(k.Oldest))
	} else {
		s = "It keeps none of your mail now."
	}
	switch {
	case len(k.Gone) > 0:
		days := int(now.Sub(time.Unix(k.Gone[0], 0)).Hours() / 24)
		s += fmt.Sprintf(" %d of the %d seen there before are gone, the newest of them from about %s: it seems to keep mail for about %d days.", len(k.Gone), k.Before, day(k.Gone[0]), days)
	case k.Before > 0:
		s += fmt.Sprintf(" None of the %d seen there before is gone.", k.Before)
	}
	return s
}

package ona

import (
	"context"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nbd-wtf/go-nostr"

	"github.com/galetaire/ona/packages/ona-relay/relay"
)

// How long a public relay keeps your mail: counted page by page, envelopes
// it no longer lists asked for by id, and the ones really gone reported,
// remembered across restarts.
func TestRelayKeeps(t *testing.T) {
	ctx := context.Background()
	me := newKey()
	signer := signerFor(t, me)

	// A public relay that answers 3 envelopes at a time, and lists nothing
	// older than 5 days (asked for by id, it still has them)
	r := relay.Build("", relay.NewRules([]string{me.pk}, 0), nil)
	store := relay.NewMemoryStore()
	relay.AttachStore(r, store)
	r.OverwriteFilter = append(r.OverwriteFilter, func(ctx context.Context, f *nostr.Filter) {
		if len(f.IDs) == 0 {
			f.Limit = 3
			since := nostr.Now() - 5*24*3600
			f.Since = &since
		}
	})
	server := httptest.NewServer(r)
	defer server.Close()
	public := "ws" + strings.TrimPrefix(server.URL, "http")

	day := int64(24 * 3600)
	var wraps []nostr.Event
	for i := int64(1); i <= 7; i++ { // 1 to 7 days old
		w := signed(t, newKey(), nostr.Event{Kind: KindGiftWrap, Tags: nostr.Tags{{"p", me.pk}}, Content: "sealed",
			CreatedAt: nostr.Timestamp(time.Now().Unix() - i*day)})
		wraps = append(wraps, w)
	}
	if err := publishTo(ctx, public, signer, wraps...); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	in, err := NewInbox(dir, mapLookup(nil), nil, "")
	if err != nil {
		t.Fatal(err)
	}

	// First look: only the 4 listed (the 3 from 5 days back are hidden from
	// lists, and Ona hasn't seen them, so it can't ask for them by id)
	k, err := in.keeps(ctx, public, signer)
	if err != nil {
		t.Fatal(err)
	}
	if k.Count != 4 || k.Before != 0 || len(k.Gone) != 0 {
		t.Fatalf("first look: %+v", k)
	}
	if d := keepsDetail(k, time.Now()); !strings.Contains(d, "It keeps 4 sealed envelopes") || strings.Contains(d, "before") {
		t.Fatalf("first look's words: %q", d)
	}

	// The refresh saw all 7 at some point (as when they were newer)
	in.noteKept(me.pk, public, wraps)
	in.saveKept()

	// Now the 3 older ones are asked for by id, and found: nothing is gone
	if k, err = in.keeps(ctx, public, signer); err != nil {
		t.Fatal(err)
	}
	if k.Count != 7 || k.Before != 7 || len(k.Gone) != 0 {
		t.Fatalf("older ones asked for by id: %+v", k)
	}
	if d := keepsDetail(k, time.Now()); !strings.Contains(d, "None of the 7 seen there before is gone") {
		t.Fatalf("nothing gone: %q", d)
	}

	// The relay drops the 3 oldest (5, 6 and 7 days old)
	for _, w := range wraps[4:] {
		if err := store.DeleteEvent(ctx, &w); err != nil {
			t.Fatal(err)
		}
	}
	// Opened again from its files, as after a restart
	in, err = NewInbox(dir, mapLookup(nil), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	step := in.checkRelay(ctx, public, signer)
	if step.Status != "warn" || !strings.Contains(step.Detail, "It keeps 4 sealed envelopes") ||
		!strings.Contains(step.Detail, "3 of the 7 seen there before are gone") || !strings.Contains(step.Detail, "about 5 days") {
		t.Fatalf("3 dropped: %+v", step)
	}

	// Your own relay isn't followed: emptying Trash deletes there
	own, err := NewInbox(t.TempDir(), mapLookup(nil), nil, public)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := own.keeps(ctx, public, signer); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(own.keptPath()); !os.IsNotExist(err) {
		t.Fatalf("own relay noted: %v", err)
	}
}

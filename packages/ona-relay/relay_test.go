package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fiatjaf/eventstore/slicestore"
	"github.com/fiatjaf/khatru"
	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"
)

type key struct{ sk, pk string }

func newKey() key {
	sk := nostr.GeneratePrivateKey()
	pk, _ := nostr.GetPublicKey(sk)
	return key{sk, pk}
}

func signed(t *testing.T, k key, ev nostr.Event) nostr.Event {
	t.Helper()
	if ev.CreatedAt == 0 {
		ev.CreatedAt = nostr.Now()
	}
	if err := ev.Sign(k.sk); err != nil {
		t.Fatal(err)
	}
	return ev
}

// A gift wrap for reader, signed by a fresh random key as NIP-59 does. The
// relay never decrypts, so the content is only a stand-in.
func wrapFor(t *testing.T, reader string) nostr.Event {
	return signed(t, newKey(), nostr.Event{Kind: kindGiftWrap, Tags: nostr.Tags{{"p", reader}}, Content: "sealed",
		CreatedAt: nostr.Now() - 3600})
}

// ---------- the rules alone ----------

func TestWriteRules(t *testing.T) {
	owner, other := newKey(), newKey()
	rules := NewRules([]string{owner.pk}, 0)
	ctx := context.Background()
	cases := []struct {
		name   string
		event  nostr.Event
		reject string // "" = accepted, else the start of the message
	}{
		{"gift wrap for the owner", wrapFor(t, owner.pk), ""},
		{"gift wrap for someone else", wrapFor(t, other.pk), "blocked:"},
		{"gift wrap with two p tags", signed(t, newKey(), nostr.Event{Kind: kindGiftWrap, Tags: nostr.Tags{{"p", owner.pk}, {"p", other.pk}}}), "invalid:"},
		{"gift wrap with no p tag", signed(t, newKey(), nostr.Event{Kind: kindGiftWrap}), "invalid:"},
		{"huge gift wrap", signed(t, newKey(), nostr.Event{Kind: kindGiftWrap, Tags: nostr.Tags{{"p", owner.pk}}, Content: strings.Repeat("a", maxWrapContent+1)}), "invalid:"},
		{"the owner's inbox list", signed(t, owner, nostr.Event{Kind: kindInboxList, Tags: nostr.Tags{{"relay", "wss://ona.example"}}}), ""},
		{"someone else's inbox list", signed(t, other, nostr.Event{Kind: kindInboxList}), "blocked:"},
		{"a NIP-46 request to the owner", signed(t, other, nostr.Event{Kind: kindNostrConnect, Tags: nostr.Tags{{"p", owner.pk}}}), ""},
		{"a NIP-46 answer from the owner", signed(t, owner, nostr.Event{Kind: kindNostrConnect, Tags: nostr.Tags{{"p", other.pk}}}), ""},
		{"NIP-46 between strangers", signed(t, other, nostr.Event{Kind: kindNostrConnect, Tags: nostr.Tags{{"p", newKey().pk}}}), "blocked:"},
		{"a note, even from the owner", signed(t, owner, nostr.Event{Kind: 1, Content: "hi"}), "blocked:"},
		{"a NIP-04 message to the owner", signed(t, other, nostr.Event{Kind: 4, Tags: nostr.Tags{{"p", owner.pk}}}), "blocked:"},
	}
	for _, c := range cases {
		ev := c.event
		reject, msg := rules.RejectEvent(ctx, &ev)
		if c.reject == "" && reject {
			t.Errorf("%s: rejected (%s), want accepted", c.name, msg)
		}
		if c.reject != "" && (!reject || !strings.HasPrefix(msg, c.reject)) {
			t.Errorf("%s: got (%v, %q), want rejected with %q", c.name, reject, msg, c.reject)
		}
	}
}

func TestProofOfWork(t *testing.T) {
	owner := newKey()
	rules := NewRules([]string{owner.pk}, 8)
	ev := wrapFor(t, owner.pk)
	// A random id has 8 leading zero bits 1 time in 256
	for nostrDifficulty(ev.ID) >= 8 {
		ev = wrapFor(t, owner.pk)
	}
	if reject, msg := rules.RejectEvent(context.Background(), &ev); !reject || !strings.HasPrefix(msg, "pow:") {
		t.Fatalf("got (%v, %q), want a pow: rejection", reject, msg)
	}
}

func nostrDifficulty(id string) int {
	n := 0
	for _, c := range id {
		v := strings.IndexRune("0123456789abcdef", c)
		for bit := 3; bit >= 0; bit-- {
			if v&(1<<bit) != 0 {
				return n
			}
			n++
		}
	}
	return n
}

func TestReadRules(t *testing.T) {
	owner, other := newKey(), newKey()
	as := func(pk string) *Rules {
		r := NewRules([]string{owner.pk}, 0)
		r.authed = func(context.Context) string { return pk }
		return r
	}
	ctx := context.Background()
	wraps := []int{kindGiftWrap}
	cases := []struct {
		name   string
		authed string
		filter nostr.Filter
		reject string
	}{
		{"own wraps, signed in", owner.pk, nostr.Filter{Kinds: wraps, Tags: nostr.TagMap{"p": {owner.pk}}}, ""},
		{"own wraps, not signed in", "", nostr.Filter{Kinds: wraps, Tags: nostr.TagMap{"p": {owner.pk}}}, "auth-required:"},
		{"someone else's wraps", other.pk, nostr.Filter{Kinds: wraps, Tags: nostr.TagMap{"p": {owner.pk}}}, "restricted:"},
		{"wraps without #p", owner.pk, nostr.Filter{Kinds: wraps}, "restricted:"},
		{"wraps for two keys", owner.pk, nostr.Filter{Kinds: wraps, Tags: nostr.TagMap{"p": {owner.pk, other.pk}}}, "restricted:"},
		{"no kinds: could match wraps", "", nostr.Filter{Authors: []string{owner.pk}}, "auth-required:"},
		{"wraps by id", other.pk, nostr.Filter{IDs: []string{"00"}, Kinds: wraps}, "restricted:"},
		{"an inbox list, not signed in", "", nostr.Filter{Kinds: []int{kindInboxList}, Authors: []string{owner.pk}}, ""},
		{"NIP-46 traffic, not signed in", "", nostr.Filter{Kinds: []int{kindNostrConnect}, Tags: nostr.TagMap{"p": {other.pk}}}, ""},
	}
	for _, c := range cases {
		reject, msg := as(c.authed).RejectFilter(ctx, c.filter)
		if c.reject == "" && reject {
			t.Errorf("%s: rejected (%s), want allowed", c.name, msg)
		}
		if c.reject != "" && (!reject || !strings.HasPrefix(msg, c.reject)) {
			t.Errorf("%s: got (%v, %q), want rejected with %q", c.name, reject, msg, c.reject)
		}
	}
}

func TestOwners(t *testing.T) {
	k := newKey()
	npub, _ := nip19.EncodePublicKey(k.pk)
	other := newKey()
	owners, err := ParseOwners(" " + npub + ",\n" + strings.ToUpper(k.pk) + " nostr:" + npub + "\r\n" + other.pk)
	if err != nil || len(owners) != 2 || owners[0] != k.pk || owners[1] != other.pk {
		t.Fatalf("ParseOwners: %v, %v", owners, err)
	}
	if owners, err := ParseOwners("  "); err != nil || len(owners) != 0 {
		t.Fatalf("ParseOwners of nothing: %v, %v", owners, err)
	}
	for _, bad := range []string{"npub1abc", "123"} {
		if _, err := ParseOwners(bad); err == nil {
			t.Errorf("ParseOwners(%q): want an error", bad)
		}
	}
	nsec, _ := nip19.EncodePrivateKey(k.sk)
	if _, err := ParseOwners(nsec); err == nil || !strings.Contains(err.Error(), "secret key") {
		t.Errorf("an nsec: got %v, want a warning about secret keys", err)
	}
}

// ---------- a real relay, through go-nostr's client ----------

func startRelay(t *testing.T, owners ...string) string {
	t.Helper()
	db := &slicestore.SliceStore{}
	db.Init()
	relay := buildRelay("", NewRules(owners, 0))
	attachStore(relay, db)
	server := httptest.NewServer(relay)
	t.Cleanup(server.Close)
	return "ws" + strings.TrimPrefix(server.URL, "http")
}

func connect(t *testing.T, url string, as *key) *nostr.Relay {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r, err := nostr.RelayConnect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	if as != nil {
		// The relay sends its challenge on connect; give it a moment to arrive
		time.Sleep(100 * time.Millisecond)
		if err := r.Auth(ctx, func(ev *nostr.Event) error { return ev.Sign(as.sk) }); err != nil {
			t.Fatalf("auth: %v", err)
		}
	}
	return r
}

// The events a REQ returns, or the reason it was CLOSED
func query(t *testing.T, r *nostr.Relay, filter nostr.Filter) ([]*nostr.Event, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	sub, err := r.Subscribe(ctx, nostr.Filters{filter})
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Unsub()
	var events []*nostr.Event
	for {
		select {
		case ev := <-sub.Events:
			events = append(events, ev)
		case <-sub.EndOfStoredEvents:
			return events, ""
		case reason := <-sub.ClosedReason:
			return events, reason
		case <-ctx.Done():
			t.Fatal("no EOSE or CLOSED")
		}
	}
}

func TestRelayEndToEnd(t *testing.T) {
	owner, stranger := newKey(), newKey()
	url := startRelay(t, owner.pk)
	ctx := context.Background()

	// Anyone may deliver a wrap for the owner, without signing in
	sender := connect(t, url, nil)
	wrap := wrapFor(t, owner.pk)
	if err := sender.Publish(ctx, wrap); err != nil {
		t.Fatalf("publishing a wrap for the owner: %v", err)
	}
	// But not for anyone else, nor anything else
	if err := sender.Publish(ctx, wrapFor(t, stranger.pk)); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("a wrap for a stranger: got %v, want blocked", err)
	}
	if err := sender.Publish(ctx, signed(t, stranger, nostr.Event{Kind: 1, Content: "spam"})); err == nil {
		t.Fatal("a kind 1 note was accepted")
	}

	filter := nostr.Filter{Kinds: []int{kindGiftWrap}, Tags: nostr.TagMap{"p": {owner.pk}}}

	// Not signed in: CLOSED with auth-required, so clients know to sign in
	if events, reason := query(t, sender, filter); len(events) != 0 || !strings.HasPrefix(reason, "auth-required:") {
		t.Fatalf("not signed in: got %d events, reason %q", len(events), reason)
	}
	// Signed in as someone else: restricted
	snoop := connect(t, url, &stranger)
	if events, reason := query(t, snoop, filter); len(events) != 0 || !strings.HasPrefix(reason, "restricted:") {
		t.Fatalf("signed in as a stranger: got %d events, reason %q", len(events), reason)
	}
	// Signed in as the owner: the wrap
	me := connect(t, url, &owner)
	events, reason := query(t, me, filter)
	if reason != "" || len(events) != 1 || events[0].ID != wrap.ID {
		t.Fatalf("the owner: got %d events, reason %q", len(events), reason)
	}
}

// limit: 0 subscriptions skip khatru's filter check; new wraps still only go
// to their signed-in recipient.
func TestLiveWrapsOnlyReachTheirRecipient(t *testing.T) {
	owner := newKey()
	url := startRelay(t, owner.pk)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	live := nostr.Filter{Kinds: []int{kindGiftWrap}, Tags: nostr.TagMap{"p": {owner.pk}}, LimitZero: true}

	snooper := connect(t, url, nil)
	snoopSub, err := snooper.Subscribe(ctx, nostr.Filters{live})
	if err != nil {
		t.Fatal(err)
	}
	me := connect(t, url, &owner)
	mySub, err := me.Subscribe(ctx, nostr.Filters{live})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)

	wrap := wrapFor(t, owner.pk)
	if err := connect(t, url, nil).Publish(ctx, wrap); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-mySub.Events:
		if ev.ID != wrap.ID {
			t.Fatalf("the owner got %s, want %s", ev.ID, wrap.ID)
		}
	case <-ctx.Done():
		t.Fatal("the owner didn't get the new wrap")
	}
	select {
	case ev := <-snoopSub.Events:
		t.Fatalf("a client that never signed in got wrap %s", ev.ID)
	case <-time.After(500 * time.Millisecond):
	}
}

var _ = khatru.GetAuthed

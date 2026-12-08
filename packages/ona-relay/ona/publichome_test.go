package ona

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/nbd-wtf/go-nostr"

	"github.com/galetaire/ona/packages/ona-relay/relay"
)

// The Umbrel in public mode: public relays as the home, with its own relay
// among them, so nothing depends on the public ones alone.
func TestPublicHomeWithLocal(t *testing.T) {
	ctx := context.Background()
	me, other := newKey(), newKey()
	signer, err := TestKeySigner(me.sk)
	if err != nil {
		t.Fatal(err)
	}
	signerFn := func() Signer { return signer }
	rules := relay.NewRules([]string{me.pk}, 0)
	store := relay.NewMemoryStore()
	local := relay.Home{Store: store, Relay: relay.Build("", rules, nil), Rules: rules}
	public := startRelay(t, me.pk)
	const dead = "ws://127.0.0.1:1"
	h := NewPublicHome(local, []string{public, dead}, signerFn)
	defer h.Close()
	direct := NewRelayHome(public, signerFn)
	defer direct.Close()

	// What's on one relay, by kind
	on := func(home Home, kind int) []string {
		t.Helper()
		ch, err := home.QueryEvents(ctx, nostr.Filter{Kinds: []int{kind}, Tags: nostr.TagMap{"p": {me.pk}}})
		if kind != KindGiftWrap {
			ch, err = home.QueryEvents(ctx, nostr.Filter{Kinds: []int{kind}, Authors: []string{me.pk}})
		}
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for ev := range ch {
			got = append(got, ev.Content)
		}
		slices.Sort(got)
		return got
	}

	// A piece of the synced state goes to every relay; the dead one is only logged
	v1 := signed(t, me, nostr.Event{Kind: 30078, CreatedAt: 1000, Tags: nostr.Tags{{"d", "ona/test"}}, Content: "v1"})
	if err := h.ReplaceEvent(ctx, &v1); err != nil {
		t.Fatalf("saving with one relay down: %v", err)
	}
	if got := on(local, 30078); !slices.Equal(got, []string{"v1"}) {
		t.Fatalf("on this relay: %v", got)
	}
	if got := on(direct, 30078); !slices.Equal(got, []string{"v1"}) {
		t.Fatalf("on the public relay: %v", got)
	}
	// The newest wins, wherever it is
	v2 := signed(t, me, nostr.Event{Kind: 30078, CreatedAt: 2000, Tags: nostr.Tags{{"d", "ona/test"}}, Content: "v2"})
	if err := local.ReplaceEvent(ctx, &v2); err != nil {
		t.Fatal(err)
	}
	if got := on(h, 30078); !slices.Equal(got, []string{"v2"}) {
		t.Fatalf("merged state: %v", got)
	}

	// Mail: a copy kept everywhere, and mail that reached only a public relay
	mine := signed(t, newKey(), nostr.Event{Kind: KindGiftWrap, Tags: nostr.Tags{{"p", me.pk}}, Content: "kept", CreatedAt: nostr.Now() - 3600})
	if err := h.Deliver(ctx, &mine); err != nil {
		t.Fatal(err)
	}
	arrived := signed(t, newKey(), nostr.Event{Kind: KindGiftWrap, Tags: nostr.Tags{{"p", me.pk}}, Content: "arrived", CreatedAt: nostr.Now() - 3600})
	if err := direct.Deliver(ctx, &arrived); err != nil {
		t.Fatal(err)
	}
	if got := on(h, KindGiftWrap); !slices.Equal(got, []string{"arrived", "kept"}) {
		t.Fatalf("mail: %v", got)
	}
	if got := on(local, KindGiftWrap); !slices.Equal(got, []string{"kept"}) {
		t.Fatalf("mail on this relay: %v", got)
	}
	// Deleting reaches only this relay: no one can delete a wrap elsewhere
	if err := h.DeleteEvent(ctx, &mine); err != nil {
		t.Fatal(err)
	}
	if got := on(local, KindGiftWrap); len(got) != 0 {
		t.Fatalf("after deleting, on this relay: %v", got)
	}
	if got := on(direct, KindGiftWrap); !slices.Equal(got, []string{"arrived", "kept"}) {
		t.Fatalf("after deleting, on the public relay: %v", got)
	}

	// Owners are this relay's; with no relay here, everyone is
	if !h.IsOwner(me.pk) || h.IsOwner(other.pk) {
		t.Error("owners with this relay")
	}
	phone := NewPublicHome(nil, []string{dead}, signerFn)
	defer phone.Close()
	if !phone.IsOwner(other.pk) {
		t.Error("owners on a phone")
	}
	// With no relay managing, it's an error naming them
	if err := phone.ReplaceEvent(ctx, &v1); err == nil || !strings.Contains(err.Error(), dead) {
		t.Errorf("every relay down: %v", err)
	}
	if err := NewPublicHome(nil, nil, signerFn).ReplaceEvent(ctx, &v1); err == nil || !strings.Contains(err.Error(), "no public relays") {
		t.Errorf("no relays: %v", err)
	}
}

func TestCleanPublicLists(t *testing.T) {
	relays, servers, err := CleanPublicLists([]string{" wss://nos.lol/ ", "", "wss://nos.lol", "ws://127.0.0.1:7000"}, []string{"https://blossom.primal.net/"})
	if err != nil || !slices.Equal(relays, []string{"wss://nos.lol", "ws://127.0.0.1:7000"}) || !slices.Equal(servers, []string{"https://blossom.primal.net"}) {
		t.Fatalf("clean: %v %v %v", relays, servers, err)
	}
	if relays, servers, err := CleanPublicLists(nil, []string{" "}); err != nil || relays != nil || servers != nil {
		t.Errorf("empty means the defaults: %v %v %v", relays, servers, err)
	}
	if _, _, err := CleanPublicLists([]string{"https://nos.lol"}, nil); err == nil || !strings.Contains(err.Error(), "relay's address") {
		t.Errorf("an https relay: %v", err)
	}
	if _, _, err := CleanPublicLists(nil, []string{"wss://nos.lol"}); err == nil || !strings.Contains(err.Error(), "file server") {
		t.Errorf("a wss file server: %v", err)
	}
}

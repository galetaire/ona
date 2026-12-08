package ona

// How long saving and sending take when relays behave like the public ones:
// no sign-in asked for, and one of them slow.

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fiatjaf/khatru"
	"github.com/nbd-wtf/go-nostr"

	"github.com/galetaire/ona/packages/ona-relay/relay"
)

// publicRelay: a relay that takes anything and never asks anyone to sign in,
// as nos.lol does, answering each write after delay.
func publicRelay(t *testing.T, delay time.Duration) (string, relay.MemoryStore) {
	t.Helper()
	r := khatru.NewRelay()
	store := relay.NewMemoryStore()
	r.RejectEvent = append(r.RejectEvent, func(ctx context.Context, ev *nostr.Event) (bool, string) {
		time.Sleep(delay)
		return false, ""
	})
	relay.AttachStore(r, store)
	server := httptest.NewServer(r)
	t.Cleanup(server.Close)
	return "ws" + strings.TrimPrefix(server.URL, "http"), store
}

func storedOn(store relay.MemoryStore, id string) bool {
	ch, err := store.QueryEvents(context.Background(), nostr.Filter{IDs: []string{id}})
	if err != nil {
		return false
	}
	for range ch {
		return true
	}
	return false
}

// A draft saved to public relays takes as long as the fastest one, not the
// slowest, and the slow one still gets it.
func TestPublicHomeIsAsFastAsTheFastestRelay(t *testing.T) {
	ctx := context.Background()
	me := newKey()
	signer := signerFor(t, me)
	fast1, _ := publicRelay(t, 0)
	fast2, _ := publicRelay(t, 0)
	slow, slowStore := publicRelay(t, 4*time.Second)
	h := NewPublicHome(nil, []string{fast1, fast2, slow}, func() Signer { return signer })
	defer h.Close()

	for i := range 2 {
		ev := signed(t, me, nostr.Event{Kind: kindDraft, Tags: nostr.Tags{{"d", "speed"}}, Content: "draft", CreatedAt: nostr.Now() + nostr.Timestamp(i)})
		start := time.Now()
		if err := h.ReplaceEvent(ctx, &ev); err != nil {
			t.Fatal(err)
		}
		took := time.Since(start)
		t.Logf("save %d: %v", i+1, took.Round(time.Millisecond))
		if took > time.Second {
			t.Fatalf("save %d took %v: it waited for the slow relay or for a sign-in no one asked for", i+1, took.Round(time.Millisecond))
		}
		deadline := time.Now().Add(8 * time.Second)
		for !storedOn(slowStore, ev.ID) {
			if time.Now().After(deadline) {
				t.Fatalf("save %d never reached the slow relay", i+1)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}

// Reading from a relay that asks for a sign-in only when you read (as Ona's
// relay does) still works without waiting for a challenge up front.
func TestRelayHomeSignsInWhenAsked(t *testing.T) {
	ctx := context.Background()
	me := newKey()
	signer := signerFor(t, me)
	own := startOna(t, 0, me.pk)
	h := NewRelayHome(own.url, func() Signer { return signer })
	defer h.Close()
	ev := signed(t, me, nostr.Event{Kind: kindDraft, Tags: nostr.Tags{{"d", "x"}}, Content: "draft"})
	if err := h.ReplaceEvent(ctx, &ev); err != nil {
		t.Fatal(err)
	}
	ch, err := h.QueryEvents(ctx, nostr.Filter{Kinds: []int{kindDraft}, Authors: []string{me.pk}})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for range ch {
		n++
	}
	if n != 1 {
		t.Fatalf("read %d drafts back, want 1", n)
	}
}

// Typing a long message saves the draft many times, and each save asks Clau
// twice. On your relay, those requests and Clau's answers all come from one
// address (the Umbrel's proxy, or Castell's), which the relay's limit for
// strangers (60 at once, then 10 a minute) would throttle within a minute.
func TestBunkerKeepsUpWithManySaves(t *testing.T) {
	user := newKey()
	relayURL := startRelay(t, user.pk)
	startFakeClau(t, relayURL, user, "s3cret")
	signer, err := ConnectBunker(context.Background(), t.TempDir(), "bunker://"+user.pk+"?relay="+relayURL+"&secret=s3cret", nil)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	for i := range 40 {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if _, err := signer.Encrypt(ctx, user.pk, "draft"); err != nil {
			cancel()
			t.Fatalf("save %d, encrypting: %v", i+1, err)
		}
		ev := nostr.Event{Kind: kindDraft, CreatedAt: nostr.Now(), Tags: nostr.Tags{{"d", "x"}}}
		err := signer.Sign(ctx, &ev)
		cancel()
		if err != nil {
			t.Fatalf("save %d, signing: %v", i+1, err)
		}
	}
	t.Logf("40 saves' requests to Clau: %v", time.Since(start).Round(time.Millisecond))
}

// A relay that refuses a request to the signer gets its reason shown at
// once, not after waiting for an answer that can't come.
func TestBunkerSaysWhenTheRelayRefuses(t *testing.T) {
	user := newKey()
	relayURL := startRelay(t, user.pk)
	// Requests to a signer this relay doesn't keep traffic for are refused
	b, err := NewBunker(newKey().sk, newKey().pk, []string{relayURL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := time.Now()
	_, err = b.Call(ctx, "ping")
	if err == nil || !strings.Contains(err.Error(), "blocked") || time.Since(start) > 3*time.Second {
		t.Fatalf("after %v: %v", time.Since(start).Round(time.Millisecond), err)
	}
}

// slowEncrypt: a signer that takes a while to encrypt, as Clau does over
// the network; a save asks it to encrypt and then sign, a delete only to sign.
type slowEncrypt struct {
	Signer
	wait time.Duration
}

func (s slowEncrypt) Encrypt(ctx context.Context, to, text string) (string, error) {
	time.Sleep(s.wait)
	return s.Signer.Encrypt(ctx, to, text)
}

// Discarding a draft while a save of it is still on its way: the save
// landing afterwards doesn't bring it back.
func TestDraftDeletedWhileSaving(t *testing.T) {
	ctx := context.Background()
	me := newKey()
	signer := slowEncrypt{signerFor(t, me), time.Second}
	public, _ := publicRelay(t, 0)
	home := NewPublicHome(nil, []string{public}, func() Signer { return signer })
	defer home.Close()
	in, err := NewInbox(t.TempDir(), mapLookup(nil), home, "")
	if err != nil {
		t.Fatal(err)
	}
	in.UseSigner(signer)
	d, err := in.SaveDraft(ctx, Draft{To: "pal", Text: "first"})
	if err != nil {
		t.Fatal(err)
	}
	saved := make(chan error, 1)
	go func() {
		_, err := in.SaveDraft(ctx, Draft{ID: d.ID, To: "pal", Text: "first, then more"})
		saved <- err
	}()
	time.Sleep(200 * time.Millisecond)
	if err := in.DeleteDraft(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if err := <-saved; err != nil {
		t.Fatal(err)
	}
	if n := len(in.Status().Drafts); n != 0 {
		t.Fatalf("%d drafts listed after discarding", n)
	}
}

// Connecting Clau with a new link tells whoever asked (the Umbrel, which
// then forgets a secret key it kept).
func TestOnClauConnected(t *testing.T) {
	user := newKey()
	relayURL := startRelay(t, user.pk)
	startFakeClau(t, relayURL, user, "s3cret")
	here := startOna(t, 0, user.pk)
	in, err := NewInbox(t.TempDir(), mapLookup(nil), here.home(), here.url)
	if err != nil {
		t.Fatal(err)
	}
	called := make(chan struct{}, 1)
	in.OnClauConnected(func() { called <- struct{}{} })
	if err := in.Connect("bunker://" + user.pk + "?relay=" + relayURL + "&secret=s3cret"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-called:
	case <-time.After(10 * time.Second):
		t.Fatalf("not told; status: %+v", in.Status().ConnectErr)
	}
	if s := in.Signer(); s == nil || s.PublicKey() != user.pk {
		t.Fatal("not signing with Clau")
	}
}

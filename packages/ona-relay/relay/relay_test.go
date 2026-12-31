package relay

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fiatjaf/khatru"
	"github.com/nbd-wtf/go-nostr"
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
		{"the owner's draft", signed(t, owner, nostr.Event{Kind: kindDraft, Tags: nostr.Tags{{"d", "abcdef12"}}, Content: "sealed"}), ""},
		{"someone else's draft", signed(t, other, nostr.Event{Kind: kindDraft, Tags: nostr.Tags{{"d", "abcdef12"}}}), "blocked:"},
		{"the owner's Ona state", signed(t, owner, nostr.Event{Kind: kindAppData, Tags: nostr.Tags{{"d", "ona/state"}}, Content: "sealed"}), ""},
		{"the owner's other app data", signed(t, owner, nostr.Event{Kind: kindAppData, Tags: nostr.Tags{{"d", "someapp/settings"}}}), "blocked:"},
		{"someone else's Ona state", signed(t, other, nostr.Event{Kind: kindAppData, Tags: nostr.Tags{{"d", "ona/state"}}}), "blocked:"},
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
		{"own drafts, signed in", owner.pk, nostr.Filter{Kinds: []int{kindDraft}, Authors: []string{owner.pk}}, ""},
		{"drafts, not signed in", "", nostr.Filter{Kinds: []int{kindDraft}, Authors: []string{owner.pk}}, "auth-required:"},
		{"someone else's drafts", other.pk, nostr.Filter{Kinds: []int{kindDraft}, Authors: []string{owner.pk}}, "restricted:"},
		{"drafts by anyone", owner.pk, nostr.Filter{Kinds: []int{kindDraft}}, "restricted:"},
		{"own app data, signed in", owner.pk, nostr.Filter{Kinds: []int{kindAppData}, Authors: []string{owner.pk}}, ""},
		{"app data, not signed in", "", nostr.Filter{Kinds: []int{kindAppData}, Authors: []string{owner.pk}}, "auth-required:"},
		{"someone else's app data", other.pk, nostr.Filter{Kinds: []int{kindAppData}, Authors: []string{owner.pk}}, "restricted:"},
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

// ---------- a real relay, through go-nostr's client ----------

func startRelay(t *testing.T, owners ...string) string {
	t.Helper()
	relay := Build("", NewRules(owners, 0), nil)
	AttachStore(relay, NewMemoryStore())
	server := httptest.NewServer(relay)
	t.Cleanup(server.Close)
	return "ws" + strings.TrimPrefix(server.URL, "http")
}

// connect opens a client, signed in as `as` unless it's nil.
func connect(t *testing.T, url string, as *key) *client {
	t.Helper()
	c := dial(t, url)
	if as != nil {
		c.signIn(*as)
	}
	return c
}

func TestRelayEndToEnd(t *testing.T) {
	owner, stranger := newKey(), newKey()
	url := startRelay(t, owner.pk)

	// Anyone may deliver a wrap for the owner, without signing in
	sender := connect(t, url, nil)
	wrap := wrapFor(t, owner.pk)
	if err := sender.publish(wrap); err != nil {
		t.Fatalf("publishing a wrap for the owner: %v", err)
	}
	// But not for anyone else, nor anything else
	if err := sender.publish(wrapFor(t, stranger.pk)); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("a wrap for a stranger: got %v, want blocked", err)
	}
	if err := sender.publish(signed(t, stranger, nostr.Event{Kind: 1, Content: "spam"})); err == nil {
		t.Fatal("a kind 1 note was accepted")
	}

	filter := nostr.Filter{Kinds: []int{kindGiftWrap}, Tags: nostr.TagMap{"p": {owner.pk}}}

	// Not signed in: CLOSED with auth-required, so clients know to sign in
	if events, reason := sender.query(filter); len(events) != 0 || !strings.HasPrefix(reason, "auth-required:") {
		t.Fatalf("not signed in: got %d events, reason %q", len(events), reason)
	}
	// Signed in as someone else: restricted
	snoop := connect(t, url, &stranger)
	if events, reason := snoop.query(filter); len(events) != 0 || !strings.HasPrefix(reason, "restricted:") {
		t.Fatalf("signed in as a stranger: got %d events, reason %q", len(events), reason)
	}
	// Signed in as the owner: the wrap
	me := connect(t, url, &owner)
	events, reason := me.query(filter)
	if reason != "" || len(events) != 1 || events[0].ID != wrap.ID {
		t.Fatalf("the owner: got %d events, reason %q", len(events), reason)
	}
}

// limit: 0 subscriptions skip khatru's filter check; new wraps still only go
// to their signed-in recipient.
func TestLiveWrapsOnlyReachTheirRecipient(t *testing.T) {
	owner := newKey()
	url := startRelay(t, owner.pk)
	live := nostr.Filter{Kinds: []int{kindGiftWrap}, Tags: nostr.TagMap{"p": {owner.pk}}, LimitZero: true}

	snooper := connect(t, url, nil)
	snoopSub := snooper.subscribe(live)
	me := connect(t, url, &owner)
	mySub := me.subscribe(live)
	time.Sleep(200 * time.Millisecond)

	wrap := wrapFor(t, owner.pk)
	if err := connect(t, url, nil).publish(wrap); err != nil {
		t.Fatal(err)
	}
	if ev, got := me.event(mySub, 5*time.Second); !got || ev.ID != wrap.ID {
		t.Fatalf("the owner didn't get the new wrap (got %v)", got)
	}
	if ev, got := snooper.event(snoopSub, 500*time.Millisecond); got {
		t.Fatalf("a client that never signed in got wrap %s", ev.ID)
	}
}

var _ = khatru.GetAuthed

// The relay's address: a page for browsers, a line of text for the rest,
// the relay's document for Nostr apps, and serve's answers (files) first.
func TestFrontPage(t *testing.T) {
	server := httptest.NewServer(Build("", NewRules([]string{newKey().pk}, 0), func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/file" {
			return false
		}
		io.WriteString(w, "a file")
		return true
	}))
	defer server.Close()
	browser := "text/html,application/xhtml+xml,*/*;q=0.8"
	const line = "Ona inbox: a Nostr relay for private mail (NIP-17). Connect with a Nostr client.\n"
	for _, c := range []struct{ path, accept, kind, has string }{
		{"/", browser, "text/html; charset=utf-8", "<p>A Nostr relay for private mail (NIP-17).</p>"},
		{"/", "", "text/plain; charset=utf-8", line},
		{"/", "*/*", "text/plain; charset=utf-8", line},
		{"/other", browser, "text/plain; charset=utf-8", line},
		{"/", "application/nostr+json", "application/nostr+json", `"name":"Ona inbox"`},
		{"/file", browser, "text/plain; charset=utf-8", "a file"},
	} {
		req, _ := http.NewRequest("GET", server.URL+c.path, nil)
		if c.accept != "" {
			req.Header.Set("Accept", c.accept)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || res.Header.Get("Content-Type") != c.kind || !strings.Contains(string(body), c.has) {
			t.Errorf("%s for %q: %d %q %.120q", c.path, c.accept, res.StatusCode, res.Header.Get("Content-Type"), body)
		}
		if policy := res.Header.Get("Content-Security-Policy"); (c.kind == "text/html; charset=utf-8") != strings.HasPrefix(policy, "default-src 'none'") {
			t.Errorf("%s for %q: policy %q", c.path, c.accept, policy)
		}
	}
}

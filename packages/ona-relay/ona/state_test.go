package ona

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nbd-wtf/go-nostr"
)

// countingSigner counts the signer's work, as each is a Clau request.
type countingSigner struct {
	Signer
	calls atomic.Int64
}

func (c *countingSigner) Sign(ctx context.Context, ev *nostr.Event) error {
	c.calls.Add(1)
	return c.Signer.Sign(ctx, ev)
}

func (c *countingSigner) Encrypt(ctx context.Context, peer, text string) (string, error) {
	c.calls.Add(1)
	return c.Signer.Encrypt(ctx, peer, text)
}

func TestStateEntries(t *testing.T) {
	s := inboxState{Address: "hi@belikebill", Contacts: map[string]string{strings.Repeat("a", 64): "friend"},
		Accepted: map[string]int64{strings.Repeat("b", 64): 5}, Blocked: map[string]int64{strings.Repeat("c", 64): 6},
		Marks: map[string]Mark{strings.Repeat("d", 64): {Folder: "archive", At: 7, Read: true, Starred: true}},
		Extra: map[string]string{"x:future": `{"a":1}`}}
	flat := flatten(s)
	back := unflatten(flat, nil)
	if back.Address != s.Address || back.Contacts[strings.Repeat("a", 64)] != "friend" || back.Accepted[strings.Repeat("b", 64)] != 5 ||
		back.Blocked[strings.Repeat("c", 64)] != 6 || back.Marks[strings.Repeat("d", 64)] != s.Marks[strings.Repeat("d", 64)] ||
		back.Extra["x:future"] != `{"a":1}` {
		t.Fatalf("round trip: %+v", back)
	}
	// Entries that make no sense are kept aside, not taken in
	odd := unflatten(map[string]string{"m:nothex": `["",0,1]`, "m:" + strings.Repeat("e", 64): `["spam",0,0]`}, nil)
	if len(odd.Marks) != 0 || len(odd.Extra) != 2 {
		t.Errorf("odd entries: %+v", odd)
	}
	// An entry's wire form
	var e stateEntry
	if err := json.Unmarshal([]byte(`[12, {"b":1, "a":2}]`), &e); err != nil || e.T != 12 || !e.Has || e.V != `{"a":2,"b":1}` {
		t.Errorf("entry: %+v %v", e, err)
	}
	if b, _ := json.Marshal(stateEntry{T: 3}); string(b) != "[3]" {
		t.Errorf("a deletion: %s", b)
	}
	// The newer change wins; at the same time, a value, then the larger one
	for _, c := range []struct {
		e     stateEntry
		t     int64
		v     string
		has   bool
		newer bool
	}{
		{stateEntry{T: 2, V: "1", Has: true}, 1, "2", true, true},
		{stateEntry{T: 1, V: "2", Has: true}, 2, "1", true, false},
		{stateEntry{T: 2}, 1, "1", true, true},
		{stateEntry{T: 2}, 2, "1", true, false},
		{stateEntry{T: 2, V: "1", Has: true}, 2, "", false, true},
		{stateEntry{T: 2, V: "2", Has: true}, 2, "1", true, true},
		{stateEntry{T: 2, V: "1", Has: true}, 2, "2", true, false},
	} {
		if got := newer(c.e, c.t, c.v, c.has); got != c.newer {
			t.Errorf("newer(%+v, %d, %q, %v) = %v", c.e, c.t, c.v, c.has, got)
		}
	}
}

func TestStateSync(t *testing.T) {
	ctx := context.Background()
	me, friend, stranger := newKey(), newKey(), newKey()
	here := startOna(t, 0, me.pk)
	lookup := mapLookup(map[string][]string{
		"_nostr.mine":   {"v=nostr1;pk=" + me.pk + ";inbox=" + here.url},
		"_nostr.friend": {"v=nostr1;pk=" + friend.pk},
	}, func(a *TXTAnswer) {})
	open := func(dir string) (*Inbox, *countingSigner) {
		in, err := NewInbox(dir, lookup, here.home(), here.url)
		if err != nil {
			t.Fatal(err)
		}
		signer := &countingSigner{Signer: signerFor(t, me)}
		in.UseSigner(signer)
		return in, signer
	}
	dirA, dirB := t.TempDir(), t.TempDir()
	a, aSigner := open(dirA) // the Umbrel
	b, _ := open(dirB)       // the phone
	var ids []string
	for _, text := range []string{"one", "two", "three"} {
		rumor := NewRumor(friend.pk, []Recipient{{PubKey: me.pk}}, text, "", "")
		wrap, err := SealAndWrap(ctx, signerFor(t, friend), rumor, me.pk, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := here.home().Deliver(ctx, &wrap); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, rumor.ID)
	}
	one, two, three := ids[0], ids[1], ids[2]
	waitRefresh(t, a, false)
	waitRefresh(t, b, false)
	// Nothing to share yet: no work for Clau
	if n := aSigner.calls.Load(); n != 0 {
		t.Errorf("an empty state cost %d signer calls", n)
	}

	// Changes on one device show on the other
	str, yes, no := func(s string) *string { return &s }, true, false
	if _, err := a.SetAddress(ctx, "mine"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.NameContact(ctx, friend.pk, "friend"); err != nil {
		t.Fatal(err)
	}
	if err := a.SetSignature("Ana\r\n**hola@galetaire**\n\n"); err != nil {
		t.Fatal(err)
	}
	if err := a.SetSignature(strings.Repeat("x", maxSignature+1)); err == nil {
		t.Error("a signature too long was kept")
	}
	for _, req := range []MarkRequest{
		{IDs: []string{one}, Folder: str("archive")},
		{IDs: []string{two}, Read: &yes},
		{IDs: []string{three}, Pinned: &yes},
	} {
		if err := a.Mark(req); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.Accept([]string{friend.pk}, true); err != nil {
		t.Fatal(err)
	}
	if err := a.Block([]string{stranger.pk}, true); err != nil {
		t.Fatal(err)
	}
	waitRefresh(t, a, false)
	s := waitRefresh(t, b, false)
	if s.Signature != "Ana\n**hola@galetaire**" {
		t.Errorf("the phone's signature: %q", s.Signature)
	}
	if s.Address != "mine" || s.Marks[one].Folder != "archive" || !s.Marks[two].Read || !s.Marks[three].Pinned {
		t.Fatalf("the phone's status: address %q, marks %+v", s.Address, s.Marks)
	}
	b.mu.Lock()
	_, accepted := b.state.Accepted[friend.pk]
	_, blocked := b.state.Blocked[stranger.pk]
	contact := b.state.Contacts[friend.pk]
	b.mu.Unlock()
	if !accepted || !blocked || contact != "friend" {
		t.Fatalf("the phone: accepted %v, blocked %v, contact %q", accepted, blocked, contact)
	}
	// Refreshing again, with nothing new, costs Clau nothing
	before := aSigner.calls.Load()
	waitRefresh(t, a, false)
	waitRefresh(t, a, false)
	if n := aSigner.calls.Load() - before; n != 0 {
		t.Errorf("a refresh with nothing new cost %d signer calls", n)
	}

	// Both change different things at once: both changes stay
	if err := a.Mark(MarkRequest{IDs: []string{three}, Starred: &yes}); err != nil {
		t.Fatal(err)
	}
	if err := b.Mark(MarkRequest{IDs: []string{two}, Read: &no}); err != nil {
		t.Fatal(err)
	}
	if err := b.Accept([]string{friend.pk}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := b.NameContact(ctx, friend.pk, ""); err != nil {
		t.Fatal(err)
	}
	for _, in := range []*Inbox{a, b, a, b} {
		waitRefresh(t, in, false)
	}
	for name, in := range map[string]*Inbox{"umbrel": a, "phone": b} {
		in.mu.Lock()
		marks := maps2(in.state.Marks)
		_, accepted := in.state.Accepted[friend.pk]
		contact := in.state.Contacts[friend.pk]
		in.mu.Unlock()
		if !marks[three].Starred || marks[two] != (Mark{}) || marks[one].Folder != "archive" || accepted || contact != "" {
			t.Errorf("%s: marks %+v, accepted %v, contact %q", name, marks, accepted, contact)
		}
	}

	// Emptying the trash on one deletes the message on the other
	if err := b.Mark(MarkRequest{IDs: []string{three}, Folder: str("trash")}); err != nil {
		t.Fatal(err)
	}
	waitRefresh(t, b, false)
	waitRefresh(t, a, false)
	if n, err := a.EmptyTrash(ctx); err != nil || n != 1 {
		t.Fatalf("empty trash: %d, %v", n, err)
	}
	waitRefresh(t, a, false)
	s = waitRefresh(t, b, false)
	for _, m := range s.Messages {
		if m.ID == three {
			t.Error("the phone still shows the message deleted on the Umbrel")
		}
	}
	b.mu.Lock()
	mark := b.state.Marks[three]
	b.mu.Unlock()
	if mark.Folder != "deleted" {
		t.Errorf("the phone's mark: %+v", mark)
	}

	// What syncs is kept on disk: reopened, the phone has it all and writes nothing
	b2, b2Signer := open(dirB)
	s = waitRefresh(t, b2, false)
	if s.Address != "mine" || s.Marks[two].Read || s.Marks[one].Folder != "archive" || len(s.Messages) != 2 {
		t.Errorf("reopened: %+v", s.Marks)
	}
	if n := b2Signer.calls.Load(); n != 0 {
		t.Errorf("reopening cost %d signer calls", n)
	}

	// A large state is split into shards that fit, and the old one is blanked
	a.mu.Lock()
	for i := 0; i < 600; i++ {
		id := make([]byte, 32)
		rand.Read(id)
		a.state.Marks[hex.EncodeToString(id)] = Mark{Read: true}
	}
	a.saveState()
	a.mu.Unlock()
	waitRefresh(t, a, false)
	ch, err := here.db.QueryEvents(ctx, nostr.Filter{Kinds: []int{kindAppData}, Authors: []string{me.pk}})
	if err != nil {
		t.Fatal(err)
	}
	shards, blank := 0, 0
	for ev := range ch {
		switch d := ev.Tags.GetD(); {
		case ev.Content == "":
			blank++
		case len(d) == len(stateD)+2:
			shards++
			plain, err := signerFor(t, me).Decrypt(ctx, me.pk, ev.Content)
			if err != nil || len(plain) > maxStateShard {
				t.Errorf("shard %s: %d bytes, %v", d, len(plain), err)
			}
		default:
			t.Errorf("an unexpected shard %s", d)
		}
	}
	if shards != 16 || blank != 1 {
		t.Errorf("%d shards and %d blank, want 16 and the old single one", shards, blank)
	}
	waitRefresh(t, b, false)
	b.mu.Lock()
	n := len(b.state.Marks)
	b.mu.Unlock()
	if n < 600 {
		t.Errorf("the phone has %d marks", n)
	}
}

func maps2[K comparable, V any](m map[K]V) map[K]V {
	out := make(map[K]V, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

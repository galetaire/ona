package ona

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// names: records that can change, and a network that can go away
type testNames struct {
	mu      sync.Mutex
	records map[string][]string
	down    bool // lookups fail at once
	stuck   bool // lookups never end
}

func (n *testNames) lookup(ctx context.Context, owner string) (TXTAnswer, error) {
	n.mu.Lock()
	values, down, stuck := n.records[owner], n.down, n.stuck
	n.mu.Unlock()
	if stuck {
		<-ctx.Done()
		return TXTAnswer{}, ctx.Err()
	}
	if down {
		return TXTAnswer{}, errors.New("no current proof")
	}
	return TXTAnswer{Values: values, Authenticated: true, RCode: "NOERROR"}, nil
}

func (n *testNames) set(f func()) {
	n.mu.Lock()
	defer n.mu.Unlock()
	f()
}

// eventually: ok becomes true within a few seconds
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for start := time.Now(); time.Since(start) < 5*time.Second; time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Error(what)
}

// age makes every saved record this old
func age(in *Inbox, by time.Duration) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.loadSaved()
	for k, s := range in.saved {
		s.At = time.Now().Add(-by).Unix()
		in.saved[k] = s
	}
}

// Opening Ona again without a network that answers: your name still works,
// your relays are read, and mail goes to people checked today.
func TestSavedNames(t *testing.T) {
	ctx := context.Background()
	me, alice, eve := newKey(), newKey(), newKey()
	here, other, alices := startOna(t, 0, me.pk), startOna(t, 0, me.pk), startOna(t, 0, alice.pk)
	names := &testNames{records: map[string][]string{
		"_nostr.mine":       {"v=nostr1;pk=" + me.pk + ";inbox=" + here.url + "," + other.url},
		"alice._nostr.test": {"v=nostr1;pk=" + alice.pk + ";inbox=" + alices.url},
	}}
	dir := t.TempDir()
	open := func() *Inbox {
		t.Helper()
		in, err := NewInbox(dir, names.lookup, here.home(), here.url)
		if err != nil {
			t.Fatal(err)
		}
		in.UseSigner(signerFor(t, me))
		return in
	}
	in := open()
	if _, err := in.SetAddress(ctx, "mine"); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Send(ctx, SendRequest{To: "alice@test", Text: "hello"}); err != nil {
		t.Fatal(err)
	}

	for _, how := range []string{"down", "stuck"} {
		names.set(func() { names.down, names.stuck = how == "down", how == "stuck" })
		in = open()
		start := time.Now()
		s := waitRefresh(t, in, true)
		if s.AddressOK == nil || !*s.AddressOK || s.AddressWhy != "" || s.Relays != [2]int{1, 1} {
			t.Errorf("%s: address ok %v (%s), relays %v", how, s.AddressOK, s.AddressWhy, s.Relays)
		}
		if _, err := in.Send(ctx, SendRequest{To: "Alice@Test", Text: "again"}); err != nil {
			t.Errorf("%s: to someone checked today: %v", how, err)
		}
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("%s: took %s", how, took)
		}
	}
	names.set(func() { names.down, names.stuck = true, false })

	// A new name has to be looked up, and the error is one people can read
	_, err := in.Send(ctx, SendRequest{To: "bob@test", Text: "hi"})
	if err == nil || !strings.Contains(err.Error(), "bob@test") || strings.Contains(err.Error(), "proof") {
		t.Errorf("to a new name: %v", err)
	}
	// So does one last checked over a day ago; your own name doesn't
	age(in, savedFor+time.Minute)
	if _, err := in.Send(ctx, SendRequest{To: "alice@test", Text: "later"}); err == nil || !strings.Contains(err.Error(), "alice@test") {
		t.Errorf("to a name checked two days ago: %v", err)
	}
	if _, err := in.ownName(ctx, me.pk); err != nil {
		t.Errorf("my name: %v", err)
	}

	// What a lookup finds comes first: alice's new key is used, then no
	// longer her old one
	names.set(func() {
		names.down = false
		names.records["alice._nostr.test"] = []string{"v=nostr1;pk=" + eve.pk + ";inbox=" + alices.url}
	})
	if r, err := in.findRecipient(ctx, "alice@test"); err != nil || r.pubkey != eve.pk {
		t.Errorf("alice's new key: %+v %v", r, err)
	}
	names.set(func() { names.records["alice._nostr.test"] = nil })
	if r, err := in.findRecipient(ctx, "alice@test"); err == nil {
		t.Errorf("alice's name has no key now: %+v", r)
	}
	names.set(func() { names.down = true })
	if r, err := in.findRecipient(ctx, "alice@test"); err == nil {
		t.Errorf("the removed record came back: %+v", r)
	}
}

// Your name is checked again in the background: what that finds counts
func TestOwnNameRechecked(t *testing.T) {
	ctx := context.Background()
	me, eve := newKey(), newKey()
	here, other := startOna(t, 0, me.pk), startOna(t, 0, me.pk)
	mine := "v=nostr1;pk=" + me.pk + ";inbox=" + here.url
	names := &testNames{records: map[string][]string{"_nostr.mine": {mine}}}
	in, err := NewInbox(t.TempDir(), names.lookup, here.home(), here.url)
	if err != nil {
		t.Fatal(err)
	}
	in.UseSigner(signerFor(t, me))
	if _, err := in.SetAddress(ctx, "mine"); err != nil {
		t.Fatal(err)
	}

	// A relay added to the record is read without waiting for the next time
	names.set(func() { names.records["_nostr.mine"] = []string{mine + "," + other.url} })
	waitRefresh(t, in, true)
	eventually(t, "the new relay wasn't read", func() bool { return in.Status().Relays == [2]int{1, 1} })

	// On a new device with no network yet: no error meanwhile, and it
	// recovers by itself
	in.mu.Lock()
	in.saved, in.selfCheck = map[string]savedName{}, nil
	in.mu.Unlock()
	names.set(func() { names.down = true })
	eventually(t, "still checking", func() bool { in.mu.Lock(); defer in.mu.Unlock(); return !in.rechecking && !in.refreshing })
	if s := waitRefresh(t, in, true); s.AddressOK != nil || s.AddressWhy != "" {
		t.Errorf("not checked yet: %v %q", s.AddressOK, s.AddressWhy)
	}
	names.set(func() { names.down = false })
	eventually(t, "the name wasn't checked again", func() bool { ok := in.Status().AddressOK; return ok != nil && *ok })

	// The record names another key: that's an error, and nothing is sent
	eventually(t, "still checking", func() bool { in.mu.Lock(); defer in.mu.Unlock(); return !in.rechecking && !in.refreshing })
	names.set(func() { names.records["_nostr.mine"] = []string{"v=nostr1;pk=" + eve.pk} })
	waitRefresh(t, in, true)
	eventually(t, "the other key wasn't noticed", func() bool { ok := in.Status().AddressOK; return ok != nil && !*ok })
	if _, err := in.ownName(ctx, me.pk); err == nil || !strings.Contains(err.Error(), "another key") {
		t.Errorf("sending from it: %v", err)
	}
	// A lookup that fails after that doesn't hide it
	names.set(func() { names.down = true })
	if s := waitRefresh(t, in, true); s.AddressOK == nil || *s.AddressOK {
		t.Errorf("after a failed lookup: %v", s.AddressOK)
	}
	if _, err := in.ownName(ctx, me.pk); err == nil {
		t.Error("sent from a name that's another key's, as the network went")
	}
}

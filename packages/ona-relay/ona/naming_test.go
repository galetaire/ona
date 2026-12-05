package ona

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fiatjaf/khatru"
	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"

	"github.com/galetaire/ona/packages/ona-relay/relay"
)

// startPlainRelay: a relay that keeps anything, like the public ones
// profiles are found on.
func startPlainRelay(t *testing.T) string {
	t.Helper()
	r := khatru.NewRelay()
	relay.AttachStore(r, relay.NewMemoryStore())
	server := httptest.NewServer(r)
	t.Cleanup(server.Close)
	return "ws" + strings.TrimPrefix(server.URL, "http")
}

// Senders named without being asked: from the address in an Ona message,
// or from a profile's NIP-05, each confirmed by the address's record.
func TestNaming(t *testing.T) {
	ctx := context.Background()
	me, alice, bob, eve, carol, dave := newKey(), newKey(), newKey(), newKey(), newKey(), newKey()
	here := startOna(t, 0, me.pk)
	alicesRelay := startOna(t, 0, alice.pk)
	profiles := startPlainRelay(t)
	ProfileRelays = []string{profiles}
	t.Cleanup(func() { ProfileRelays = nil })

	records := map[string][]string{
		"_nostr.mine":          {"v=nostr1;pk=" + me.pk + ";inbox=" + here.url},
		"alice._nostr.test":    {"v=nostr1;pk=" + alice.pk + ";inbox=" + alicesRelay.url},
		"bob._nostr.test":      {"v=nostr1;pk=" + bob.pk},
		"carol._nostr.test":    {"v=nostr1;pk=" + alice.pk}, // not carol's key
		"dave._nostr.test":     {"v=nostr1;pk=" + dave.pk},
		"davesnew._nostr.test": {"v=nostr1;pk=" + dave.pk},
	}
	var mu sync.Mutex
	asked := map[string]int{}
	down := false // the resolver can't be reached
	lookup := func(ctx context.Context, owner string) (TXTAnswer, error) {
		mu.Lock()
		defer mu.Unlock()
		asked[owner]++
		if down {
			return TXTAnswer{}, errors.New("no answer")
		}
		return TXTAnswer{Values: records[owner], Authenticated: true, RCode: "NOERROR"}, nil
	}
	setRecord := func(owner string, values ...string) {
		mu.Lock()
		defer mu.Unlock()
		records[owner] = values
	}
	timesAsked := func(owner string) int {
		mu.Lock()
		defer mu.Unlock()
		return asked[owner]
	}

	in, err := NewInbox(t.TempDir(), lookup, here.home(), here.url)
	if err != nil {
		t.Fatal(err)
	}
	in.UseSigner(signerFor(t, me))
	if _, err := in.SetAddress(ctx, "mine"); err != nil {
		t.Fatal(err)
	}
	// Dave was named by hand before
	if _, err := in.NameContact(ctx, dave.pk, "dave@test"); err != nil {
		t.Fatal(err)
	}

	// Each writes to me, Ona-style, with an address in the message or none
	write := func(from key, claim, text string) {
		t.Helper()
		rumor := NewRumor(from.pk, []Recipient{{PubKey: me.pk}}, text, "hi", "")
		rumor = withAddress(rumor, claim)
		wrap, err := SealAndWrap(ctx, signerFor(t, from), rumor, me.pk, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := here.home().Deliver(ctx, &wrap); err != nil {
			t.Fatal(err)
		}
	}
	write(alice, "alice@test", "from Ona")
	write(eve, "alice@test", "pretending to be alice") // alice's record names alice's key
	write(bob, "", "from another app")
	write(carol, "", "with a profile that isn't hers")
	write(dave, "davesnew@test", "from a new address")

	// Profiles: bob's names bob@test; carol's claims carol@test, whose record
	// names someone else
	profile := func(k key, nip05 string) {
		content, _ := json.Marshal(map[string]string{"name": "x", "nip05": nip05})
		ev := signed(t, k, nostr.Event{Kind: 0, Content: string(content)})
		if err := connect(t, profiles, nil).publish(ev); err != nil {
			t.Fatal(err)
		}
	}
	profile(bob, "bob@test")
	profile(carol, "carol@test")
	// A forged profile for eve, not signed by her: ignored
	forged := signed(t, newKey(), nostr.Event{Kind: 0, Content: `{"nip05":"alice@test"}`})
	forged.PubKey = eve.pk
	connect(t, profiles, nil).publish(forged)

	s := waitRefresh(t, in, false)
	want := map[string]string{alice.pk: "alice@test", bob.pk: "bob@test", dave.pk: "dave@test"}
	for pk, name := range want {
		if s.Contacts[pk] != name {
			t.Errorf("%s… is named %q, want %q", pk[:8], s.Contacts[pk], name)
		}
	}
	for _, pk := range []string{eve.pk, carol.pk} {
		if name := s.Contacts[pk]; name != "" {
			t.Errorf("%s… was named %q from a claim that isn't theirs", pk[:8], name)
		}
	}
	// Named isn't accepted: they're still in Requests
	if s.Known[alice.pk] || s.Known[bob.pk] {
		t.Error("naming a sender moved them out of Requests")
	}
	// Those without a name wait in Unverified, with why
	if len(s.Unverified) != 2 || !strings.Contains(s.Unverified[eve.pk], "names another key") || !strings.Contains(s.Unverified[carol.pk], "names another key") {
		t.Errorf("unverified: %v", s.Unverified)
	}

	// Each claim is tried once a day, not on every refresh
	before := timesAsked("alice._nostr.test")
	waitRefresh(t, in, false)
	if after := timesAsked("alice._nostr.test"); after != before {
		t.Errorf("alice@test was looked up again: %d times, then %d", before, after)
	}

	// What I send carries my address, so Ona on the other side can name me
	if _, err := in.Send(ctx, SendRequest{To: "alice@test", Subject: "back", Text: "hola alice"}); err != nil {
		t.Fatal(err)
	}
	got := readAs(t, alicesRelay.url, alice)
	if len(got) != 1 || got[0].claim != "mine" {
		t.Fatalf("alice got %+v", got)
	}
	npubOf := func(pk string) string { n, _ := nip19.EncodePublicKey(pk); return n }
	// Ona writes only to names: a key by the name it has, and not one without
	if _, err := in.Send(ctx, SendRequest{To: npubOf(alice.pk), Text: "by key"}); err != nil {
		t.Errorf("to alice's npub: %v", err)
	}
	if _, err := in.Send(ctx, SendRequest{To: npubOf(eve.pk), Text: "to a key"}); err == nil || !strings.Contains(err.Error(), "no Handshake name") {
		t.Errorf("to a key without a name: %v", err)
	}

	// A lookup that fails proves nothing: names are kept, and tried again soon
	recheckAll := func() {
		in.mu.Lock()
		for k, c := range in.checks {
			c.Next = 0
			in.checks[k] = c
		}
		in.mu.Unlock()
	}
	mu.Lock()
	down = true
	mu.Unlock()
	recheckAll()
	s = waitRefresh(t, in, false)
	if s.Contacts[alice.pk] != "alice@test" || s.Unverified[alice.pk] != "" || len(s.Unverified) != 2 {
		t.Errorf("while the resolver was down: contacts %v, unverified %v", s.Contacts, s.Unverified)
	}
	in.mu.Lock()
	soon := time.Until(time.Unix(in.checks[alice.pk].Next, 0))
	in.mu.Unlock()
	if soon > namingSoon {
		t.Errorf("alice is checked again in %v, want within %v", soon, namingSoon)
	}
	// And I can't send from a name Ona can't check
	if _, err := in.Send(ctx, SendRequest{To: "alice@test", Text: "x"}); err == nil || !strings.Contains(err.Error(), "couldn't check your address") {
		t.Errorf("sending while the resolver was down: %v", err)
	}
	mu.Lock()
	down = false
	mu.Unlock()

	// A name that stops naming its key stops counting: dave's mail goes to Unverified
	setRecord("dave._nostr.test", "v=nostr1;pk="+eve.pk)
	setRecord("davesnew._nostr.test")
	recheckAll()
	s = waitRefresh(t, in, false)
	if s.Contacts[dave.pk] != "" || !strings.Contains(s.Unverified[dave.pk], "dave@test names another key") {
		t.Errorf("after dave@test moved: contacts %v, unverified %v", s.Contacts, s.Unverified)
	}
	// Checking again by hand, once it names him again
	setRecord("davesnew._nostr.test", "v=nostr1;pk="+dave.pk)
	if err := in.Recheck([]string{dave.pk}); err != nil {
		t.Fatal(err)
	}
	s = waitRefresh(t, in, false)
	if s.Contacts[dave.pk] != "davesnew@test" || s.Unverified[dave.pk] != "" {
		t.Errorf("after checking dave again: contacts %v, unverified %v", s.Contacts, s.Unverified)
	}
	if _, ok := s.Unverified[dave.pk]; ok {
		t.Error("dave is still in Unverified")
	}

	// Without my own name, or with one that names another key, nothing goes out
	setRecord("_nostr.mine", "v=nostr1;pk="+alice.pk)
	if _, err := in.Send(ctx, SendRequest{To: "alice@test", Text: "x"}); err == nil || !strings.Contains(err.Error(), "names another key") {
		t.Errorf("from an address that names another key: %v", err)
	}
	if _, err := in.SetAddress(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Send(ctx, SendRequest{To: "alice@test", Text: "x"}); !errors.Is(err, errNoName) {
		t.Errorf("without an address: %v", err)
	}
}

package ona

import (
	"context"
	"net/http"
	"testing"

	"github.com/nbd-wtf/go-nostr"
)

// Forgetting someone: their conversations to Trash, their name and
// acceptance gone, and their old mail no longer counting for them.
func TestForget(t *testing.T) {
	ctx := context.Background()
	me, pal, other, pest := newKey(), newKey(), newKey(), newKey()
	here := startOna(t, 0, me.pk)
	lookup := mapLookup(map[string][]string{"_nostr.pal": {"v=nostr1;pk=" + pal.pk}})
	in, err := NewInbox(t.TempDir(), lookup, here.home(), here.url)
	if err != nil {
		t.Fatal(err)
	}
	in.UseSigner(signerFor(t, me))
	post := func(from key, at nostr.Timestamp, to ...key) nostr.Event {
		var rs []Recipient
		for _, k := range to {
			rs = append(rs, Recipient{PubKey: k.pk})
		}
		rumor := NewRumor(from.pk, rs, "hola", "plans", "")
		rumor.CreatedAt = at
		rumor.ID = rumor.GetID()
		wrap, err := SealAndWrap(ctx, signerFor(t, from), rumor, me.pk, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := connect(t, here.url, nil).publish(wrap); err != nil {
			t.Fatal(err)
		}
		return rumor
	}
	old := nostr.Now() - 100
	mine := post(me, old, pal)           // you wrote to pal
	theirs := post(pal, old+1, me)       // pal answered
	group := post(me, old+2, pal, other) // and a conversation with someone else too
	elsewhere := post(other, old+3, me)  // other's own conversation
	post(pest, old, me)                  // someone you'll block
	waitRefresh(t, in, false)
	if _, err := in.NameContact(ctx, pal.pk, "pal"); err != nil {
		t.Fatal(err)
	}
	if err := in.Accept([]string{pal.pk}, true); err != nil {
		t.Fatal(err)
	}
	if s := in.Status(); !s.Known[pal.pk] || s.Contacts[pal.pk] != "pal" {
		t.Fatalf("before: known %v, contacts %v", s.Known, s.Contacts)
	}

	if err := in.Block([]string{pest.pk}, true); err != nil {
		t.Fatal(err)
	}
	if err := in.Forget([]string{pest.pk}, nil, true); err == nil {
		t.Error("forgot someone blocked, which would forget the block too")
	}
	if err := in.Forget([]string{"nope"}, nil, true); err == nil {
		t.Error("forgot something that isn't a key")
	}

	ids := []string{mine.ID, theirs.ID, group.ID, "0000000000000000000000000000000000000000000000000000000000000000"}
	if err := in.Forget([]string{pal.pk}, ids, true); err != nil {
		t.Fatal(err)
	}
	check := func(s InboxStatus, when string) {
		t.Helper()
		if s.Known[pal.pk] || s.Contacts[pal.pk] != "" || s.Accepted[pal.pk] != 0 || s.Forgotten[pal.pk] == 0 {
			t.Fatalf("%s: known %v, contacts %v, accepted %v, forgotten %v", when, s.Known, s.Contacts, s.Accepted, s.Forgotten)
		}
		if _, waiting := s.Unverified[pal.pk]; waiting {
			t.Fatalf("%s: their old mail made them unverified: %v", when, s.Unverified)
		}
		for _, id := range []string{mine.ID, theirs.ID, group.ID} {
			if s.Marks[id].Folder != "trash" {
				t.Fatalf("%s: %s isn't in Trash: %v", when, id[:8], s.Marks)
			}
		}
		if s.Marks[elsewhere.ID].Folder != "" || !s.Known[other.pk] {
			t.Fatalf("%s: other's own conversation or other changed: %v %v", when, s.Marks, s.Known)
		}
	}
	check(in.Status(), "after forgetting")
	// A refresh doesn't name them again from their old mail, nor know them
	check(waitRefresh(t, in, false), "after a refresh")
	// Kept across a restart
	again, err := NewInbox(in.dataDir, lookup, here.home(), here.url)
	if err != nil {
		t.Fatal(err)
	}
	again.UseSigner(signerFor(t, me))
	check(waitRefresh(t, again, false), "after a restart")

	// If they write again, they're a stranger: Requests
	newer := post(pal, nostr.Now()+1, me)
	s := waitRefresh(t, again, false)
	if s.Known[pal.pk] || s.Marks[newer.ID].Folder != "" {
		t.Fatalf("new mail from someone forgotten: known %v, marks %v", s.Known, s.Marks)
	}

	// Undo: their old mail counts again
	if err := again.Forget([]string{pal.pk}, nil, false); err != nil {
		t.Fatal(err)
	}
	if s := again.Status(); !s.Known[pal.pk] || s.Forgotten[pal.pk] != 0 {
		t.Fatalf("after Undo: known %v, forgotten %v", s.Known, s.Forgotten)
	}

	// Through the API
	f := apiOf{again}
	xona := map[string]string{"X-Ona": "1"}
	if code, out := f.do("POST", "/api/inbox/forget", `{"keys": ["`+pal.pk+`"], "ids": ["`+mine.ID+`"], "forget": true}`, xona); code != http.StatusOK || out["forgotten"].(map[string]any)[pal.pk] == nil {
		t.Fatalf("forget: %d %v", code, out)
	}
	if code, _ := f.do("POST", "/api/inbox/forget", `{"keys": ["`+pal.pk+`"]}`, xona); code != http.StatusBadRequest {
		t.Fatalf("forget without saying true or false: %d", code)
	}
	if code, out := f.do("POST", "/api/inbox/forget", `{"keys": ["`+pest.pk+`"], "forget": true}`, xona); code != http.StatusBadRequest {
		t.Fatalf("forget someone blocked: %d %v", code, out)
	}
}

// The forgotten entry syncs between devices like the others.
func TestForgottenSyncs(t *testing.T) {
	k := newKey().pk
	s := unflatten(flatten(inboxState{Forgotten: map[string]int64{k: 42}}), nil)
	if s.Forgotten[k] != 42 || len(s.Extra) != 0 {
		t.Fatalf("round trip: %v, extra %v", s.Forgotten, s.Extra)
	}
}

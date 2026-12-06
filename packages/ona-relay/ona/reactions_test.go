package ona

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/nbd-wtf/go-nostr"
)

// Reactions between two Onas, each with its own relay, as wrapped rumors.
func TestReactions(t *testing.T) {
	ctx := context.Background()
	me, pal, stranger := newKey(), newKey(), newKey()
	here, theirs := startOna(t, 0, me.pk), startOna(t, 0, pal.pk)
	lookup := mapLookup(map[string][]string{
		"_nostr.mine": {"v=nostr1;pk=" + me.pk + ";inbox=" + here.url},
		"_nostr.pal":  {"v=nostr1;pk=" + pal.pk + ";inbox=" + theirs.url},
	})
	open := func(dir string, home ona, k key, address string) *Inbox {
		t.Helper()
		in, err := NewInbox(dir, lookup, home.home(), home.url)
		if err != nil {
			t.Fatal(err)
		}
		in.UseSigner(signerFor(t, k))
		if _, err := in.SetAddress(ctx, address); err != nil {
			t.Fatal(err)
		}
		return in
	}
	myDir := t.TempDir()
	mine, palIn := open(myDir, here, me, "mine"), open(t.TempDir(), theirs, pal, "pal")

	sent, err := palIn.Send(ctx, SendRequest{To: "mine", Text: "lunch?", Subject: "food"})
	if err != nil || !sent.Delivered {
		t.Fatalf("sending: %v %+v", err, sent)
	}
	msg := sent.ID
	if s := waitRefresh(t, mine, false); len(s.Messages) != 1 || s.Messages[0].ID != msg {
		t.Fatalf("the message: %+v", s.Messages)
	}
	if _, err := mine.NameContact(ctx, pal.pk, "pal"); err != nil {
		t.Fatal(err)
	}
	// What each side shows: who reacted how to msg
	shows := func(in *Inbox) map[string]string {
		t.Helper()
		out := map[string]string{}
		for _, r := range waitRefresh(t, in, false).Reactions {
			if r.Target != msg {
				t.Errorf("a reaction to another message: %+v", r)
			}
			if _, twice := out[r.From]; twice {
				t.Errorf("two reactions from one person: %+v", r)
			}
			out[r.From] = r.Emoji
		}
		return out
	}
	both := func(want map[string]string) {
		t.Helper()
		for name, in := range map[string]*Inbox{"mine": mine, "pal's": palIn} {
			if got := shows(in); len(got) != len(want) || func() bool {
				for k, v := range want {
					if got[k] != v {
						return true
					}
				}
				return false
			}() {
				t.Fatalf("%s shows %v, want %v", name, got, want)
			}
		}
	}

	// Mistakes
	if _, err := mine.React(ctx, ReactRequest{Target: msg, Emoji: "two words"}); err == nil {
		t.Error("reacted with words")
	}
	if _, err := mine.React(ctx, ReactRequest{Target: strings.Repeat("ab", 32), Emoji: "👍"}); err == nil {
		t.Error("reacted to a message that isn't here")
	}
	if _, err := mine.React(ctx, ReactRequest{Target: msg}); err == nil {
		t.Error("took back a reaction that isn't there")
	}

	// React, change it, take it back: each side sees one at most
	if r, err := mine.React(ctx, ReactRequest{Target: msg, Emoji: "👍"}); err != nil || !r.Delivered {
		t.Fatalf("reacting: %v %+v", err, r)
	}
	both(map[string]string{me.pk: "👍"})
	if _, err := mine.React(ctx, ReactRequest{Target: msg, Emoji: "❤️"}); err != nil {
		t.Fatal(err)
	}
	both(map[string]string{me.pk: "❤️"})
	if _, err := palIn.React(ctx, ReactRequest{Target: msg, Emoji: "😂"}); err != nil {
		t.Fatal(err)
	}
	both(map[string]string{me.pk: "❤️", pal.pk: "😂"})
	if _, err := mine.React(ctx, ReactRequest{Target: msg}); err != nil {
		t.Fatal(err)
	}
	both(map[string]string{pal.pk: "😂"})
	if s := mine.Status(); len(s.Messages) != 1 || s.Known[stranger.pk] {
		t.Fatalf("reactions became messages: %+v", s.Messages)
	}

	// Others can't react in a conversation they aren't in, nor take back
	// someone else's reaction
	post := func(from key, rumor nostr.Event) {
		t.Helper()
		rumor.PubKey = from.pk
		rumor.ID = rumor.GetID()
		wrap, err := SealAndWrap(ctx, signerFor(t, from), rumor, me.pk, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := connect(t, here.url, nil).publish(wrap); err != nil {
			t.Fatal(err)
		}
	}
	post(stranger, nostr.Event{Kind: kindReaction, CreatedAt: nostr.Now() + 5, Content: "💩", Tags: nostr.Tags{{"e", msg}, {"p", me.pk}}})
	var palsReaction string
	for _, r := range waitRefresh(t, mine, false).Reactions {
		palsReaction = r.ID
	}
	post(stranger, nostr.Event{Kind: kindDeletion, CreatedAt: nostr.Now() + 5, Tags: nostr.Tags{{"e", palsReaction}, {"k", "7"}}})
	if got := shows(mine); len(got) != 1 || got[pal.pk] != "😂" {
		t.Fatalf("after a stranger's reaction and deletion: %v", got)
	}

	// A custom emoji (NIP-30) keeps its picture's address; "" is a like
	post(pal, nostr.Event{Kind: kindReaction, CreatedAt: nostr.Now() + 10, Content: ":ona:", Tags: nostr.Tags{{"e", msg}, {"emoji", "ona", "https://pictures.invalid/ona.png"}}})
	if s := waitRefresh(t, mine, false); len(s.Reactions) != 1 || s.Reactions[0].Emoji != ":ona:" || s.Reactions[0].Image != "https://pictures.invalid/ona.png" {
		t.Fatalf("a custom emoji: %+v", s.Reactions)
	}
	post(pal, nostr.Event{Kind: kindReaction, CreatedAt: nostr.Now() + 20, Tags: nostr.Tags{{"e", msg}}})
	if got := shows(mine); got[pal.pk] != "+" {
		t.Fatalf("an empty reaction: %v", got)
	}

	// Blocked people's reactions don't show
	mine.Block([]string{pal.pk}, true)
	if got := shows(mine); len(got) != 0 {
		t.Fatalf("a blocked person's reaction: %v", got)
	}
	mine.Block([]string{pal.pk}, false)

	// Kept across a restart, from the relay
	again := open(myDir, here, me, "mine")
	if got := shows(again); got[pal.pk] != "+" {
		t.Fatalf("after a restart: %v", got)
	}

	// Through the API
	f := apiOf{again}
	xona := map[string]string{"X-Ona": "1"}
	if code, out := f.do("POST", "/api/inbox/react", `{"target": "`+msg+`", "emoji": "🎉"}`, xona); code != http.StatusOK || out["delivered"] != true {
		t.Fatalf("react: %d %v", code, out)
	}
	if code, out := f.do("GET", "/api/inbox", "", xona); code != http.StatusOK || len(out["reactions"].([]any)) != 2 {
		t.Fatalf("status: %d %v", code, out["reactions"])
	}
	if code, _ := f.do("POST", "/api/inbox/react", `{"target": "`+msg+`", "emoji": "a\nb"}`, xona); code != http.StatusBadRequest {
		t.Fatalf("a reaction with a line break: %d", code)
	}

	// Deleting the message for good deletes its reactions here too
	trash := "trash"
	if err := again.Mark(MarkRequest{IDs: []string{msg}, Folder: &trash}); err != nil {
		t.Fatal(err)
	}
	if _, err := again.EmptyTrash(ctx); err != nil {
		t.Fatal(err)
	}
	if s := again.Status(); len(s.Reactions) != 0 || len(again.reactions) != 0 {
		t.Fatalf("after deleting the message: %+v", s.Reactions)
	}
	c := connect(t, here.url, &me)
	left, _ := c.query(nostr.Filter{Kinds: []int{kindGiftWrap}, Tags: nostr.TagMap{"p": {me.pk}}})
	for _, w := range left {
		if r, err := Unwrap(ctx, signerFor(t, me), w); err == nil && r.Kind == kindReaction {
			if rr, _ := reactionFrom(r); rr.Target == msg {
				t.Fatalf("a reaction to the deleted message is still on the relay: %+v", rr)
			}
		}
	}
	if s := waitRefresh(t, open(myDir, here, me, "mine"), false); len(s.Reactions) != 0 {
		t.Fatalf("after deleting and restarting: %+v", s.Reactions)
	}
}

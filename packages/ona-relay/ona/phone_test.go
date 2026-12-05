package ona

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nbd-wtf/go-nostr"
)

// decryptCounter counts decryptions too: opening a message costs two.
type decryptCounter struct {
	countingSigner
	decrypts atomic.Int64
}

func (c *decryptCounter) Decrypt(ctx context.Context, peer, payload string) (string, error) {
	c.decrypts.Add(1)
	return c.Signer.Decrypt(ctx, peer, payload)
}

// The Umbrel's inbox on the relay's own store, and a phone's on the same
// relay reached over the network (RelayHome), with the opened-mail cache.
func TestPhoneInbox(t *testing.T) {
	ctx := context.Background()
	me, friend := newKey(), newKey()
	here := startOna(t, 0, me.pk)
	theirs := startOna(t, 0, friend.pk)
	lookup := mapLookup(map[string][]string{
		"_nostr.mine":   {"v=nostr1;pk=" + me.pk + ";inbox=" + here.url},
		"_nostr.friend": {"v=nostr1;pk=" + friend.pk + ";inbox=" + theirs.url},
	}, func(a *TXTAnswer) {})
	umbrel, err := NewInbox(t.TempDir(), lookup, here.home(), here.url)
	if err != nil {
		t.Fatal(err)
	}
	umbrel.UseSigner(signerFor(t, me))

	phoneDir, cacheKey := t.TempDir(), bytes.Repeat([]byte{7}, 32)
	openPhone := func(key []byte) (*Inbox, *decryptCounter, *RelayHome) {
		var in *Inbox
		home := NewRelayHome(here.url, func() Signer { return in.Signer() })
		t.Cleanup(home.Close)
		in, err := NewInbox(phoneDir, lookup, home, here.url)
		if err != nil {
			t.Fatal(err)
		}
		if err := in.SetCache(key); err != nil {
			t.Fatal(err)
		}
		in.UploadToRelay()
		signer := &decryptCounter{countingSigner: countingSigner{Signer: signerFor(t, me)}}
		in.UseSigner(signer)
		return in, signer, home
	}
	phone, phoneSigner, phoneHome := openPhone(cacheKey)
	if !phoneHome.IsOwner(me.pk) || phoneHome.IsOwner(friend.pk) {
		t.Error("the phone's home should keep mail for its signer only")
	}

	var ids []string
	for _, text := range []string{"hola from afar", "second"} {
		rumor := NewRumor(friend.pk, []Recipient{{PubKey: me.pk}}, text, "plans", "")
		wrap, err := SealAndWrap(ctx, signerFor(t, friend), rumor, me.pk, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := here.home().Deliver(ctx, &wrap); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, rumor.ID)
	}
	if s := waitRefresh(t, phone, false); len(s.Messages) != 2 {
		t.Fatalf("the phone has %d messages", len(s.Messages))
	}
	// Signed in once, and the connection is kept
	signIns := phoneSigner.calls.Load()
	waitRefresh(t, phone, false)
	waitRefresh(t, phone, false)
	if n := phoneSigner.calls.Load(); n != signIns || n != 1 {
		t.Errorf("%d signatures after three refreshes, want the one sign-in", n)
	}

	// The phone sends: the friend gets it, and the Umbrel has your copy
	if _, err := phone.SetAddress(ctx, "mine"); err != nil {
		t.Fatal(err)
	}
	res, err := phone.Send(ctx, SendRequest{To: "friend", Subject: "plans", Text: "from my phone", ReplyTo: ids[0]})
	if err != nil || !res.Delivered {
		t.Fatalf("send: %+v %v", res, err)
	}
	got := readAs(t, theirs.url, friend)
	if len(got) != 1 || got[0].Content != "from my phone" {
		t.Errorf("the friend got %+v", got)
	}
	sent := false
	for _, m := range waitRefresh(t, umbrel, false).Messages {
		sent = sent || (m.From == me.pk && m.Content == "from my phone")
	}
	if !sent {
		t.Error("the Umbrel doesn't have the phone's sent message")
	}

	// Marks and drafts made on the phone show on the Umbrel
	yes, trash := true, "trash"
	if err := phone.Mark(MarkRequest{IDs: []string{ids[0]}, Read: &yes}); err != nil {
		t.Fatal(err)
	}
	if _, err := phone.SaveDraft(ctx, Draft{To: "friend", Text: "half a thought"}); err != nil {
		t.Fatal(err)
	}
	waitRefresh(t, phone, false)
	s := waitRefresh(t, umbrel, false)
	if !s.Marks[ids[0]].Read || len(s.Drafts) != 1 || s.Drafts[0].Text != "half a thought" {
		t.Errorf("the Umbrel: marks %+v, drafts %+v", s.Marks, s.Drafts)
	}

	// Reopened with the cache, nothing is decrypted again
	phone2, signer2, _ := openPhone(cacheKey)
	if s := waitRefresh(t, phone2, false); len(s.Messages) != 3 || !s.Marks[ids[0]].Read {
		t.Fatalf("reopened: %d messages, marks %+v", len(s.Messages), s.Marks)
	}
	if n := signer2.decrypts.Load(); n > 2 { // the state and the draft, not the mail
		t.Errorf("reopening decrypted %d times", n)
	}
	files, _ := filepath.Glob(filepath.Join(phoneDir, "opened-*.bin"))
	if len(files) != 1 {
		t.Fatalf("cache files: %v", files)
	}
	if data, _ := os.ReadFile(files[0]); bytes.Contains(data, []byte("hola from afar")) || len(data) == 0 {
		t.Error("the cache isn't encrypted")
	}
	// With another key the cache is ignored, and mail is opened again
	phone3, signer3, _ := openPhone(bytes.Repeat([]byte{8}, 32))
	if s := waitRefresh(t, phone3, false); len(s.Messages) != 3 || signer3.decrypts.Load() < 6 {
		t.Errorf("another key: %d messages, %d decryptions", len(s.Messages), signer3.decrypts.Load())
	}

	// Deleted for good on the phone: the Umbrel deletes its copy from the store
	if err := phone2.Mark(MarkRequest{IDs: []string{ids[1]}, Folder: &trash}); err != nil {
		t.Fatal(err)
	}
	if n, err := phone2.EmptyTrash(ctx); n != 1 || err != nil {
		t.Fatalf("empty trash: %d %v", n, err)
	}
	waitRefresh(t, phone2, false)
	waitRefresh(t, umbrel, false)
	ch, _ := here.db.QueryEvents(ctx, nostr.Filter{Kinds: []int{kindGiftWrap}, Tags: nostr.TagMap{"p": {me.pk}}})
	left := 0
	for range ch {
		left++
	}
	if left != 2 { // the first message and the phone's own copy of its reply
		t.Errorf("%d wraps left in the store, want 2", left)
	}
	for _, m := range waitRefresh(t, umbrel, false).Messages {
		if m.ID == ids[1] || strings.Contains(m.Content, "second") {
			t.Error("the Umbrel still shows the message deleted on the phone")
		}
	}
}

package ona

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// Cc, Bcc and a message's font, between four Onas, each with its own relay.
func TestCcBcc(t *testing.T) {
	ctx := context.Background()
	me, ana, bo, dani := newKey(), newKey(), newKey(), newKey()
	here, anaR, boR, daniR := startOna(t, 0, me.pk), startOna(t, 0, ana.pk), startOna(t, 0, bo.pk), startOna(t, 0, dani.pk)
	lookup := mapLookup(map[string][]string{
		"_nostr.mine": {"v=nostr1;pk=" + me.pk + ";inbox=" + here.url},
		"_nostr.ana":  {"v=nostr1;pk=" + ana.pk + ";inbox=" + anaR.url},
		"_nostr.bo":   {"v=nostr1;pk=" + bo.pk + ";inbox=" + boR.url},
		"_nostr.dani": {"v=nostr1;pk=" + dani.pk + ";inbox=" + daniR.url},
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
	mine := open(myDir, here, me, "mine")
	anaIn, boIn, daniIn := open(t.TempDir(), anaR, ana, "ana"), open(t.TempDir(), boR, bo, "bo"), open(t.TempDir(), daniR, dani, "dani")

	for _, bad := range []SendRequest{{To: "ana", Text: "x", Font: "comic"}, {To: "ana", Text: "x", FontSize: "tiny"}} {
		if _, err := mine.Send(ctx, bad); err == nil {
			t.Errorf("sent with %q %q", bad.Font, bad.FontSize)
		}
	}
	if _, err := mine.Send(ctx, SendRequest{Text: "x", Cc: "", Bcc: " "}); err == nil || !strings.Contains(err.Error(), "who to") {
		t.Errorf("no recipients: %v", err)
	}
	many := []string{}
	for i := range maxRecipients + 1 {
		many = append(many, fmt.Sprintf("p%d", i))
	}
	if _, err := mine.Send(ctx, SendRequest{To: strings.Join(many[:10], ","), Cc: strings.Join(many[10:20], ","), Bcc: strings.Join(many[20:], ","), Text: "x"}); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Errorf("too many: %v", err)
	}

	sent, err := mine.Send(ctx, SendRequest{To: "ana", Cc: "bo", Bcc: "dani, mine", Subject: "plans", Text: "see you", Font: "georgia", FontSize: "large"})
	if err != nil || !sent.Delivered {
		t.Fatalf("sending: %v %+v", err, sent)
	}
	var labels []string
	for _, d := range sent.Deliveries {
		labels = append(labels, d.Label)
	}
	if want := []string{"your copy", "ana", "bo", "dani (Bcc)"}; !reflect.DeepEqual(labels, want) {
		t.Errorf("deliveries %v, want %v", labels, want)
	}

	find := func(in *Inbox, who string) Message {
		t.Helper()
		for _, m := range waitRefresh(t, in, false).Messages {
			if m.ID == sent.ID {
				return m
			}
		}
		t.Fatalf("%s didn't get the message", who)
		return Message{}
	}
	visible := []string{ana.pk, bo.pk}
	for who, in := range map[string]*Inbox{"ana": anaIn, "bo": boIn, "dani": daniIn, "me": mine} {
		m := find(in, who)
		if !reflect.DeepEqual(m.To, visible) || !reflect.DeepEqual(m.Cc, []string{bo.pk}) {
			t.Errorf("%s sees to %v cc %v", who, m.To, m.Cc)
		}
		if m.Font != "georgia" || m.FontSize != "large" {
			t.Errorf("%s sees font %q size %q", who, m.Font, m.FontSize)
		}
		wantBcc := []string(nil)
		if who == "me" {
			wantBcc = []string{dani.pk}
		}
		if !reflect.DeepEqual(m.Bcc, wantBcc) {
			t.Errorf("%s sees bcc %v, want %v", who, m.Bcc, wantBcc)
		}
	}

	// Who you Bcc'd is kept: after a restart, and in the synced state
	mine = open(myDir, here, me, "mine")
	if m := find(mine, "me again"); !reflect.DeepEqual(m.Bcc, []string{dani.pk}) {
		t.Errorf("after a restart, bcc %v", m.Bcc)
	}
	mine.mu.Lock()
	back := unflatten(flatten(mine.state), nil)
	mine.mu.Unlock()
	if !reflect.DeepEqual(back.Bcc, map[string][]string{sent.ID: {dani.pk}}) || len(back.Extra) != 0 {
		t.Errorf("state round trip: %v, extra %v", back.Bcc, back.Extra)
	}
	for _, bad := range []string{`[]`, `["nope"]`, `"x"`} {
		if s := unflatten(map[string]string{"bcc:" + sent.ID: bad}, nil); len(s.Bcc) != 0 || len(s.Extra) != 1 {
			t.Errorf("took bcc %s: %v", bad, s.Bcc)
		}
	}

	// Someone in two fields is kept in the first; Bcc alone is fine
	dup, err := mine.Send(ctx, SendRequest{To: "ana", Bcc: "ana", Text: "once"})
	if err != nil || len(dup.Deliveries) != 2 || dup.Deliveries[1].Label != "ana" {
		t.Errorf("ana twice: %v %+v", err, dup)
	}
	only, err := mine.Send(ctx, SendRequest{Bcc: "dani", Text: "quietly"})
	if err != nil || !only.Delivered {
		t.Fatalf("Bcc only: %v %+v", err, only)
	}
	for _, m := range waitRefresh(t, daniIn, false).Messages {
		if m.ID == only.ID && len(m.To) != 0 {
			t.Errorf("a Bcc-only message names %v", m.To)
		}
	}

	// Emptying Trash forgets who was Bcc'd
	trash := "trash"
	if err := mine.Mark(MarkRequest{IDs: []string{sent.ID}, Folder: &trash}); err != nil {
		t.Fatal(err)
	}
	if _, err := mine.EmptyTrash(ctx); err != nil {
		t.Fatal(err)
	}
	mine.mu.Lock()
	_, kept := mine.state.Bcc[sent.ID]
	mine.mu.Unlock()
	if kept {
		t.Error("the Bcc list outlived the message")
	}
}

// Drafts keep Cc, Bcc, the font and the size.
func TestDraftCcBcc(t *testing.T) {
	ctx := context.Background()
	me := newKey()
	here := startOna(t, 0, me.pk)
	open := func() *Inbox {
		in, err := NewInbox(t.TempDir(), mapLookup(nil), here.home(), here.url)
		if err != nil {
			t.Fatal(err)
		}
		in.UseSigner(signerFor(t, me))
		return in
	}
	in := open()
	if _, err := in.SaveDraft(ctx, Draft{Text: "x", Font: "comic"}); err == nil {
		t.Error("saved an unknown font")
	}
	// Only Bcc: still a draft
	d, err := in.SaveDraft(ctx, Draft{Bcc: "dani@test", Font: "courier", FontSize: "small"})
	if err != nil {
		t.Fatal(err)
	}
	d.To, d.Cc, d.Text = "ana@test", "bo@test, cleo@test", "hola"
	if _, err := in.SaveDraft(ctx, d); err != nil {
		t.Fatal(err)
	}
	got := waitRefresh(t, open(), false).Drafts
	if len(got) != 1 || got[0].To != d.To || got[0].Cc != d.Cc || got[0].Bcc != d.Bcc || got[0].Font != "courier" || got[0].FontSize != "small" || got[0].Text != "hola" {
		t.Fatalf("reopened: %+v", got)
	}
}

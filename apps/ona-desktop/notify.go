package main

// New mail as Windows notifications, by the phone's rule (CheckJob.kt):
// one per sender, for mail that isn't yours, from a blocked key, read or
// filed; the first check only sets the mark, as old mail isn't news. While
// Ona runs (in the tray too), it ticks the inbox every few seconds, so mail
// is read from your relays as it comes.

import (
	"context"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nbd-wtf/go-nostr/nip19"

	onaapp "github.com/galetaire/ona/packages/ona-app"
	"github.com/galetaire/ona/packages/ona-relay/ona"
)

// note: one notification
type note struct {
	From      string // the sender's key ("" for "New mail" alone)
	Title     string
	Body      string
	MessageID string // the newest message, which a click opens
}

// newMail: what to notify since seen, and the new mark (at least now, the
// first time, so the first mail to an empty inbox is news). showSender
// off, it's one notification that says only how many.
func newMail(s ona.InboxStatus, seen int64, showSender bool, now int64) ([]note, int64) {
	if !s.Connected {
		return nil, seen
	}
	newest := seen
	bySender := map[string][]ona.Message{}
	var order []string
	for _, m := range s.Messages {
		newest = max(newest, m.CreatedAt)
		if m.CreatedAt <= seen || m.From == s.PubKey || s.Blocked[m.From] {
			continue
		}
		if mark, ok := s.Marks[m.ID]; ok && (mark.Read || mark.Folder != "") {
			continue
		}
		if _, ok := bySender[m.From]; !ok {
			order = append(order, m.From)
		}
		bySender[m.From] = append(bySender[m.From], m)
	}
	if seen == 0 {
		return nil, max(newest, now)
	}
	if len(order) == 0 {
		return nil, newest
	}
	if !showSender {
		n := 0
		var last ona.Message
		for _, list := range bySender {
			n += len(list)
			for _, m := range list {
				if m.CreatedAt >= last.CreatedAt {
					last = m
				}
			}
		}
		body := "A new message"
		if n > 1 {
			body = fmt.Sprintf("%d new messages", n)
		}
		return []note{{Title: "New mail", Body: body, MessageID: last.ID}}, newest
	}
	var notes []note
	for _, from := range order {
		list := bySender[from]
		last := slices.MaxFunc(list, func(a, b ona.Message) int { return int(a.CreatedAt - b.CreatedAt) })
		name := s.Contacts[from]
		if name == "" {
			name = shortNpub(from)
		}
		title := name
		if !s.Known[from] {
			title = "Request from " + name
		}
		subject := last.Subject
		if subject == "" {
			subject = clip(last.Content, 80)
		}
		if subject == "" {
			subject = "A file"
		}
		body := subject
		if len(list) > 1 {
			body = fmt.Sprintf("%d new messages: %s", len(list), subject)
		}
		notes = append(notes, note{From: from, Title: title, Body: body, MessageID: last.ID})
	}
	return notes, newest
}

func shortNpub(hex string) string {
	npub, err := nip19.EncodePublicKey(hex)
	if err != nil || len(npub) < 20 {
		return hex
	}
	return npub[:12] + "…" + npub[len(npub)-6:]
}

// clip: the first line, cut at n characters
func clip(text string, n int) string {
	text, _, _ = strings.Cut(strings.TrimSpace(text), "\n")
	if utf8.RuneCountInString(text) <= n {
		return text
	}
	r := []rune(text)
	return strings.TrimSpace(string(r[:n])) + "…"
}

// watchMail ticks the inbox and notifies what's new until ctx ends.
func watchMail(ctx context.Context, e *onaapp.Engine, store *prefStore, show func(note) error) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		in := e.Inbox()
		in.Tick()
		p := store.get()
		if st := in.Status(); !st.Refreshing {
			notes, newest := newMail(st, p.NotifiedUpTo, p.ShowSender, time.Now().Unix())
			if newest != p.NotifiedUpTo {
				store.update(func(p *prefs) { p.NotifiedUpTo = newest })
			}
			if p.Notify {
				for _, n := range notes {
					if err := show(n); err != nil {
						log.Printf("The notification: %v", err)
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

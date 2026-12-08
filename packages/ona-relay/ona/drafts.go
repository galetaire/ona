package ona

// Drafts that save themselves, as NIP-37 draft wraps: a kind 31234 event per
// draft (its d tag is the draft's id), whose content is the unsigned kind 14
// message, NIP-44 encrypted to yourself through the signer. They're kept in
// this relay's store only, so the disk holds them encrypted, and other
// NIP-37 apps signed in as you can open them. Saving over a draft replaces
// it; deleting one replaces it with a blank content, as NIP-37 says.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"
)

const (
	kindDraft = KindDraft
	// NIP-37 suggests drafts expire (NIP-40); each save pushes it back
	draftLife = 90 * 24 * time.Hour
	// The longest draft text, as for a message
	maxDraftText = 64 * 1024
	// The raw To line, kept so addresses survive until they're looked up
	tagDraftTo  = "ona-to"
	tagDraftCc  = "ona-cc"
	tagDraftBcc = "ona-bcc"
)

var draftIDRE = regexp.MustCompile(`^[0-9a-f]{8,64}$`)

type Draft struct {
	ID        string `json:"id"`
	To        string `json:"to"`
	Cc        string `json:"cc,omitempty"`
	Bcc       string `json:"bcc,omitempty"`
	Subject   string `json:"subject,omitempty"`
	Font      string `json:"font,omitempty"`
	FontSize  string `json:"fontSize,omitempty"`
	Text      string `json:"text"`
	ReplyTo   string `json:"replyTo,omitempty"`
	UpdatedAt int64  `json:"updatedAt"`
	// Attachments; from the page, only their ids count
	Files []Attachment `json:"files,omitempty"`
	files []fileMeta
}

func (d Draft) empty() bool {
	return strings.TrimSpace(d.To) == "" && strings.TrimSpace(d.Cc) == "" && strings.TrimSpace(d.Bcc) == "" && strings.TrimSpace(d.Subject) == "" && strings.TrimSpace(d.Text) == "" && len(d.Files) == 0
}

// draftTime: a created_at later than the draft's last one, so the store
// always takes the newer save (it keeps the newest of the same second by id).
// Callers hold mu.
func (in *Inbox) draftTime(id string) nostr.Timestamp {
	at := nostr.Now()
	if last := in.draftAt[id]; at <= last {
		at = last + 1
	}
	in.draftAt[id] = at
	return at
}

// SaveDraft keeps d, encrypted to yourself; an empty one is deleted. A new
// draft (no id) gets one.
func (in *Inbox) SaveDraft(ctx context.Context, d Draft) (Draft, error) {
	in.mu.Lock()
	signer := in.signer
	in.mu.Unlock()
	if signer == nil {
		return Draft{}, errors.New("connect Clau first")
	}
	if d.ID == "" {
		b := make([]byte, 16)
		rand.Read(b)
		d.ID = hex.EncodeToString(b)
	}
	if !draftIDRE.MatchString(d.ID) {
		return Draft{}, errors.New("that isn't a draft id")
	}
	if len(d.Text) > maxDraftText {
		return Draft{}, errors.New("the draft is too long")
	}
	if d.ReplyTo != "" && !hexKeyRE.MatchString(d.ReplyTo) {
		return Draft{}, errors.New("replyTo isn't a message id")
	}
	if err := checkStyle(d.Font, d.FontSize); err != nil {
		return Draft{}, err
	}
	// Attachments that are still here (an upload lost to a restart is dropped)
	var files []Attachment
	in.mu.Lock()
	for _, a := range d.Files {
		if meta, ok := in.uploads[a.ID]; ok && len(files) < maxFiles {
			d.files, files = append(d.files, meta), append(files, meta.Attachment)
		}
	}
	in.mu.Unlock()
	d.Files = files
	if d.empty() {
		return Draft{}, in.DeleteDraft(ctx, d.ID)
	}
	me := signer.PublicKey()

	// The message as it would be sent, unsigned
	msg := nostr.Event{PubKey: me, Kind: kindPrivateMessage, Content: d.Text, Tags: nostr.Tags{{tagDraftTo, d.To}}}
	for _, target := range strings.Split(d.To, ",") {
		if key, err := bareKey(target); err == nil && key != "" {
			msg.Tags = append(msg.Tags, nostr.Tag{"p", key})
		}
	}
	// Cc and Bcc as written; only To's keys are p tags, as in the message
	if d.Cc != "" {
		msg.Tags = append(msg.Tags, nostr.Tag{tagDraftCc, d.Cc})
	}
	if d.Bcc != "" {
		msg.Tags = append(msg.Tags, nostr.Tag{tagDraftBcc, d.Bcc})
	}
	if s := strings.TrimSpace(d.Subject); s != "" {
		msg.Tags = append(msg.Tags, nostr.Tag{"subject", s})
	}
	msg = withStyle(msg, d.Font, d.FontSize)
	if d.ReplyTo != "" {
		msg.Tags = append(msg.Tags, nostr.Tag{"e", d.ReplyTo})
	}
	for _, f := range d.files {
		// With the key: the draft itself is encrypted
		msg.Tags = append(msg.Tags, nostr.Tag{tagDraftFile, f.ID, f.URL, f.Type, strconv.FormatInt(f.Size, 10), f.Key, f.Nonce, f.OX, f.Name})
	}
	d.files = nil
	in.mu.Lock()
	at := in.draftTime(d.ID)
	in.mu.Unlock()
	msg.CreatedAt = at
	msg.ID = msg.GetID()
	plain, err := json.Marshal(msg)
	if err != nil {
		return Draft{}, err
	}
	sealed, err := signer.Encrypt(ctx, me, string(plain))
	if err != nil {
		return Draft{}, err
	}
	ev, err := in.draftWrap(ctx, signer, d.ID, sealed, at)
	if err != nil {
		return Draft{}, err
	}
	d.UpdatedAt = int64(at)
	in.mu.Lock()
	// Unless it was deleted (or saved again) while this one was on its way
	if in.signer == signer && in.draftAt[d.ID] == at {
		in.drafts[d.ID], in.draftEvent[d.ID] = d, ev.ID
	}
	in.mu.Unlock()
	return d, nil
}

// forgetDraft takes a draft off the list at once, before it's blanked on
// the relays (DeleteDraft), so the list doesn't show it meanwhile.
func (in *Inbox) forgetDraft(id string) {
	in.mu.Lock()
	delete(in.drafts, id)
	in.mu.Unlock()
}

// DeleteDraft blanks the draft (NIP-37's way to delete one).
func (in *Inbox) DeleteDraft(ctx context.Context, id string) error {
	if !draftIDRE.MatchString(id) {
		return errors.New("that isn't a draft id")
	}
	in.mu.Lock()
	signer := in.signer
	at := in.draftTime(id)
	in.mu.Unlock()
	if signer == nil {
		return errors.New("connect Clau first")
	}
	in.forgetDraft(id)
	ev, err := in.draftWrap(ctx, signer, id, "", at)
	if err != nil {
		return err
	}
	in.mu.Lock()
	if in.signer == signer && in.draftAt[id] == at {
		delete(in.drafts, id)
		in.draftEvent[id] = ev.ID
	}
	in.mu.Unlock()
	return nil
}

// draftWrap signs and stores the kind 31234 event, replacing the last one.
func (in *Inbox) draftWrap(ctx context.Context, signer Signer, id, content string, at nostr.Timestamp) (nostr.Event, error) {
	ev := nostr.Event{Kind: kindDraft, CreatedAt: at, Content: content, Tags: nostr.Tags{
		{"d", id},
		{"k", strconv.Itoa(kindPrivateMessage)},
		{"expiration", strconv.FormatInt(int64(at)+int64(draftLife/time.Second), 10)},
	}}
	if err := signer.Sign(ctx, &ev); err != nil {
		return ev, err
	}
	return ev, in.home.ReplaceEvent(ctx, &ev)
}

// loadDrafts opens the drafts in the store that changed since last time.
func (in *Inbox) loadDrafts(ctx context.Context, signer Signer) {
	me := signer.PublicKey()
	ch, err := in.home.QueryEvents(ctx, nostr.Filter{Kinds: []int{kindDraft}, Authors: []string{me}, Limit: 10_000})
	if err != nil {
		return
	}
	var events []nostr.Event
	for ev := range ch {
		events = append(events, *ev)
	}
	present := map[string]bool{}
	for _, ev := range events {
		id := ev.Tags.GetD()
		if !draftIDRE.MatchString(id) {
			continue
		}
		present[id] = true
		in.mu.Lock()
		seen := in.draftEvent[id] == ev.ID
		if ev.CreatedAt > in.draftAt[id] {
			in.draftAt[id] = ev.CreatedAt
		}
		in.mu.Unlock()
		if seen {
			continue
		}
		d, ok := openDraft(ctx, signer, ev)
		in.mu.Lock()
		if in.signer == signer {
			in.draftEvent[id] = ev.ID
			if ok {
				for _, f := range d.files {
					in.uploads[f.ID] = f
				}
				d.files = nil
				in.drafts[id] = d
			} else {
				delete(in.drafts, id) // blanked, or not a message draft
			}
		}
		in.mu.Unlock()
	}
	in.mu.Lock()
	for id := range in.drafts {
		if !present[id] {
			delete(in.drafts, id)
		}
	}
	in.mu.Unlock()
}

// openDraft decrypts a draft wrap of a message (k = 14); blank ones are deleted.
func openDraft(ctx context.Context, signer Signer, ev nostr.Event) (Draft, bool) {
	if ev.Content == "" {
		return Draft{}, false
	}
	if k := ev.Tags.GetFirst([]string{"k", ""}); k == nil || (*k)[1] != strconv.Itoa(kindPrivateMessage) {
		return Draft{}, false
	}
	plain, err := signer.Decrypt(ctx, signer.PublicKey(), ev.Content)
	if err != nil {
		log.Printf("A draft couldn't be opened: %v", err)
		return Draft{}, false
	}
	var msg nostr.Event
	if err := json.Unmarshal([]byte(plain), &msg); err != nil {
		return Draft{}, false
	}
	d := Draft{ID: ev.Tags.GetD(), Text: msg.Content, UpdatedAt: int64(ev.CreatedAt)}
	var keys []string
	for _, tag := range msg.Tags {
		if len(tag) < 2 {
			continue
		}
		switch tag[0] {
		case tagDraftTo:
			d.To = tag[1]
		case tagDraftCc:
			d.Cc = tag[1]
		case tagDraftBcc:
			d.Bcc = tag[1]
		case fontTag:
			if messageFonts[tag[1]] {
				d.Font = tag[1]
			}
		case fontSizeTag:
			if messageFontSizes[tag[1]] {
				d.FontSize = tag[1]
			}
		case "subject":
			d.Subject = tag[1]
		case "e":
			if hexKeyRE.MatchString(tag[1]) {
				d.ReplyTo = tag[1]
			}
		case "p":
			keys = append(keys, tag[1])
		case tagDraftFile:
			if len(tag) >= 9 && sha256RE.MatchString(tag[1]) {
				size, _ := strconv.ParseInt(tag[4], 10, 64)
				f := fileMeta{Attachment: Attachment{ID: tag[1], Type: cleanType(tag[3]), Size: size, Name: cleanName(tag[8])}, URL: tag[2], Key: tag[5], Nonce: tag[6], OX: tag[7]}
				d.files, d.Files = append(d.files, f), append(d.Files, f.Attachment)
			}
		}
	}
	if d.To == "" && len(keys) > 0 {
		// From another app: only keys
		for i, k := range keys {
			if npub, err := nip19.EncodePublicKey(k); err == nil {
				keys[i] = npub
			}
		}
		d.To = strings.Join(keys, ", ")
	}
	return d, true
}

// draftList: the drafts, newest first. Callers hold mu.
func (in *Inbox) draftList() []Draft {
	list := make([]Draft, 0, len(in.drafts))
	for _, d := range in.drafts {
		list = append(list, d)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].UpdatedAt > list[j].UpdatedAt })
	return list
}

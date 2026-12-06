package ona

// Reactions (NIP-25 kind 7) to private messages, sent the way NIP-17 sends
// mail: a rumor, sealed and gift-wrapped for each person in the conversation,
// plus your own copy. Relays can't tell who reacted, to what, or that anyone
// did. Each person has one reaction per message: their newest counts. Taking
// one back (or changing it) sends a deletion (NIP-09 kind 5) of the old one,
// wrapped the same way. A custom emoji (NIP-30, ":name:" with an emoji tag)
// keeps its picture's address, which the page doesn't load yet.

import (
	"context"
	"errors"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nbd-wtf/go-nostr"
)

// The longest reaction: an emoji sequence or a :shortcode:
const maxReaction = 64

type Reaction struct {
	ID        string `json:"id"`
	From      string `json:"from"`
	Target    string `json:"target"`            // the message's rumor id
	Emoji     string `json:"emoji"`             // "+" is a like (NIP-25)
	Image     string `json:"-"`                 // a custom emoji's picture address
	Picture   string `json:"picture,omitempty"` // its id, once Ona has it (emoji.go)
	CreatedAt int64  `json:"createdAt"`
}

// withdrawal: a kind 5 rumor taking a reaction back
type withdrawal struct{ id, from string }

var shortcodeRE = regexp.MustCompile(`^:([A-Za-z0-9_-]+):$`)

// validReaction: short, one line, no spaces
func validReaction(s string) bool {
	if s == "" || len(s) > maxReaction || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// reactionFrom reads a kind 7 rumor; ok is false if it isn't a usable one.
func reactionFrom(rumor nostr.Event) (Reaction, bool) {
	r := Reaction{ID: rumor.ID, From: rumor.PubKey, CreatedAt: int64(rumor.CreatedAt), Emoji: strings.TrimSpace(rumor.Content)}
	if r.Emoji == "" {
		r.Emoji = "+"
	}
	for _, tag := range rumor.Tags {
		// The last e tag is the message reacted to (NIP-25)
		if len(tag) >= 2 && tag[0] == "e" && hexKeyRE.MatchString(tag[1]) {
			r.Target = tag[1]
		}
	}
	if r.Target == "" || !validReaction(r.Emoji) {
		return r, false
	}
	if name := shortcodeRE.FindStringSubmatch(r.Emoji); name != nil {
		r.Image = emojiTags(rumor.Tags)[name[1]]
	}
	return r, true
}

// keepReaction notes a kind 7 or kind 5 rumor; false if it's neither, or
// not usable. Callers hold mu.
func (in *Inbox) keepReaction(rumor nostr.Event) bool {
	switch rumor.Kind {
	case kindReaction:
		r, ok := reactionFrom(rumor)
		if !ok {
			return false
		}
		in.reactions[r.ID] = r
	case kindDeletion:
		for _, tag := range rumor.Tags {
			if len(tag) < 2 || tag[0] != "e" || !hexKeyRE.MatchString(tag[1]) {
				continue
			}
			w := withdrawal{rumor.ID, rumor.PubKey}
			if !containsWithdrawal(in.withdrawn[tag[1]], w) {
				in.withdrawn[tag[1]] = append(in.withdrawn[tag[1]], w)
			}
		}
	default:
		return false
	}
	return true
}

func containsWithdrawal(list []withdrawal, w withdrawal) bool {
	for _, x := range list {
		if x == w {
			return true
		}
	}
	return false
}

// reactionGone: a reaction to a message deleted for good. Callers hold mu.
func (in *Inbox) reactionGone(rumor nostr.Event) bool {
	r, ok := reactionFrom(rumor)
	return rumor.Kind == kindReaction && ok && in.state.Marks[r.Target].Folder == "deleted"
}

// taken back by whoever made it. Callers hold mu.
func (in *Inbox) withdrawnReaction(r Reaction) bool {
	for _, w := range in.withdrawn[r.ID] {
		if w.from == r.From {
			return true
		}
	}
	return false
}

// liveReactions: each person's newest reaction to each message here, from
// people in that conversation, not blocked, not taken back. Callers hold mu.
func (in *Inbox) liveReactions(me string) []Reaction {
	best := map[[2]string]Reaction{}
	for _, r := range in.reactions {
		m, ok := in.messages[r.Target]
		if !ok || in.state.Marks[r.Target].Folder == "deleted" {
			continue
		}
		if r.From != m.From && !contains(m.To, r.From) {
			continue // not someone in the conversation
		}
		if r.From != me && in.state.Blocked[r.From] != 0 {
			continue
		}
		if in.withdrawnReaction(r) {
			continue
		}
		k := [2]string{r.Target, r.From}
		if b, ok := best[k]; !ok || r.CreatedAt > b.CreatedAt || (r.CreatedAt == b.CreatedAt && r.ID > b.ID) {
			best[k] = r
		}
	}
	out := make([]Reaction, 0, len(best))
	for _, r := range best {
		out = append(out, r)
	}
	sortReactions(out)
	return out
}

func sortReactions(list []Reaction) {
	sort.Slice(list, func(i, j int) bool {
		if list[i].CreatedAt != list[j].CreatedAt {
			return list[i].CreatedAt < list[j].CreatedAt
		}
		return list[i].ID < list[j].ID
	})
}

// dropReactions forgets the reactions to a message deleted for good, and
// returns their copies in this relay's store. Callers hold mu.
func (in *Inbox) dropReactions(target string) []nostr.Event {
	var wraps []nostr.Event
	for id, r := range in.reactions {
		if r.Target != target {
			continue
		}
		wraps = append(wraps, in.localWraps[id]...)
		delete(in.localWraps, id)
		delete(in.reactions, id)
		for _, w := range in.withdrawn[id] {
			wraps = append(wraps, in.localWraps[w.id]...)
			delete(in.localWraps, w.id)
		}
		delete(in.withdrawn, id)
	}
	return wraps
}

// ReactRequest: your reaction to a message; an empty emoji takes it back.
type ReactRequest struct {
	Target string `json:"target"`
	Emoji  string `json:"emoji"`
	// A custom emoji's picture, by its id: one Ona has, as someone else's
	// reaction gave it
	Picture string `json:"picture"`
}

// React sends your reaction to everyone in the message's conversation. It
// takes back the one you had there, if any.
func (in *Inbox) React(ctx context.Context, req ReactRequest) (SendResult, error) {
	emoji := strings.TrimSpace(req.Emoji)
	if emoji != "" && !validReaction(emoji) {
		return SendResult{}, errors.New("a reaction is one emoji")
	}
	in.mu.Lock()
	signer := in.signer
	m, ok := in.messages[req.Target]
	var image []string
	if req.Picture != "" {
		name := shortcodeRE.FindStringSubmatch(emoji)
		u := in.pictureURL(req.Picture)
		if name == nil || u == "" {
			in.mu.Unlock()
			return SendResult{}, errors.New("that custom emoji's picture isn't here")
		}
		image = []string{"emoji", name[1], u}
	}
	var mine []string
	if signer != nil {
		for _, r := range in.reactions {
			if r.Target == req.Target && r.From == signer.PublicKey() && !in.withdrawnReaction(r) {
				mine = append(mine, r.ID)
			}
		}
	}
	in.mu.Unlock()
	if signer == nil {
		return SendResult{}, errors.New("connect Clau first")
	}
	if !ok {
		return SendResult{}, errors.New("that message isn't here any more")
	}
	if emoji == "" && len(mine) == 0 {
		return SendResult{}, errors.New("you haven't reacted to that message")
	}
	me := signer.PublicKey()
	if _, err := in.ownName(ctx, me); err != nil {
		return SendResult{}, err
	}
	// Everyone in the conversation but you, by the names that name them
	var recipients []recipient
	for _, k := range append([]string{m.From}, m.To...) {
		if k == me || containsRecipient(recipients, k) {
			continue
		}
		r, err := in.findRecipient(ctx, k)
		if err != nil {
			return SendResult{}, err
		}
		if len(r.inbox) == 0 {
			return SendResult{}, errors.New(r.label + " has no inbox relays, so there's nowhere to deliver")
		}
		recipients = append(recipients, r)
	}
	people := nostr.Tags{}
	for _, r := range recipients {
		people = append(people, nostr.Tag{"p", r.pubkey, r.inbox[0]})
	}
	at := nostr.Now()
	rumor := func(kind int, content string, tags ...nostr.Tag) nostr.Event {
		ev := nostr.Event{Kind: kind, CreatedAt: at, PubKey: me, Content: content, Tags: append(nostr.Tags(tags), people...)}
		ev.ID = ev.GetID()
		return ev
	}
	var rumors []nostr.Event
	for _, id := range mine {
		rumors = append(rumors, rumor(kindDeletion, "", nostr.Tag{"e", id}, nostr.Tag{"k", strconv.Itoa(kindReaction)}))
	}
	if emoji != "" {
		kind := kindPrivateMessage
		if m.File != nil {
			kind = kindFileMessage
		}
		tags := []nostr.Tag{{"e", req.Target, "", m.From}, {"k", strconv.Itoa(kind)}}
		if image != nil {
			tags = append(tags, image)
		}
		rumors = append(rumors, rumor(kindReaction, emoji, tags...))
	}
	return in.deliver(ctx, signer, recipients, rumors)
}

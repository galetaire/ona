package ona

// NIP-17 private messages (kind 14), sealed (NIP-59 kind 13) and gift-wrapped
// (kind 1059), through a Signer so the key can stay in Clau. The same steps
// as packages/ona-cli/lib/nip17.js: seals and wraps carry a random time up to
// two days back, so relays can't tell when a message was really sent.

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"

	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip44"
)

const (
	kindPrivateMessage = KindPrivateMessage
	kindSeal           = 13
	twoDays            = 2 * 24 * 60 * 60
	// NIP-44 payloads hold at most 64 KiB of plaintext; base64 makes them larger
	maxPayload = 200_000
)

func randomPast() nostr.Timestamp {
	return nostr.Now() - nostr.Timestamp(rand.IntN(twoDays))
}

type Recipient struct {
	PubKey string
	Relay  string // a hint for replies, optional
	Cc     bool   // marked as Cc'd (cc.go)
}

// NewRumor is the unsigned kind 14 event.
func NewRumor(sender string, to []Recipient, text, subject, replyTo string) nostr.Event {
	tags := nostr.Tags{}
	for _, r := range to {
		tag := nostr.Tag{"p", r.PubKey}
		if r.Relay != "" || r.Cc {
			tag = append(tag, r.Relay)
		}
		if r.Cc {
			tag = append(tag, ccMarker)
		}
		tags = append(tags, tag)
	}
	if replyTo != "" {
		tags = append(tags, nostr.Tag{"e", replyTo})
	}
	if subject != "" {
		tags = append(tags, nostr.Tag{"subject", subject})
	}
	rumor := nostr.Event{Kind: kindPrivateMessage, CreatedAt: nostr.Now(), Tags: tags, Content: text, PubKey: sender}
	rumor.ID = rumor.GetID()
	return rumor
}

// SealAndWrap seals the rumor by the sender for one reader, then wraps it
// with a fresh random key so relays don't see who sent it. powBits > 0 adds
// that much NIP-13 proof of work to the wrap.
func SealAndWrap(ctx context.Context, signer Signer, rumor nostr.Event, reader string, powBits int) (nostr.Event, error) {
	sealed, err := signer.Encrypt(ctx, reader, rumor.String())
	if err != nil {
		return nostr.Event{}, err
	}
	seal := nostr.Event{Kind: kindSeal, CreatedAt: randomPast(), Tags: nostr.Tags{}, Content: sealed}
	if err := signer.Sign(ctx, &seal); err != nil {
		return nostr.Event{}, err
	}
	wrapKey := nostr.GeneratePrivateKey()
	key, err := nip44.GenerateConversationKey(reader, wrapKey)
	if err != nil {
		return nostr.Event{}, err
	}
	content, err := nip44.Encrypt(seal.String(), key)
	if err != nil {
		return nostr.Event{}, err
	}
	wrap := nostr.Event{Kind: kindGiftWrap, CreatedAt: randomPast(), Tags: nostr.Tags{{"p", reader}}, Content: content}
	if powBits > 0 {
		if err := addWork(ctx, &wrap, wrapKey, powBits); err != nil {
			return nostr.Event{}, err
		}
	}
	if err := wrap.Sign(wrapKey); err != nil {
		return nostr.Event{}, err
	}
	return wrap, nil
}

var errNotWrap = errors.New("not a gift wrap")

// Unwrap opens a gift wrap addressed to the signer. It returns the message,
// with the real sender in PubKey, or an error if anything doesn't check out.
func Unwrap(ctx context.Context, signer Signer, wrap nostr.Event) (nostr.Event, error) {
	if wrap.Kind != kindGiftWrap {
		return nostr.Event{}, errNotWrap
	}
	if ok, _ := wrap.CheckSignature(); !ok || !wrap.CheckID() {
		return nostr.Event{}, errors.New("the gift wrap's signature is invalid")
	}
	if len(wrap.Content) > maxPayload {
		return nostr.Event{}, errors.New("the gift wrap is too large")
	}
	plain, err := signer.Decrypt(ctx, wrap.PubKey, wrap.Content)
	if err != nil {
		return nostr.Event{}, err
	}
	var seal nostr.Event
	if json.Unmarshal([]byte(plain), &seal) != nil || seal.Kind != kindSeal {
		return nostr.Event{}, errors.New("the gift wrap doesn't hold a seal")
	}
	if ok, _ := seal.CheckSignature(); !ok || !seal.CheckID() {
		return nostr.Event{}, errors.New("the seal's signature is invalid")
	}
	if len(seal.Content) > maxPayload {
		return nostr.Event{}, errors.New("the seal is too large")
	}
	plain, err = signer.Decrypt(ctx, seal.PubKey, seal.Content)
	if err != nil {
		return nostr.Event{}, err
	}
	var rumor nostr.Event
	if json.Unmarshal([]byte(plain), &rumor) != nil {
		return nostr.Event{}, errors.New("the message isn't valid JSON")
	}
	// Whoever signed the seal is the sender: the message can't claim someone else
	if rumor.PubKey != seal.PubKey {
		return nostr.Event{}, errors.New("the message claims another sender than the one who sealed it")
	}
	if !rumor.CheckID() {
		return nostr.Event{}, errors.New("the message's id doesn't match its contents")
	}
	return rumor, nil
}

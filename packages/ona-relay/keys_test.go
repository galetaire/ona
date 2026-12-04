package main

import (
	"testing"

	"github.com/nbd-wtf/go-nostr"
)

type key struct{ sk, pk string }

func newKey() key {
	sk := nostr.GeneratePrivateKey()
	pk, _ := nostr.GetPublicKey(sk)
	return key{sk, pk}
}

func signed(t *testing.T, k key, ev nostr.Event) nostr.Event {
	t.Helper()
	if ev.CreatedAt == 0 {
		ev.CreatedAt = nostr.Now()
	}
	if err := ev.Sign(k.sk); err != nil {
		t.Fatal(err)
	}
	return ev
}

// A gift wrap for reader, signed by a fresh random key as NIP-59 does
func wrapFor(t *testing.T, reader string) nostr.Event {
	return signed(t, newKey(), nostr.Event{Kind: 1059, Tags: nostr.Tags{{"p", reader}}, Content: "sealed",
		CreatedAt: nostr.Now() - 3600})
}

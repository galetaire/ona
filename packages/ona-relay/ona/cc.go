package ona

// Cc, Bcc and a message's look, as in email.
//
// Cc'd people are recipients everyone sees, so they're p tags like To (in
// NIP-17 the p tags are who the conversation is with), marked with a fourth
// element: ["p", <key>, <relay or "">, "cc"]. Apps that don't know it see
// one more recipient.
//
// Bcc'd people get the very same message (same id), gift-wrapped to them,
// without a p tag, so nobody else's copy says they got it. Who you Bcc'd
// is kept in your synced state ("bcc:<message id>", state.go), encrypted
// to you, since the message itself can't say. Someone who finds a message
// without their key in it was Bcc'd.
//
// A message's font and size ride in its own tags, ["font", <name>] and
// ["font-size", <name>], for Ona on the other side; other apps show the
// text as it is. Only the names below count.

import (
	"fmt"

	"github.com/nbd-wtf/go-nostr"
)

const (
	ccMarker    = "cc"
	fontTag     = "font"
	fontSizeTag = "font-size"
	// To, Cc and Bcc together: each is a lookup and a delivery
	maxRecipients = 30
)

var (
	messageFonts     = map[string]bool{"arial": true, "georgia": true, "times": true, "verdana": true, "courier": true}
	messageFontSizes = map[string]bool{"small": true, "large": true, "huge": true}
)

// checkStyle: "" is Ona's own font and the usual size
func checkStyle(font, size string) error {
	if font != "" && !messageFonts[font] {
		return fmt.Errorf("%q isn't one of Ona's fonts", font)
	}
	if size != "" && !messageFontSizes[size] {
		return fmt.Errorf("%q isn't one of Ona's text sizes", size)
	}
	return nil
}

// withStyle adds the message's font and size, when they aren't the usual.
func withStyle(rumor nostr.Event, font, size string) nostr.Event {
	if font == "" && size == "" {
		return rumor
	}
	if font != "" {
		rumor.Tags = append(rumor.Tags, nostr.Tag{fontTag, font})
	}
	if size != "" {
		rumor.Tags = append(rumor.Tags, nostr.Tag{fontSizeTag, size})
	}
	rumor.ID = rumor.GetID()
	return rumor
}

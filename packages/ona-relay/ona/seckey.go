package ona

// Reading a secret key someone pastes: the phone keeps it (apps/ona-android)
// and so can the Umbrel (packages/ona-relay/key.go). Errors never repeat it.

import (
	"errors"
	"strings"

	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"
)

// ParseSecretKey reads an nsec, or 64 hex characters, as a hex secret key.
func ParseSecretKey(value string) (string, error) {
	value = strings.TrimSpace(value)
	switch {
	case value == "":
		return "", errors.New("paste your secret key (nsec) first")
	case strings.HasPrefix(value, "npub"):
		return "", errors.New("that's your public key (npub): Ona needs the secret one, which starts with nsec")
	case strings.HasPrefix(value, "ncryptsec"):
		return "", errors.New("that key is encrypted with a password (ncryptsec): paste the nsec itself")
	case strings.HasPrefix(value, "nsec"):
		prefix, data, err := nip19.Decode(value)
		if err != nil || prefix != "nsec" {
			return "", errors.New("that isn't a valid nsec: check it was copied whole")
		}
		value = data.(string)
	}
	value = strings.ToLower(value)
	if !nostr.IsValid32ByteHex(value) {
		return "", errors.New("a secret key is an nsec, or 64 hex characters")
	}
	if _, err := nostr.GetPublicKey(value); err != nil {
		return "", errors.New("that secret key isn't usable")
	}
	return value, nil
}

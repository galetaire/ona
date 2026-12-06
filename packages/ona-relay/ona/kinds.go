package ona

// The Nostr event kinds Ona uses, shared with the relay's rules
const (
	KindDeletion       = 5     // NIP-09, wrapped: a reaction taken back
	KindReaction       = 7     // NIP-25, wrapped like the mail
	KindPrivateMessage = 14    // NIP-17 rumor
	KindFileMessage    = 15    // NIP-17 file message
	KindGiftWrap       = 1059  // NIP-59
	KindInboxList      = 10050 // NIP-17 inbox relays
	KindNostrConnect   = 24133 // NIP-46
	KindDraft          = 31234 // NIP-37
	KindAppData        = 30078 // NIP-78: Ona's synced state (state.go)
	// A gift wrap holds one sealed message: 64 KiB of NIP-44 plaintext, twice
	// encrypted and base64-encoded, stays well under this
	MaxWrapContent = 256 * 1024
)

const (
	kindGiftWrap  = KindGiftWrap
	kindReaction  = KindReaction
	kindDeletion  = KindDeletion
	kindInboxList = KindInboxList
)

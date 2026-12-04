// Package ona is Ona's mail engine: private messages (NIP-17) between
// Handshake names, signed and opened through Clau (NIP-46) or another
// Signer. It's the inbox the web page on the Umbrel uses, and the one Ona's
// Android app runs on the phone.
//
//   - Addresses: hola@galetaire is the TXT record hola._nostr.galetaire, and
//     only answers proven with DNSSEC count (resolve.go). The lookup is
//     given: Dit on the Umbrel, ShakePortal's engine on a phone.
//   - Mail: kept on your relay (Home: the relay in the same program on the
//     Umbrel) and on the other inbox relays your record lists, opened in
//     memory (inbox.go); folders, marks and the people you trust in
//     <data>/inbox.json (marks.go, senders.go); drafts as NIP-37 events
//     (drafts.go); files encrypted and served from your relay (files.go).
//   - The address check (check.go) and the JSON API the web inbox uses
//     (api.go).
//   - Net (net.go): how relays and file hosts are reached; the system's by
//     default.
package ona

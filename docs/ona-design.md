# Ona — messages to Handshake names, design draft

Design draft · 2 December 2026

## Summary

Ona gives every Handshake name an inbox: you write to `hola@galetaire` like an email address, and the message travels encrypted over Nostr, not SMTP. There's no mail server, no port 25 and no provider holding your address.

The one rule that makes it work: **the name says where to deliver.** A DNSSEC-signed record on the Handshake name gives the recipient's public key and their inbox relays. It plays the role an MX record plays in email, and nobody can forge it.

- **Addresses:** `local@name`, the same form as email and Nostr's NIP-05 identifiers, so `hola@galetaire` is also a valid Nostr identity.
- **Messages:** standard Nostr private messages (NIP-17), so Nostr apps that support NIP-17 can write to Ona users, and Ona can write to any Nostr user with a Handshake name.
- **Inbox:** public relays your name lists, read by Ona on the Umbrel, Windows or Android; or a relay on your Umbrel, listed next to one public relay, so messages wait somewhere when the Umbrel is off.

Ona builds on the `_nostr` record (Castell's spec, used by Clau), Clau's Nostr signer, Castell's signed zone, and validated lookups: Dit on the Umbrel, and ShakePortal's Handshake engine, which proves names from the chain, in the Windows and Android apps.

## How a message travels

A message to `hola@galetaire` takes three steps: look up the name, send the sealed message to the listed relays, and the recipient fetches it.

```mermaid
flowchart LR
    S["<b>Sender</b><br/>Ona or a NIP-17 app<br/>resolves the name with DNSSEC"]
    R["<b>Name record</b><br/>hola._nostr.galetaire<br/>key + inbox relays, DNSSEC"]
    U["<b>Public inbox relays</b><br/>or your Umbrel relay"]
    P["<b>Another inbox relay</b><br/>a copy in case one drops it"]
    C["<b>Recipient</b><br/>Ona on Umbrel, Windows or Android<br/>opens it with your key"]
    S -- "1 look up the name" --> R
    S -- "2 send" --> U
    S -- "2 send" --> P
    U -- "3 fetch after sign-in" --> C
    P -- "3 fetch after sign-in" --> C
```

*Relays see who a message is for, never who sent it or what it says.*

The sender encrypts with NIP-44 and wraps the message with a fresh random key (NIP-59), one copy per recipient plus one for the sender's own sent folder ([NIP-17](https://github.com/nostr-protocol/nips/blob/master/17.md)). NIP-17 also says relays should hand those wraps only to the person they're addressed to, after NIP-42 sign-in, and that inbox lists should stay at one to three relays.

## The name record

Each address gets one TXT record in the name's own zone, served and signed by Castell. Ona uses the existing `_nostr` record, version `nostr1`, defined in Castell's [NOSTR-RECORD.md](https://github.com/galetaire/castell/blob/main/NOSTR-RECORD.md) and checked by Clau. It adds one optional key, `inbox`, instead of inventing a second record.

| Address | Record name | Example value |
| --- | --- | --- |
| `_@galetaire` (shown as just `galetaire`) | `_nostr.galetaire.` | `v=nostr1;pk=<64 hex>;inbox=wss://ona.galetaire,wss://relay.example.com` |
| `hola@galetaire` | `hola._nostr.galetaire.` | same keys, its own public key or the same one |

**Keys**

- `v` — always `nostr1`, and first. Records with any other `v` are ignored.
- `pk` — the public key, 64 lower-case hex characters, as NIP-05 uses it.
- `relays` — optional, already in `nostr1`: where the key *publishes* (like NIP-05's `relays`).
- `inbox` — optional, **new**: one to three relay URLs where this address *receives* private messages. It mirrors Nostr's kind 10050 inbox list, but comes from the name instead of from a relay.

**Why this is safe for existing readers.** `nostr1` says unknown keys are ignored, and Clau only reads `v` and `pk` (`docker/web/server.js`), so a record with `inbox` still shows as published in Clau. `inbox` must be added to NOSTR-RECORD.md in Castell, which owns the spec. A record with `pk`, `relays` and three `inbox` URLs still fits in one 255-byte TXT string.

**Rules a reader follows** (from NOSTR-RECORD.md):

- `<local>` is lower-cased and limited to `a-z`, `0-9`, `-` and `_`.
- Only records starting with `v=nostr1` count. None means "not found"; two different `pk` values mean ambiguous, also "not found".
- Spaces around `;`, `=` and `,` are ignored, and the strings of one TXT record are joined before parsing.

**Who writes which record.** Clau manages one key with several Handshake names and shows `_nostr.<name>` records only, which cover `_@name`. It has no local parts, so `hola._nostr.galetaire` is written by Castell's *Nostr identities* card or by Ona's settings page.

**Lookup order for a sender**

1. `local._nostr.name` TXT, validated. On the Umbrel and the command line the answer must carry the DNSSEC AD flag from a resolver you control (Dit on the Umbrel or your network, as Clau's `requireDnssec` does); the Windows and Android apps prove it from the Handshake chain themselves. Anything else counts as "not found".
2. Without a valid `_nostr` record, the TXT record at the name itself (0.2.18), which can be on the Handshake chain: records there name their address with `name=<local>`, and for the bare name a `nostr:<npub>` record counts too.
3. When the record gives a key but no `inbox`, the key's kind 10050 inbox list, read from the record's `relays` or the usual public relays.

Ona writes only to Handshake names: a key (npub or hex) is written to by the name it has, which must still name it (0.2.27).

Castell's `nostr.json` over DANE (NIP-05) was planned as a fallback, but isn't used: the record is enough.

**Why not on chain?** Handshake on-chain records exist only on the TLD itself, and they aren't returned when the name has NS records. The ShakeHole tests showed this. Records under the name (`hola._nostr.galetaire`) therefore need a nameserver, which Castell already is. A name with no nameserver could still carry one on-chain TXT for `_@name`, but it would be limited to one address and slow to change.

NIP-05 says clients should keep the public key, not the address: if the address later points to another key, they stop showing the address but keep the original key ([NIP-05](https://github.com/nostr-protocol/nips/blob/master/05.md)). Ona follows that rule, so a stolen or expired name can't silently take over existing conversations.

## Ona on Umbrel

Ona is one Umbrel app with two parts. It signs with Clau, or with your secret key kept on the Umbrel (0.2.52); you publish its record on your name yourself (in Castell or your nameserver), as Settings explains, and Settings checks it.

| Part | What it does |
| --- | --- |
| Inbox relay | A small relay built on khatru that only accepts private messages addressed to your keys, and only hands them to you after you sign in to it (NIP-42 AUTH) |
| Web app | Inbox, compose, contacts by Handshake name, and Settings, which says what your name's `_nostr` record should hold and checks it |
| Signer (Clau, not part of Ona) | Clau's NIP-46 remote signer holds the private key and encrypts and decrypts for Ona; or Ona keeps your key itself (`key.json`) |

**Where the decryption key lives: Clau's signer.** Clau's passkeys can't do the secp256k1 maths Nostr needs, but since version 0.3.0 Clau also runs a NIP-46 remote signer ("bunker") on the Umbrel. It keeps the Nostr secret key in its own `nostr.json`, and it already answers `nip44_encrypt` and `nip44_decrypt` (`docker/web/lib/signer.js`). The passkey only *approves* each app. So Ona connects to Clau with a `bunker://` link, approved once with your passkey, and never holds the key itself.

- **Speed.** Every NIP-17 message needs two decryptions: unwrap the gift wrap, then open the seal. Each one is a NIP-46 round trip over relays. Clau's relays can be changed, so Ona should point the NIP-46 traffic at its own inbox relay on the Umbrel, keeping those round trips on your network.
- **Scope.** An approved app can sign and decrypt anything until it's removed. Per-app permissions are on Clau's roadmap, and Ona would benefit from a "decrypt only" permission.
- **Android.** Any NIP-46 app on the phone can use the same Clau signer, so the key stays in one place. Amber (with the nsec copied to the phone) remains an option for signing when the Umbrel can't be reached.

**The inbox relay: a small relay built on khatru.** [khatru](https://github.com/fiatjaf/khatru) is a Go framework for writing relays: the rules go in hooks, and NIP-42 sign-in is built in. Ona's relay is a short Go program with exactly Ona's rules:

- **Who may write** (an event hook): kind 1059 gift wraps whose `p` tag is one of your keys. The author of a wrap is a random one-time key, so the check is on the recipient, never the author. Also your kind 10050 inbox list, your drafts (kind 31234) and Ona's synced state (kind 30078, `d` = `ona/…`), and kind 24133 NIP-46 traffic to and from Clau for your keys. Everything else is rejected with a reason.
- **Who may read** (a filter hook): a request that can return gift wraps must be signed in (NIP-42), and its `#p` must be only the signed-in key; otherwise it's refused with `auth-required: …` (not signed in) or `restricted: …` (signed in as someone else). Checking the filter is enough: a request limited to `#p` = your key can only return wraps for you. khatru's own `RejectKind04Snoopers` policy does the same for kind 4 messages, and is the model.
- **Signing in:** the relay sends its NIP-42 challenge when a client connects, and its URL (`wss://ona.<name>`) is the one the sign-in event must name.
- **Storage:** khatru's eventstore with Badger (`events/` in Ona's data folder).

**Why not strfry** (looked at first, December 2026): strfry is mature and fast, and its write-policy plugin covers who may write, but restricted reads ([PR #250](https://github.com/hoytech/strfry/pull/250)) were only on master, not in the last tag (1.1.3), and master answered refused reads with `ERROR: auth-required: …` ([issue #270](https://github.com/hoytech/strfry/issues/270)), which clients don't recognise, so they never sign in and retry. Ona would have needed a patched build. Worth another look once a release has both. **Haven** (a personal relay using khatru's storage) was archived in November 2026, and its inbox accepts anything tagging the owner, with nothing specific to gift wraps.

**khatru's own status.** The `github.com/fiatjaf/khatru` repository was archived in January 2026; development continues as `fiatjaf.com/nostr/khatru`, whose README warns that its API still changes. Ona pins the last archived version, v0.19.1, and since 0.2.12 uses its own copy of it (`packages/ona-relay/third_party/khatru`) with a data race in broadcasting fixed; it upgrades on purpose.

**Reaching your Umbrel relay from outside.** Senders must be able to connect to it. The natural URL is `wss://ona.galetaire` with a DANE certificate, served through Castell. That works for Ona users, since they resolve Handshake through Dit. Ordinary Nostr apps can't reach it, which is why each inbox list also names one or two public relays. Port forwarding (or another way in) is still needed for your own relay to receive from outside your network. *Dropped (December 2026):* not needed. Since 0.2.48 the Umbrel can keep its mail on public relays, which senders reach from anywhere; your own relay serves your devices at home.

**Working with existing Nostr apps.** Messages are standard NIP-17, so:

- Ona can write to any Nostr user whose Handshake name's `_nostr` record names their key; a bare npub isn't enough (0.2.27). Mail from a key without such a name arrives, in Unverified.
- A Nostr app that supports NIP-17 can write to `hola@galetaire` if its device resolves Handshake names (Fingertip, Dit) and the inbox list includes a relay it can reach.

## Spam and who may write to you

The relay can't see who sent a message: each wrap is signed with a fresh random key. So filtering happens in two layers.

**At the relay (before anything is stored)**

- Only wraps addressed to your own keys are accepted.
- A proof-of-work minimum (NIP-13) on each wrap makes bulk sending expensive. The owner sets the difficulty.
- A rate limit per address: 60 events, then 10 a minute; also on connections (30, then 1 a minute) and requests (100, then 20 a minute). What an owner signed isn't limited, and requests to the owner's signer get a roomier limit, since everything through a proxy shares an address.

**In the app (after decrypting)**

- Messages from contacts go to the inbox.
- Messages from unknown senders go to a **Requests** folder, like message requests on other platforms.
- Senders are named by their Handshake address once its `_nostr` record names their key (0.2.16); mail from a sender without one waits in Unverified (0.2.27).

Paid delivery (a small Lightning payment to reach a stranger's inbox) would fit, since Umbrel already runs Lightning. *Parked* for later (see the build plan).

## Your PGP key on your name: dropped

The idea was to publish your PGP public key on your name as an OPENPGPKEY record ([RFC 7929](https://www.rfc-editor.org/rfc/rfc7929.html)), for people on ordinary email. *Dropped (December 2026):* it adds little. Only machines that resolve Handshake names can fetch it, the address has no ordinary mailbox for the key to encrypt to, and the RFC is experimental, with few mail apps looking keys up this way.

## Risks and open questions

**Risks**

- **Only Handshake-aware senders can look you up.** A sender must resolve Handshake names with DNSSEC (Dit, Arrel, Fingertip). Everyone else can still reach you by npub, but not by `hola@galetaire`.
- **Relays can drop messages.** Keep two or three inbox relays; Health check shows how much of your mail each public one keeps (0.2.60).
- **The recipient is visible to relays.** NIP-17 hides the sender and the real time, not who the message is for.
- **Losing the key loses the inbox.** Messages are encrypted to the key; a new key can't read old messages. When Ona makes a key, it asks you to keep the secret key somewhere safe before going on; a separate backup guide isn't planned (December 2026).
- **Name expiry.** If the Handshake name lapses, someone else could point it at their key. Ona keeps conversations, aliases and trust by key, and names a sender only while their name's record still names their key: a name that now names another key stops showing for the old one (the NIP-05 rule), and Ona won't write to the old key under that name, saying the name now names another key.

**Open questions**

- [x] What exact syntax does Clau use for `_nostr` today, and can it carry an `inbox` field without breaking Clau? *Settled:* `v=nostr1;pk=<hex>[;relays=…]` from Castell's NOSTR-RECORD.md. Unknown keys are ignored, so `inbox=` is safe; add it to that spec.
- [x] Where does Ona's decryption key live? *Settled:* in Clau's NIP-46 signer on the Umbrel, which already does NIP-44. Ona has no signer of its own; Amber is optional on Android.
- [ ] Should Clau gain per-app permissions (decrypt only) before Ona ships, and can Clau's NIP-46 traffic use Ona's relay?
- [x] Which relay software fits a Raspberry Pi best and supports a write policy plus NIP-42 AUTH? *Settled:* a small relay built on khatru, with Ona's write and read rules as hooks (see "The inbox relay"). strfry was considered and set aside for now.
- [x] How do people outside your home network reach your relay: port forwarding, Tor, or a tunnel? *Dropped:* not needed, since public relays carry mail from outside (0.2.48).
- [ ] How long do public relays keep your mail? *Measured from Ona 0.2.60, Windows 0.1.14 and Android 0.1.58 on:* each time Ona reads a public inbox relay it notes the envelopes there, by id and date (`relays-kept.json`, each device's own). Settings → Health check then says, for each relay, how many envelopes it keeps and the oldest one's date, and which of those seen there before are gone, asking for them by id first, so a relay that lists only its newest few isn't taken for one that dropped them. Your own relay isn't followed, since emptying Trash deletes there. The answer grows with your mail: early on it can only say nothing is gone yet.

## Build plan

Each phase ends with something usable.

1. **Record spec + resolver library.** *Done (December 2026):* `inbox` is in Castell's NOSTR-RECORD.md and Castell's form, and the library is [`packages/ona-resolve`](../packages/ona-resolve). Add `inbox` to Castell's NOSTR-RECORD.md. Then a library that turns `hola@galetaire` into a key and inbox relays: a TXT lookup through Dit, rejecting any answer without the AD flag. Dit has no DoH listener (v0.1 serves plain DNS on port 5300 or 53), so reuse Clau's `lib/dns.js` (also in `hns-login`), which speaks plain DNS and DoH. Only the TXT step; the `nostr.json`-over-DANE fallback waits for phase 2. Small, and every later part uses it.
2. **Command-line send and receive.** *Done (December 2026):* [`packages/ona-cli`](../packages/ona-cli). Tested against fake relays, and live between `belikebill` (key in Clau, over NIP-46) and `fuckyea` (a test key), both ways through `wss://nos.lol`. Use an existing NIP-17 implementation (nostr-tools) on top of the library, with Clau's `bunker://` as the signer. Proves the whole path with two test names before any UI exists.
3. **Umbrel app.** Inbox relay with its write policy, the web inbox, and the connection to Clau's signer. *Built:* [`packages/ona-relay`](../packages/ona-relay), packaged as the Umbrel app [`ona-inbox`](../ona-inbox) (this repository is its community app store; the image is built by `.github/workflows/build-image.yml`). The relay runs on khatru v0.19.1 (a patched copy, see above); the web inbox reads and writes with the key in Clau (NIP-46) or kept by Ona, looks names up through Dit, and also reads the owner's other inbox relays. Tested in Go, with `ona-cli`, and live with Clau and Dit (belikebill and fuckyea over nos.lol). Running it on the Umbrel at `wss://ona.<name>`, reachable from outside: dropped (December 2026), with reaching your relay from outside.
   *Mail features,* so it feels like an email client: one conversation per subject (0.2.2); Inbox, Starred, Sent, Archive and Trash with Undo, read and starred marks kept on the server for every device, and mail-app keyboard shortcuts (0.2.4). Search, and drafts that save themselves, encrypted to yourself as NIP-37 draft wraps on your own relay (0.2.5). Attachments as NIP-17 file messages (kind 15), each file encrypted with its own key and served by your own relay at its public address (0.2.7). Forward, To autocomplete from the people you know, and blocking senders (0.2.8). A People page, and an address check in Settings that tests the whole path a message takes to you (0.2.9). Other people's Ona relays reached by DANE: their certificates are checked against TLSA records Dit validated, for sending and for files (0.2.10). Ona's state synced between your devices as encrypted NIP-78 events on your relay, and Blossom uploads signed by your key, both for the Android app (0.2.11). A race in khatru's broadcasting fixed, and the inbox page easier on a phone (0.2.12). Files sent through public Blossom servers, and signing through Amber, both for the Android app (0.2.13). The repository renamed from ones to ona (0.2.14). Signing in with your nsec in the Android app (0.2.15). Senders named by themselves: the address Ona puts in each message, or a profile's NIP-05, once its `_nostr` record names their key (0.2.16). The inbox's top bar kept in place on long lists, and keys created in the Android app (0.2.17). Addresses read from the TXT record at the name itself, which can be on the Handshake chain (0.2.18). Formatting (Markdown, with a bar of buttons and emoji) and a signature shared by your devices (0.2.19). The inbox laid out as a desktop mail app: full-width rows, and a conversation opened across the page (0.2.20); the newest message first, ticking several conversations to act on at once, and pins (0.2.21); writing across the page instead of in a corner window (0.2.22); the box to select a conversation over its avatar, and a search for emoji (0.2.23); messages across the whole width (0.2.24); writing with the formatting shown, the Markdown a button away (0.2.25); every emoji, searchable by name (0.2.26); names required, to send and to receive, with mail from senders without one held in Unverified (0.2.27); the Android app laid out as phone mail apps are, with a menu and Write at the bottom right (0.2.28); an empty Inbox shown as clear, with the logo (0.2.29); the address check in the Android app too (0.2.30); reactions, sealed and wrapped like the mail (0.2.31); custom emoji, their pictures fetched by Ona only for people you know (0.2.32); the Android app saying which step its first look for mail is at (0.2.33); signatures across the whole width (0.2.34); pictures from a `pic=` field in the `_nostr` record (0.2.35), whose Copy button works over plain http too (0.2.36), and that show on the Umbrel too, with custom emoji and attached photos (0.2.37); forgetting someone from People, with the blocked folded away there (0.2.38); Starred after Drafts in the menu (0.2.39); letters in six palette colours, taken from the name after the @, your own folders inside Archive, and Drafts before Sent in the menu (0.2.40); Requests after Trash, and Archive's folders folded away until its arrow opens them (0.2.41); Signature and Picture in Settings (0.2.42); on the Umbrel, Signature, Picture and Health check as tabs of Settings, under Inbox (0.2.43), then a flat menu with Back to inbox and a Relay tab (0.2.44); Cc and Bcc, Reply apart from Reply all, and a message's font and text size (0.2.45); your name on the Umbrel's Settings page, with whether it works and a field to change it (0.2.46), and on the phone's too (0.2.47); public relays on the Umbrel, without Castell or port forwarding (0.2.48); Connect Clau again, when Clau no longer knows Ona (0.2.49); relay.primal.net, nos.lol and relay.snort.social as the usual public relays (0.2.50); faster drafts and sending, and Send that sends once (0.2.51); signing in on the Umbrel with your secret key too (0.2.52); one Settings page for the Umbrel and the apps, and the apps' engine as a package of its own, ahead of a Windows app (0.2.53); Clau reached through every relay of its link, and checked names remembered (0.2.54); Settings opening again after 0.2.54 broke it (0.2.55); aliases for people, shared by your devices (0.2.56); aliases in the mail lists and messages (0.2.57); a new logo (0.2.58); another, an envelope on a wave, with the old one kept for the empty Inbox (0.2.59); how much of your mail each public relay keeps, in Health check (0.2.60).
4. **Castell integration.** Ona writing the `_nostr` inbox record, `nostr.json` and the OPENPGPKEY record into Castell's zone. *Dropped (December 2026):* you add the record to your name's zone yourself, once, as Settings explains.
5. **Android.** *Done:* its own app, [`apps/ona-android`](../apps/ona-android), with ShakePortal's Handshake engine and Clau, Amber or your key as the signer ([ona-android.md](ona-android.md)). Windows followed ([ona-desktop.md](ona-desktop.md)).
6. **Spam controls.** Proof-of-work settings, the Requests folder (0.2.6: mail from people you've never written to or accepted waits there). Lightning-paid delivery is parked.

**December 2026:** Ona for Linux was released on 16 December ([ona-linux.md](ona-linux.md)), and Ona for Mac as a beta on 18 December ([ona-mac.md](ona-mac.md)), from the Windows app's shell; next, a real Mac's check.

**Parked for later (December 2026):** Lightning payments to reach a stranger's inbox; several names in one inbox; Windows on ARM, and the Microsoft Store.

**Dropped (December 2026):** reaching your Umbrel relay from outside your home, Castell writing your records, your PGP key on your name, instant notifications on Android, a key backup guide, and one app with ShakePortal (Ona and ShakePortal stay two apps sharing the Handshake engine).

## Sources

- [NIP-17: Private Direct Messages](https://github.com/nostr-protocol/nips/blob/master/17.md)
- [NIP-05: Mapping Nostr keys to DNS-based internet identifiers](https://github.com/nostr-protocol/nips/blob/master/05.md)
- [NIP-46: Nostr Remote Signing](https://github.com/nostr-protocol/nips/blob/master/46.md)
- [The `_nostr` record (Castell)](https://github.com/galetaire/castell/blob/main/NOSTR-RECORD.md)

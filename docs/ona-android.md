# Ona for Android: architecture

A plan, December 2026. The goal: **a Nostr app** for Android, Ona's private mail between Handshake names, **as independent as possible**. It resolves Handshake names itself, talks to Nostr relays itself, and keeps working when the Umbrel's Ona is off, as far as the signing key allows.

## Spike results (4 December 2026)

A throwaway Go program joined Ona's mail code (`resolve.go`, `nostrclient.go`, `nip17.go`, `signer.go`) with ShakePortal's Handshake engine (`go/`, without `main.go`). It ran on the PC and as a static binary on the Android 17 emulator, with no Dit, no Umbrel login and no trusted resolver:

| Step | Result |
|---|---|
| Sync Handshake headers from peers, verified on the device | ✓ tip block 358659. Cold start on the emulator 154 s (checkpoint 13 days old); 12–25 s with saved headers |
| Resolve `hi@belikebill` (`hi._nostr.belikebill` TXT) | ✓ proven from the chain: Urkel proof from a peer, checked against the synced headers, then DNSSEC |
| Reach `wss://ona.belikebill` | ✓ address from the chain, certificate matched a TLSA record proven from the on-chain DS |
| Sign in (NIP-42) and read | ✓ |
| Send a NIP-17 message to `hi@belikebill` from a throwaway key | ✓ delivered to `wss://ona.belikebill` and `wss://nos.lol` |
| Read a gift wrap back from `wss://nos.lol` and open it | ✓ |

What it taught:
- **The pieces fit with almost no glue.** The engine's generic `resolveAny` gives Ona's `LookupTXT`; a websocket dialer with ShakePortal's address lookup and a TLSA check in `VerifyConnection` gives DANE for relays and for files.
- **Startup time is the thing to work on.** Every run waits for a fresh header sync, even with saved headers, because ShakePortal only trusts roots after a sync in the same process. The app should keep the engine running as a long-lived service, use saved headers that are recent enough at once, and refresh the checkpoint in each release.
- **`hi@belikebill`'s record lists `wss://ona.belikebill`.** `one.belikebill` doesn't exist on the chain.
- `ona.belikebill`'s certificate has no Stateless DANE proofs, so its TLSA came from the nameservers (DNSSEC from the chain). Both paths work.

## The key finding: ShakePortal already solved the hard part

The hardest part of an independent client is Handshake on the phone: resolving `_nostr.galetaire`, proving it with DNSSEC, and trusting `wss://ona.galetaire`'s certificate. Android can do none of that, and every public Handshake DoH server was down when ShakePortal was built.

ShakePortal does it already, without trusting anyone, and it's proven on a real phone:

- It syncs Handshake block headers from peers and verifies them like a light wallet, starting from a checkpoint built into the app.
- It gets each top-level name's on-chain record as an Urkel proof from a peer, checked against those headers.
- Its own iterative resolver asks the name's nameservers and checks every answer with DNSSEC from the on-chain DS.
- It verifies Stateless DANE certificates, as Castell makes them, offline.

That's **stronger than what Ona on Umbrel does today**: Ona trusts Dit's AD flag, while ShakePortal proves the answer from the chain itself. Both are written in Go:

- Ona's resolution takes any `LookupTXT` function.
- ShakePortal's resolver has a generic `resolveAny(name, qtype)`.

So TXT lookups through ShakePortal's engine fit straight into Ona's `Resolve`.

## What the app is

The phone runs **Ona's own inbox engine** (Go, the same code as on Umbrel) together with **ShakePortal's Handshake engine**, as one Go program inside the app. ShakePortal already uses this pattern: a static Go binary shipped as a native library and run by the app. A Kotlin app on top handles the screens, notifications, files and sharing.

```
 Phone: Ona app
 ┌─────────────────────────────────────────────────────────────┐
 │ Kotlin: screens, notifications, share sheet, files          │
 │         │ loopback API (the same /api/inbox the web uses)   │
 │ Go:  Ona inbox engine ── Handshake engine (from ShakePortal) │
 │      NIP-17, folders,     headers, Urkel proofs, DNSSEC,      │
 │      drafts, files        DANE / Stateless DANE               │
 │      encrypted cache of opened mail                          │
 └───────┬──────────────────────┬───────────────────┬──────────┘
         │ signs, decrypts      │ reads, sends      │ proofs, headers
         ▼                      ▼                   ▼
   Clau (NIP-46)          wss://ona.galetaire   Handshake peers,
   or Amber on the phone  wss://nos.lol,        the names' own
                          recipients' relays    nameservers
```

### What talks to what

**Mail goes straight to and from relays.**
- Reading: the phone signs in (NIP-42) to your own relay (`wss://ona.<name>`, verified with DANE) and to the other relays your `_nostr` record lists.
- Sending: it resolves each recipient's address itself and publishes their gift wraps to that person's inbox relays.

The Umbrel's Ona doesn't have to be running for any of this, but your relay does, if it's in your list.

**Sent mail is already shared.** Ona keeps your own copy of everything you send on your relay, so the phone sees it, and the phone puts its own copies there too.

**Drafts are already shared.** They're NIP-37 events (kind 31234), encrypted to yourself.

**Folders and the people you trust are not shared yet.** Ona keeps marks (folders, starred, read), accepted and blocked senders, and contact names in its own data folder. New on both sides: that state is also kept as an encrypted event addressed to yourself (NIP-78, kind 30078, `d=ona/state`). Each change carries a timestamp and the newest wins. Ona and the phone merge it on every refresh, so the web and the phone agree, and the state is backed up on your relays as a bonus.

**Files.**
- Downloading: from the sender's address (`https://ona.<their name>/<sha256>`), verified with DANE by the Handshake engine, then decrypted on the phone.
- Uploading: needs somewhere to put the encrypted file. New on the Ona side: your relay accepts uploads signed by your key (Blossom, kind 24242), so the phone can put files there.

### The signing key: how independent can it be?

Everything above is independent of the Umbrel's Ona. The key decides the rest:

| | Clau over NIP-46 (recommended first) | Amber (NIP-55), key on the phone |
|---|---|---|
| Where the key is | Stays in Clau, on the Umbrel | On the phone, in Amber |
| Works with the Umbrel off | No: every signature and every opened message asks Clau | Yes, fully |
| Speed | Each new message costs two round trips to Clau; the cache means only new mail pays | Instant |
| Setup | Approve the phone as a second client in Clau (passkey), from a bunker QR code | Import the key into Amber |
| If the phone is lost | Revoke it in Clau; the key is safe | The key is exposed as far as Amber protects it |

The engine already takes any signer (Ona's `Signer` interface). So the app can start with Clau and add Amber as an option, and you pick per phone. Clau can be reached from outside the home network, so Clau mode works anywhere.

### ShakePortal: share the engine, then maybe one app

| | How | Verdict |
|---|---|---|
| Paired apps | Ona asks ShakePortal, as a separate app, to resolve and connect (a bound service or a loopback API) | Two apps that must both be installed and running, plus a protocol between them. Not worth it |
| **Shared engine (recommended)** | Turn ShakePortal's `go/` into an importable package; Ona's phone engine imports it | Same language, no IPC, each app stays whole. Each app syncs its own headers (a few KB a day) |
| One app, later | Ona includes the portal: browsing Handshake sites, plus mail | Easy once the engine is shared: the portal is the VPN, the local proxy and the CA on top of the same engine |

### Notifications without depending on anything

Two modes, and you choose:
- **Check every 15 minutes:** Android's WorkManager does this, battery-friendly and fully independent, but late.
- **Stay connected:** a foreground service keeps the relay subscriptions open. Mail arrives at once, but Android shows a permanent "Ona is connected" notification and it uses some battery.

Later, as an option: your relay pings the phone through UnifiedPush when a wrap arrives for you. The ping carries no content.

## The difficulties

| Difficulty | Why it's hard | Plan |
|---|---|---|
| The key | Real independence needs the key on the phone, and that's a risk | Clau first (key stays home), Amber as an opt-in; the engine supports both |
| Clau's speed | First sync opens every message: two Clau round trips each, up to 45 s timeouts | Encrypted local cache of opened mail, newest first, opened in the background |
| Shared state | Ona and the phone both change folders and blocks, sometimes offline | One state event, a timestamp per change, newest wins; marks and blocks are idempotent, so applying them twice is harmless |
| Both codebases are `package main` | Neither Ona's inbox nor ShakePortal's engine can be imported today | Move Ona's inbox core into its own package (used by the relay and the phone) and ShakePortal's resolver into one. The existing tests cover the move |
| Handshake on the phone | Absence isn't proven (ShakePortal doesn't check NSEC), the first header sync takes ~30 s, and proof services are a fallback | Missing records show as "couldn't verify" rather than "no record"; headers kept between runs; ShakePortal's checkpoint refreshes in each release |
| Uploading files | Ona only takes uploads through the Umbrel-login web page today | Blossom uploads with an owner signature on your relay |
| Running in the background | Android stops idle apps (Doze) | WorkManager polling or a foreground service, your choice |
| Local data | Opened mail on a phone that can be lost | App-private storage encrypted with a key in the Android Keystore; clearing the app clears it |
| Proof of work | Some relays ask senders for it | NIP-13 on the phone: fine for the small amounts relays ask |

Things that were difficulties in the earlier plan and no longer are:
- **Build tools:** Android Studio, Gradle and the SDK are on this PC, building ShakePortal.
- **Signing and publishing:** ShakePortal's release signing and Zapstore publishing already work.
- **Reaching Ona from outside:** the phone no longer needs the Umbrel's web inbox at all.

## Phases

1. **Spike: done (4 December 2026),** see the results at the top.
2. **Libraries: done (4 December 2026).**
   - **ShakePortal: `go/hns`** (`github.com/galetaire/ShakePortal/go/hns`).
     - `hns.New(Config{DataDir, IsICANN, Logf, Report})` gives a `*hns.Resolver`, with `Run` and `Synced`.
     - It has letsdane's `LookupIP` and `LookupTLSA`, plus the new `LookupTXT`, which returns the values, whether they're proven, and NXDOMAIN.
     - The proxy (`go/main.go`) now uses the package too.
     - Tests pass in Linux, live ones included; `TestLookupTXTLive` proves `hi._nostr.belikebill` from the chain.
   - **Ona: three packages** in `packages/ona-relay`.
     - `ona`: the mail engine. It has no khatru, no Badger and no Umbrel code.
     - `relay`: the rules and khatru.
     - `main`: settings, pages and wiring.
   - **What the inbox needs from its surroundings is now passed in:**
     - `ona.Home`: your relay's store and owners. On the Umbrel that's `relay.Home`; on a phone it would be your relay over the network.
     - `SetLookupIP`, for the address check.
     - `ona.Net`: how relays, NIP-11 documents and file hosts are reached. An app sets its own resolver and certificate check there.
   - The JSON API moved with the inbox (`Inbox.ServeAPI`), so an app could serve it on the loopback for its screens.
   - Tests: all 29 kept, plus one for the admin pages and two for `ona.Net`. Race tests pass, and the Docker image builds and runs.
   - A program importing both packages, as the app will, resolved `hi@belikebill` from the chain and signed in to `wss://ona.belikebill` (by DANE) and `wss://nos.lol` through `ona.Net`. Its dependencies include neither khatru, Badger nor letsdane.
   - **Found on the way, fixed in Ona 0.2.10: other people's Ona relays.** `ona.belikebill`'s certificate is vouched for by DANE, not a certificate authority, so plain TLS refused it. The Umbrel's Ona used plain TLS, so sending to someone else's Handshake relay, and downloading files they sent from it, failed; only public relays got through.
     - The fix: `ona.Net` on the Umbrel now resolves through Dit and checks certificates against TLSA records Dit validated (`ona/dane.go`).
     - Checked live: through the real Dit, `wss://ona.belikebill` is accepted with DANE and refused without it.
3. **Ona side.** State as an encrypted NIP-78 event, merged on refresh, and Blossom uploads on your relay. These go out as normal Ona releases and are useful on their own: a state backup.
4. **App 0.1.**
   - Connect to Clau by scanning a bunker QR.
   - Inbox, conversations, reply and compose, with the encrypted cache.
   - Checks every 15 minutes.
   - Distributed through Zapstore and GitHub Releases, like ShakePortal.
5. **Files and sharing.** Attachments both ways, plus the share sheet.
6. **Choices.** Amber as a signer, "stay connected" notifications, Requests, People, search.
7. **Maybe one app.** ShakePortal's portal inside Ona, or Ona inside ShakePortal.

## Questions to settle

- **One app or two:** one app later, or keep ShakePortal and Ona as separate apps sharing the engine?
- **Where the shared Go engine lives:** in the ShakePortal repository as a package, or in its own repository?
- **Notifications:** is a 15-minute check acceptable for 0.1?

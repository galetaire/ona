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

**Folders and the people you trust are shared (Ona 0.2.11).** Ona keeps marks (folders, starred, read), accepted and blocked senders, contact names and your address in its own data folder, and also on your relay, encrypted to yourself (NIP-78, kind 30078, `d=ona/state`). Each entry carries the time it last changed and the newer change wins, entry by entry. Ona and the phone merge it on every refresh, so the web and the phone agree, and the state is backed up on your relay as a bonus.

**Files.**
- Downloading: from the sender's address (`https://ona.<their name>/<sha256>`), verified with DANE by the Handshake engine, then decrypted on the phone.
- Uploading: your relay accepts uploads signed by your key (Blossom, kind 24242, Ona 0.2.11), so the phone puts the encrypted file there. The engine does it with `Inbox.UploadToRelay`.

**Without a relay of your own.** The app also works with public relays only. Your copies, drafts and the synced state go to every public relay you choose, and files to the first public Blossom server that takes them (`Inbox.UploadTo`). It's less safe than your own relay, since public relays may drop old events, but it needs nothing at home.

### The signing key: how independent can it be?

Everything above is independent of the Umbrel's Ona. The key decides the rest:

| | Clau over NIP-46 (recommended first) | Amber (NIP-55), key on the phone | Your nsec, kept by Ona |
|---|---|---|---|
| Where the key is | Stays in Clau, on the Umbrel | On the phone, in Amber | On the phone, in Ona, sealed under a key the Keystore wraps |
| Works with the Umbrel off | No: every signature and every opened message asks Clau | Yes, fully | Yes, fully |
| Speed | Each new message costs two round trips to Clau; the cache means only new mail pays | Instant | Instant |
| Setup | Approve the phone as a second client in Clau (passkey), from a bunker QR code | Import the key into Amber | Paste the nsec, or let Ona create one |
| If the phone is lost | Revoke it in Clau; the key is safe | The key is exposed as far as Amber protects it | The key is exposed as far as Android protects Ona's files and Keystore |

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
| Shared state | Ona and the phone both change folders and blocks, sometimes offline | Done in 0.2.11: a change time per entry, the newer wins, deletions included; shards small enough for Clau to sign |
| Both codebases are `package main` | Neither Ona's inbox nor ShakePortal's engine can be imported today | Move Ona's inbox core into its own package (used by the relay and the phone) and ShakePortal's resolver into one. The existing tests cover the move |
| Handshake on the phone | Absence isn't proven (ShakePortal doesn't check NSEC), the first header sync takes ~30 s, and proof services are a fallback | Missing records show as "couldn't verify" rather than "no record"; headers kept between runs; ShakePortal's checkpoint refreshes in each release |
| Uploading files | Ona only took uploads through the Umbrel-login web page | Done in 0.2.11: Blossom uploads with an owner signature on your relay |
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
3. **Ona side: done (4 December 2026), in Ona 0.2.11.**
   - **Synced state** (`ona/state.go`).
     - Everything `inbox.json` keeps is a set of entries, each with the time it last changed, deletions included. Merging takes the newer change per entry; at the same time a value beats a deletion, then the larger value, so every device picks the same.
     - It's NIP-78 app data on your relay, NIP-44 encrypted to yourself through the signer. Ona merges on every refresh and writes only shards that differ from what's there, so a refresh with nothing new costs Clau nothing.
     - A bunker's requests are NIP-44 encrypted too, so an event it signs must stay well under 64 KiB. The state is split by the first hex digits of each entry's sha256 into shards of at most 24 KiB: one event for most inboxes, 16 or 256 for very large ones. A device that needs more shards blanks the old ones.
     - The relay takes kind 30078 only from owners, with `d` starting `ona/`, and shows it only to its author, signed in.
   - **Blossom uploads** (`ona/blossom.go`): `PUT /upload` with a kind 24242 authorization signed by an owner key, its `x` tag matching the file. The file joins `files/sent` and is served at `/<sha256>`. `UploadBlob` is the client, and `Inbox.UploadToRelay` makes the inbox send its files that way.
   - Tests: two inboxes with one key and one relay converge, including changes made on both at once and a trash emptied on one; uploads are refused to strangers and to expired, tampered or mismatched authorizations.
4. **App 0.1: built (4 December 2026), not yet released.** In `apps/ona-android`.
   - **The engine, `onad`** (`apps/ona-android/go`): Ona's inbox and ShakePortal's `hns`, built as a static Linux program and shipped in the APK as `libonad.so`. The app starts it as a child process; it serves the inbox page, the same `web.Inbox` as the Umbrel's, on the loopback, to whoever has the token the app made.
   - **Your relay is the inbox's home** (`ona/relayhome.go`): drafts, marks and the synced state are kept there, mail you send is stored there, and files go there by Blossom. The phone finds it among the inbox relays your address lists (the first one whose NIP-11 says it's Ona), or you give it in Settings.
   - **Opened mail is cached** (`ona/cache.go`), AES-GCM encrypted with a random key the Android Keystore wraps, so Clau opens each message once.
   - **Handshake on the phone:** addresses and your relay's certificate (TLSA, usage 3) are proven from the chain. ShakePortal's `hns` gained `TrustSaved`: saved headers under 12 hours old are used at once, so a mail check doesn't wait for a sync. Its DNS seeds are now asked at once, and peers get 10 seconds before the proof services are asked: one dead seed made every name lookup on the emulator fail.
   - **Connecting Clau:** a `bunker://` link opens Ona (scanned with the camera, or tapped), or it's pasted in the page, as on the Umbrel.
   - **Checks every 15 minutes** with JobScheduler, even with Ona closed, and notifies one line per sender ("Request from …" for people you haven't written to). The lock screen shows only "New mail".
   - **Checked on the Android 17 emulator,** against a real Ona relay on the computer: mail arrived and opened, a request showed as one, drafts saved to the relay and came back after a reinstall, the check notified with the sender's npub, the notification opened Ona, and `hi@belikebill` was checked from the chain in 3 seconds. Sending failed only because the test sender has no inbox relays, as it should.
   - **Found on the way: a data race in khatru** v0.19.1, the relay library. Sending an event read the list of subscriptions while a client closing one changed it. The phone's test found it, since the phone keeps one connection open. Ona's rules check every receiver again, so no mail went to the wrong person. Ona's relay now uses a copy of khatru with that fixed (`packages/ona-relay/third_party/khatru`), from Ona 0.2.12.
   - **Without a relay of your own (5 December 2026):** the phone can keep everything on public relays instead (`apps/ona-android/go/publichome.go`).
     - Your copies, drafts and the synced state are written to every relay chosen, and it's enough that one takes them. Reading merges them all, each event once, and of a replaceable event (a draft, a piece of the state) only the newest, since a relay that missed an update still has the old one.
     - Files go to public Blossom servers, the first that takes them (`Inbox.UploadTo`, which also accepts a 201 now).
     - The defaults are nos.lol, bitcoiner.social and relay.primal.net, and blossom.primal.net and nostr.download for files; Settings can change them. The Blossom servers were checked to take an upload from any key with a signed preflight, uploading nothing.
     - Until Ona finds your relay from your address, it uses public relays. Choosing them in Settings keeps it there, even if your address lists an Ona relay; giving a relay goes back.
     - Tested in Go with local relays standing in for public ones: mail that reached one relay arrives, a file falls back past a dead server, your copies reach every relay, and a second phone with the same key sees the sent mail, the star and the draft. On the emulator, Settings switched to two relays on the computer, and mail delivered to the second showed as a request.
     - Not yet tried against the real public relays: whether they keep gift wraps, drafts and app data from any key for long.
   - **Amber beside Clau (5 December 2026):** a NIP-55 signer app such as Amber can hold the key on the phone instead (`apps/ona-android/go/nip55.go`, `SignerApp.kt`).
     - onad can't call another app, so it asks the Ona app over its own pipes: a line `@nip55 {request}` on its stdout, the answer as a line on its stdin. Only the app holds those pipes. The log moved to stderr.
     - The app asks the signer's content provider first, which answers in the background for what you told the signer to remember. Otherwise it opens the signer for you to approve, one request at a time, if Ona is on the screen. The 15-minute check can only use what's remembered.
     - Connecting asks for the public key and, in the same approval, for the permissions Ona needs: signing relay sign-ins (22242), seals (13), drafts (31234), the synced state (30078) and Blossom uploads (24242), and NIP-44 encrypting and decrypting.
     - Every signature is checked. The choice is kept in `amber.json`; the newer of it and Clau's session wins at startup, and choosing one forgets the other.
     - On the phone only: the engine marks the inbox page as the Android app's, so its welcome screen offers Amber beside Clau. Settings' Clau section became Signing.
     - Tested in Go with a fake signer app on the pipes: connecting (an npub answer, as older Amber versions give), mail opened and sent through it, the choice kept after a restart, a refusal, and disconnecting. On the emulator, without a signer app installed, the welcome screen offers Amber and says none is installed.
     - Checked on the emulator with Amber 6.6.9 and a throwaway key: Amber asked for exactly Ona's seven permissions; once remembered, mail was opened and drafts were signed in the background; with a permission set to Ask, Amber opened for approval and the draft saved. After the inbox files were removed, the draft and the mail came back from the relays, and Ona still signed through Amber after a restart. Not tried: sending to someone else.
   - **Found by the race tests (Ona 0.2.13):** onad's module built with khatru v0.19.1 itself, not the relay's fixed copy, since a module's `replace` doesn't carry over to the modules that use it; its `go.mod` now names the copy too. And the relay's in-memory test store (`relay.MemoryStore`) read and wrote its events with no lock; it takes one now. Neither touched real mail: the Umbrel's relay stores in Badger, and onad doesn't run a relay.
   - **Your secret key (Ona 0.2.15, app 0.1.3):** a third way to sign, beside Clau and Amber: you paste your nsec and Ona keeps it (`apps/ona-android/go/nsec.go`).
     - `onad` seals it into `key.bin` with AES-GCM, under a key derived (HKDF) from the opened-mail cache key, which the Android Keystore wraps. The key is never written in the clear, and a copy of the app's files can't open it. The app already keeps no backups.
     - It's read as an nsec or 64 hex characters. An npub or an ncryptsec gets its own explanation, and no error repeats what was pasted. The field is a password field.
     - The newest of `key.bin`, `amber.json` and Clau's `signer.json` wins at startup, and choosing one deletes the others; connecting Clau does so only once the link is taken. Settings can forget the key, after a confirmation.
     - The page's alerts, confirmations and prompts now show without Android's "The page at http://127.0.0.1 says:" title.
     - Tested in Go (reading keys, refusing an npub without repeating it, key.bin holding nothing in the clear and opening only with the app's key, mail opened, a restart, switching to Amber and back, forgetting) and on the emulator with a throwaway key: signing in from the welcome screen, a restart, Settings, and forgetting it.
   - **Senders named by themselves (Ona 0.2.16, app 0.1.4):** the engine's `naming.go`, so the phone does what the Umbrel does. Each message Ona sends carries your address; mail from a key without a name is named from the address in it, or from the `nip05` in the sender's profile, once that address's `_nostr` record names the same key. On the phone the record is proven the way every address is, through the DNSSEC chain. Names you gave stay, and named senders stay in Requests. Tested in Go with a sender from Ona, one from another app with a profile, an impostor claiming someone else's address, a profile naming an address that isn't theirs, a forged profile, and a sender named by hand.
   - **Cc, Bcc, fonts (Ona 0.2.45, app 0.1.33):** `cc.go`. Cc'd people are `p` tags like To, marked with a fourth element, `["p", <key>, <relay or "">, "cc"]`, so other apps see one more recipient. Bcc'd people get the same rumor (same id) gift-wrapped to them, with no `p` tag; who you Bcc'd is the synced state entry `bcc:<message id>` (dropped when the message is deleted for good), and someone who finds a message without their key in it was Bcc'd. To, Cc and Bcc hold at most 30 people together; someone in two fields stays in the first; Bcc alone works. A message's font (`arial`, `georgia`, `times`, `verdana`, `courier`) and size (`small`, `large`, `huge`) are its tags `font` and `font-size`, empty for Ona's own font and the usual size; drafts keep them with `ona-cc` and `ona-bcc`. The page: Cc and Bcc links on the To line open their fields; message headers say "to … · cc … · bcc …" (Bcc only on your own, or "bcc me"); Reply answers the sender, Reply all (`a`) everyone but Bcc, warning when you were Bcc'd; font and size pickers start the formatting bar of the writer and replies. Tested in Go between four Onas (who sees what, the Bcc list after a restart and in the state, emptying Trash, duplicates, Bcc only, limits, drafts) in a browser against a stand-in server, and on the emulator (the Cc and Bcc links, the font list, Courier New in the writer).
   - **Relay tab on the Umbrel (Ona 0.2.44, app 0.1.32):** the Umbrel's Settings menu is flat: Back to inbox (an arrow; it only leaves Settings), then Signature, Picture, Relay and Health check at the same level, and Light mode and Settings at the bottom. Relay (`setup#relay`) holds the relay settings (owner keys, address, proof of work) and Publishing it; the Settings tab keeps Mail waiting. Only `admin.html` changed; the app's version moves to stay in step. Checked in a browser against a stand-in server, wide and narrow.
   - **Settings tabs on the Umbrel (Ona 0.2.43, app 0.1.31):** the Umbrel's Settings page has its own sidebar: Inbox (back to the inbox) with Signature, Picture and Health check under it, then Light mode and Settings. Each is a tab of the page (`setup#signature`, `#picture`, `#health`); Health check holds "Check your address". Signature and Picture are the inbox page's own editors in a frame: framed at `./#signature` or `./#picture`, the inbox page shows only that editor as a card, keeps the hash so a reload shows it again, stays open after Save, ignores the mail shortcuts, follows the theme toggle, and tells the Settings page its height (with the emoji picker open too). Not signed in, it says to sign in to the inbox first. The phone's Settings is unchanged; the app takes the new inbox page only to stay in step. Checked in a browser against a stand-in server (tabs, saving, a picture upload, the emoji picker, the check, light and dark, a narrow window, a reload, the page alone at `#signature`); not yet on a real Umbrel.
   - **Signature and Picture in Settings (Ona 0.2.42, app 0.1.30):** they left the drawer. On the phone, Settings starts with "Your messages" and its two buttons; on the Umbrel they hang under Settings in its sidebar. Both open the inbox page at `#signature` or `#picture`, which shows that sheet alone on a plain page and goes back in history to Settings when it closes (the pages send no referrer, so it goes by the history), so Back from Settings still reaches the inbox in one step. Checked in the browser and on the emulator.
   - **Requests after Trash, Archive folded (Ona 0.2.41, app 0.1.29):** the menu is now Inbox, Drafts, Sent, Starred, Archive, Trash, Requests, Unverified, People. Archive's folders and New folder start hidden; the arrow at the end of Archive's row shows and hides them (Archive itself still opens with a tap on its name). Checked in the browser, in the Android layout too, and on the emulator.
   - **Letter colours, folders in Archive (Ona 0.2.40, app 0.1.28):** the menu is now Inbox, Requests, Drafts, Sent, Starred, Archive, Trash, Unverified, People, and your own folders hang under Archive in the drawer (orange, with New folder at the end); Move to folder files a conversation or a selection there, rename and delete are on the folder's list, and deleting one leaves its mail in Archive. The folders sync with the Umbrel as state entries (`folder:` and `box:`), the message's folder apart from its mark so an older Ona still sees it archived. Without a picture, the round avatar shows the first letter of the name after the @ (M for hi@marcnadal), and each letter has its own colour among six from the palette (Harbour, a deep Signal orange, a deep Sky, Foam, Signal orange, Sky), so the same letter always looks the same. Checked in the browser, and the drawer on the emulator.
   - **Starred after Drafts (Ona 0.2.39, app 0.1.27):** the menu, in the drawer and on the Umbrel, is now Inbox, Requests, Sent, Drafts, Starred, Archive, Trash, Unverified, People. Only the order of the buttons changed. Checked in the browser.
   - **Forgetting someone (Ona 0.2.38, app 0.1.26):** "Forget" on a person's page in People moves every conversation they're in to Trash, group ones too (the confirmation says how many, and how many have other people in them), and forgets their name, that you accepted them, their name checks and their picture. People isn't a stored list: it's worked out from mail, names, acceptances and blocks, so their mail in Trash would bring them straight back. So forgetting is a synced state entry, `f:<key>` with the time (older Onas keep it as an unknown entry): mail from before it no longer makes them someone you know, gives them a name or puts them in Unverified, and the page doesn't list them for it. If they write again they're a stranger, in Requests. Blocked people can't be forgotten (it would forget the block too: unblock first). Undo stops forgetting them, puts each message back in its folder, accepts them again and names them again from their record. People also keeps "Blocked" folded, with its count, until you open it (a search still finds them). `TestForget` covers it, through a refresh, a restart and the API; checked in the browser with the Undo.
   - **Pictures on the Umbrel (Ona 0.2.37, app 0.1.25):** the page shows pictures through `blob:` links it makes from what Ona gives it (people's pictures, custom emoji, attached photos), but the Umbrel served it with `default-src 'self'` and no `img-src`, which blocks them: a picture showed as its dark background with the edge of a broken image, a custom emoji as `:name:`, and an attached photo as a file to download. The policy now has `img-src 'self' blob:`; blob links are only ever the page's own, so no other host's pictures load. The phone's engine sends no such policy, so the app was never affected. Reproduced in the browser with the old policy and checked with the new one; `TestPagePolicy` holds it.
   - **Copying the picture's text (Ona 0.2.36, app 0.1.24):** the Copy button under an uploaded picture used only `navigator.clipboard`, which a browser offers only to https and localhost pages, so on the Umbrel at `http://umbrel.local` it did nothing. It now falls back to copying a hidden text box, as Settings' Copy buttons do, and if that fails too it selects the text and says so. Checked in the browser with the clipboard API taken away: the exact `pic=…` text reached the system clipboard.
   - **Pictures (Ona 0.2.35, app 0.1.23):** a `pic=<https address>` field in a name's `_nostr` record is its picture, shown round next to the name in the list, the conversation and People, with the letter while it loads or when there's none. The engine fetches pictures like custom emoji: only for you and people you know, when mail arrives, at most 256 KB, PNG/GIF/WebP/JPEG by their bytes, from public addresses only, kept in the encrypted cache; if the address ends in a sha256 (Blossom style) the bytes must match it. Each name's record is read again at most once a day (`avatars.json`). "Picture" in the drawer makes the chosen photo square, 256 pixels and WebP in the page (which also drops what the camera wrote into it), uploads it to your Blossom servers, and shows the exact `pic=…` text to add to your record; Ona doesn't change the record. The address check in Settings gets a "Your picture" step. Checked with Go tests (race too), in the browser, and on the emulator (the drawer and the sheet; no upload, which would go to public Blossom servers).
   - **Signatures across the width (Ona 0.2.34, app 0.1.22):** a signature, in the editor and in messages, was held to 46 characters wide, so on a phone it wrapped well before the edge. Now only the dashed line over it is that short; the text takes the whole width. Checked in the browser at phone and desktop size, in both themes.
   - **Showing the wait (Ona 0.2.33, app 0.1.21):** opening the app showed "Looking for mail…" until the first refresh was done, which on a phone can take a while. The inbox's status now says which step a refresh is at (`stage`: reading your relay, checking your address, reading your inbox relays with how many are done, opening with how many, checking senders' names, finishing), and the engine adds `handshake` while a step that looks up Handshake names waits for the chain's headers to sync (`handshakeSynced`, from ShakePortal's `Synced`). The app shows it in place of "Looking for mail…": "Syncing with the Handshake network…", "Reading your relay…", "Checking your address…", "Reading your inbox relays (1 of 2)…", "Opening 17 of 48…", "Checking who wrote to you…" (naming senders), "Almost done…" (custom emoji and the synced state). The Umbrel's page keeps "Looking for mail…". Tested in Go (`TestRefreshStage`), in the browser at phone size against a fake engine walking through the steps, and on the emulator (where the test identity, with no address and saved headers, gets through in a second or two).
   - **Custom emoji (Ona 0.2.32, app 0.1.20):** NIP-30 `:name:` in messages and reactions shows as its picture (`emoji.go`). The engine fetches the pictures, never the WebView: only for people you know, as the mail arrives (not as you read), over https from public addresses (through `Net`, so with DANE for Handshake hosts), at most 256 KB, PNG, GIF, WebP or JPEG by their bytes. On the phone they're also kept in `emoji/`, sealed with the same Keystore-protected key as the opened-mail cache, so a restart doesn't fetch them again. The page gets them from `GET /api/inbox/emoji/<id>` and never sees their addresses. Choosing someone's custom emoji reaction sends the same picture. Tested in Go (`TestCustomEmoji`: strangers' pictures never fetched, one fetch each, SVG and oversized pictures refused, no private addresses, the encrypted cache across a restart) and in the browser at phone size.
   - **Reactions (Ona 0.2.31, app 0.1.19):** an emoji under any message, from the same engine and page as the Umbrel (`reactions.go`, `POST /api/inbox/react`), so nothing in the app changed but the version. Each is a NIP-25 kind 7 rumor sealed and wrapped for each person in the conversation and for yourself, like the mail; one per person per message (the newest), and changing or taking one back also sends a wrapped NIP-09 kind 5 for the old one. Only people in the conversation count, blocked senders don't show, and a custom emoji (NIP-30) shows as its `:name:` until custom emoji are shown. Tested in Go (`TestReactions`, between two Onas with their own relays) and in the browser at phone size.
   - **The address check (Ona 0.2.30, app 0.1.18):** Settings has a "Check your address" button, as the Umbrel's settings do, with the steps a phone has: how Ona signs (your key, Amber or Clau), your address's record (proven from the Handshake chain) and that it names your key, the inbox relays it lists, and each of them signed in to and read, your own relay included (reached with DANE). The Umbrel's other steps (Clau as the signer, the owner key, reaching its relay from outside with a one-time token) aren't there: the engine answers `POST /api/inbox/check` with `Inbox.CheckPhone`. On both, a relay with no mail for you yet says so, since reading there doesn't prove it takes mail from others. Tested in Go (`TestCheck`, `TestEngine`), in the browser at phone size, and on the emulator.
   - **Everything clear (Ona 0.2.29, app 0.1.17):** an empty Inbox no longer switches between "No mail yet" and "Looking for mail…" each time Ona looks again: "Looking for mail…" shows only on the first look, and after that an empty Inbox shows Ona's logo, cut round, and "Everything clear!" (on the Umbrel too). In the app the folder's name sits on the line under the search bar, beside Refresh, instead of on a line of its own. The launcher icon is made again from the new `ona.svg`: `scripts/svg2vector.py` now applies the paths' `transform` matrices, which it had left out, so the lines they move were missing from the icon. Tested in the browser at phone and desktop sizes and on the emulator (the icon, the empty Inbox, the header).
   - **A phone mail app's layout (Ona 0.2.28, app 0.1.16):** the folders, Write, Signature, the theme and Settings no longer sit in a row of icons across the top. On top there's a menu button (three lines), the search bar and Refresh, with the folder's name under them; the menu slides in from the left with the folders by name, their counts, and Signature, the theme and Settings at the bottom, and closes on a folder, a tap beside it, `Esc` or the phone's back button. Write floats at the bottom right, with its pencil and its name, over the list (not over an open conversation or a message being written), and the list scrolls clear of it. Only in the app, on a phone-sized screen: the Umbrel's page, and the app on a wide screen, are unchanged. On both, Unverified moves down the list of folders, between Trash and People. Tested in the browser at phone and desktop sizes and on the emulator (the menu, a folder, the back button).
   - **Names required (Ona 0.2.27, app 0.1.15):** Ona is mail between Handshake names, and now it holds to that, on the phone and on the Umbrel alike.
     - Sending needs your own address: it's looked up (with DNSSEC) as you send, and nothing goes out if it doesn't name the key you sign with, or can't be checked just then. Writing goes only to names; an npub is taken only for someone whose name Ona already has, and that name must still name the key.
     - Mail from a sender without a name whose record has their key waits in a new Unverified folder, with the reason ("xavi@port names another key", "They gave no Handshake name…"), and shows nowhere else: not in the Inbox, Requests or search. It can be deleted, blocked or checked again, but not answered. Nothing is deleted on its own, so a resolver that's down can't lose mail.
     - The check (`naming.go`) runs as mail arrives: a sender's address in their message, else their profile's, up to 16 senders per refresh. Every name is checked again each day, so one that stops naming its key moves its sender's mail to Unverified (the name is removed, on every device). A lookup that gets no answer, or none validated, proves nothing: names are kept and it's tried again in 5 minutes. The checks are kept in `names-checked.json`, on each device.
     - People lists those without a confirmed name apart, and To suggests only people with a name. Tested in Go (a name that moves to another key and comes back, a resolver that's down, sending by npub with and without a name, without an address and from one that names another key) and in the browser.
   - **Every emoji (Ona 0.2.26, app 0.1.14):** the emoji picker had about 160; now it has all 1,841 standard emoji as of Unicode 15.1, each with its name: faces, people, animals, food, objects and symbols, the 259 country flags (and England, Scotland and Wales), keycaps, and those made of two joined, such as a woman running or the rainbow flag. The everyday ones still come first, with their friendlier words ("lol", "happy"); the search finds any of them by any word of its name ("melting", "spain", "avocado", "woman run"), and scrolling down reaches the rest, drawn a few hundred at a time so the picker opens at once. The list was made from Python's Unicode names and Node's list of the emoji that phones and browsers draw, and is part of the page, so nothing is fetched. Tested in the browser and on the emulator, where the flags and joined emoji show.
   - **Writing with the formatting shown (Ona 0.2.25, app 0.1.13):** a message being written (and a reply, and the signature) shows its formatting as it's written, bold as bold and a list as a list, instead of the Markdown marks. The bar's last button, which showed a preview, now shows the Markdown, editable, in a code font, and the formatting again; Ona remembers the choice. The message itself is unchanged: the formatted view writes Markdown into the text box underneath, which is what's saved and sent. The bar's buttons work in both views; a link gets a small box for its address (to add, change or remove it). Pasting keeps bold, italics, links, lists and the like as Markdown and drops everything else, scripts and pictures included. Tested in the browser (Markdown turned into the formatted view and back gives the same text for lists, quotes, tables, code, the signature and a forwarded message; typing, every button, the Markdown view, the reply and signature boxes, pasting from Google Docs) and on the emulator (bold and emoji with the phone's keyboard).
   - **Messages across the whole width (Ona 0.2.24, app 0.1.12):** a message's text no longer stops at about 76 characters a line, and the message cards, the reply box and the new message no longer stop at 1120 pixels: on a wide screen they fill the pane, with the same margins as before.
   - **The box under the avatar, and a search for emoji (Ona 0.2.23, app 0.1.11):** a row's box to tick no longer has a column of its own: it lies over the avatar, showing when the pointer is on the avatar and on every row once one is ticked; on the phone a tap on the avatar ticks the row. Select all stays in the column header. The emoji picker gets a search box over the emoji, which finds them by name ("heart", "thumbs up", "fire"); Enter puts in the first one, and with a mouse the search takes the typing at once. About 30 more emoji, food, animals and travel among them. Tested in the browser at desktop and phone sizes and on the emulator.
   - **Writing across the page (Ona 0.2.22, app 0.1.10):** Write (and Forward) no longer opens a small window in the bottom-right corner. The new message takes the whole right side, as an open conversation does: a bar with the way back ("‹ Inbox", or "‹ Back" over a conversation), a large "New message" heading, and To, Subject, the formatting bar and a message box that fills the height, with Send at the bottom. Going back, pressing `Esc`, the phone's back button or choosing a folder saves it as a draft. On the phone the top bar stays, and Send stays in view with the keyboard up. Tested in the browser at desktop and phone sizes and on the emulator.
   - **Newest first, pins and choosing several (Ona 0.2.21, app 0.1.9):** an open conversation shows its newest message on top, with Reply, Forward and New subject right under it, and the earlier messages below ("Earlier in this conversation"), newest to oldest. Each row in a folder has a box to tick; a bar then archives, deletes, marks as read or unread, or pins the ones ticked, or ticks the whole folder (`Shift`+click for a run, `Esc` to clear, Undo after a move). Pinned conversations stay at the top of their folder (`p` on the one open); the pin is a fourth flag on each message's mark, so it syncs between the phone and the Umbrel with the rest. Tested with Go tests (the pin syncing), in the browser at desktop and phone sizes (a run of rows, ticking all, archiving 60 and undoing, marking read, pinning) and on the emulator.
   - **The inbox laid out as a mail app (Ona 0.2.20, app 0.1.8):** the list and the open conversation no longer share the screen on a computer. A folder's list takes the whole right side, as a table of rows (From or To, Subject with the start of the message, Received), and opening a conversation replaces it, with "‹ Inbox" (the folder's name) to go back, its actions on the right, a large subject, wider message cards and Reply, Forward and New subject under them. On the phone the list keeps its stacked rows and the open conversation gets the same look. Tested in the browser at desktop and phone sizes (each folder, People, going back, `j` and `u`) and on the emulator.
   - **Formatting and a signature (Ona 0.2.19, app 0.1.7):** in the shared inbox page, so on the phone and on the Umbrel alike.
     - A formatting bar over new messages and replies: bold, italic, strikethrough, superscript, link, bulleted and numbered lists, quote, code, code block, table, emoji and preview. It writes Markdown into the text, so the message stays plain text, as NIP-17 expects, and other Nostr apps still read it. On the phone the bar scrolls sideways.
     - Ona reads that Markdown with a small renderer of its own (no dependency): it escapes everything first, makes only the tags it knows, and links only to `http(s)`, `mailto:` and `nostr:` (on the phone they open outside the app). Lists and snippets lose their marks in the message list.
     - The signature is an entry of the inbox's state (`signature`, up to 2,000 characters), so it reaches every device through the encrypted state on your relay. `PUT /api/inbox/signature` sets it. New messages, replies and forwards get it after a `-- ` line, which Ona shows greyed under a dashed line. A message with only a signature counts as empty, for sending and for drafts.
     - Tested in Go (the signature syncing from one device to the other, trimmed, too long refused), in the browser (each button, undoing bold, lists going on with Enter and ending on an empty item, tables, links, emoji, preview, a signature swapped in an open message, scripts and `javascript:` links left as text) and on the emulator (the bar, the emoji picker, the signature saved and added to a new message, the preview).
   - **Your public key in Settings (app 0.1.7):** Settings starts with your npub and its hex form, each with a Copy button: the npub to give people, the hex for a record's `pk=`. A public key isn't secret, so it goes on the ordinary clipboard (`navigator.clipboard`, or `execCommand('copy')` if the page may not), not through `OnaSecret`. The engine's `/api/phone` now gives `npub` with `pubkey`. Tested in Go and on the emulator: both copies pasted back exactly.
   - **Addresses on the chain (Ona 0.2.18, app 0.1.6):** an address can resolve from the TXT record at the name itself, which a Handshake name can hold on the chain, so it needs no nameserver (`NOSTR-RECORD.md` in Castell: `v=nostr1;name=<local>;pk=…;inbox=…`, or nostr.name's `nostr:<npub>` for the bare name). It's read only when the `_nostr` record gives no key.
     - On the phone, ShakePortal's `hns` reads the TXT records of a name's on-chain record (it skipped them before) and answers TXT at a top-level name from them, as hnsd's root does even when the name has nameservers. They count as proven only when the record's Urkel proof leads to a tree root of the checked block headers, not when the proof services merely agree. A name with no nameservers has nothing under it, so `_nostr.<name>` is a clean "no such name" there instead of an error.
     - On the Umbrel, Dit (hnsd) answers it the same way, signed by its root key.
     - Tested in Go (the engine, ShakePortal's resolver, and `ona-resolve` with the same cases): addresses chosen by `name=`, nostr.name's formats for the bare name only, a `_nostr` record winning over the name's, no nameserver at all, answers not validated, two keys. Not tried against a real name: none with an on-chain Nostr record was found.
   - **Your keys made by Ona (Ona 0.2.17, app 0.1.5):** "Create your keys" on the welcome screen, for someone new to Nostr.
     - `onad` makes the pair with go-nostr's `GeneratePrivateKey`, the library Ona already uses: 40 bytes from Go's `crypto/rand` (the kernel's getrandom on Android), reduced to a valid secp256k1 key. No new dependency.
     - The page shows the npub and the nsec, says the nsec is the only way back in, and starts only once you tick that you've kept it. Until then nothing is kept; going back forgets the pair. Then it's kept as a pasted nsec is, in `key.bin`.
     - Settings can show the kept secret key again, after a confirmation. While a secret key is on the screen the window is `FLAG_SECURE`, so it stays out of screenshots, screen recordings and the recent apps. Copy marks the clip sensitive, so the clipboard doesn't preview it, and clears it a minute later when Ona is in front. The engine's answers are `Cache-Control: no-store`.
     - Tested in Go (20 pairs, each valid and different, nothing kept until used, shown back from Settings only while Ona signs with it) and on the emulator: creating, copying, Start refused until the box is ticked, the secure flag on while the key is shown and off after, showing and hiding it in Settings, and forgetting it.
     - A new key has no Handshake name and no kind 10050 list, so mail can reach it only once a `_nostr` record names it.
   - **The inbox's top bar on long lists (Ona 0.2.17, app 0.1.5):** with many messages the list's row grew to the whole list's height, squeezing the bar of buttons and scrolling the page. The row is now `minmax(0, 1fr)`, so the list scrolls inside it, in every folder, on the phone and on the Umbrel.
   - **The repository renamed (Ona 0.2.14, app 0.1.2):** `galetaire/ones` became `galetaire/ona`, and the Go modules with it. An Ona relay is recognised by the software its NIP-11 document names, so the app accepts the new address and the old one, which relays from before 0.2.14 still give.
   - **Still to do before a release:** signing in with Clau on a real phone (the passkey can't be tried on the emulator), a release keystore, and the Zapstore and GitHub Releases steps, like ShakePortal's.
5. **Files and sharing.** Attachments both ways, plus the share sheet.
6. **Choices.** "Stay connected" notifications, Requests, People, search.
7. **Maybe one app.** ShakePortal's portal inside Ona, or Ona inside ShakePortal.

## Questions to settle

- **One app or two:** one app later, or keep ShakePortal and Ona as separate apps sharing the engine?
- **Where the shared Go engine lives:** in the ShakePortal repository as a package, or in its own repository?
- **Notifications:** is a 15-minute check acceptable for 0.1? It's what 0.1 does.

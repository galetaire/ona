# ona-relay

Ona on the Umbrel, phase 3 in the [design doc](../../docs/ona-design.md):

- **the inbox relay**, a small Nostr relay built on
  [khatru](https://github.com/fiatjaf/khatru) that keeps private messages
  (NIP-17 gift wraps) for its owner keys, and hands them only to the owner;
- **the web inbox**, behind the Umbrel login, to read and write messages with
  the key in Clau.

## The web inbox

The app's page (`/`). Connect Clau once with a bunker link from Clau's Nostr
page; Ona keeps the session in `signer.json` (a client key Clau approved,
never your key) and reconnects after a restart. If Clau forgets Ona (its key
entered again, or Ona removed from its apps), Clau answers "This app isn’t
connected to Clau"; Ona notes it (`signerForgotten` in the inbox's status,
cleared by any later answer), the inbox shows **Connect Clau again**, which
takes a new link without signing out first, and the health check fails its
Clau step. Or paste your secret key (nsec) instead (`key.go`): Ona keeps it
in `key.json`, readable only by Ona, and uses it after a restart. It's the
simplest way, but anyone who can read the Umbrel's disk or its backups could
use it; Clau keeps the key apart. Whichever you chose last is used: the key
forgets Clau's session, and connecting Clau forgets the key. **Sign out** in
Settings forgets both. Then:

- **Reading.** Messages for your key come from this relay's store, and from
  your other inbox relays, the `inbox=` list of your address's record (such as
  `wss://nos.lol`), where Ona signs in (NIP-42) through Clau. Your address's
  record is checked again with DNSSEC each time. Clau opens every message (two
  NIP-44 decryptions); the opened text stays in memory only, so on disk there
  are only the encrypted gift wraps. The store is read every 10 seconds, other
  relays every 5 minutes or on Refresh.
- **Writing.** Only from a name, and only to names. Your own address is
  looked up as you send, and nothing goes out unless its record names the key
  you sign with. Recipients are Handshake addresses (looked up through Dit;
  anything not validated with DNSSEC is refused); an npub is taken only for
  someone Ona already has a name for, and that name must still name the key.
  Clau seals the message; Ona wraps it with a fresh key, adds the proof
  of work a recipient's relay asks for in its NIP-11 document (up to 24 bits),
  and publishes it. Your own copy goes straight into this relay's store, as do
  messages to its other owners.
- **Layout.** As in a desktop mail app, a folder's list fills the page:
  one row per conversation, with who, the subject and how it starts, and
  when. Opening one shows it across the page, under a bar with the way back
  to the folder and its actions. The newest message is on top, with Reply
  (Reply all when there are several people), Forward and New subject right
  under it, and the earlier ones below, newest to oldest. Writing a new
  message (or forwarding one) takes the same place, with the way back
  saving it as a draft. On a phone the rows stack the same three things.
  In Ona's Android app on a phone the page is laid out as phone mail apps
  are: a menu button and the search bar on top, the folders in a menu that
  slides in from the left, and Write at the bottom right.
- **Selecting and pinning.** Each row's box to tick lies under its avatar:
  it shows when the pointer is on the avatar (on a phone, a tap there
  ticks it), and on every row once one is ticked. Ticking one shows a bar to archive, delete, mark as read or unread, or pin the ones ticked,
  and to tick every conversation in the folder. `Shift`+click ticks a run of
  rows and `Esc` clears them; an Undo follows a move. Pinned conversations
  stay at the top of their folder, above the rest, and `p` pins or unpins
  the one open. Pins sync with the other marks.
- **Conversations and folders.** As in email, each subject is its own
  conversation, and replies join the one they answer. Inbox, Starred, Sent,
  Archive and Trash work as in other mail apps: archiving takes a conversation
  out of the Inbox until someone writes again, and Trash empties itself after
  30 days. Folder, read, starred and pinned marks are kept per message in
  `inbox.json`, so every device sees the same. Deleting for good removes the
  copy in this relay's store; copies on other relays (such as nos.lol) can't
  be deleted, since each gift wrap is signed by a one-time key, so Ona keeps
  hiding them. Keys: `c` write, `/` search, `j`/`k` next and previous, `e`
  archive, `v` move to a folder, `#` delete, `Shift+U` mark unread, `s` star, `p` pin, `a` accept, `f`
  forward, `r` reply, `u` or `Esc` back. As you type in To, Ona suggests the
  people you know, the ones you wrote with last first.
- **Folders in Archive.** Your own folders hang under Archive in the menu,
  folded away until the arrow on Archive's row shows them (New folder, or Move to folder on a conversation or a selection, where a
  new one can be made too). Archive itself lists what's in none of them.
  Rename or delete a folder from its list; deleting one leaves its mail in
  Archive. The folders and what's in each are part of the state your devices
  share (`folders.go`); a message's folder is its own entry, so an older Ona
  still sees it as archived.
- **Requests.** Mail from someone you've never written to waits in Requests,
  like message requests in other apps, so your Inbox holds only people you
  know. Accept a sender to move their mail to the Inbox from then on, or
  delete it; replying accepts them too. Ona works out who you know on the
  server, so every device sorts mail the same way: anyone you've written to,
  from any app, and the senders you accepted (kept in `inbox.json`).
- **Unverified.** Ona is mail between Handshake names: mail from a sender
  without a name whose `_nostr` record (with DNSSEC) has their key waits in
  Unverified, with the reason, and shows nowhere else. It can be deleted,
  blocked or checked again, but not answered. Their mail moves out once a
  name is confirmed (see below), and back in if the name stops naming the
  key. Nothing there is deleted on its own, so a resolver that's down can't
  lose mail.
- **Blocking.** Block a sender and their mail goes to Trash, what's there
  and whatever they send later, so Trash deletes it after 30 days. Mail from
  before the block that you take back out of Trash stays out. Blocked
  senders are kept in `inbox.json`; a banner on their mail unblocks them,
  and accepting them does too. Pictures show themselves only from people
  you know.
- **Search** looks at subjects, message text and people's names, addresses
  and npubs, in every folder but Trash, as you type. It runs in the page,
  over the mail Ona has already opened.
- **Formatting.** A bar over every message being written: bold, italic,
  strikethrough, superscript, links, bulleted and numbered lists, quotes,
  code, code blocks, tables, and emoji: all of them, every standard emoji
  and country flag, with a search by name. What you
  write shows formatted as you write it, as in other mail apps, and the
  bar's last button shows the Markdown underneath, to read or write in
  (Ona remembers which you prefer). Either way the message is sent as
  Markdown, so it stays plain text, as NIP-17 expects: other Nostr apps
  show the marks (many render them), and Ona shows the formatting.
  `Ctrl+B`, `Ctrl+I` and `Ctrl+K` work too. What you paste keeps only the
  formatting Markdown has. Ona reads only that Markdown: everything else is
  escaped, and links go only to `https://`, `http://`, `mailto:` and
  `nostr:` addresses, opening outside.
- **Signature.** Written once (Signature, in Settings or on the
  formatting bar), added to the end of every new message and reply after a
  `-- ` line, as in email, where it can still be changed. It's kept with the
  folders and the rest of the inbox's state, encrypted to you on your relay,
  so the phone and the Umbrel share it. Ona shows a signature greyed under a
  line, other people's too.
- **Cc and Bcc.** As in email: Cc'd people are recipients everyone sees,
  marked in the message's `p` tags (`["p", <key>, <relay>, "cc"]`), and
  Bcc'd people get the same message without being named in it; who you
  Bcc'd is kept in your synced state, so only you see it. Reply answers the
  sender and Reply all everyone named; replying to all when you were Bcc'd
  warns first.
- **Font and size.** The writer can set a message's font (Arial, Georgia,
  Times New Roman, Verdana or Courier New, or Ona's own) and text size,
  carried in its `font` and `font-size` tags: Ona shows them, other apps
  show the plain text.
- **Drafts.** New messages and replies save themselves two seconds after you
  stop typing, and are deleted once sent. Each is a NIP-37 draft wrap (kind
  31234): the unsigned message, NIP-44 encrypted to yourself through Clau,
  kept in this relay's store only, so the disk holds it encrypted. The relay
  shows drafts only to their author, signed in, so nobody else can even see
  that they exist. Deleting one blanks it, as NIP-37 says.
- **Attachments.** Files up to 25 MB, up to 10 per message, sent as NIP-17
  file messages (kind 15), so other NIP-17 apps open them too. Ona encrypts
  each file with its own AES-256-GCM key and keeps it in `files/sent`, and
  the relay serves the encrypted file at its public address
  (`https://ona.<name>/<sha256>`, as Blossom servers do). The key travels
  only inside the sealed message, so the relay, and anyone who finds the
  link, sees only noise. That address is the relay address in Settings, so
  sending files this way needs it set and reachable from outside; with
  public relays (see Running it), they go to public Blossom servers instead,
  encrypted the same way. Files people
  send you are downloaded when you open them, checked against their sha256,
  kept encrypted in `files/cache` and decrypted for the page. Pictures show
  in the message; for Requests they wait for a click, and files from
  strangers are never fetched from addresses inside your network. Drafts
  keep their attachments. Forwarding a message forwards its files too: Ona
  opens each one and encrypts it again with a new key, kept on your relay,
  so the forward doesn't depend on the original sender's server.
  An app that isn't on the Umbrel, such as Ona on your phone, uploads the
  encrypted file to this relay instead, with Blossom's `PUT /upload`
  (BUD-02), authorized by a kind 24242 event signed by an owner key.
- **Reactions.** Any message can get an emoji, from the button under it or
  the most used ones at the top of the emoji picker; choosing someone's
  reaction joins it, and choosing yours again takes it back. Each is a
  NIP-25 reaction (kind 7) sent the way NIP-17 sends mail: sealed and
  wrapped for each person in the conversation, plus your own copy, so
  relays can't tell who reacted, to what, or that anyone did. Each person
  has one reaction per message, their newest; changing or taking one back
  also sends a deletion (NIP-09 kind 5) of the old one, wrapped the same
  way. Ona shows reactions only from people in that conversation, not from
  blocked senders, and doesn't offer them in Requests, Unverified or Trash.
  Choosing someone's custom emoji reaction sends the same picture.
  Deleting a message for good deletes its reactions from your relay too.
- **Custom emoji.** A NIP-30 custom emoji (`:name:` with an `emoji` tag
  giving its picture), in a message or a reaction, shows as its picture.
  Ona fetches the pictures itself (here, the relay; on a phone, the app's
  engine), never the page, so their hosts can't follow you: only for people
  you know (never for Requests, Unverified or blocked senders, so a picture
  can't tell a stranger that their mail arrived); when the mail arrives, not
  when you read it; only over https from public addresses; at most 256 KB;
  and only PNG, GIF, WebP or JPEG, by their bytes (never SVG). They're kept
  in memory, and on a phone also in its encrypted cache. The page gets them
  from Ona by id, and never learns where they're hosted; until a picture is
  here, `:name:` shows as text. Inside code it always does.
- **Pictures.** A `pic=<https address>` field in a name's `_nostr` record is
  its picture: shown round next to the name in the list, the conversation and
  People, and a letter while it loads, when there's none, or when it fails:
  the first of the name after the @, in a colour of its own. Ona fetches them as it does custom emoji (only for you and people
  you know, when mail arrives, https from public addresses, at most 256 KB,
  PNG, GIF, WebP or JPEG), and reads each name's record again at most once a
  day (`avatars.json`). If the address ends in a sha256, Blossom style, the
  bytes must match it. "Picture", in Settings next to Signature, makes your photo square
  and 256 pixels in the page (which drops what the camera wrote into it),
  uploads it to this relay (on a phone, to your Blossom servers), and shows
  the exact `pic=…` text to add to your record; Ona never changes the record.
  The address check tells whether your picture loads.
- **People.** Everyone Ona knows about, in one place: the people you know,
  those waiting in Requests, those without a confirmed name, and the ones
  you blocked, with their names, keys and how their mail is treated. Each can
  have an alias, a name of your own for them ("Marc Nadal" for
  `hi@marcnadal`) which only you see: click it in the list, or on their page,
  to change it. It's kept by their key and shared by your devices, encrypted
  to you; People, the search and To find them by it. The mail lists show it
  instead of their address, and a message shows both. From there you can write to them (if they have a name), find their
  conversations, accept, move back to Requests, block or unblock, check
  their address, or check their name again. The blocked stay folded away
  until you open them.
- **Forgetting someone.** "Forget", on their page in People, moves every
  conversation they're in (group ones too) to Trash and forgets their name,
  your alias for them and that you accepted them, on all your devices. Their mail from before
  then no longer counts for them, wherever it is, so if they write again
  they're a stranger, in Requests. Undo puts it all back. Someone blocked
  must be unblocked first, since forgetting them would forget the block.
- **Address check.** In Settings, one button tests the path a message takes
  to you: Clau, your owner key, your `_nostr` record (with DNSSEC), each
  inbox relay it lists (signing in and reading there), and this relay at
  its public address. For that last step the relay is asked, by its public
  name looked up through Dit, for a one-time token only this Ona knows
  (`/.well-known/ona-check/<token>`), so an answer proves the address
  reaches this relay and the files it serves. Some routers can't reach
  their own public address from inside; the check says so when it can't
  tell. A relay with no mail for you yet is reported as such: reading
  there proves you can, not that it takes mail from others. For each other
  inbox relay it also says how much of your mail it keeps (how many sealed
  envelopes, and the oldest one's date) and whether any it had before is
  gone (`relaykeep.go`): each time Ona reads that relay it notes the
  envelopes there, by id and date, in `relays-kept.json` (this device's
  own), and one it no longer lists is asked for by id before it counts as
  gone. This relay isn't followed, since emptying Trash deletes here. Ona's
  Android and Windows apps run the same check from their Settings
  (`CheckPhone`), without the steps only the Umbrel has (Clau, the owner
  key, this relay from outside), signing in to every inbox relay, their own
  relay included.
- **Addresses on the chain.** An address resolves from its `_nostr` record
  or, when that gives no key, from the TXT record at the name itself, which
  can be on the Handshake chain, so a name needs no nameserver: `v=nostr1;
  name=hola;pk=…;inbox=…;pic=…` (no `name=` for the bare name), or nostr.name's
  `nostr:<npub>` for the bare name. Dit (hnsd) answers it from the chain even
  when the name has nameservers. See `NOSTR-RECORD.md` in Castell.
- **Names.** People you write to by address are remembered by that address.
  A sender known only by key can be named: Ona checks that the address you
  give names that key. Names and your address live in `inbox.json`.
- **Senders named by themselves.** What you send carries your address in a
  `nip05` tag inside the sealed message, so Ona on the other side can name
  you. When mail comes from a key without a name, Ona takes the address in
  their message, or else the `nip05` in their profile (kind 0, NIP-05) found
  on `ona.ProfileRelays` (relay.primal.net, nos.lol, relay.snort.social), and
  names them only if that address's `_nostr` record, checked with DNSSEC,
  names the same key: the check you'd do by hand. Until then their mail
  waits in Unverified. Every name is checked again each day; one that stops
  naming its key is removed (on every device, as names sync), and the
  sender's newest address is tried instead. A lookup that gets no answer, or
  none validated, proves nothing either way: names are kept, and it's tried
  again in 5 minutes. At most 16 senders are checked per refresh, and the
  checks are kept in `names-checked.json`, on this device only. Being named
  doesn't move anyone out of Requests. Asking for
  a profile tells those relays whose profile Ona wants; an ICANN NIP-05 name
  (`bob@example.com`) only counts if it has a DNSSEC-signed `_nostr` record,
  since `/.well-known/nostr.json` alone proves only who runs the web server.
- **Synced state.** Everything `inbox.json` keeps (folders and your own
  folders in Archive, read, starred and pinned marks, accepted and blocked
  senders, names and your address, the signature, aliases, and who you
  Bcc'd) is
  also kept on this relay as NIP-78 app data (kind 30078), NIP-44 encrypted
  to yourself through Clau, so Ona on your phone sees the same. Each entry
  carries the time it last changed, deletions too, and merging takes the
  newer change entry by entry, so two devices that change different things
  at once both keep their changes. Ona merges on every refresh and writes
  only what changed. A bunker's requests are NIP-44 encrypted too, so the
  state is split into shards of at most 24 KiB: one event (`d` =
  `ona/state`) for most inboxes, 16 or 256 for very large ones.

Its API, under `/api/inbox`, takes the same Umbrel-only and `X-Ona: 1` checks
as the settings, for reads too.

## The rules

**Who may write**

| Event | Accepted when |
|---|---|
| Gift wrap (kind 1059) | Its single `p` tag is an owner key. The author is a random one-time key, so the recipient is what's checked |
| Inbox list (kind 10050) | It's by an owner key |
| Draft (kind 31234, NIP-37) | It's by an owner key |
| Ona's synced state (kind 30078, NIP-78) | It's by an owner key and its `d` tag starts with `ona/` |
| Remote signing (kind 24133, NIP-46) | It's to or from an owner key, so Clau can answer apps through this relay |
| Anything else | Never: `blocked: this relay only takes private messages…` |

Gift wraps over 256 KiB are refused, and with `ONA_MIN_POW` they need that
much NIP-13 proof of work. Dates may be up to two days in the past (NIP-59
hides the real time) but not more than 30 minutes in the future.

**Who may read**

- A request that could return gift wraps (kind 1059, or no kinds given) must
  come from a client signed in with NIP-42, and must ask only for wraps
  addressed to that key (`#p` = exactly the signed-in key).
- Not signed in: `CLOSED` with `auth-required: …`, so clients sign in and ask
  again. Signed in as another key: `restricted: …`.
- The relay sends its sign-in challenge as soon as a client connects.
- **New** gift wraps are pushed live only to their signed-in recipient. khatru
  doesn't check the read rule for `limit: 0` subscriptions (they only receive
  new events), so without this anyone could watch an owner's inbox fill up.
  `TestLiveWrapsOnlyReachTheirRecipient` fails if this guard is removed.
- Drafts and the synced state are only for their author, signed in
  (`authors` = exactly the signed-in key), and only pushed live to them.
- Inbox lists and NIP-46 traffic can be read by anyone, as on any relay.
- **Uploads** (`PUT /upload`) need a Blossom authorization (kind 24242,
  `t` = `upload`, an `x` tag with the file's sha256, not expired) signed by an
  owner key. Anyone may download, as from any Blossom server: the files are
  encrypted.
- **A browser** that opens the relay's address sees a page saying what it is,
  with a link to get Ona (`web/relay.html`); anything else gets the same in a
  line of text. It's public, so it never says whose relay it is.

## Running it

On Umbrel, install the **Ona** app from this repository's community app
store (see [Installing on Umbrel](#installing-on-umbrel)). Elsewhere:

```
go run .
```

The relay listens on two ports:

- **4848, the relay** (`ONA_LISTEN`). With senders delivering here, it's the
  public one: Castell serves it over TLS as `wss://ona.<your name>`. With
  public relays (below), only your devices use it.
- **3000, the inbox and the setup page** (`ONA_ADMIN_LISTEN`). The setup page
  (`/setup`, "Settings" in the inbox) has the owner keys, the relay's address,
  proof of work, how many messages wait for each owner, and your name: the
  Handshake address of the key you signed in with, whether its `_nostr`
  record still names that key, and a field to change it (`GET` and
  `PUT /api/inbox/address?brief`, which answer without the mail). Its menu has
  Back to inbox, then Signature, Picture, Relay and Health check (the
  address check), which open as tabs; Signature and Picture are the inbox
  page's own editors in a frame. On Umbrel it's
  what the app icon opens, behind the Umbrel login. It only answers
  connections routed by Umbrel (its gateway, its app proxy, or loopback), and
  saving needs an `X-Ona: 1` header that another site's page can't send.

**Public relays instead.** The Relay tab chooses where senders deliver:
this relay, reached from outside through Castell (port forwarding needed),
or public relays (none needed, and the simpler way). With public relays (`usePublic`,
`publicRelays` and `fileServers` in `settings.json`; empty lists mean
relay.primal.net, nos.lol and relay.snort.social, and blossom.primal.net
and nostr.download), the inbox's home is `ona/publichome.go`, shared with the
phone: drafts, the synced state and copies of what you send are written to
every public relay and to this one, and read back from all of them, with the
newest of each draft and piece of state winning. A public relay that fails is
only logged while this one works. Mail is read from this relay and from every
inbox relay your record lists. The files you send go to the first public
Blossom server that takes them, encrypted. Changing it restarts Ona. The
Relay tab then shows the `inbox=` list for your record, and the health check
says this relay isn't needed from outside.

Settings live in `<ONA_DATA>/settings.json`, written by the setup page. Until
that file exists, they come from the environment:

| Variable | Default | |
|---|---|---|
| `ONA_OWNERS` | none | Owner keys, npub or hex. With none, the relay accepts nothing |
| `ONA_RELAY_URL` | from each request | The relay's public address, e.g. `wss://ona.galetaire`. Sign-in events must name it |
| `ONA_MIN_POW` | `0` | NIP-13 difficulty required on gift wraps |
| `ONA_DATA` | `data` (`/data` in Docker) | `settings.json`, `interface.json`, the Badger store (`events/`), `signer.json` or `key.json`, `inbox.json`, the files (`files/`), and what Ona remembers about names, pictures and relays (`names.json`, `names-checked.json`, `avatars.json`, `relays-kept.json`) |
| `ONA_LISTEN` | `:4848` | The relay |
| `ONA_ADMIN_LISTEN` | `:3000` | The inbox and setup page |
| `ONA_RESOLVER` | `host.docker.internal:5300` | The validating resolver for Handshake names (Dit on the Umbrel), `host:port` |
| `ONA_HOST_PORT` | `4848` | The host port the relay is published on, shown in the setup page |
| `ONA_PROXY_HOST` | none | Umbrel's app proxy container, trusted by the setup page |
| `ONA_TRUSTED_IPS` | none | More addresses the setup page trusts, comma separated |
| `ONA_ALLOW_ANY_SOURCE` | off | `true` lets anyone reach the setup page: only for local testing |
| `ONA_NEWUI` | `1` | The interface shown until one is chosen in Settings, Appearance: the new one (`docs/ona-desktop-ui.md`), or with `0` the classic one. Phones always get the classic one |
| `ONA_NSEC` | none | A test key (nsec or hex) to sign with instead of Clau: only for a second identity while testing |

Owner keys and proof of work apply as soon as they're saved. A new relay
address restarts the relay (it exits with code 3, and Docker's
`restart: on-failure` starts it again), because the address is fixed at start:
taking it from each request would let a sign-in made for another relay work
here.

```
docker build -t ona-relay .
docker run --restart on-failure -v ona-data:/data -p 4848:4848 -p 127.0.0.1:3000:3000 ona-relay
```

The image runs the relay as user 1000 (Umbrel's app data owner), after giving
it the data folder. It's built for amd64 and arm64 by
`.github/workflows/build-image.yml` and published as
`ghcr.io/galetaire/ona-relay:<version>`, the version in
`ona-inbox/umbrel-app.yml`.

## A second identity for testing

To try Ona between two names, run a second copy on your computer with a
test key. `ONA_NSEC` makes it sign with that key instead of Clau; the inbox
says so, and connecting Clau is refused while it's set. Keep real keys in
Clau: this one sits in the container's environment.

In PowerShell, with the test key in `$env:ONA_NSEC` (Docker reads it from
there, so it isn't on the command line) and the name's `_nostr` record
naming that key:

```powershell
docker build -t ona-relay:dev packages/ona-relay
docker run -d --name ona-test -e ONA_NSEC -e ONA_RESOLVER=192.168.1.27:5300 -e ONA_ALLOW_ANY_SOURCE=true -v ona-test:/data -p 127.0.0.1:3001:3000 -p 127.0.0.1:4849:4848 ona-relay:dev
```

Open http://127.0.0.1:3001, add the key's npub as an owner in Settings (so
your sent copies are kept) and the name as your address (so Ona reads its
inbox relays). Mail to that name arrives through the record's public
`inbox=` relays, such as nos.lol. `docker rm -f ona-test` stops it, and
`docker volume rm ona-test` forgets its mail.

## Installing on Umbrel

1. In umbrelOS, open the App Store, then **⋯ → Community App Stores**, and add
   `https://github.com/galetaire/ona`. Install **Ona** from the Ona App Store.
2. Open Ona and sign in: connect Clau with a bunker link from Clau's Nostr
   page, or paste your secret key. In Settings, add your npub as an owner key
   (never your nsec), so this relay keeps your drafts, your state and your
   own copies.
3. In Settings, Relay, choose public relays. Senders then deliver to
   relay.primal.net, nos.lol and relay.snort.social (or the ones you list),
   and nothing needs to reach your Umbrel from outside.
4. In your name's `_nostr` record, list those relays as inbox relays, as the
   Relay tab shows:
   `v=nostr1;pk=<hex>;inbox=wss://relay.primal.net,wss://nos.lol,wss://relay.snort.social`
5. In the inbox, add your address (such as `hola@galetaire`), then run
   Health check in Settings: every step should pass.

To have senders deliver to this relay instead, choose it in the Relay tab and
follow the steps there: give it a public address (such as
`wss://ona.galetaire`), add that site in Castell forwarded to
`<your Umbrel's address>:4848` with the A and TLSA records it gives you, make
port 443 of your network reach Castell, and list the relay in your record next
to one public relay (`inbox=wss://ona.galetaire,wss://nos.lol`).

## Versions

khatru is pinned at **v0.19.1** (September 2025), the last tag of
`github.com/fiatjaf/khatru`, which was archived in January 2026. Development
continues untagged as `fiatjaf.com/nostr/khatru`, whose API still changes.
The relay uses only a few hooks (`RejectEvent`, `RejectFilter`,
`RejectConnection`, `PreventBroadcast`, `OnConnect` with `RequestAuth`, and
the store's), so moving later is small.
Upgrade on purpose, and re-run the tests. Since 0.2.12 the relay builds
from a copy with one fix, in `third_party/khatru` (see Development).

## Development

```
go test ./...
```

Four packages:

- **`ona/`, the mail engine** (package `ona`). It's independent of the relay
  and of Umbrel, so Ona's Android app runs the same code on the phone.
  - `inbox.go`: the inbox. It reads mail from `Home` (your relay; here, the
    relay's own store) and your other inbox relays.
  - `signer.go`: Clau (NIP-46) and local keys.
  - `nip17.go`: sealing and opening messages, as `ona-cli` does.
  - `resolve.go`: Handshake addresses, the Go port of `ona-resolve`. The
    lookup is passed in.
  - `nostrclient.go`: the client the inbox uses to talk to relays.
  - `net.go`: how relays and file hosts are reached, which an app can
    replace.
  - `dane.go`: DANE through a validating resolver. Here, `main.go` points
    `ona.Net` at Dit, so a Handshake relay's certificate (Castell's) is
    accepted when it matches a TLSA record Dit validated. Other hosts keep the
    system's certificate authorities.
  - `marks.go`, `folders.go`, `senders.go`, `aliases.go`, `cc.go`,
    `drafts.go`, `files.go`, `reactions.go`, `emoji.go`, `avatars.go`,
    `check.go` and `relaykeep.go`: folders, your folders in Archive, trusted
    and blocked senders, aliases, Cc, Bcc and a message's font, drafts,
    attachments, reactions, custom emoji, pictures, the address check, and
    what each public relay keeps.
  - `savednames.go`: the records of names already checked, kept on this
    device (`names.json`), so opening Ona doesn't wait for the Handshake
    network.
  - `seckey.go` and `kinds.go`: reading a pasted secret key, and the event
    kinds Ona uses.
  - `state.go`: the state synced between your devices (NIP-78).
  - `naming.go`: naming senders from the address in their messages or
    their profile. Tests set `ProfileRelays = nil` (in `TestMain`), so they
    never reach public relays.
  - `blossom.go`: uploads to your relay, both the relay's side and the app's.
    An app can also send its files to public Blossom servers
    (`Inbox.UploadTo`).
  - `relayhome.go`: your relay over the network as the inbox's home, for an
    app: one signed-in connection, kept between refreshes.
  - `publichome.go`: public relays as the inbox's home (Settings, Relay),
    shared by the Umbrel and the apps.
  - `cache.go`: an app's cache of opened mail, AES-GCM encrypted with a key
    the app keeps, so Clau isn't asked to open the same message twice.
  - `api.go`: the JSON API that `inbox.html` uses.
- **`relay/`, the relay** (package `relay`).
  - `rules.go`: the rules above.
  - `relay.go`: khatru set up with those rules, and `Home`, the relay as the
    inbox's home.
- **The program** (package `main`).
  - `main.go`: storage, wiring and the two listeners.
  - `settings.go`: `settings.json` and parsing owner keys.
  - `key.go`: your secret key, when you keep it here (`key.json`).
  - `ui.go`: which interface computers get, chosen in Settings, Appearance
    (`interface.json`).
  - `admin.go`: the setup page behind the Umbrel login (`web/settings.html`),
    which also serves the inbox page.
  - `source.go`: who may reach those pages.
- **`web/`, the pages** (package `web`): `inbox.html`, `settings.html`, the
  logo (`ona.svg`) and the empty Inbox's picture (`clear.svg`), shared by the
  Umbrel and the apps (`packages/ona-app`). An app marks
  a page as its own with `data-app` (`android`, `desktop`); `settings.html`
  holds every flavour's sections, each tagged with `data-only`.
  `relay.html` is the relay's own front page, which loads nothing else.
  - `shared.js`: the part of the inbox page that isn't its screens (names,
    people, conversations, folders, Markdown to safe HTML, writing, drafts,
    sending, the first screen),
    so another page can use it too. `web.go` puts it into the page's script.
    `shared_test.js` tests it in Node, run by `go test`.
  - `desktop.html`, `desktop.css`, `desktop.js`: the new inbox page for
    computers (`docs/ona-desktop-ui.md`). `web.Desktop`
    joins them with `shared.js`; `web.Write` joins `write.js` instead, for
    the window a message is written in (`/write`). Its Settings are
    `settings.html` in a frame. Shown on the Umbrel and in the desktop app
    once it's chosen in Settings, Appearance.

`third_party/khatru` is khatru v0.19.1 with one fix: broadcasting an event
no longer races with a client closing a subscription. Its README says what
changed and when to drop it.

Tests:

- **`ona/resolve_test.go`** runs `ona-resolve`'s cases, over a fake DNS
  resolver too.
- **`ona/inbox_test.go`** tests:
  - NIP-17, forged senders included;
  - the NIP-46 client, against a fake Clau answering over a real relay;
  - the inbox: reading this relay and another one that needs sign-in, sending
    by address and by npub with proof of work, refusing names that aren't
    validated, and its API.
- **`ona/state_test.go`** runs two inboxes with one key and one relay, as
  the Umbrel and a phone: marks, senders, names and the address made on one
  show on the other, changes made on both at once all stay, emptying the
  trash on one deletes the message on the other, a refresh with nothing new
  costs Clau nothing, and a large state is split into shards that fit.
- **`ona/blossom_test.go`** uploads as the owner and as a stranger, with
  expired, tampered and mismatched authorizations, and from an inbox that
  sends its files that way.
- **`ona/phone_test.go`** runs a phone's inbox against the Umbrel's relay
  over the network: it signs in once across refreshes, sends mail the Umbrel
  sees, syncs marks and drafts both ways, reopens from its encrypted cache
  without asking Clau again (and opens mail again with a wrong key), and
  emptying the trash on the phone deletes the Umbrel's copy.
- **`ona/net_test.go`** reaches relays, NIP-11 documents and files through an
  app's own resolver and certificate check.
- **`ona/dane_test.go`** matches TLSA records, then reaches a file and a relay
  over TLS with a certificate no authority signed, through a fake validating
  resolver. It's accepted with a matching validated record, and refused with
  another key, with no record, or with a record that wasn't validated.
- Each feature has its own tests beside it: folders, aliases, Cc and Bcc,
  reactions, custom emoji, pictures, naming senders, saved names, public
  relays (`publichome_test.go`) and what each relay keeps
  (`relaykeep_test.go`, against a relay that answers a few at a time and
  hides older mail from lists).
- **`admin_test.go`** tests settings, saving owners (applied without a
  restart), the restart for a new address, the pages, and refusing
  connections from outside Umbrel.
- **`relay/relay_test.go`** tests the rules on their own, then runs a real
  relay in-process with a small client (`client_test.go`; go-nostr's own
  client has a data race of its own under `-race`). It covers delivering,
  refused writes, reading when not signed in, as a stranger and as the owner,
  and live delivery.
- `ona-cli` was also run against the built binary: two owners exchanged
  messages and read them back, a non-owner couldn't store a message there, and
  signed in as itself it got `restricted` when asking for an owner's messages.
- The Docker image was run with an empty data volume: the folder went to
  user 1000, the relay ran as 1000, and saving an address on the setup page
  restarted it once with the new address.
- The inbox was run against the real Clau and Dit, as belikebill: it read the
  earlier messages with fuckyea from nos.lol (signed in through Clau),
  confirmed the sender as fuckyea, and sent a reply that nos.lol accepted.

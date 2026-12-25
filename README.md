# Ona 🌊

Private mail between **Handshake** names, over **Nostr**. You write to
`hi@galetaire`, or just `galetaire`, as you would to an email address, and
only they can read it. There's no mail server, no port 25 and no provider
holding your address: the name itself says where your mail goes.

Ona runs on **Windows**, **Linux**, **Mac** and **Android**, and on **Umbrel**
(with an inbox relay of its own), and they all share one mailbox.

## Why

Email works because a name (`gmail.com`) says where mail goes, but every
server along the way can read it, and a sender's address is easy to forge.
Nostr's private messages fix both: they're end-to-end encrypted and signed by
the sender's key. What they lack is an address a person can remember and
type; a Nostr key looks like `npub1…` and 58 more characters.

A Handshake name is that address. Nobody can take it from you, and it can
publish signed records, like a domain with DNSSEC. Ona puts one record on the
name: your Nostr key and the relays where you receive mail. Senders read it,
check its signature, and deliver there.

## How it works

The one rule that makes it work: **the name says where to deliver.** It plays
the role an MX record plays in email, and nobody can forge it.

```mermaid
flowchart LR
    S["<b>Sender</b><br/>Ona, or any NIP-17 app"]
    R["<b>Name record</b><br/>hola._nostr.galetaire<br/>key + inbox relays, DNSSEC"]
    U["<b>Your relay</b><br/>on your Umbrel"]
    P["<b>Public relays</b><br/>hold mail while it's off"]
    C["<b>You</b><br/>Ona on Umbrel, your<br/>computer or Android"]
    S -- "1 look up the name" --> R
    S -- "2 send" --> U
    S -- "2 send" --> P
    U -- "3 fetch" --> C
    P -- "3 fetch" --> C
```

1. **Look up the name.** The sender reads the `_nostr` TXT record of the
   address and checks it with DNSSEC. Ona's apps prove it from the Handshake
   chain themselves.
2. **Send.** The message is a standard Nostr private message
   ([NIP-17](https://github.com/nostr-protocol/nips/blob/master/17.md)):
   encrypted (NIP-44), sealed, then wrapped in an envelope signed by a
   random single-use key (NIP-59). One copy goes to each recipient's inbox
   relays, and one to your own, for your Sent folder.
3. **Fetch.** Your relays hand the envelopes only to you, after you sign in
   to them (NIP-42), and Ona opens them with your key.

Relays see who a message is for, never who sent it, what it says or its
subject.

**Your relay is the mailbox's home.** Besides your mail, it keeps your
drafts, folders, read and starred marks, aliases and signature, encrypted to
your key, so your Umbrel, your computer and your phone always show the same
mailbox.

Because messages are plain NIP-17, Ona users can write to anyone on Nostr,
and Nostr apps that support NIP-17 can write to Ona users.

## Get Ona

| | Install | What it is |
|---|---|---|
| **Umbrel** | In umbrelOS, App Store → **⋯ → Community App Stores**, add `https://github.com/galetaire/ona`, then install **Ona** | The inbox relay, and the inbox in your browser |
| **Windows** | [GitHub Releases](https://github.com/galetaire/ona/releases): `Ona-X.Y.Z-setup.exe`, or the standalone `.exe` | A desktop app that updates itself; Windows 10 or 11 |
| **Linux** | [GitHub Releases](https://github.com/galetaire/ona/releases): `Ona-X.Y.Z-x86_64.AppImage` | The same app; 64-bit, with GTK 4 and WebKitGTK 6.0 (Ubuntu 24.04, Debian 13, Fedora 40 or newer) |
| **Mac** (beta) | [GitHub Releases](https://github.com/galetaire/ona/releases): `Ona-X.Y.Z.dmg` | The same app, for Apple Silicon and Intel; macOS 12 or newer |
| **Android** | [Zapstore](https://zapstore.dev/apps/io.github.galetaire.ona), or the `.apk` from [GitHub Releases](https://github.com/galetaire/ona/releases) | Android 10 or newer, 64-bit ARM phones |
| **Command line** | [`packages/ona-cli`](packages/ona-cli) | Send and read from a terminal (Node.js) |

The desktop and Android apps don't need your Umbrel: they talk to your
relays directly and prove names themselves. The Windows and Mac apps aren't
code-signed yet, so the system warns about them the first time; each release
says how to open them, and lists the files' SHA-256 to check first.

## Get an address

An address is one TXT record on your Handshake name, in the `nostr1` format:

| Address | Record name | Value |
|---|---|---|
| `galetaire` (that is, `_@galetaire`) | `_nostr.galetaire.` | `v=nostr1;pk=<your key, 64 hex>;inbox=wss://relay.one,wss://relay.two` |
| `hola@galetaire` | `hola._nostr.galetaire.` | the same, with its own key or the same one |

- `pk` is your Nostr public key in hex. Every Ona shows it in Settings with
  a Copy button.
- `inbox` lists one to three relays where you receive mail: your Umbrel's
  relay and one or two public ones, so mail waits somewhere while the
  Umbrel is off.
- An optional `pic=` gives your picture.

A name without a nameserver can carry the record for `_@name` on the Handshake chain
instead. Ona's **Settings** checks the whole path a message takes to you and
says what's missing.

Your key can stay out of Ona: sign with
[Clau](https://github.com/galetaire/clau) (a `bunker://` link) or, on
Android, a signer app such as Amber. Or let Ona keep it: it's sealed on the
device, and the desktop and Android apps can create a new key for you.

## What you can do

- **Folders as in email:** Inbox, Starred, Drafts, Sent, Archive (with your
  own folders inside), Trash and Requests; pins, read marks and Undo.
- **Conversations by subject,** with Reply, Reply all, Forward, Cc and Bcc.
- **Writing:** formatting (Markdown underneath), every emoji, a signature,
  and drafts that save themselves, encrypted to you.
- **Attachments,** each file encrypted with its own key; reactions, sealed
  like the mail; custom emoji.
- **People:** aliases, pictures from the sender's record, blocking.
- **Search** across your mail.
- **Notifications** for new mail on your computer and on Android, checked
  every 15 minutes on the phone even with Ona closed.

## Security and privacy

- **Who can read your mail:** only the people it's addressed to. Messages
  are end-to-end encrypted, and relays store only sealed envelopes.
- **What relays see:** who a message is for and roughly when, never the
  sender, the subject or the text. NIP-17 also blurs the time.
- **Spam:** your relay accepts only mail addressed to you, can ask for proof
  of work, and limits how fast an address may send. Mail from people you've
  never written to waits in **Requests**, and mail from senders without a
  verified Handshake name in **Unverified**.
- **Deleting:** Trash empties itself after 30 days, or when you empty it.
  That deletes the copy on your own relay and on your devices. Copies on
  public relays can't be deleted, by anyone: each envelope is signed by a
  single-use key that no one keeps, so no one can prove it's theirs. Ona
  hides those copies from then on. They stay encrypted to you, and the
  other person's copy of a conversation is theirs, as with email.
- **On your devices:** opened mail is cached encrypted with a key the
  system protects (the Android Keystore, Windows' DPAPI, the Mac's Keychain
  or your Linux desktop's keyring; without a keyring, a file only you can
  read). The Android app is signed with Ona's release key, and the desktop
  app installs an update only when it's signed with Ona's key.

## Known limits

- **Senders need a Handshake-aware Ona or resolver** to reach you by name.
  Anyone on Nostr can still reach you by your `npub`.
- **Losing your key loses your mailbox.** Mail is encrypted to the key, and
  a new key can't read the old mail. Keep a backup.
- **Relays can drop mail.** Keep two or three inbox relays, one of them your
  own.
- **A name can lapse.** If your Handshake name expires, someone else could
  point it at their key. Keep it renewed.
- **The Windows and Mac apps aren't code-signed yet.** The Mac app is a
  beta, tested only on GitHub's Macs so far. The Linux app is built for
  64-bit PCs (x86_64) only, and the Android app for 64-bit ARM phones only.

## Repository layout

| Folder | What it is |
|---|---|
| [`packages/ona-resolve`](packages/ona-resolve) | Turns an address into a key and inbox relays, DNSSEC-checked |
| [`packages/ona-cli`](packages/ona-cli) | The command line |
| [`packages/ona-relay`](packages/ona-relay) | Ona on the Umbrel: the inbox relay, the web inbox and its pages, shared by every app |
| [`packages/ona-app`](packages/ona-app) | The apps' shared engine, run by the desktop and Android apps |
| [`apps/ona-desktop`](apps/ona-desktop) | Ona for Windows, Linux and Mac |
| [`apps/ona-android`](apps/ona-android) | Ona for Android |
| [`ona-inbox`](ona-inbox) | The Umbrel app's listing; this repository is its community app store |
| [`docs`](docs) | The design ([`ona-design.md`](docs/ona-design.md)) and the plans for Windows, Linux, Mac, Android and the desktop interface |

The READMEs in `packages/` and `apps/` say how to build, run and test each part.

## License

MIT, see [LICENSE](LICENSE). Ona is built on
[khatru](https://github.com/fiatjaf/khatru) (the relay),
[go-nostr](https://github.com/nbd-wtf/go-nostr) and
[Wails](https://wails.io/) (the desktop app), and Handshake proofs from
[ShakePortal](https://github.com/galetaire/shakeportal).

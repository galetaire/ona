# ona-cli

Phase 2 of [Ona](../../docs/ona-design.md): send and read private messages to
Handshake addresses from the command line. It proves the whole path before any
app exists:

1. look up the recipient's `_nostr` record with [ona-resolve](../ona-resolve)
   (DNSSEC-validated through the resolver), which gives their key and inbox relays;
2. wrap the message as standard NIP-17 (kind 14, sealed and gift-wrapped),
   one copy for each recipient and one for you;
3. publish each copy to its reader's inbox relays;
4. read your own inbox back, signing in to the relays (NIP-42) and opening
   each copy.

Messages are plain NIP-17, so other Nostr apps that support it can read and
answer them.

## Keys

The command line never needs your main key on disk:

- **Clau** (recommended). Clau's Nostr signer keeps the key on your Umbrel;
  Ona asks it to sign, encrypt and decrypt (NIP-46). On Clau's Nostr page,
  create a `bunker://` link (approve with your passkey), then within 10 minutes:
  `ona connect "bunker://…"`. The session is saved in `~/.ona/bunker.json`
  (or `ONA_HOME`). `ona disconnect` forgets it on this computer; removing the
  app on Clau's Nostr page revokes it everywhere.
- **A test key** in `ONA_NSEC` (nsec or hex). Used instead of Clau while it's
  set. `ona keygen` makes one.

Reading with Clau costs two signer round trips per message (unwrap, then open
the seal), so a long inbox is slow.

## Commands

```
ona send <to>[,<to>…] <message>   [--as <your address>] [--subject <text>]
ona inbox                         [--as <your address>] [--since 7d]
ona resolve <address>
ona whoami                        [--as <your address>]
ona connect <bunker://…>
ona disconnect
ona keygen
```

- `<to>` is an address (`hola@galetaire`, or `galetaire`), an npub or a hex key.
- `--as` is your own address. Ona checks that it names the key you're signing
  with, and uses its `inbox=` relays for your copy and for reading. Without it,
  Ona looks for your key's kind 10050 inbox list.
- Where to deliver: the name's `inbox=` relays; if the record has none, the
  key's kind 10050 list (looked up on the record's `relays=`, or on
  `nos.lol`, `relay.snort.social/` and `relay.primal.net`).
- The resolver comes from `--resolver host:port` or `ONA_RESOLVER`.

## Trying it with two names

In PowerShell, from `packages/ona-cli` (after `npm install`):

```powershell
$env:ONA_RESOLVER = "192.168.1.27:5300"
node bin/ona.js connect "bunker://…"                       # your Clau key (belikebill)
node bin/ona.js send fuckyea "hola from belikebill" --as belikebill

$env:ONA_NSEC = "nsec1…"                                   # fuckyea's test key
node bin/ona.js inbox --as fuckyea
node bin/ona.js send belikebill "hola back" --as fuckyea

Remove-Item Env:ONA_NSEC                                   # back to Clau
node bin/ona.js inbox --as belikebill
```

## Not yet

- Proof of work on wraps (NIP-13), and the Requests folder: phase 6.
- Showing senders by Handshake name: the inbox shows npubs. Since Ona 0.2.16
  each message carries its sender's address, which the apps check against
  the sender's key; the command line doesn't check it yet.
- The NIP-05 fallback over DANE.

## Development

```
npm test
```

The tests need no internet: two identities resolve through a stand-in lookup,
and their inboxes are fake relays (`test/support/fake-relay.js`, from Clau's)
that require NIP-42 sign-in and hand gift wraps only to their recipient.
`lib/nip17.js` is also checked against nostr-tools' own NIP-17 in both directions.

nostr-tools' NIP-17 helpers need the secret key itself, so `lib/nip17.js`
does the same steps through a signer, which works with Clau's remote signer.

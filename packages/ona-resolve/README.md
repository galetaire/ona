# ona-resolve

Turns a Handshake address such as `hola@galetaire` into the Nostr public key
and inbox relays its name publishes. It's phase 1 of
[Ona](../../docs/ona-design.md): every later part (the command line, the Umbrel
app, Android) finds recipients with it.

The address's name publishes a `_nostr` TXT record, version `nostr1`
([NOSTR-RECORD.md](https://github.com/galetaire/castell/blob/main/NOSTR-RECORD.md)
in Castell):

```
hola._nostr.galetaire.  TXT  "v=nostr1;pk=<64 hex>;inbox=wss://ona.galetaire,wss://nos.lol"
```

Without a nameserver, the same value can sit in the name's own TXT record,
which can live on the Handshake chain itself, with `name=` saying which
address it's for (no `name=` is the bare name). nostr.name's `nostr:<npub>`
there counts for the bare name:

```
galetaire.  TXT  "v=nostr1;pk=<64 hex>;inbox=wss://nos.lol"
galetaire.  TXT  "v=nostr1;name=hola;pk=<64 hex>;inbox=wss://nos.lol"
```

It's read only when the `_nostr` record gives no key, so a `_nostr` record
always wins.

**Only DNSSEC-validated answers count.** If the resolver doesn't vouch for the
answer, the address doesn't resolve, even when the record looks right. hnsd
(and Dit) answer a name's on-chain TXT from the chain even when the name has
nameservers; hsd only when it has none.

No dependencies; Node 18 or later.

## Use

```js
const {resolve} = require('ona-resolve');

const result = await resolve('hola@galetaire', {resolver: '192.168.1.27:5300'});
if (result.ok) {
  result.pubkey; // '42a8…8978', hex
  result.inbox;  // ['wss://ona.galetaire', 'wss://nos.lol']: deliver NIP-17 messages here
  result.relays; // where the key publishes (may be empty)
} else {
  result.code;   // 'not-validated', 'no-record', …
  result.reason; // a sentence to show people
}
```

`createResolver({resolver})` gives an object whose `resolve(address)` reuses the
same options. Instead of `resolver` you can pass
`lookupTxt: async owner => ({values, authenticated, rcode})` to use your own lookup.

From the command line:

```
node bin/ona-resolve.js hola@galetaire --resolver 192.168.1.27:5300
```

It prints the result as JSON and exits with 0 if the address resolved, 1 if
not. `ONA_RESOLVER` can replace `--resolver`.

### Addresses

| Address | Record looked up |
|---|---|
| `galetaire` or `_@galetaire` | `_nostr.galetaire`, then `galetaire` |
| `hola@galetaire` | `hola._nostr.galetaire`, then `galetaire` (`name=hola`) |
| `ana@blog.ismael` | `ana._nostr.blog.ismael`, then `blog.ismael` (`name=ana`) |

`owner` in the result says which record the key came from.

The part before `@` can only have letters, digits, `-` and `_` (no dots).
Addresses are lower-cased.

### Results

| `code` | Meaning |
|---|---|
| (none, `ok: true`) | One key, validated. `inbox` and `relays` may be empty |
| `invalid-address` | Not an address this format allows |
| `not-validated` | The resolver didn't validate the answer (no AD flag): the zone isn't signed, or the resolver isn't a validating one |
| `no-record` | Validated, but no `v=nostr1` record with a valid key (or the name doesn't exist) |
| `ambiguous` | Records name two or more different keys, so none counts |
| `resolver-error` | The resolver answered SERVFAIL or similar. A validating resolver also answers SERVFAIL when the signatures are wrong |
| `unreachable` | No answer from the resolver |

Only a missing `resolver` or `lookupTxt` option throws; everything else comes
back as a result.

### Reading records

As the spec says: a record counts only if it starts with `v=nostr1`, and its
`pk` must be 64 hex characters. Unknown keys and spaces are ignored, and a
record split into several strings is joined first. Relay lists keep only
`wss://` and `ws://` URLs, each once, without a trailing slash. Several records
naming the *same* key are combined.

## Which resolver to trust

The library trusts the resolver's AD flag, the "I validated this" bit, as
Clau does with `requireDnssec`. That flag is only as good as the path to the
resolver:

- **Good:** Dit or hnsd on the same machine or on your own network, or a DoH
  URL (`https://…`) you trust.
- **Not good:** plain DNS to a resolver across the internet. Anyone on the path
  can fake the flag.

Checking the DNSSEC chain itself, as Dit does for DANE, would remove that
trust; it isn't needed while Ona runs next to Dit.

## Not in this version

- The `nostr.json` (NIP-05) fallback over DANE, and the kind `10050` fallback
  from the design doc. They need an HTTPS client that checks DANE and a relay
  client, so they come with phase 2.
- nostr.name's `nostr:<npub>` record at the name itself, which NOSTR-RECORD.md
  says readers *may* accept.

## Development

```
npm test
```

The tests run against a fake resolver (`test/support/fake-resolver.js`) that
can set or withhold the AD flag and answer SERVFAIL, so no Umbrel is needed.

`lib/dns.js` is a copy of Clau's `docker/web/lib/dns.js` (itself from
Castell), unchanged. Copy it again when Clau's changes.

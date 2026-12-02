# ona-relay

Ona's inbox relay: the first part of phase 3 in the
[design doc](../../docs/ona-design.md). It's a small Nostr relay built on
[khatru](https://github.com/fiatjaf/khatru) that keeps private messages
(NIP-17 gift wraps) for its owner keys, and hands them only to the owner.

## The rules

**Who may write**

| Event | Accepted when |
|---|---|
| Gift wrap (kind 1059) | Its single `p` tag is an owner key. The author is a random one-time key, so the recipient is what's checked |
| Inbox list (kind 10050) | It's by an owner key |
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
- Inbox lists and NIP-46 traffic can be read by anyone, as on any relay.

## Running it

On Umbrel, install the **Ona** app from this repository's community app
store (see [Installing on Umbrel](#installing-on-umbrel)). Elsewhere:

```
go run .
```

The relay listens on two ports:

- **4848, the relay** (`ONA_LISTEN`). The public one: Castell serves it over
  TLS as `wss://ona.<your name>`.
- **3000, the setup page** (`ONA_ADMIN_LISTEN`). Owner keys, the relay's
  address, proof of work, and how many messages wait for each owner. On Umbrel
  it's what the app icon opens, behind the Umbrel login. It only answers
  connections routed by Umbrel (its gateway, its app proxy, or loopback), and
  saving needs an `X-Ona: 1` header that another site's page can't send.

Settings live in `<ONA_DATA>/settings.json`, written by the setup page. Until
that file exists, they come from the environment:

| Variable | Default | |
|---|---|---|
| `ONA_OWNERS` | none | Owner keys, npub or hex. With none, the relay accepts nothing |
| `ONA_RELAY_URL` | from each request | The relay's public address, e.g. `wss://ona.galetaire`. Sign-in events must name it |
| `ONA_MIN_POW` | `0` | NIP-13 difficulty required on gift wraps |
| `ONA_DATA` | `data` (`/data` in Docker) | `settings.json` and the Badger store (`events/`) |
| `ONA_LISTEN` | `:4848` | The relay |
| `ONA_ADMIN_LISTEN` | `:3000` | The setup page |
| `ONA_HOST_PORT` | `4848` | The host port the relay is published on, shown in the setup page |
| `ONA_PROXY_HOST` | none | Umbrel's app proxy container, trusted by the setup page |
| `ONA_TRUSTED_IPS` | none | More addresses the setup page trusts, comma separated |
| `ONA_ALLOW_ANY_SOURCE` | off | `1` lets anyone reach the setup page: only for local testing |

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

## Installing on Umbrel

1. In umbrelOS, open the App Store, then **⋯ → Community App Stores**, and add
   `https://github.com/galetaire/ones`. Install **Ona** from the Ona App Store.
2. Open Ona. Add your npub as an owner key (never your nsec: the key stays in
   Clau), and the address you'll publish the relay at, e.g.
   `wss://ona.galetaire`. Save.
3. In Castell, add the site `ona.galetaire`, forward it to
   `<your Umbrel's address>:4848`, and publish the A and TLSA records it gives
   you.
4. Forward port 443 of your router to Castell, so senders outside your network
   can deliver.
5. In your name's `_nostr` record, list the relay next to one public relay, for
   senders that can't resolve Handshake names:
   `v=nostr1;pk=<hex>;relays=…;inbox=wss://ona.galetaire,wss://nos.lol`
6. Check: from outside your network, `ona send hola@<name> "test"`, then
   `ona inbox` on your side; the setup page's count goes up as messages arrive.

## Versions

khatru is pinned at **v0.19.1** (September 2025), the last tag of
`github.com/fiatjaf/khatru`, which was archived in January 2026. Development
continues untagged as `fiatjaf.com/nostr/khatru`, whose API still changes.
The relay uses only a few hooks (`RejectEvent`, `RejectFilter`,
`PreventBroadcast`, `OnConnect`, `RequestAuth`), so moving later is small.
Upgrade on purpose, and re-run the tests.

## Development

```
go test ./...
```

- `rules.go`: the rules above. `main.go`: storage, khatru setup, the two
  listeners. `settings.go`: `settings.json` and parsing owner keys.
  `admin.go` and `admin.html`: the setup page. `source.go`: who may reach it.
- `admin_test.go` tests settings, saving owners (applied without a restart),
  the restart for a new address, and refusing connections from outside Umbrel.
- `relay_test.go` tests the rules on their own, then runs a real relay
  in-process with a small client (`client_test.go`; go-nostr's own client
  has a data race of its own under `-race`): delivering, refused writes, reading not
  signed in, as a stranger and as the owner, and live delivery.
- `ona-cli` was also run against the built binary: two owners exchanged
  messages and read them back, a non-owner couldn't store a message there, and
  signed in as itself it got `restricted` when asking for an owner's messages.
- The Docker image was run with an empty data volume: the folder went to
  user 1000, the relay ran as 1000, and saving an address on the setup page
  restarted it once with the new address.

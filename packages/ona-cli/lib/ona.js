// Sending and reading Ona messages: find where to deliver (ona-resolve, then
// kind 10050 as a fallback), wrap with NIP-17, publish, and read an inbox back.
import {SimplePool} from 'nostr-tools/pool';
import {decode} from 'nostr-tools/nip19';
import {KINDS, unwrapMessage, wrapMessage} from './nip17.js';

// Where to look for kind 10050 lists when a name gives no relays
export const DEFAULT_RELAYS = ['wss://nos.lol', 'wss://relay.damus.io', 'wss://relay.primal.net'];
const INBOX_LIST = 10050;
const TWO_DAYS = 2 * 24 * 60 * 60;
const MAX_WAIT = 8000;

// A pool whose relays may ask the signer to sign in (NIP-42 AUTH), which
// inbox relays require before they hand out gift wraps.
export function createPool(signer) {
  const pool = new SimplePool();
  pool.automaticallyAuth = () => template => signer.signEvent(template);
  return pool;
}

// The relays a key lists in its kind 10050 inbox list, or []
export async function inboxList(pool, pubkey, relays = DEFAULT_RELAYS) {
  const event = await pool.get(relays, {kinds: [INBOX_LIST], authors: [pubkey]}, {maxWait: MAX_WAIT});
  if (!event) return [];
  return [...new Set(event.tags.filter(t => t[0] === 'relay' && /^wss?:\/\//.test(t[1] || '')).map(t => t[1]))];
}

// An npub or 64 hex characters, or null
function bareKey(target) {
  const text = String(target).trim();
  if (/^[0-9a-f]{64}$/i.test(text)) return text.toLowerCase();
  if (/^(nostr:)?npub1/i.test(text)) {
    try {
      return decode(text.replace(/^nostr:/i, '').toLowerCase()).data;
    } catch (e) {
      throw new Error(`"${text}" isn't a valid npub.`);
    }
  }
  return null;
}

// Who a message goes to, and where: {label, pubkey, inbox, source}.
// target: a Handshake address (hola@galetaire), an npub or a hex key.
// resolve: ona-resolve's resolve(address), already bound to a resolver.
export async function findRecipient(target, {resolve, pool}) {
  const key = bareKey(target);
  if (key) {
    const inbox = await inboxList(pool, key);
    return {label: target, pubkey: key, inbox, source: inbox.length ? 'kind 10050' : 'none'};
  }
  const found = await resolve(target);
  if (!found.ok) throw new Error(`${target}: ${found.reason}`);
  if (found.inbox.length) return {label: found.address, pubkey: found.pubkey, inbox: found.inbox, source: 'name record'};
  // The name gives the key but no inbox: the key's own kind 10050 list
  const inbox = await inboxList(pool, found.pubkey, found.relays.length ? found.relays : DEFAULT_RELAYS);
  return {label: found.address, pubkey: found.pubkey, inbox, source: inbox.length ? 'kind 10050' : 'none'};
}

// The signer's own inbox. With `as` (an address), it must name the signer's
// key: that is how Ona knows which identity it speaks for.
export async function findSelf(signer, {as, resolve, pool}) {
  const me = await signer.getPublicKey();
  if (as) {
    const self = await findRecipient(as, {resolve, pool});
    if (self.pubkey !== me) {
      throw new Error(`${self.label} names the key ${self.pubkey.slice(0, 12)}…, but you are signing as ${me.slice(0, 12)}…. Use the key for ${self.label}.`);
    }
    return self;
  }
  const inbox = await inboxList(pool, me);
  return {label: 'you', pubkey: me, inbox, source: inbox.length ? 'kind 10050' : 'none'};
}

// Signs in (NIP-42) to each relay that sends a challenge when we connect,
// before asking for anything. Relays that don't ask are left alone, and a
// failed sign-in only means the relay may refuse the request afterwards.
const CHALLENGE_WAIT = 1500;
async function signInFirst(pool, signer, relays) {
  const sign = template => signer.signEvent(template);
  await Promise.all(relays.map(async url => {
    try {
      const relay = await pool.ensureRelay(url, {connectionTimeout: MAX_WAIT});
      for (let waited = 0; !relay.challenge && waited < CHALLENGE_WAIT; waited += 100) {
        await new Promise(done => setTimeout(done, 100));
      }
      if (relay.challenge) await relay.auth(sign);
    } catch (e) {
      // Unreachable or sign-in refused: the query below reports what it can
    }
  }));
}

// Every event matching filter on relays, signing in first, and again where a
// relay still closes the request with auth-required. querySync can't retry
// after signing in, so this collects the events from subscribeEose itself.
async function queryWithAuth(pool, signer, relays, filter) {
  await signInFirst(pool, signer, relays);
  return new Promise(resolve => {
    const events = new Map();
    pool.subscribeEose(relays, filter, {
      maxWait: MAX_WAIT,
      onauth: template => signer.signEvent(template),
      onevent: event => events.set(event.id, event),
      onclose: () => resolve([...events.values()]),
    });
  });
}

// Publishes one event to some relays; returns [{relay, ok, message}]
async function publish(pool, relays, event) {
  const results = await Promise.allSettled(pool.publish(relays, event, {maxWait: MAX_WAIT}));
  return results.map((r, i) => ({relay: relays[i], ok: r.status === 'fulfilled', message: r.status === 'fulfilled' ? r.value : String(r.reason?.message || r.reason)}));
}

// Sends text to targets. Returns {id, deliveries: [{label, pubkey, source, results}]},
// one delivery per recipient plus the sender's own copy (label "your copy").
export async function send({signer, to, text, as, subject, resolve, pool}) {
  if (!to.length) throw new Error('Who to? Give an address such as hola@galetaire.');
  if (!String(text || '').trim()) throw new Error('The message is empty.');
  const self = await findSelf(signer, {as, resolve, pool});
  const recipients = [];
  for (const target of to) {
    const r = await findRecipient(target, {resolve, pool});
    if (!r.inbox.length) throw new Error(`${r.label} has no inbox relays (no inbox= in its record, and no kind 10050 list found), so there's nowhere to deliver.`);
    recipients.push(r);
  }
  const {rumor, wraps} = await wrapMessage(signer, recipients.map(r => ({pubkey: r.pubkey, relay: r.inbox[0]})), text, {subject});
  const deliveries = [];
  for (const {reader, wrap} of wraps) {
    const whom = reader === self.pubkey ? {...self, label: 'your copy'} : recipients.find(r => r.pubkey === reader);
    const results = whom.inbox.length ? await publish(pool, whom.inbox, wrap) : [];
    deliveries.push({label: whom.label, pubkey: reader, source: whom.source, results});
  }
  return {id: rumor.id, deliveries};
}

// Reads the signer's inbox: every gift wrap for its key on its inbox relays,
// opened. since: seconds since the epoch. Returns {relays, messages, failed}.
export async function readInbox({signer, as, since, resolve, pool}) {
  const self = await findSelf(signer, {as, resolve, pool});
  if (!self.inbox.length) throw new Error('No inbox relays to read: give --as <your address> (its record lists them), or publish a kind 10050 list.');
  // Wraps are dated up to two days before the message, so look further back
  const filter = {kinds: [KINDS.GIFT_WRAP], '#p': [self.pubkey]};
  if (since) filter.since = since - TWO_DAYS;
  const wraps = await queryWithAuth(pool, signer, self.inbox, filter);
  const seenWraps = new Set();
  const byId = new Map();
  let failed = 0;
  for (const wrap of wraps) {
    if (seenWraps.has(wrap.id)) continue;
    seenWraps.add(wrap.id);
    try {
      const rumor = await unwrapMessage(signer, wrap);
      if (rumor.kind !== KINDS.PRIVATE_MESSAGE) continue;
      if (since && rumor.created_at < since) continue;
      byId.set(rumor.id, rumor);
    } catch (e) {
      failed++;
    }
  }
  const messages = [...byId.values()].sort((a, b) => a.created_at - b.created_at).map(rumor => ({
    id: rumor.id,
    from: rumor.pubkey,
    mine: rumor.pubkey === self.pubkey,
    to: rumor.tags.filter(t => t[0] === 'p').map(t => t[1]),
    subject: (rumor.tags.find(t => t[0] === 'subject') || [])[1],
    createdAt: rumor.created_at,
    content: rumor.content,
  }));
  return {relays: self.inbox, label: self.label, pubkey: self.pubkey, messages, failed};
}

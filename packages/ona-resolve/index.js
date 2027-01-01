'use strict';

// Ona's resolver: turns an address such as hola@galetaire into the Nostr
// public key and inbox relays its Handshake name publishes, in the `_nostr`
// TXT record (NOSTR-RECORD.md in github.com/galetaire/castell). Without a
// valid `_nostr` record, the TXT record at the name itself counts too, which
// can be on the Handshake chain (no nameserver needed): records there say
// which address they're for with name=<local>, and for the bare name
// nostr.name's "nostr:<npub>" is read as well. Only answers the resolver
// validated with DNSSEC count. No dependencies.
const dns = require('./lib/dns');

// NIP-05 local part as NOSTR-RECORD.md limits it: "_" or letters, digits, "-"
// and "_", no dots (a dot would add a DNS label)
const LOCAL_RE = /^(_|[a-z0-9](?:[a-z0-9_-]{0,61}[a-z0-9])?)$/;
// One DNS label of a Handshake name or subdomain
const LABEL_RE = /^(?!-)[a-z0-9-]{1,63}(?<!-)$/;
const HEX_RE = /^[0-9a-f]{64}$/;
// nostr.name's record at the name itself: nostr:<npub>, nostr=<npub> or a bare npub
const NOSTR_NAME_RE = /^\s*(?:nostr\s*[:=]\s*)?(npub1[a-z0-9]+)\s*$/i;
const BECH32 = 'qpzry9x8gf2tvdw0s3jn54khce6mua7l';
// The longest DNS name, without the trailing dot
const MAX_NAME = 253;

class ResolveError extends Error {}

// "hola@galetaire", "_@galetaire" or "galetaire" (= _@galetaire), any case.
// Returns {local, name, address, owner}; throws ResolveError if it isn't one.
function parseAddress(input) {
  const text = String(input ?? '').trim().toLowerCase().replace(/\.$/, '');
  const at = text.lastIndexOf('@');
  const local = at === -1 ? '_' : text.slice(0, at);
  const name = at === -1 ? text : text.slice(at + 1);
  if (!LOCAL_RE.test(local)) {
    throw new ResolveError(`"${local}" can't be the part before @: use letters, digits, "-" and "_" (no dots).`);
  }
  if (!name || !name.split('.').every(label => LABEL_RE.test(label))) {
    throw new ResolveError(`"${name}" isn't a Handshake name.`);
  }
  const owner = local === '_' ? `_nostr.${name}` : `${local}._nostr.${name}`;
  if (owner.length > MAX_NAME) throw new ResolveError(`"${text}" is too long for DNS.`);
  return {local, name, address: local === '_' ? name : `${local}@${name}`, owner};
}

// Relay URLs from a comma-separated list: wss:// or ws:// only, no trailing
// slash, each once. Anything else in the list is skipped.
function relayList(text) {
  const urls = [];
  for (const item of String(text || '').split(',')) {
    const url = item.trim().replace(/\/+$/, '');
    if (!/^wss?:\/\/[^\s,;"\\]+$/i.test(url)) continue;
    try {
      new URL(url);
    } catch (e) {
      continue;
    }
    if (!urls.includes(url)) urls.push(url);
  }
  return urls;
}

// The address of a picture: https:// only, as resolve.go does. Anything else
// is undefined, and the record still counts.
function pictureUrl(text) {
  const url = String(text || '');
  if (url.length > 2048 || /\s/.test(url) || !url.startsWith('https://')) return undefined;
  try {
    new URL(url);
  } catch (e) {
    return undefined;
  }
  return url;
}

// One TXT value into {pubkey, relays, inbox, name, pic?}, or null if it isn't a
// valid nostr1 record. It must start with v=nostr1; unknown keys are
// ignored; spaces around ";", "=" and "," don't matter. name (from name=,
// "_" when absent) says which address a record at the name itself is for;
// records at `_nostr` ignore it.
function parseRecord(value) {
  const text = String(value);
  if (!/^\s*v\s*=\s*nostr1\s*(;|$)/i.test(text)) return null;
  const fields = {};
  for (const part of text.split(';')) {
    const at = part.indexOf('=');
    if (at > 0) {
      const key = part.slice(0, at).trim().toLowerCase();
      // The first occurrence of a key wins
      if (!(key in fields)) fields[key] = part.slice(at + 1).trim();
    }
  }
  // pk is an npub or 64 hex characters; from here on it's hex
  const pk = (fields.pk || '').toLowerCase();
  const pubkey = HEX_RE.test(pk) ? pk : npubKey(pk);
  if (!pubkey) return null;
  const record = {pubkey, relays: relayList(fields.relays), inbox: relayList(fields.inbox), name: (fields.name || '').toLowerCase() || '_'};
  const pic = pictureUrl(fields.pic);
  return pic ? {...record, pic} : record;
}

// An npub's public key as hex (BIP-173 bech32), or null
function npubKey(npub) {
  const text = npub.toLowerCase();
  if (!text.startsWith('npub1') || text.length > 90) return null;
  const data = [...text.slice(5)].map(c => BECH32.indexOf(c));
  if (data.length < 7 || data.includes(-1)) return null;
  const G = [0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3];
  let chk = 1;
  const hrp = [...'npub'].map(c => c.charCodeAt(0));
  for (const v of hrp.map(c => c >> 5).concat([0], hrp.map(c => c & 31), data)) {
    const b = chk >>> 25;
    chk = ((chk & 0x1ffffff) << 5) ^ v;
    for (let i = 0; i < 5; i++) if ((b >>> i) & 1) chk ^= G[i];
  }
  if (chk !== 1) return null;
  const bytes = [];
  let acc = 0, bits = 0;
  for (const v of data.slice(0, -6)) {
    acc = (acc << 5) | v; bits += 5;
    if (bits >= 8) { bits -= 8; bytes.push((acc >>> bits) & 0xff); }
  }
  if (bytes.length !== 32 || bits >= 5 || (acc & ((1 << bits) - 1))) return null;
  return bytes.map(b => b.toString(16).padStart(2, '0')).join('');
}

// nostr.name's record at the name itself, for the bare name: nostr:<npub>,
// nostr=<npub> or just the npub. No relays.
function parseNostrName(value) {
  const m = NOSTR_NAME_RE.exec(String(value));
  const pubkey = m && npubKey(m[1]);
  return pubkey ? {pubkey, relays: [], inbox: [], name: '_'} : null;
}

// The decision, from the TXT lookup's answer. answer: {values, authenticated, rcode}.
// atName: the answer is for the TXT record at the name itself.
function decide(parsed, answer, atName = false) {
  const owner = atName ? parsed.name : parsed.owner;
  const base = {address: parsed.address, owner};
  const fail = (code, reason) => ({ok: false, code, reason, ...base});
  // SERVFAIL is also what a validating resolver answers when signatures are wrong
  if (answer.rcode && answer.rcode !== 'NOERROR' && answer.rcode !== 'NXDOMAIN') {
    const hint = answer.rcode === 'SERVFAIL' ? ' A validating resolver also answers that when the DNSSEC signatures are wrong.' : '';
    return fail('resolver-error', `The resolver answered ${answer.rcode} for ${owner}.${hint}`);
  }
  // Records, or their absence (NXDOMAIN), only count when validated
  if (!answer.authenticated) {
    return fail('not-validated', `The resolver didn't validate the answer for ${owner} with DNSSEC, so it proves nothing. Is the name's zone signed, and is the resolver a validating one (Dit, hnsd)?`);
  }
  const records = atName
    ? answer.values.map(v => parseRecord(v) || (parsed.local === '_' ? parseNostrName(v) : null)).filter(r => r && r.name === parsed.local)
    : answer.values.map(parseRecord).filter(Boolean);
  if (!records.length) {
    return fail('no-record', atName ? `${owner}'s own TXT record has no v=nostr1 record for ${parsed.address}.` : `${owner} has no v=nostr1 record with a public key.`);
  }
  const keys = [...new Set(records.map(r => r.pubkey))];
  if (keys.length > 1) {
    return fail('ambiguous', `${owner} names ${keys.length} different keys for ${parsed.address}, so it isn't valid. The name's owner should keep one record.`);
  }
  // Several records for the same key: their relay lists together, and the first picture
  const merge = list => [...new Set(records.flatMap(r => r[list]))];
  const pic = records.map(r => r.pic).find(Boolean);
  return {ok: true, ...base, local: parsed.local, name: parsed.name, pubkey: keys[0], inbox: merge('inbox'), relays: merge('relays'), ...(pic && {pic}), dnssec: true};
}

// A lookupTxt function that asks a Handshake resolver: "host", "host:port"
// (plain DNS, such as Dit on port 5300) or an https:// DNS-over-HTTPS URL.
function resolverLookup(server) {
  if (!/^https:\/\//i.test(server)) dns.parseServer(server); // throws on a bad address
  return async name => {
    const response = await dns.query(server, name, 'TXT');
    return {values: response.answers.map(a => a.value), authenticated: response.authenticated, rcode: response.rcode};
  };
}

// Resolves an address. options: {resolver} or {lookupTxt: async owner =>
// {values, authenticated, rcode}}. Returns
//   {ok: true, address, owner, local, name, pubkey, inbox, relays, pic?, dnssec: true}
// or {ok: false, code, reason, address?, owner?}, where code is one of
// invalid-address, not-validated, no-record, ambiguous, resolver-error, unreachable.
// Only a bad options object throws.
async function resolve(address, options = {}) {
  const lookupTxt = options.lookupTxt || (options.resolver && resolverLookup(options.resolver));
  if (typeof lookupTxt !== 'function') {
    throw new TypeError('resolve needs a resolver (e.g. "192.168.1.10:5300") or a lookupTxt function');
  }
  let parsed;
  try {
    parsed = parseAddress(address);
  } catch (e) {
    if (e instanceof ResolveError) return {ok: false, code: 'invalid-address', reason: e.message};
    throw e;
  }
  const ask = async owner => {
    const answer = await lookupTxt(owner);
    return Array.isArray(answer) ? {values: answer, authenticated: false} : {values: [], ...answer};
  };
  let result;
  try {
    result = decide(parsed, await ask(parsed.owner));
  } catch (e) {
    result = {ok: false, code: 'unreachable', reason: `Couldn't ask the resolver about ${parsed.owner}: ${e.message}`, address: parsed.address, owner: parsed.owner};
  }
  // A _nostr record decides; an ambiguous one is the owner's mistake to fix
  if (result.ok || result.code === 'ambiguous') return result;
  // Else the TXT record at the name itself, which can be on the chain
  try {
    const atName = decide(parsed, await ask(parsed.name), true);
    if (atName.ok || atName.code === 'ambiguous') return atName;
  } catch (e) {
    // The _nostr record's failure is the one reported
  }
  return result;
}

// The same options for many lookups.
function createResolver(options = {}) {
  const lookupTxt = options.lookupTxt || (options.resolver && resolverLookup(options.resolver));
  if (typeof lookupTxt !== 'function') {
    throw new TypeError('createResolver needs a resolver (e.g. "192.168.1.10:5300") or a lookupTxt function');
  }
  return {resolve: address => resolve(address, {lookupTxt})};
}

module.exports = {resolve, createResolver, parseAddress, parseRecord, resolverLookup, ResolveError};

'use strict';

// Ona's resolver: turns an address such as hola@galetaire into the Nostr
// public key and inbox relays its Handshake name publishes, in the `_nostr`
// TXT record (NOSTR-RECORD.md in github.com/galetaire/castell). Only answers
// the resolver validated with DNSSEC count. No dependencies.
const dns = require('./lib/dns');

// NIP-05 local part as NOSTR-RECORD.md limits it: "_" or letters, digits, "-"
// and "_", no dots (a dot would add a DNS label)
const LOCAL_RE = /^(_|[a-z0-9](?:[a-z0-9_-]{0,61}[a-z0-9])?)$/;
// One DNS label of a Handshake name or subdomain
const LABEL_RE = /^(?!-)[a-z0-9-]{1,63}(?<!-)$/;
const HEX_RE = /^[0-9a-f]{64}$/;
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

// One TXT value into {pubkey, relays, inbox}, or null if it isn't a valid
// nostr1 record. It must start with v=nostr1; unknown keys are ignored;
// spaces around ";", "=" and "," don't matter.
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
  const pubkey = (fields.pk || '').toLowerCase();
  if (!HEX_RE.test(pubkey)) return null;
  return {pubkey, relays: relayList(fields.relays), inbox: relayList(fields.inbox)};
}

// The decision, from the TXT lookup's answer. answer: {values, authenticated, rcode}.
function decide(parsed, answer) {
  const base = {address: parsed.address, owner: parsed.owner};
  const fail = (code, reason) => ({ok: false, code, reason, ...base});
  // SERVFAIL is also what a validating resolver answers when signatures are wrong
  if (answer.rcode && answer.rcode !== 'NOERROR' && answer.rcode !== 'NXDOMAIN') {
    const hint = answer.rcode === 'SERVFAIL' ? ' A validating resolver also answers that when the DNSSEC signatures are wrong.' : '';
    return fail('resolver-error', `The resolver answered ${answer.rcode} for ${parsed.owner}.${hint}`);
  }
  // Records, or their absence (NXDOMAIN), only count when validated
  if (!answer.authenticated) {
    return fail('not-validated', `The resolver didn't validate the answer for ${parsed.owner} with DNSSEC, so it proves nothing. Is the name's zone signed, and is the resolver a validating one (Dit, hnsd)?`);
  }
  const records = answer.values.map(parseRecord).filter(Boolean);
  if (!records.length) return fail('no-record', `${parsed.owner} has no v=nostr1 record with a public key.`);
  const keys = [...new Set(records.map(r => r.pubkey))];
  if (keys.length > 1) {
    return fail('ambiguous', `${parsed.owner} names ${keys.length} different keys, so it isn't valid. The name's owner should keep one record.`);
  }
  // Several records for the same key: their relay lists together
  const merge = list => [...new Set(records.flatMap(r => r[list]))];
  return {ok: true, ...base, local: parsed.local, name: parsed.name, pubkey: keys[0], inbox: merge('inbox'), relays: merge('relays'), dnssec: true};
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
//   {ok: true, address, owner, local, name, pubkey, inbox, relays, dnssec: true}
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
  let answer;
  try {
    answer = await lookupTxt(parsed.owner);
  } catch (e) {
    return {ok: false, code: 'unreachable', reason: `Couldn't ask the resolver about ${parsed.owner}: ${e.message}`, address: parsed.address, owner: parsed.owner};
  }
  if (Array.isArray(answer)) answer = {values: answer, authenticated: false};
  return decide(parsed, {values: [], ...answer});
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

'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const {resolve, createResolver, parseAddress, parseRecord} = require('..');
const {startResolver} = require('./support/fake-resolver');

const KEY = '42a819c635a6b6ea09e62dff3cc78bdf08b4d00a4b037893e0acd569f6f68978';
const OTHER = 'ffa6edf6ac56d4501b81f5b0c875790a82bc3ec7a082679879d2b074e2327032';

// A lookupTxt that answers from a map, validated unless told otherwise
const lookup = (records, extra = {}) => async owner => ({values: records[owner] || [], authenticated: true, rcode: 'NOERROR', ...extra});

test('addresses', () => {
  assert.deepEqual(parseAddress('hola@galetaire'), {local: 'hola', name: 'galetaire', address: 'hola@galetaire', owner: 'hola._nostr.galetaire'});
  assert.deepEqual(parseAddress(' Galetaire. '), {local: '_', name: 'galetaire', address: 'galetaire', owner: '_nostr.galetaire'});
  assert.equal(parseAddress('_@galetaire').owner, '_nostr.galetaire');
  assert.equal(parseAddress('ana_b-1@blog.ismael').owner, 'ana_b-1._nostr.blog.ismael');
  assert.throws(() => parseAddress('a.b@galetaire'), /no dots/);
  assert.throws(() => parseAddress('-a@galetaire'), /before @/);
  assert.throws(() => parseAddress('hola@'), /isn't a Handshake name/);
  assert.throws(() => parseAddress('hola@gale taire'), /isn't a Handshake name/);
  assert.throws(() => parseAddress('hola@-galetaire'), /isn't a Handshake name/);
  assert.throws(() => parseAddress('hola@a..b'), /isn't a Handshake name/);
  assert.throws(() => parseAddress(`hola@${'a'.repeat(63)}.${'b'.repeat(63)}.${'c'.repeat(63)}.${'d'.repeat(63)}`), /too long/);
});

test('records', () => {
  assert.deepEqual(parseRecord(`v=nostr1;pk=${KEY}`), {pubkey: KEY, relays: [], inbox: []});
  assert.deepEqual(parseRecord(` v = nostr1 ; PK=${KEY.toUpperCase()} ; relays = wss://nos.lol/ , wss://nos.lol ; inbox=wss://ona.galetaire,ws://10.0.0.2:4848 ; extra=1`),
    {pubkey: KEY, relays: ['wss://nos.lol'], inbox: ['wss://ona.galetaire', 'ws://10.0.0.2:4848']});
  // Entries that aren't ws(s) URLs are skipped, the rest kept
  assert.deepEqual(parseRecord(`v=nostr1;pk=${KEY};inbox=https://example.com,wss://nos.lol,,wss://bad url`).inbox, ['wss://nos.lol']);
  // The first pk wins
  assert.equal(parseRecord(`v=nostr1;pk=${KEY};pk=${OTHER}`).pubkey, KEY);
  // v must be nostr1, and first
  assert.equal(parseRecord(`v=nostr2;pk=${KEY}`), null);
  assert.equal(parseRecord(`pk=${KEY};v=nostr1`), null);
  assert.equal(parseRecord(`v=nostr10;pk=${KEY}`), null);
  // A key that isn't 64 hex characters, or an npub
  assert.equal(parseRecord(`v=nostr1;pk=${KEY.slice(1)}`), null);
  assert.equal(parseRecord('v=nostr1;pk=npub1sg6plzptd64u62a878hep2kev88swjh3tw00gjsfl8f237lmu63q0uf63m'), null);
  assert.equal(parseRecord('v=nostr1'), null);
});

test('a validated record resolves', async () => {
  const result = await resolve('Hola@Galetaire', {lookupTxt: lookup({
    'hola._nostr.galetaire': ['google-site-verification=abc', `v=nostr1;pk=${KEY};relays=wss://nos.lol;inbox=wss://ona.galetaire,wss://nos.lol`],
  })});
  assert.deepEqual(result, {
    ok: true, address: 'hola@galetaire', owner: 'hola._nostr.galetaire', local: 'hola', name: 'galetaire',
    pubkey: KEY, inbox: ['wss://ona.galetaire', 'wss://nos.lol'], relays: ['wss://nos.lol'], dnssec: true,
  });
});

test('two records for the same key: their relays together', async () => {
  const result = await resolve('galetaire', {lookupTxt: lookup({
    '_nostr.galetaire': [`v=nostr1;pk=${KEY};inbox=wss://a.example`, `v=nostr1;pk=${KEY};inbox=wss://b.example`],
  })});
  assert.deepEqual(result.inbox, ['wss://a.example', 'wss://b.example']);
});

test('what does not resolve', async () => {
  const records = {'_nostr.galetaire': [`v=nostr1;pk=${KEY}`]};
  const code = async (address, options) => (await resolve(address, options)).code;
  // Not validated: even a good record proves nothing
  assert.equal(await code('galetaire', {lookupTxt: lookup(records, {authenticated: false})}), 'not-validated');
  // A bare array from lookupTxt can't say it was validated
  assert.equal(await code('galetaire', {lookupTxt: async () => [`v=nostr1;pk=${KEY}`]}), 'not-validated');
  assert.equal(await code('hola@galetaire', {lookupTxt: lookup(records)}), 'no-record');
  assert.equal(await code('galetaire', {lookupTxt: lookup({'_nostr.galetaire': ['v=nostr2;pk=' + KEY, `nostr:npub1abc`]})}), 'no-record');
  assert.equal(await code('galetaire', {lookupTxt: lookup({'_nostr.galetaire': [`v=nostr1;pk=${KEY}`, `v=nostr1;pk=${OTHER}`]})}), 'ambiguous');
  assert.equal(await code('galetaire', {lookupTxt: lookup(records, {rcode: 'SERVFAIL', authenticated: false})}), 'resolver-error');
  assert.equal(await code('galetaire', {lookupTxt: async () => { throw new Error('timed out'); }}), 'unreachable');
  const bad = await resolve('a.b@galetaire', {lookupTxt: lookup(records)});
  assert.equal(bad.code, 'invalid-address');
  assert.match(bad.reason, /no dots/);
  await assert.rejects(resolve('galetaire', {}), TypeError);
  assert.throws(() => createResolver({}), TypeError);
});

test('over DNS: a validating resolver', async t => {
  const long = `v=nostr1;pk=${KEY};relays=${Array.from({length: 4}, (_, i) => `wss://relay-${i}.a-rather-long-domain-name.example`).join(',')};inbox=wss://ona.galetaire`;
  assert.ok(Buffer.byteLength(long) > 255);
  const dns = await startResolver({
    '_nostr.galetaire': [`v=nostr1;pk=${KEY};inbox=wss://ona.galetaire,wss://nos.lol`],
    'hola._nostr.galetaire': [long],
  });
  t.after(dns.close);
  const resolver = createResolver({resolver: dns.server});
  const root = await resolver.resolve('galetaire');
  assert.equal(root.ok, true);
  assert.equal(root.pubkey, KEY);
  assert.deepEqual(root.inbox, ['wss://ona.galetaire', 'wss://nos.lol']);
  // A value split into several strings is joined before parsing
  const hola = await resolver.resolve('hola@galetaire');
  assert.equal(hola.ok, true);
  assert.deepEqual(hola.inbox, ['wss://ona.galetaire']);
  assert.equal(hola.relays.length, 4);
  // Validated NXDOMAIN: no record
  assert.equal((await resolver.resolve('ana@galetaire')).code, 'no-record');
  assert.deepEqual(dns.queries, ['_nostr.galetaire', 'hola._nostr.galetaire', 'ana._nostr.galetaire']);
});

test('over DNS: a resolver that does not validate', async t => {
  const dns = await startResolver({'_nostr.galetaire': [`v=nostr1;pk=${KEY}`]}, {ad: false});
  t.after(dns.close);
  const result = await resolve('galetaire', {resolver: dns.server});
  assert.equal(result.code, 'not-validated');
});

test('over DNS: SERVFAIL, as for broken signatures', async t => {
  const dns = await startResolver({'_nostr.galetaire': [`v=nostr1;pk=${KEY}`]}, {ad: false, rcode: 2});
  t.after(dns.close);
  const result = await resolve('galetaire', {resolver: dns.server});
  assert.equal(result.code, 'resolver-error');
  assert.match(result.reason, /SERVFAIL/);
});

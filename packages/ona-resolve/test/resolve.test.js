'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const {resolve, createResolver, parseAddress, parseRecord} = require('..');
const {startResolver} = require('./support/fake-resolver');

const KEY = '42a819c635a6b6ea09e62dff3cc78bdf08b4d00a4b037893e0acd569f6f68978';
const OTHER = 'ffa6edf6ac56d4501b81f5b0c875790a82bc3ec7a082679879d2b074e2327032';
const NPUB = 'npub1g25pn33456mw5z0x9hlne3utmuytf5q2fvph3ylq4n2knahk39uq6er745'; // KEY's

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
  assert.deepEqual(parseRecord(`v=nostr1;pk=${KEY}`), {pubkey: KEY, relays: [], inbox: [], name: '_'});
  assert.equal(parseRecord(`v=nostr1;Name=Hola;pk=${KEY}`).name, 'hola');
  assert.deepEqual(parseRecord(` v = nostr1 ; PK=${KEY.toUpperCase()} ; relays = wss://nos.lol/ , wss://nos.lol ; inbox=wss://ona.galetaire,ws://10.0.0.2:4848 ; extra=1`),
    {pubkey: KEY, relays: ['wss://nos.lol'], inbox: ['wss://ona.galetaire', 'ws://10.0.0.2:4848'], name: '_'});
  // Entries that aren't ws(s) URLs are skipped, the rest kept
  assert.deepEqual(parseRecord(`v=nostr1;pk=${KEY};inbox=https://example.com,wss://nos.lol,,wss://bad url`).inbox, ['wss://nos.lol']);
  // The first pk wins
  assert.equal(parseRecord(`v=nostr1;pk=${KEY};pk=${OTHER}`).pubkey, KEY);
  // v must be nostr1, and first
  assert.equal(parseRecord(`v=nostr2;pk=${KEY}`), null);
  assert.equal(parseRecord(`pk=${KEY};v=nostr1`), null);
  assert.equal(parseRecord(`v=nostr10;pk=${KEY}`), null);
  // An npub is the same key; with a typing mistake it's none, and an nsec never is
  assert.equal(parseRecord('v=nostr1;pk=npub1g25pn33456mw5z0x9hlne3utmuytf5q2fvph3ylq4n2knahk39uq6er745').pubkey, '42a819c635a6b6ea09e62dff3cc78bdf08b4d00a4b037893e0acd569f6f68978');
  assert.equal(parseRecord('v=nostr1;pk=npub1g25qn33456mw5z0x9hlne3utmuytf5q2fvph3ylq4n2knahk39uq6er745'), null);
  assert.equal(parseRecord('v=nostr1;pk=nsec1vl029mgpspedva04g90vltkh6fvh240zqtv9k0t9af8935ke9laqsnlfe5'), null);
  // A key that isn't 64 hex characters
  assert.equal(parseRecord(`v=nostr1;pk=${KEY.slice(1)}`), null);
  assert.equal(parseRecord('v=nostr1'), null);
});

test('pictures', async () => {
  const pic = 'https://ona.galetaire/a.png';
  assert.equal(parseRecord(`v=nostr1;pk=${KEY}; pic = ${pic} `).pic, pic);
  // Everything after the first "=" is the address
  assert.equal(parseRecord(`v=nostr1;pk=${KEY};pic=${pic}?size=2`).pic, `${pic}?size=2`);
  // A bad picture is left out, and the record still counts
  for (const bad of ['http://ona.galetaire/a.png', 'javascript:alert(1)', 'https://', 'https://a b', `https://a/${'x'.repeat(2048)}`, '']) {
    assert.deepEqual(parseRecord(`v=nostr1;pk=${KEY};pic=${bad}`), {pubkey: KEY, relays: [], inbox: [], name: '_'});
  }
  // Several records for the same key: the first valid one
  const both = await resolve('galetaire', {lookupTxt: lookup({
    '_nostr.galetaire': [`v=nostr1;pk=${KEY};pic=http://a.example/a.png`, `v=nostr1;pk=${KEY};pic=${pic}`, `v=nostr1;pk=${KEY};pic=https://b.example/b.png`],
  })});
  assert.equal(both.pic, pic);
  // None: no pic at all
  const none = await resolve('galetaire', {lookupTxt: lookup({'_nostr.galetaire': [`v=nostr1;pk=${KEY}`]})});
  assert.ok(none.ok && !('pic' in none));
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

// The same cases as TestRecordAtName in packages/ona-relay/ona/resolve_test.go
test('the TXT record at the name itself, which can be on the chain', async () => {
  const onChain = {galetaire: [`v=nostr1;pk=${KEY};inbox=wss://ona.galetaire,wss://nos.lol`, `v=nostr1; NAME=Hola ;pk=${OTHER}`, 'some-site-verification=abc']};
  // Each address gets its own record; the bare name, the one without name=
  const root = await resolve('galetaire', {lookupTxt: lookup(onChain)});
  assert.equal(root.ok, true);
  assert.equal(root.pubkey, KEY);
  assert.equal(root.owner, 'galetaire');
  assert.deepEqual(root.inbox, ['wss://ona.galetaire', 'wss://nos.lol']);
  assert.equal((await resolve('hola@galetaire', {lookupTxt: lookup(onChain)})).pubkey, OTHER);
  const ana = await resolve('ana@galetaire', {lookupTxt: lookup(onChain)});
  assert.equal(ana.code, 'no-record');
  assert.equal(ana.owner, 'ana._nostr.galetaire');

  // nostr.name's record, for the bare name only
  for (const v of [`nostr:${NPUB}`, `nostr=${NPUB.toUpperCase()}`, ` ${NPUB} `]) {
    const records = {galetaire: [v]};
    const r = await resolve('galetaire', {lookupTxt: lookup(records)});
    assert.equal(r.ok, true, v);
    assert.equal(r.pubkey, KEY);
    assert.deepEqual(r.inbox, []);
    assert.equal((await resolve('hola@galetaire', {lookupTxt: lookup(records)})).ok, false);
  }
  assert.equal((await resolve('galetaire', {lookupTxt: lookup({galetaire: ['nostr:npub1notakey']})})).ok, false);
  assert.equal((await resolve('galetaire', {lookupTxt: lookup({galetaire: [`nostr:${NPUB.slice(0, -1)}q`]})})).ok, false);

  // A _nostr record decides, even when the name's record names another key
  const both = await resolve('galetaire', {lookupTxt: lookup({'_nostr.galetaire': [`v=nostr1;pk=${OTHER}`], galetaire: [`v=nostr1;pk=${KEY}`]})});
  assert.equal(both.pubkey, OTHER);
  assert.equal(both.owner, '_nostr.galetaire');

  // Only validated answers count, at either place
  const partly = validated => async owner => {
    if (owner === '_nostr.galetaire' && !validated[owner]) throw new Error('no nameserver answers');
    return {values: onChain[owner] || [], authenticated: !!validated[owner], rcode: 'NOERROR'};
  };
  // No nameserver at all: the record on the chain is enough
  assert.equal((await resolve('galetaire', {lookupTxt: partly({galetaire: true})})).pubkey, KEY);
  // Not validated: the _nostr failure is what's reported
  assert.equal((await resolve('galetaire', {lookupTxt: partly({})})).code, 'unreachable');

  // Two keys for one address is ambiguous there too
  const two = await resolve('galetaire', {lookupTxt: lookup({galetaire: [`v=nostr1;pk=${KEY}`, `nostr:${NPUB}`, `v=nostr1;name=_;pk=${OTHER}`]})});
  assert.equal(two.code, 'ambiguous');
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
  // ana's has no record, so the name's own TXT record is asked too
  assert.deepEqual(dns.queries, ['_nostr.galetaire', 'hola._nostr.galetaire', 'ana._nostr.galetaire', 'galetaire']);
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

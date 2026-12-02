import test from 'node:test';
import assert from 'node:assert/strict';
import {finalizeEvent, generateSecretKey, getPublicKey} from 'nostr-tools/pure';
import * as nip17 from 'nostr-tools/nip17';
import {encrypt, getConversationKey} from 'nostr-tools/nip44';
import {KINDS, unwrapMessage, wrapMessage} from '../lib/nip17.js';
import {localSigner, parseSecretKey} from '../lib/signers.js';
import {nsecEncode} from 'nostr-tools/nip19';

const aliceKey = generateSecretKey();
const bobKey = generateSecretKey();
const alice = localSigner(aliceKey);
const bob = localSigner(bobKey);
const ALICE = getPublicKey(aliceKey);
const BOB = getPublicKey(bobKey);

test('keys: nsec or hex', () => {
  assert.deepEqual(parseSecretKey(nsecEncode(aliceKey)), aliceKey);
  assert.deepEqual(parseSecretKey(Buffer.from(aliceKey).toString('hex').toUpperCase()), aliceKey);
  assert.throws(() => parseSecretKey('npub1abc'), /nsec1/);
  assert.throws(() => parseSecretKey('nsec1qqqq'), /isn't valid/);
});

test('a message: one wrap for the recipient, one for the sender', async () => {
  const {rumor, wraps} = await wrapMessage(alice, [{pubkey: BOB, relay: 'wss://ona.galetaire'}], 'hola!', {subject: 'test'});
  assert.equal(rumor.kind, KINDS.PRIVATE_MESSAGE);
  assert.equal(rumor.pubkey, ALICE);
  assert.deepEqual(rumor.tags, [['p', BOB, 'wss://ona.galetaire'], ['subject', 'test']]);
  assert.deepEqual(wraps.map(w => w.reader), [ALICE, BOB]);
  for (const {reader, wrap} of wraps) {
    assert.equal(wrap.kind, KINDS.GIFT_WRAP);
    assert.deepEqual(wrap.tags, [['p', reader]]);
    // Wrapped by a fresh key, not the sender's
    assert.notEqual(wrap.pubkey, ALICE);
    assert.ok(!wrap.content.includes('hola'));
  }
  // Each reader opens their own copy
  assert.equal((await unwrapMessage(bob, wraps[1].wrap)).content, 'hola!');
  const own = await unwrapMessage(alice, wraps[0].wrap);
  assert.equal(own.id, rumor.id);
  // But not someone else's
  await assert.rejects(unwrapMessage(bob, wraps[0].wrap));
});

test('standard NIP-17: nostr-tools reads ours, and we read nostr-tools\'', async () => {
  const {wraps} = await wrapMessage(alice, [{pubkey: BOB}], 'from Ona');
  assert.equal(nip17.unwrapEvent(wraps[1].wrap, bobKey).content, 'from Ona');
  const theirs = nip17.wrapEvent(bobKey, {publicKey: ALICE}, 'from another app');
  const rumor = await unwrapMessage(alice, theirs);
  assert.equal(rumor.content, 'from another app');
  assert.equal(rumor.pubkey, BOB);
});

test('forged messages are refused', async () => {
  const mallory = generateSecretKey();
  // A seal signed by Mallory, holding a message that claims to be from Alice
  const fake = {kind: 14, created_at: 1, tags: [['p', BOB]], content: 'trust me', pubkey: ALICE};
  fake.id = (await import('nostr-tools/pure')).getEventHash(fake);
  const seal = finalizeEvent({kind: 13, created_at: 1, tags: [], content: encrypt(JSON.stringify(fake), getConversationKey(mallory, BOB))}, mallory);
  const wrapKey = generateSecretKey();
  const wrap = finalizeEvent({kind: 1059, created_at: 1, tags: [['p', BOB]], content: encrypt(JSON.stringify(seal), getConversationKey(wrapKey, BOB))}, wrapKey);
  await assert.rejects(unwrapMessage(bob, wrap), /another sender/);
  // A wrap altered after signing. Through JSON, as from a relay: nostr-tools
  // marks events it has verified, and a spread copy would keep that mark.
  const {wraps} = await wrapMessage(alice, [{pubkey: BOB}], 'hi');
  const altered = JSON.parse(JSON.stringify({...wraps[1].wrap, content: wraps[1].wrap.content.slice(0, -4) + 'AAAA'}));
  await assert.rejects(unwrapMessage(bob, altered), /signature/);
  // Not a gift wrap at all
  await assert.rejects(unwrapMessage(bob, seal), /not a gift wrap/);
});

test('sending to yourself makes one copy', async () => {
  const {wraps} = await wrapMessage(alice, [{pubkey: ALICE}], 'note to self');
  assert.equal(wraps.length, 1);
});

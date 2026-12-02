// End to end, without the internet: two identities on Handshake names (a fake
// lookup), each with an inbox on a fake relay that requires NIP-42 sign-in.
import test from 'node:test';
import assert from 'node:assert/strict';
import resolveLib from 'ona-resolve';
import {generateSecretKey, getPublicKey} from 'nostr-tools/pure';
import {localSigner} from '../lib/signers.js';
import {createPool, readInbox, send} from '../lib/ona.js';
import {startRelay} from './support/fake-relay.js';

const billKey = generateSecretKey();
const yeaKey = generateSecretKey();
const BILL = getPublicKey(billKey);
const YEA = getPublicKey(yeaKey);

async function setup(t) {
  const billInbox = await startRelay({auth: true});
  const yeaInbox = await startRelay({auth: true});
  t.after(() => Promise.all([billInbox.close(), yeaInbox.close()]));
  const records = {
    '_nostr.belikebill': [`v=nostr1;pk=${BILL};inbox=${billInbox.url}`],
    '_nostr.fuckyea': [`v=nostr1;pk=${YEA};inbox=${yeaInbox.url}`],
    // A name with a key but no inbox and no kind 10050 list anywhere
    '_nostr.nowhere': [`v=nostr1;pk=${'ab'.repeat(32)};relays=${yeaInbox.url}`],
  };
  const {resolve} = resolveLib.createResolver({lookupTxt: async owner => ({values: records[owner] || [], authenticated: true, rcode: 'NOERROR'})});
  const session = key => {
    const signer = localSigner(key);
    const pool = createPool(signer);
    t.after(() => pool.destroy());
    return {signer, pool, resolve};
  };
  return {billInbox, yeaInbox, bill: session(billKey), yea: session(yeaKey)};
}

test('belikebill writes to fuckyea, who reads it and answers', async t => {
  const {billInbox, yeaInbox, bill, yea} = await setup(t);

  const sent = await send({...bill, to: ['fuckyea'], text: 'hola from belikebill', as: 'belikebill', subject: 'first'});
  assert.deepEqual(sent.deliveries.map(d => [d.label, d.source, d.results.map(r => r.ok)]), [
    ['your copy', 'name record', [true]],
    ['fuckyea', 'name record', [true]],
  ]);
  // Each inbox got one wrap, addressed to its owner, from a random key
  assert.equal(yeaInbox.events.length, 1);
  assert.deepEqual(yeaInbox.events[0].tags, [['p', YEA]]);
  assert.notEqual(yeaInbox.events[0].pubkey, BILL);
  assert.equal(billInbox.events.length, 1);

  const inbox = await readInbox({...yea, as: 'fuckyea'});
  // The relay only answered after fuckyea signed in
  assert.ok(yeaInbox.authed.includes(YEA));
  assert.equal(inbox.messages.length, 1);
  assert.deepEqual({...inbox.messages[0], id: undefined, createdAt: undefined},
    {id: undefined, createdAt: undefined, from: BILL, mine: false, to: [YEA], subject: 'first', content: 'hola from belikebill'});

  await send({...yea, to: ['belikebill'], text: 'hola back', as: 'fuckyea'});
  const billSees = await readInbox({...bill, as: 'belikebill'});
  assert.deepEqual(billSees.messages.map(m => [m.mine, m.content]), [[true, 'hola from belikebill'], [false, 'hola back']]);
  assert.equal(billSees.failed, 0);
});

test('fuckyea can\'t read belikebill\'s inbox', async t => {
  const {yea, bill, billInbox} = await setup(t);
  await send({...yea, to: ['belikebill'], text: 'private', as: 'fuckyea'});
  // Signed in as fuckyea on belikebill's relay: the wrap isn't handed out
  const wraps = await yea.pool.querySync([billInbox.url], {kinds: [1059], '#p': [BILL]}, {maxWait: 3000});
  assert.equal(wraps.length, 0);
  assert.equal((await readInbox({...bill, as: 'belikebill'})).messages.length, 1);
});

test('mistakes are reported', async t => {
  const {bill} = await setup(t);
  await assert.rejects(send({...bill, to: ['fuckyea'], text: 'hi', as: 'fuckyea'}), /you are signing as/);
  await assert.rejects(send({...bill, to: ['nobody'], text: 'hi', as: 'belikebill'}), /nobody: .*no v=nostr1 record/);
  await assert.rejects(send({...bill, to: ['nowhere'], text: 'hi', as: 'belikebill'}), /no inbox relays/);
  await assert.rejects(send({...bill, to: ['fuckyea'], text: '  ', as: 'belikebill'}), /empty/);
});

test('--since skips older messages', async t => {
  const {bill, yea} = await setup(t);
  await send({...bill, to: ['fuckyea'], text: 'now', as: 'belikebill'});
  const later = Math.floor(Date.now() / 1000) + 60;
  assert.equal((await readInbox({...yea, as: 'fuckyea', since: later})).messages.length, 0);
  assert.equal((await readInbox({...yea, as: 'fuckyea', since: later - 3600})).messages.length, 1);
});

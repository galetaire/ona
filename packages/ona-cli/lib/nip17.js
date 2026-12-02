// NIP-17 private messages (kind 14), sealed (NIP-59 kind 13) and gift-wrapped
// (kind 1059), through a signer instead of a raw secret key, so the sender's
// key can stay in Clau's remote signer (NIP-46).
//
// A signer is {getPublicKey(), signEvent(template), nip44Encrypt(peer, text),
// nip44Decrypt(peer, text)}; see signers.js. nostr-tools' own nip17 and nip59
// helpers need the secret key itself, so the steps are written out here, the
// same way: the output is plain NIP-17 that any client can read.
import {finalizeEvent, generateSecretKey, getEventHash, verifyEvent} from 'nostr-tools/pure';
import {encrypt, getConversationKey} from 'nostr-tools/nip44';

const PRIVATE_MESSAGE = 14;
const SEAL = 13;
const GIFT_WRAP = 1059;
const TWO_DAYS = 2 * 24 * 60 * 60;
// NIP-44 payloads are at most 64 KiB of plaintext; base64 makes them larger
const MAX_PAYLOAD = 200_000;

const now = () => Math.floor(Date.now() / 1000);
// Seals and wraps carry a random time up to two days back, so relays can't
// tell when a message was really sent (NIP-59)
const randomPast = () => now() - Math.floor(Math.random() * TWO_DAYS);

// The unsigned kind 14 event. recipients: [{pubkey, relay?}].
export function createRumor(senderPubkey, recipients, text, {subject, createdAt} = {}) {
  const tags = recipients.map(({pubkey, relay}) => (relay ? ['p', pubkey, relay] : ['p', pubkey]));
  if (subject) tags.push(['subject', subject]);
  const rumor = {kind: PRIVATE_MESSAGE, created_at: createdAt ?? now(), tags, content: String(text), pubkey: senderPubkey};
  rumor.id = getEventHash(rumor);
  return rumor;
}

// The rumor sealed by the sender for one reader, then wrapped with a fresh
// random key so relays don't see who sent it.
export async function sealAndWrap(signer, rumor, readerPubkey) {
  const seal = await signer.signEvent({
    kind: SEAL,
    created_at: randomPast(),
    tags: [],
    content: await signer.nip44Encrypt(readerPubkey, JSON.stringify(rumor)),
  });
  const wrapKey = generateSecretKey();
  return finalizeEvent({
    kind: GIFT_WRAP,
    created_at: randomPast(),
    tags: [['p', readerPubkey]],
    content: encrypt(JSON.stringify(seal), getConversationKey(wrapKey, readerPubkey)),
  }, wrapKey);
}

// One message to some recipients: a wrap for each, plus one for the sender's
// own copy (NIP-17's "sent" folder). Returns [{reader, wrap}], the sender's first.
export async function wrapMessage(signer, recipients, text, options = {}) {
  if (!recipients.length) throw new Error('A message needs at least one recipient.');
  const me = await signer.getPublicKey();
  const rumor = createRumor(me, recipients, text, options);
  const readers = [me, ...recipients.map(r => r.pubkey).filter(p => p !== me)];
  const wraps = [];
  // One at a time: a remote signer answers requests in order anyway
  for (const reader of readers) wraps.push({reader, wrap: await sealAndWrap(signer, rumor, reader)});
  return {rumor, wraps};
}

const parse = (text, what) => {
  try {
    return JSON.parse(text);
  } catch (e) {
    throw new Error(`the ${what} isn't valid JSON`);
  }
};

// Opens a gift wrap addressed to the signer. Returns the rumor (the message,
// with the real sender in rumor.pubkey), or throws if anything doesn't check out.
export async function unwrapMessage(signer, wrap) {
  if (wrap.kind !== GIFT_WRAP) throw new Error(`not a gift wrap (kind ${wrap.kind})`);
  if (!verifyEvent(wrap)) throw new Error('the gift wrap\'s signature is invalid');
  if (typeof wrap.content !== 'string' || wrap.content.length > MAX_PAYLOAD) throw new Error('the gift wrap is too large');
  const seal = parse(await signer.nip44Decrypt(wrap.pubkey, wrap.content), 'seal');
  if (!seal || seal.kind !== SEAL) throw new Error('the gift wrap doesn\'t hold a seal');
  if (!verifyEvent(seal)) throw new Error('the seal\'s signature is invalid');
  if (typeof seal.content !== 'string' || seal.content.length > MAX_PAYLOAD) throw new Error('the seal is too large');
  const rumor = parse(await signer.nip44Decrypt(seal.pubkey, seal.content), 'message');
  // Whoever signed the seal is the sender: the message can't claim someone else
  if (!rumor || rumor.pubkey !== seal.pubkey) throw new Error('the message claims another sender than the one who sealed it');
  if (rumor.id !== getEventHash(rumor)) throw new Error('the message\'s id doesn\'t match its contents');
  return rumor;
}

export const KINDS = {PRIVATE_MESSAGE, SEAL, GIFT_WRAP};

// Who Ona signs and decrypts as. Two kinds of signer, with the same methods:
//   getPublicKey(), signEvent(template), nip44Encrypt(peer, text), nip44Decrypt(peer, text), close()
// - a local key (nsec or hex), for test identities;
// - Clau's remote signer (NIP-46 "bunker"), where the key stays on the Umbrel.
//   `ona connect bunker://…` approves Ona once; the session is saved so later
//   commands reuse it.
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import {finalizeEvent, generateSecretKey, getPublicKey} from 'nostr-tools/pure';
import {decrypt, encrypt, getConversationKey} from 'nostr-tools/nip44';
import {decode} from 'nostr-tools/nip19';
import {BunkerSigner, parseBunkerInput} from 'nostr-tools/nip46';
import {bytesToHex, hexToBytes} from 'nostr-tools/utils';

// An nsec1… or 64 hex characters into the secret key's bytes
export function parseSecretKey(input) {
  const text = String(input || '').trim();
  if (/^nsec1/i.test(text)) {
    let decoded;
    try {
      decoded = decode(text.toLowerCase());
    } catch (e) {
      throw new Error('That nsec isn\'t valid (the checksum doesn\'t match).');
    }
    return decoded.data;
  }
  if (/^[0-9a-f]{64}$/i.test(text)) return hexToBytes(text.toLowerCase());
  throw new Error('A secret key is an nsec1… or 64 hex characters.');
}

export function localSigner(secret) {
  const secretKey = secret instanceof Uint8Array ? secret : parseSecretKey(secret);
  const pubkey = getPublicKey(secretKey);
  const key = peer => getConversationKey(secretKey, peer);
  return {
    kind: 'local',
    getPublicKey: async () => pubkey,
    signEvent: async template => finalizeEvent(template, secretKey),
    nip44Encrypt: async (peer, text) => encrypt(text, key(peer)),
    nip44Decrypt: async (peer, payload) => decrypt(payload, key(peer)),
    close: async () => {},
  };
}

// ---------- Clau (NIP-46) ----------

export const homeDir = (env = process.env) => env.ONA_HOME || path.join(os.homedir(), '.ona');
const sessionFile = env => path.join(homeDir(env), 'bunker.json');

// Wraps nostr-tools' BunkerSigner: the public key is asked once, and close()
// ends the relay connections so the command can exit.
function wrapBunker(bunker, pubkey) {
  let cached = pubkey;
  return {
    kind: 'bunker',
    getPublicKey: async () => (cached ??= await bunker.getPublicKey()),
    signEvent: template => bunker.signEvent(template),
    nip44Encrypt: (peer, text) => bunker.nip44Encrypt(peer, text),
    nip44Decrypt: (peer, payload) => bunker.nip44Decrypt(peer, payload),
    close: () => bunker.close(),
  };
}

// Clau's approval page, for requests it wants approved with a passkey (NIP-46 auth_url)
const onauth = url => console.error(`\nClau asks you to approve this with your passkey. Open:\n  ${url}\n`);

// Connects to a bunker:// link from Clau's Nostr page (it works once, within
// 10 minutes) and saves the session. Returns the signer.
export async function connectBunker(link, {env = process.env, timeout = 60_000} = {}) {
  const pointer = await parseBunkerInput(link);
  if (!pointer) throw new Error('That isn\'t a bunker:// link. Create one on Clau\'s Nostr page.');
  const clientKey = generateSecretKey();
  const bunker = BunkerSigner.fromBunker(clientKey, pointer, {onauth, timeout});
  try {
    await bunker.connect({name: 'Ona (command line)'});
    const user = await bunker.getPublicKey();
    const file = sessionFile(env);
    fs.mkdirSync(path.dirname(file), {recursive: true});
    // The client key only lets this machine ask Clau; Clau can revoke it
    fs.writeFileSync(file, JSON.stringify({client: bytesToHex(clientKey), bunker: {pubkey: pointer.pubkey, relays: pointer.relays}, user}, null, 2) + '\n', {mode: 0o600});
    return wrapBunker(bunker, user);
  } catch (e) {
    await bunker.close().catch(() => {});
    throw e;
  }
}

export function savedBunker({env = process.env, timeout = 60_000} = {}) {
  let session;
  try {
    session = JSON.parse(fs.readFileSync(sessionFile(env), 'utf8'));
  } catch (e) {
    return null;
  }
  const bunker = BunkerSigner.fromBunker(hexToBytes(session.client), {...session.bunker, secret: null}, {onauth, timeout});
  return wrapBunker(bunker, session.user);
}

export function forgetBunker({env = process.env} = {}) {
  fs.rmSync(sessionFile(env), {force: true});
}

// The signer for a command: ONA_NSEC (a local key) if set, else the saved Clau session.
export function loadSigner({env = process.env} = {}) {
  if (env.ONA_NSEC) return localSigner(env.ONA_NSEC);
  const bunker = savedBunker({env});
  if (bunker) return bunker;
  throw new Error('No key to use. Either connect Clau (ona connect bunker://…) or set ONA_NSEC to a test key.');
}

#!/usr/bin/env node
// ona: send and read NIP-17 private messages to Handshake addresses.
import {parseArgs} from 'node:util';
import resolveLib from 'ona-resolve';
import {generateSecretKey, getPublicKey} from 'nostr-tools/pure';
import {npubEncode, nsecEncode} from 'nostr-tools/nip19';
import {connectBunker, forgetBunker, homeDir, loadSigner} from '../lib/signers.js';
import {createPool, readInbox, send} from '../lib/ona.js';

const USAGE = `ona: private messages to Handshake names, over Nostr (NIP-17)

  ona send <to>[,<to>…] <message>   send a message
  ona inbox                         read your inbox
  ona resolve <address>             what an address's record says (_nostr, or the name's own TXT)
  ona whoami                        the key you're signing with
  ona connect <bunker://…>          use your Clau key (link from Clau's Nostr page)
  ona disconnect                    forget the Clau session
  ona keygen                        make a test key

<to> is an address (hola@galetaire, or just galetaire), an npub or a hex key.

Options:
  --as <address>        your own address: checked against your key, and its
                        inbox gets your copy (send) or is read (inbox)
  --subject <text>      a conversation title (send)
  --since <time>        only newer messages (inbox): 30m, 12h, 7d, or a date; default 7d
  --resolver <server>   your Handshake resolver, e.g. 192.168.1.27:5300 (or ONA_RESOLVER)

The key: ONA_NSEC (a test key, nsec or hex) if set, else your Clau session.`;

const short = hex => {
  const npub = npubEncode(hex);
  return `${npub.slice(0, 12)}…${npub.slice(-4)}`;
};

function parseSince(text) {
  const match = /^(\d+)\s*([mhd])$/.exec(String(text).trim());
  if (match) return Math.floor(Date.now() / 1000) - Number(match[1]) * {m: 60, h: 3600, d: 86400}[match[2]];
  const date = Date.parse(text);
  if (Number.isNaN(date)) throw new Error(`--since: "${text}" isn't a time like 12h, 7d or 2026-12-01.`);
  return Math.floor(date / 1000);
}

function resolverFor(values) {
  const server = values.resolver || process.env.ONA_RESOLVER;
  if (!server) return async () => ({ok: false, reason: 'no resolver to look it up: pass --resolver host:port or set ONA_RESOLVER.'});
  return resolveLib.createResolver({resolver: server}).resolve;
}

async function main() {
  const {values, positionals} = parseArgs({
    allowPositionals: true,
    options: {
      as: {type: 'string'},
      subject: {type: 'string'},
      since: {type: 'string'},
      resolver: {type: 'string'},
      help: {type: 'boolean', short: 'h'},
    },
  });
  const [command, ...args] = positionals;
  if (values.help || !command) {
    console.log(USAGE);
    return;
  }
  const resolve = resolverFor(values);

  if (command === 'keygen') {
    const key = generateSecretKey();
    console.log(`secret (keep private): ${nsecEncode(key)}`);
    console.log(`public:                ${npubEncode(getPublicKey(key))}`);
    console.log(`public, hex:           ${getPublicKey(key)}   <- for the _nostr record's pk=`);
    return;
  }
  if (command === 'resolve') {
    if (args.length !== 1) throw new Error('Usage: ona resolve <address>');
    const result = await resolve(args[0]);
    console.log(JSON.stringify(result, null, 2));
    process.exitCode = result.ok ? 0 : 1;
    return;
  }
  if (command === 'disconnect') {
    forgetBunker();
    console.log('Forgot the Clau session. Remove "Ona (command line)" from the apps on Clau\'s Nostr page too.');
    return;
  }
  if (command === 'connect') {
    if (args.length !== 1) throw new Error('Usage: ona connect <bunker://…>');
    console.log('Connecting to Clau…');
    const signer = await connectBunker(args[0]);
    try {
      const me = await signer.getPublicKey();
      console.log(`Connected. Signing as ${npubEncode(me)}`);
      console.log(`Session saved in ${homeDir()}`);
    } finally {
      await signer.close();
    }
    return;
  }

  const signer = loadSigner();
  const pool = createPool(signer);
  try {
    if (command === 'whoami') {
      const me = await signer.getPublicKey();
      console.log(`${npubEncode(me)}\n${me}\n(${signer.kind === 'local' ? 'local key from ONA_NSEC' : 'Clau'})`);
      if (values.as) {
        const found = await resolve(values.as);
        console.log(found.ok ? (found.pubkey === me ? `${found.address} names this key.` : `${found.address} names another key: ${found.pubkey}`) : `${values.as}: ${found.reason}`);
      }
    } else if (command === 'send') {
      if (args.length < 2) throw new Error('Usage: ona send <to>[,<to>…] <message>');
      const to = args[0].split(',').map(s => s.trim()).filter(Boolean);
      const result = await send({signer, to, text: args.slice(1).join(' '), as: values.as, subject: values.subject, resolve, pool});
      let delivered = 0;
      for (const d of result.deliveries) {
        console.log(`${d.label} (${short(d.pubkey)}), inbox from ${d.source}:`);
        if (!d.results.length) console.log('  not stored: no inbox relays known');
        for (const r of d.results) console.log(`  ${r.ok ? 'ok    ' : 'failed'} ${r.relay}${r.ok || !r.message ? '' : `: ${r.message}`}`);
        if (d.label !== 'your copy' && d.results.some(r => r.ok)) delivered++;
      }
      const recipients = result.deliveries.filter(d => d.label !== 'your copy').length;
      console.log(`\nDelivered to ${delivered} of ${recipients} recipient${recipients === 1 ? '' : 's'}. Message id ${result.id.slice(0, 16)}…`);
      process.exitCode = delivered === recipients ? 0 : 1;
    } else if (command === 'inbox') {
      const since = parseSince(values.since || '7d');
      const result = await readInbox({signer, as: values.as, since, resolve, pool});
      console.log(`Inbox of ${result.label} (${short(result.pubkey)}) on ${result.relays.join(', ')}\n`);
      if (!result.messages.length) console.log('No messages.');
      for (const m of result.messages) {
        const when = new Date(m.createdAt * 1000).toLocaleString();
        const others = m.to.filter(p => p !== m.from);
        const head = m.mine ? `you → ${others.map(short).join(', ') || 'yourself'}` : `${short(m.from)} → you`;
        console.log(`${when}  ${head}${m.subject ? `  [${m.subject}]` : ''}`);
        console.log(`  ${m.content.replace(/\n/g, '\n  ')}\n`);
      }
      if (result.failed) console.log(`(${result.failed} wrap${result.failed === 1 ? '' : 's'} couldn't be opened.)`);
    } else {
      throw new Error(`Unknown command "${command}". Run ona --help.`);
    }
  } finally {
    pool.destroy();
    await signer.close();
  }
}

main().catch(err => {
  console.error(err.message);
  process.exitCode = 2;
});

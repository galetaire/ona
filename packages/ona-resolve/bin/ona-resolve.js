#!/usr/bin/env node
'use strict';

// ona-resolve <address> [--resolver host:port | https://…]
// Prints what the address's _nostr record says, as JSON. The resolver can also
// come from ONA_RESOLVER. Exit code 0 if the address resolved, 1 if not, 2 on
// wrong usage.
const {resolve} = require('..');

const args = process.argv.slice(2);
let resolver = process.env.ONA_RESOLVER;
const addresses = [];
for (let i = 0; i < args.length; i++) {
  if (args[i] === '--resolver') resolver = args[++i];
  else if (args[i].startsWith('--resolver=')) resolver = args[i].slice('--resolver='.length);
  else addresses.push(args[i]);
}

if (addresses.length !== 1 || !resolver) {
  console.error('Usage: ona-resolve <address> --resolver <host:port | https://…>');
  console.error('   or: ONA_RESOLVER=<host:port> ona-resolve <address>');
  console.error('Example: ona-resolve hola@galetaire --resolver 192.168.1.10:5300');
  process.exit(2);
}

resolve(addresses[0], {resolver}).then(result => {
  console.log(JSON.stringify(result, null, 2));
  process.exitCode = result.ok ? 0 : 1;
}, err => {
  console.error(err.message);
  process.exitCode = 2;
});

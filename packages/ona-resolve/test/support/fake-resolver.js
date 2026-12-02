'use strict';

// A stand-in Handshake resolver for tests, after Clau's fake-dns.js: answers
// TXT queries over UDP from a {owner: [values]} map. Options:
//   ad     set the AD (DNSSEC-validated) flag, default true
//   rcode  answer this code instead (e.g. 2 = SERVFAIL)
// Owners not in the map get NXDOMAIN. Values over 255 bytes are split into
// several strings, as DNS hosts do.
const dgram = require('dgram');

function readName(buf, off) {
  const labels = [];
  while (buf[off]) {
    labels.push(buf.toString('latin1', off + 1, off + 1 + buf[off]));
    off += buf[off] + 1;
  }
  return {name: labels.join('.').toLowerCase(), end: off + 1};
}

function txtAnswer(value) {
  const bytes = Buffer.from(value, 'utf8');
  const strings = [];
  for (let i = 0; i < bytes.length; i += 255) {
    const chunk = bytes.subarray(i, i + 255);
    strings.push(Buffer.from([chunk.length]), chunk);
  }
  const rdata = Buffer.concat(strings);
  const head = Buffer.alloc(12);
  head.writeUInt16BE(0xc00c, 0); // pointer to the question's name
  head.writeUInt16BE(16, 2); // TXT
  head.writeUInt16BE(1, 4); // IN
  head.writeUInt32BE(300, 6);
  head.writeUInt16BE(rdata.length, 10);
  return Buffer.concat([head, rdata]);
}

// Returns {server: "127.0.0.1:<port>", queries: [owner names asked], close()}
function startResolver(records = {}, {ad = true, rcode} = {}) {
  const socket = dgram.createSocket('udp4');
  const queries = [];
  socket.on('message', (msg, rinfo) => {
    const {name, end} = readName(msg, 12);
    const type = msg.readUInt16BE(end);
    queries.push(name);
    const known = Object.prototype.hasOwnProperty.call(records, name);
    const code = rcode ?? (known ? 0 : 3);
    const answers = code === 0 && type === 16 ? (records[name] || []).map(txtAnswer) : [];
    const header = Buffer.from(msg.subarray(0, 12));
    // QR, RD, RA, and AD if validated
    header.writeUInt16BE(0x8180 | (ad ? 0x20 : 0) | code, 2);
    header.writeUInt16BE(1, 4);
    header.writeUInt16BE(answers.length, 6);
    header.writeUInt16BE(0, 8);
    header.writeUInt16BE(0, 10);
    socket.send(Buffer.concat([header, msg.subarray(12, end + 4), ...answers]), rinfo.port, rinfo.address);
  });
  return new Promise(resolve => {
    socket.bind(0, '127.0.0.1', () => resolve({
      server: `127.0.0.1:${socket.address().port}`,
      queries,
      close: () => new Promise(done => socket.close(done)),
    }));
  });
}

module.exports = {startResolver};

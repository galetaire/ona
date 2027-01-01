// What every Ona inbox page does the same: names, conversations, folders,
// search, attachments, Markdown and the writing box, emoji, drafts, marks
// and sending. web.go puts it at the top of the page's own script, in place
// of its "shared.js" comment, so the two are one script and share their names.
//
// A page draws the screens. It gives this file:
//   V               what it's showing: V.folder (a FOLDERS name or
//                   'box:<id>') and V.query (the search)
//   render()        draws the page again, after S changed; the first screen
//                   (renderWelcome) while welcoming() says so
//   closeThread()   leaves the open conversation, and draws
//   window.onaGo()  opens a message or a new one, for the tray and
//                   notifications of the desktop app
//   #toast          the element toast() writes in
//   EMBED           whether it's in Settings' frame (inbox.html's <head>)

const $ = id => document.getElementById(id);
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({'&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'})[c]);
const ICONS = {
  inbox: '<path d="M3 13h5l1.5 3h5L16 13h5"/><path d="M5 5h14l2 8v6H3v-6z"/>',
  sent: '<path d="M21 3 10 14"/><path d="M21 3 14 21l-4-7-7-4z"/>',
  write: '<path d="M4 20h4L19 9l-4-4L4 16z"/><path d="m13.5 6.5 4 4"/>',
  menu: '<path d="M4 7h16M4 12h16M4 17h16"/>',
  gear: '<path d="M10.3 3.2a1.8 1.8 0 0 1 3.4 0l.3.9a1.8 1.8 0 0 0 2.5 1l.8-.4a1.8 1.8 0 0 1 2.4 2.4l-.4.8a1.8 1.8 0 0 0 1 2.5l.9.3a1.8 1.8 0 0 1 0 3.4l-.9.3a1.8 1.8 0 0 0-1 2.5l.4.8a1.8 1.8 0 0 1-2.4 2.4l-.8-.4a1.8 1.8 0 0 0-2.5 1l-.3.9a1.8 1.8 0 0 1-3.4 0l-.3-.9a1.8 1.8 0 0 0-2.5-1l-.8.4a1.8 1.8 0 0 1-2.4-2.4l.4-.8a1.8 1.8 0 0 0-1-2.5l-.9-.3a1.8 1.8 0 0 1 0-3.4l.9-.3a1.8 1.8 0 0 0 1-2.5l-.4-.8a1.8 1.8 0 0 1 2.4-2.4l.8.4a1.8 1.8 0 0 0 2.5-1z"/><circle cx="12" cy="12" r="3"/>',
  refresh: '<path d="M20 11a8 8 0 0 0-14.6-4.5L4 8"/><path d="M4 3v5h5"/><path d="M4 13a8 8 0 0 0 14.6 4.5L20 16"/><path d="M20 21v-5h-5"/>',
  back: '<path d="M15 18 9 12l6-6"/>',
  down: '<path d="m6 9 6 6 6-6"/>',
  folder: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2.5h8a2 2 0 0 1 2 2V18a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  move: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2.5h8a2 2 0 0 1 2 2V18a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/><path d="M10 13.5h6M13.5 11l2.5 2.5-2.5 2.5"/>',
  close: '<path d="M6 6l12 12M18 6 6 18"/>',
  reply: '<path d="M9 14 4 9l5-5"/><path d="M4 9h10a6 6 0 0 1 6 6v4"/>',
  pin: '<path d="M9 3h6l-1 6 3.5 3.5V15h-11v-2.5L10 9z"/><path d="M12 15v6"/>',
  read: '<path d="M3 10 12 4l9 6v10H3z"/><path d="m3 10 9 6 9-6"/>',
  star: '<path d="m12 3 2.8 5.7 6.2.9-4.5 4.4 1.1 6.2L12 17.3l-5.6 2.9 1.1-6.2L3 9.6l6.2-.9z"/>',
  archive: '<rect x="3" y="4" width="18" height="5" rx="1"/><path d="M5 9v10h14V9"/><path d="M10 13h4"/>',
  trash: '<path d="M4 7h16"/><path d="M10 11v6M14 11v6"/><path d="M6 7l1 13h10l1-13"/><path d="M9 7V4h6v3"/>',
  unread: '<rect x="3" y="5" width="18" height="14" rx="2"/><path d="m3 7 9 6 9-6"/>',
  restore: '<path d="M4 12a8 8 0 1 0 2.3-5.7L4 8.5"/><path d="M4 4v4.5h4.5"/>',
  search: '<circle cx="11" cy="11" r="7"/><path d="m20 20-4-4"/>',
  draft: '<path d="M14 3H6v18h12V7z"/><path d="M14 3v4h4"/><path d="M9 13h6M9 17h4"/>',
  requests: '<circle cx="9" cy="8" r="4"/><path d="M2 21a7 7 0 0 1 14 0"/><path d="M19 8v6M16 11h6"/>',
  accept: '<path d="m5 12 5 5L20 7"/>',
  unverified: '<path d="M12 3 4 6v6c0 4.6 3.4 8 8 9 4.6-1 8-4.4 8-9V6z"/><path d="M9.7 9.5a2.4 2.4 0 0 1 4.6.9c0 1.6-2.3 2-2.3 3.4M12 16.8v.2"/>',
  clip: '<path d="m20.5 11.5-8.6 8.6a5.5 5.5 0 0 1-7.8-7.8l8.6-8.6a3.7 3.7 0 0 1 5.2 5.2l-8.6 8.6a1.8 1.8 0 0 1-2.6-2.6l7.9-7.9"/>',
  file: '<path d="M14 3H6v18h12V7z"/><path d="M14 3v4h4"/>',
  forward: '<path d="m15 14 5-5-5-5"/><path d="M20 9H10a6 6 0 0 0-6 6v4"/>',
  block: '<circle cx="12" cy="12" r="9"/><path d="m5.6 5.6 12.8 12.8"/>',
  people: '<circle cx="9" cy="8" r="3.5"/><path d="M2.5 20a6.5 6.5 0 0 1 13 0"/><path d="M16 4.5a3.5 3.5 0 0 1 0 7"/><path d="M18 14a6.5 6.5 0 0 1 3.5 6"/>',
  'f-link': '<path d="M10 14a4.2 4.2 0 0 0 6 0l3-3a4.2 4.2 0 0 0-6-6l-1 1"/><path d="M14 10a4.2 4.2 0 0 0-6 0l-3 3a4.2 4.2 0 0 0 6 6l1-1"/>',
  'f-ul': '<path d="M9 6h11M9 12h11M9 18h11"/><circle cx="4.5" cy="6" r=".6"/><circle cx="4.5" cy="12" r=".6"/><circle cx="4.5" cy="18" r=".6"/>',
  'f-ol': '<path d="M10 6h10M10 12h10M10 18h10"/><path d="M4 4.5h1.2V9"/><path d="M3.8 14.3a1.3 1.3 0 0 1 2.4.6c0 1-2.4 1.8-2.4 3.1h2.5"/>',
  'f-quote': '<path d="M4 6h16M8 11h12M8 16h12M4 11v5"/>',
  'f-code': '<path d="m8 8-4 4 4 4M16 8l4 4-4 4"/>',
  'f-codeblock': '<rect x="3" y="4" width="18" height="16" rx="2"/><path d="m10 10-2 2 2 2M14 10l2 2-2 2"/>',
  'f-table': '<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M3 9.5h18M3 15h18M10 4v16"/>',
  react: '<path d="M20.6 13.2A8.6 8.6 0 1 1 12 3.4"/><path d="M8.5 14.5a4 4 0 0 0 7 0"/><path d="M9 9.5h.01M15 9.5h.01"/><path d="M19 2.5v6M16 5.5h6"/>',
  'f-emoji': '<circle cx="12" cy="12" r="9"/><path d="M8.5 14.5a4 4 0 0 0 7 0"/><path d="M9 9.5h.01M15 9.5h.01"/>',
  'f-pic': '<circle cx="12" cy="12" r="9.5"/><circle cx="12" cy="10" r="3.2"/><path d="M5.8 18.6a7 7 0 0 1 12.4 0"/>',
  'f-sign': '<path d="M3 17c2.5 0 3.5-7 6-7 2 0 .5 6 3 6 2 0 2-3 4-3 1.5 0 2 2 5 2"/><path d="M3 21h18"/>',
  'f-source': '<rect x="2" y="5" width="20" height="14" rx="2"/><path d="M6 15V9l3 3 3-3v6M17 9v6m-2.2-2.2L17 15l2.2-2.2"/>',
};
const icon = name => `<svg class="i" viewBox="0 0 24 24" aria-hidden="true">${ICONS[name]}</svg>`;

let S = null;   // the latest status from the server
// In the apps (their engine marks the page): your secret key or new keys
// kept on the device; on Android, a signer app beside Clau too
const ANDROID = document.documentElement.dataset.app === 'android';
const DESKTOP = document.documentElement.dataset.app === 'desktop';
const APPS = ANDROID || DESKTOP;
const DEVICE = DESKTOP ? 'computer' : 'phone';
// Where the device keeps the key your secret key is sealed with
const KEPT = DESKTOP ? (window.OnaSystem?.kept || 'a key Windows keeps for your account') : "a key Android's keystore holds";

// outlive: the request goes on if the page closes meanwhile. Browsers do so
// for up to 64 KB; the apps' own addresses can't, and don't need it.
async function api(method, path, body, outlive = false) {
  const json = body ? JSON.stringify(body) : undefined;
  const res = await fetch(path, {method, cache: 'no-store', headers: {'X-Ona': '1', ...(body ? {'Content-Type': 'application/json'} : {})}, body: json,
    ...(outlive && !APPS && json.length < 20000 ? {keepalive: true} : {})});
  let data = {};
  try { data = await res.json(); } catch (e) {}
  if (!res.ok) throw new Error(data.error || `Error ${res.status}`);
  return data;
}

// ---------- names ----------
// bech32 for npubs (BIP-173), so the page needs no library
const CHARSET = 'qpzry9x8gf2tvdw0s3jn54khce6mua7l';
function polymod(values) {
  const G = [0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3];
  let chk = 1;
  for (const v of values) { const b = chk >> 25; chk = ((chk & 0x1ffffff) << 5) ^ v; for (let i = 0; i < 5; i++) if ((b >> i) & 1) chk ^= G[i]; }
  return chk;
}
function toNpub(hex) {
  if (!/^[0-9a-f]{64}$/.test(hex || '')) return hex || '';
  const data = []; let acc = 0, bits = 0;
  for (const b of hex.match(/../g).map(h => parseInt(h, 16))) { acc = (acc << 8) | b; bits += 8; while (bits >= 5) { bits -= 5; data.push((acc >> bits) & 31); } }
  if (bits) data.push((acc << (5 - bits)) & 31);
  const hrp = 'npub', expand = [...hrp].map(c => c.charCodeAt(0) >> 5).concat([0], [...hrp].map(c => c.charCodeAt(0) & 31));
  const mod = polymod(expand.concat(data, [0, 0, 0, 0, 0, 0])) ^ 1;
  return hrp + '1' + data.concat(Array.from({length: 6}, (_, i) => (mod >> (5 * (5 - i))) & 31)).map(d => CHARSET[d]).join('');
}
const shortNpub = hex => { const n = toNpub(hex); return `${n.slice(0, 10)}…${n.slice(-4)}`; };
const known = hex => S.contacts?.[hex];
// Your own name for them, which only you see (aliases.go)
const aliasOf = hex => S.aliases?.[hex] || '';
const nameOf = hex => hex === S.pubkey ? 'Me' : known(hex) || shortNpub(hex);
// Where a reply goes: the address (looked up again, with DNSSEC), else the npub
const targetOf = hex => known(hex) || toNpub(hex);
// A message for you without your key in it: you were Bcc'd
const bccMe = m => m.from !== S.pubkey && !m.to.includes(S.pubkey);
// "to Ana, Bo · cc Carla · bcc Dani": Bcc only on your own, or "bcc me"
function whoLine(m) {
  const cc = m.cc || [], nm = p => p === S.pubkey ? 'me' : aliasOf(p) ? `${nameOf(p)} (${aliasOf(p)})` : nameOf(p);
  const to = m.to.filter(p => p !== m.from && !cc.includes(p)).map(nm);
  const parts = [];
  if (to.length) parts.push(`to ${to.join(', ')}`);
  if (cc.length) parts.push(`cc ${cc.map(nm).join(', ')}`);
  if (m.bcc?.length) parts.push(`bcc ${m.bcc.map(nm).join(', ')}`);
  if (bccMe(m)) parts.push('bcc me');
  return parts.join(' · ') || 'to me';
}
// Who a reply goes to. It answers the newest message from someone else (the
// newest of yours if there's none): Reply, its sender (or, on yours, who it
// was to); Reply all, everyone it names but you, Cc'd people in Cc. Never
// whoever was Bcc'd.
function replyBase(t) { return t.messages.filter(m => m.from !== S.pubkey).at(-1) || t.last; }
function replyPeople(t, all) {
  const m = replyBase(t), cc = (m.cc || []).filter(p => p !== S.pubkey);
  let to = m.from === S.pubkey ? m.to.filter(p => p !== S.pubkey && !cc.includes(p)) : [m.from];
  if (all && m.from !== S.pubkey) to = [...to, ...m.to.filter(p => p !== S.pubkey && p !== m.from && !cc.includes(p))];
  if (!to.length) to = [m.from];
  return {to, cc: all ? cc.filter(p => !to.includes(p)) : [], bccd: all && bccMe(m)};
}
// A colour for each first letter, so the same letter always looks the same
const AV_COLOURS = { A: 0, B: 2, C: 1, D: 4, E: 5, F: 3, G: 2, H: 0, I: 1, J: 5, K: 4, L: 3, M: 1,
  N: 2, O: 0, P: 4, Q: 3, R: 5, S: 1, T: 2, U: 0, V: 4, W: 3, X: 5, Y: 1, Z: 2 };
function avatar(hex) {
  const name = hex === S.pubkey ? (S.address || 'me') : known(hex) || '';
  // The name's letter, after the @: M for hi@marcnadal
  const letter = name ? (name.split('@').pop() || name)[0].toUpperCase() : '?';
  const colour = AV_COLOURS[letter] ?? parseInt(hex.slice(0, 2), 16) % 6;
  // The picture from their _nostr record (pic=), fetched by Ona like custom
  // emoji; the letter until it's here, or when there's none
  const id = S.avatars?.[hex], src = id ? emojiPic(id) : '';
  return `<span class="av c${colour}${src ? ' pic' : ''}" aria-hidden="true">${src ? `<img src="${src}" alt="">` : esc(letter)}</span>`;
}

// ---------- threads ----------
// Like email: a conversation is one subject between the same people (the
// sender and every p tag). A reply joins the conversation of the message it
// answers (its e tag); without one, "Re: plans" joins "plans". Messages with
// no subject, as chat apps send them, share one conversation per group.
const bareSubject = s => String(s || '').trim().replace(/^((re|fwd?|aw|sv)\s*:\s*)+/i, '').trim();
function threads() {
  const map = new Map(), byId = new Map();
  for (const m of S.messages) {
    const people = [...new Set([m.from, ...m.to])].filter(p => p !== S.pubkey).sort();
    const group = people.join(',') || S.pubkey;
    const subject = bareSubject(m.subject);
    const parent = m.replyTo && byId.get(m.replyTo);
    const key = parent ? parent.key : subject ? `${group}|${subject.toLowerCase()}` : group;
    if (!map.has(key)) map.set(key, {key, people: people.length ? people : [S.pubkey], subject, messages: []});
    const t = map.get(key);
    t.subject ||= subject;
    t.messages.push(m);
    byId.set(m.id, t);
  }
  for (const t of map.values()) {
    t.last = t.messages[t.messages.length - 1];
  }
  return [...map.values()].sort((a, b) => b.last.createdAt - a.last.createdAt);
}
// The lists show your alias for someone instead of their address, which shows
// on hover and inside the conversation
const title = t => t.people[0] === S.pubkey ? 'Me' : t.people.map(p => aliasOf(p) || nameOf(p)).join(', ');
const addresses = t => t.people.some(aliasOf) ? t.people.map(nameOf).join(', ') : '';

// ---------- folders ----------
// Each message's folder (archive or trash), read and starred marks are kept
// on the server (marks.go), so every device sees the same.
const FOLDERS = {inbox: 'Inbox', requests: 'Requests', unverified: 'Unverified', starred: 'Starred', sent: 'Sent', drafts: 'Drafts', archive: 'Archive', trash: 'Trash', people: 'People', search: 'Search'};
const mk = m => S.marks[m.id] || {};
// Your folders inside Archive (folders.go), by name; 'box:<id>' is one as a place
const boxIds = () => Object.keys(S.folders || {}).sort((a, b) => S.folders[a].localeCompare(S.folders[b], undefined, {numeric: true, sensitivity: 'base'}));
const isBox = f => typeof f === 'string' && f.startsWith('box:');
const folderTitle = f => isBox(f) ? S.folders?.[f.slice(4)] || 'Archive' : FOLDERS[f];
const archives = () => ['archive', ...boxIds().map(id => 'box:' + id)];
// Where a message is: inbox, archive, a folder in it, or trash
const placeOf = m => { const k = mk(m); return k.folder === 'archive' && S.folders?.[k.box] ? 'box:' + k.box : k.folder || 'inbox'; };
const fromOthers = m => m.from !== S.pubkey;
// Requests: conversations where nobody you know has written, neither you
// nor anyone you've written to or accepted (the server works that out)
const isRequest = t => !t.messages.some(m => !fromOthers(m) || S.known?.[m.from]);
const strangers = t => [...new Set(t.messages.filter(fromOthers).map(m => m.from))];
// Unverified: mail from senders without a Handshake name whose record has
// their key. It shows nowhere else, and can't be answered (the server checks
// the names: S.unverified says why, or '' while it's checking)
const held = m => fromOthers(m) && !!S.unverified && m.from in S.unverified;
const heldFrom = list => [...new Set(list.filter(held).map(m => m.from))];
// The messages of t that show in folder, or null when t isn't in it. Trash
// shows a conversation's deleted messages; every other folder the rest. A
// new message in an archived conversation brings it back to the Inbox.
// Archive shows what's in it but in none of its folders.
function shown(t, folder) {
  if (folder === 'trash') {
    const gone = t.messages.filter(m => mk(m).folder === 'trash');
    return gone.length ? gone : null;
  }
  if (folder === 'unverified') {
    const waiting = t.messages.filter(m => held(m) && mk(m).folder !== 'trash');
    return waiting.length ? waiting : null;
  }
  const live = t.messages.filter(m => mk(m).folder !== 'trash' && !held(m));
  if (folder === 'search') return live.length && matches(t, live) ? live : null;
  if (folder === 'drafts' || folder === 'people') return null; // not conversations
  const inInbox = live.some(m => fromOthers(m) && !mk(m).folder);
  const yes = folder === 'inbox' ? inInbox && !isRequest(t)
    : folder === 'requests' ? inInbox && isRequest(t)
    : folder === 'sent' ? live.some(m => !fromOthers(m))
    : folder === 'starred' ? live.some(m => mk(m).starred)
    : !inInbox && live.some(m => placeOf(m) === folder);
  return yes ? live : null;
}
const unreadIn = list => list.filter(m => fromOthers(m) && !mk(m).read);

// ---------- search ----------
// Every word must appear somewhere in the conversation: its subject, the
// people's names, addresses and npubs, or the text. Accents don't count.
const fold = s => String(s || '').normalize('NFD').replace(/\p{Diacritic}/gu, '').toLowerCase();
function matches(t, list, query = V.query) {
  const words = fold(query).split(/\s+/).filter(Boolean);
  if (!words.length) return false;
  const hay = fold([t.subject, ...t.people.map(p => `${nameOf(p)} ${known(p) || ''} ${aliasOf(p)} ${toNpub(p)}`),
    ...list.map(m => `${m.subject || ''} ${m.content} ${m.file?.name || ''}`)].join('\n'));
  return words.every(w => hay.includes(w));
}

// ---------- attachments ----------
// A file is its own message (NIP-17 kind 15) answering the text it came
// with, from the same sender at the same time: shown as part of that one.
const MAX_FILE = 25 * 1024 * 1024;
let byIdCache = null;
function partOf(m) {
  if (!m.file || !m.replyTo) return null;
  if (byIdCache?.src !== S.messages) byIdCache = {src: S.messages, map: new Map(S.messages.map(x => [x.id, x]))};
  const p = byIdCache.map.get(m.replyTo);
  return p && p.from === m.from && Math.abs(p.createdAt - m.createdAt) <= 60 ? p : null;
}
const mailsOf = list => list.filter(m => !partOf(m));
const filesOf = (m, list) => [m, ...list.filter(x => partOf(x)?.id === m.id)].filter(x => x.file);
const size = n => n >= 1048576 ? `${(n / 1048576).toFixed(1)} MB` : n >= 1024 ? `${Math.round(n / 1024)} KB` : `${n} bytes`;
const PICTURE = /^image\/(jpeg|png|gif|webp|avif)$/;
const snippet = m => m.file ? `Attachment: ${m.file.name || m.file.type}` : plain(m.content);

// Files are fetched with the X-Ona header and shown through blob links
const fileLinks = new Map();
function loadFile(id) {
  if (!fileLinks.has(id)) fileLinks.set(id, (async () => {
    const res = await fetch(`api/inbox/files/${id}`, {headers: {'X-Ona': '1'}, cache: 'no-store'});
    if (!res.ok) { let e = {}; try { e = await res.json(); } catch (x) {} throw new Error(e.error || `Error ${res.status}`); }
    const type = res.headers.get('X-File-Type') || '';
    const blob = await res.blob();
    return URL.createObjectURL(new Blob([blob], {type: PICTURE.test(type) ? type : 'application/octet-stream'}));
  })().catch(e => { fileLinks.delete(id); throw e; }));
  return fileLinks.get(id);
}
function fileCard(m, auto) {
  const f = m.file, name = f.name || (PICTURE.test(f.type) ? 'Picture' : 'File');
  if (auto && PICTURE.test(f.type)) return `<button class="file pic" data-file="${esc(m.id)}" data-name="${esc(name)}" data-pic title="${esc(name)}"><span class="sz">Loading…</span></button>`;
  return `<button class="file" data-file="${esc(m.id)}" data-name="${esc(name)}"${PICTURE.test(f.type) ? ' data-pic' : ''} title="${PICTURE.test(f.type) ? 'Show' : 'Download'} ${esc(name)}">${icon('file')}
    <span class="meta"><span class="nm">${esc(name)}</span><span class="sz">${f.size ? size(f.size) : ''}</span></span></button>`;
}
// Pictures show themselves; other files download on a click
function wireFiles(root) {
  for (const b of root.querySelectorAll('[data-file]')) {
    const sz = b.querySelector('.sz'), was = sz ? sz.innerHTML : '';
    const show = async () => {
      // An earlier try's error goes when you try again
      if (sz && sz.querySelector('.bad')) sz.innerHTML = was;
      try {
        const url = await loadFile(b.dataset.file);
        if (b.dataset.pic !== undefined) {
          if (b.querySelector('img')) return window.open(url, '_blank', 'noopener');
          const img = new Image();
          img.alt = b.dataset.name;
          // Not a picture after all: a card that downloads it
          img.onerror = () => { delete b.dataset.pic; b.className = 'file'; b.innerHTML = `${icon('file')}<span class="meta"><span class="nm">${esc(b.dataset.name)}</span><span class="sz">Can't show it: download</span></span>`; };
          img.onload = () => { b.className = 'file pic'; b.replaceChildren(img); };
          img.src = url;
          return;
        }
        // The Windows app saves it where you choose, with Windows' Save dialog
        if (window.OnaFiles) return await window.OnaFiles.save(b.dataset.file, b.dataset.name);
        const a = document.createElement('a');
        a.href = url; a.download = b.dataset.name; a.click();
      } catch (e) { b.querySelector('.sz') ? b.querySelector('.sz').innerHTML = `<span class="bad">${esc(e.message)}</span>` : toast(e.message); }
    };
    b.onclick = show;
    if (b.classList.contains('pic') && !b.querySelector('img')) show();
  }
}

// The files waiting in a compose window or reply box: each uploads (encrypted
// by Ona) as soon as it's picked
function attacher(box, changed) {
  let list = [];
  const draw = () => {
    box.innerHTML = list.map((f, i) => `<span class="chip${f.error ? ' failed' : ''}" title="${esc(f.error || f.name)}">${icon('clip')}<span class="nm">${esc(f.name)}</span>
      <span class="sz">${f.error ? "couldn't upload" : f.id ? size(f.size) : 'uploading…'}</span>
      <button type="button" class="icon-btn" data-i="${i}" aria-label="Remove ${esc(f.name)}">${icon('close')}</button></span>`).join('');
    for (const b of box.querySelectorAll('[data-i]')) b.onclick = () => { list.splice(Number(b.dataset.i), 1); draw(); changed(); };
  };
  return {
    get busy() { return list.some(f => !f.id && !f.error); },
    ids: () => list.filter(f => f.id).map(f => f.id),
    set(files) { list = (files || []).map(f => ({...f})); draw(); },
    // Files of messages being forwarded: Ona encrypts each again, as new
    forward(messages) {
      for (const m of messages) {
        const f = {name: m.file.name || 'File', size: m.file.size};
        list.push(f);
        api('POST', 'api/inbox/files/forward', {ids: [m.id]})
          .then(d => Object.assign(f, d))
          .catch(e => { f.error = e.message; toast(`${f.name}: ${e.message}`); })
          .finally(() => { draw(); changed(); });
      }
      draw();
    },
    add(files) {
      for (const file of files) {
        const f = {name: file.name, size: file.size};
        list.push(f);
        if (file.size > MAX_FILE) { f.error = `${file.name} is larger than 25 MB`; toast(`${file.name} is larger than 25 MB.`); continue; }
        fetch('api/inbox/files', {method: 'POST', headers: {'X-Ona': '1', 'Content-Type': file.type || 'application/octet-stream', 'X-File-Name': encodeURIComponent(file.name)}, body: file})
          .then(async res => { const d = await res.json().catch(() => ({})); if (!res.ok) throw new Error(d.error || `Error ${res.status}`); Object.assign(f, d); })
          .catch(e => { f.error = e.message; toast(`${file.name}: ${e.message}`); })
          .finally(() => { draw(); changed(); });
      }
      draw();
    },
  };
}
// The paperclip, and dropping files onto the box
function wireAttach(button, input, target, att) {
  button.onclick = () => input.click();
  input.onchange = () => { att.add([...input.files]); input.value = ''; };
  target.ondragover = e => { if ([...e.dataTransfer.types].includes('Files')) { e.preventDefault(); target.classList.add('dropping'); } };
  target.ondragleave = () => target.classList.remove('dropping');
  target.ondrop = e => { if (![...e.dataTransfer.types].includes('Files')) return; e.preventDefault(); target.classList.remove('dropping'); att.add([...e.dataTransfer.files]); };
}

// A new message that forwards m, one of list: its subject and its text
function forwardOf(m, list) {
  const nm = p => p === S.pubkey ? 'me' : nameOf(p);
  const to = m.to.filter(p => p !== m.from && !(m.cc || []).includes(p)).map(nm).join(', ') || 'me';
  const cc = (m.cc || []).map(nm).join(', ');
  const subject = bareSubject(m.subject) || threads().find(t => t.messages.includes(m))?.subject || '';
  return {subject: subject ? `Fwd: ${subject}` : '', files: filesOf(m, list),
    text: `\n\n---------- Forwarded message ----------\nFrom: ${m.from === S.pubkey ? (S.address || 'me') : targetOf(m.from)}\nDate: ${when(m.createdAt, true)}\nSubject: ${subject || '(no subject)'}\nTo: ${to}${cc ? `\nCc: ${cc}` : ''}\n\n${m.content}`};
}

// ---------- people ----------
// Everyone Ona knows about: named contacts, the people you've written to or
// accepted, those waiting in Requests, and the ones you blocked. Someone you
// forgot counts only from their mail after that (senders.go).
const forgot = (p, m) => m.createdAt <= (S.forgotten?.[p] || 0);
function everyone() {
  const last = new Map(), wrote = new Set(), convs = new Map();
  for (const m of S.messages) for (const p of [m.from, ...m.to]) if (p !== S.pubkey && !forgot(p, m)) {
    last.set(p, Math.max(last.get(p) || 0, m.createdAt));
    if (m.from === S.pubkey) wrote.add(p);
  }
  for (const t of threads()) for (const p of t.people) if (t.messages.some(m => !forgot(p, m))) convs.set(p, (convs.get(p) || 0) + 1);
  const keys = new Set([...Object.keys(S.contacts || {}), ...Object.keys(S.known || {}), ...Object.keys(S.accepted || {}), ...Object.keys(S.blocked || {}), ...last.keys()]);
  keys.delete(S.pubkey);
  return [...keys].map(k => ({key: k, name: nameOf(k), alias: aliasOf(k), target: targetOf(k), at: last.get(k) || 0, convs: convs.get(k) || 0, wrote: wrote.has(k),
    status: S.blocked?.[k] ? 'blocked' : k in (S.unverified || {}) ? 'unverified' : S.known?.[k] ? 'known' : 'request'})).sort((a, b) => b.at - a.at);
}
const GROUPS = {known: 'People you know', request: 'Waiting in Requests', unverified: 'Without a confirmed name', blocked: 'Blocked'};
// Those whose name, alias, address or key has every word of query
function peopleFound(query) {
  const words = fold(query).split(/\s+/).filter(Boolean);
  return everyone().filter(p => words.every(w => fold(`${p.name} ${p.alias} ${p.target} ${toNpub(p.key)}`).includes(w)));
}
// Where a person's mail goes, and why
function personHow(p) {
  const date = at => new Date(at * 1000).toLocaleDateString([], {day: 'numeric', month: 'long', year: 'numeric'});
  return p.status === 'blocked' ? "You blocked them: their mail goes to Trash, which deletes it after 30 days."
    : p.status === 'unverified' ? `Ona couldn't confirm a Handshake name for them, so their mail waits in Unverified. ${S.unverified[p.key] || 'Checking their name…'}`
    : p.wrote ? "You've written to them, so their mail goes to your Inbox."
    : S.accepted?.[p.key] ? `You accepted them on ${date(S.accepted[p.key])}, so their mail goes to your Inbox.`
    : "You haven't written to them or accepted them, so their mail waits in Requests.";
}
const personProof = p => known(p.key) ? `${known(p.key)}: checked against its _nostr record, with DNSSEC.` : 'Known only by their key, so Ona can\'t write to them.';
// What can be done with them besides writing: {id, label, icon, run}
function personActs(p) {
  const acts = [], keys = [p.key], add = (id, label, i, run) => acts.push({id, label, icon: i, run});
  const let_ = (on, did) => async () => { try { S = await api('POST', 'api/inbox/accept', {keys, accept: on}); render(); toast(did); } catch (e) { toast(e.message); } };
  if (p.status === 'unverified') add('recheck', 'Check again', 'refresh', () => recheck(keys));
  if (p.status === 'request') add('accept', 'Accept', 'accept', let_(true, `Accepted ${p.name}. Their mail now goes to your Inbox.`));
  if (p.status === 'known' && S.accepted?.[p.key] && !p.wrote) add('unaccept', 'Move to Requests', 'requests', let_(false, `${p.name}'s mail goes to Requests again.`));
  if (p.status === 'blocked') add('unblock', 'Unblock', 'block', () => unblock(keys));
  else { add('block', 'Block', 'block', () => block(keys)); add('forget', 'Forget', 'trash', () => forget(p)); }
  return acts;
}
// Their page's two forms: your alias for them, and an address you know
async function keepAlias(p, input) {
  if (!await setAlias(p.key, input.value)) return;
  input.blur();
  toast(aliasOf(p.key) ? 'Alias saved.' : p.alias ? 'Alias removed.' : 'No alias given.');
  render();
}
async function checkAddress(key, address) {
  try { S = await api('POST', 'api/inbox/contacts', {pubkey: key, address}); toast(`Confirmed: that's ${S.contacts[key]}.`); render(); }
  catch (e) { toast(e.message); }
}
async function setAlias(key, alias) {
  try { S = await api('PUT', 'api/inbox/alias', {pubkey: key, alias}); return true; }
  catch (e) { toast(e.message); return false; }
}

// ---------- autocomplete ----------
// In To: the people you know (written to or accepted) and named contacts,
// the ones you wrote with most recently first
function people() {
  const last = new Map();
  for (const m of S.messages) for (const p of [m.from, ...m.to]) last.set(p, Math.max(last.get(p) || 0, m.createdAt));
  const keys = new Set([...Object.keys(S.contacts || {}), ...Object.keys(S.known || {})]);
  return [...keys].filter(k => k !== S.pubkey && !S.blocked?.[k] && known(k))
    .map(k => ({key: k, target: targetOf(k), name: aliasOf(k) || nameOf(k), at: last.get(k) || 0}))
    .sort((a, b) => b.at - a.at);
}
function suggester(input) {
  const box = document.createElement('div');
  box.className = 'suggest';
  box.setAttribute('role', 'listbox');
  box.hidden = true;
  input.parentNode.append(box);
  let options = [], at = 0;
  const tokens = () => input.value.split(',');
  const close = () => { box.hidden = true; options = []; };
  const pick = o => {
    const t = tokens();
    t[t.length - 1] = ` ${o.target}`;
    input.value = `${t.join(',').trim()}, `;
    close();
    input.focus();
    input.dispatchEvent(new Event('input'));
  };
  const draw = () => {
    box.innerHTML = options.map((o, i) => `<button type="button" role="option" class="${i === at ? 'on' : ''}" data-i="${i}">${avatar(o.key)}
      <span class="who"><span>${esc(o.name)}</span>${o.name !== o.target ? `<span class="sub">${esc(o.target)}</span>` : ''}</span></button>`).join('');
    for (const b of box.querySelectorAll('[data-i]')) b.onmousedown = e => { e.preventDefault(); pick(options[Number(b.dataset.i)]); };
    box.hidden = !options.length;
  };
  input.addEventListener('input', () => {
    const t = tokens(), q = fold(t[t.length - 1].trim());
    const taken = new Set(t.slice(0, -1).map(x => fold(x.trim())));
    options = q ? people().filter(o => !taken.has(fold(o.target)) && (fold(o.target).includes(q) || fold(o.name).includes(q) || toNpub(o.key).startsWith(q))).slice(0, 6) : [];
    if (options.length === 1 && fold(options[0].target) === q) options = [];
    at = 0;
    draw();
  });
  input.addEventListener('keydown', e => {
    if (box.hidden) return;
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); at = (at + (e.key === 'ArrowDown' ? 1 : options.length - 1)) % options.length; draw(); }
    else if (e.key === 'Enter' || e.key === 'Tab') { e.preventDefault(); pick(options[at]); }
    else if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); close(); }
  });
  input.addEventListener('blur', close);
}

// ---------- drafts ----------
// Drafts save themselves two seconds after you stop typing, encrypted to
// yourself through Clau (drafts.go). Each compose window or reply box gets a
// saver; an old one finishes saving on its own.
const draftOf = t => (S.drafts || []).find(d => d.replyTo && t.messages.some(m => m.id === d.replyTo));

function keepDraft(d) { S.drafts = [d, ...(S.drafts || []).filter(x => x.id !== d.id)]; render(); }
function forgetDraft(id) { S.drafts = (S.drafts || []).filter(x => x.id !== id); render(); }
function draftSaver(id, show) {
  let timer = null, pending = null, running = null, discarded = false;
  let lost = null; // what the last save couldn't keep: flush tries it again
  const s = {
    get id() { return id; },
    // Something written isn't kept yet
    get unsaved() { return !!(pending || running || lost); },
    // d: what's written now; saved shortly, or deleted if it's all empty
    changed(d) { if (discarded) return; pending = d; clearTimeout(timer); timer = setTimeout(s.flush, 2000); },
    flush() { clearTimeout(timer); pending ||= lost; if (pending && !running) running = run(); return running || Promise.resolve(); },
    // Stops saving (before sending or discarding); resolves with the id
    async hold() { clearTimeout(timer); pending = null; while (running) await running; lost = null; return id; },
    // Off the list at once; a save still on its way is deleted when it lands
    async discard() {
      discarded = true;
      clearTimeout(timer);
      pending = lost = null;
      if (id) forgetDraft(id);
      // A new draft has no id until its first save answers
      if (!id && running) await s.hold();
      const was = id;
      id = '';
      if (!was) return;
      forgetDraft(was);
      try { await api('POST', 'api/inbox/drafts/delete', {draft: was}); }
      catch (e) { toast(`Couldn't delete the draft: ${e.message}`); }
    },
  };
  async function run() {
    while (pending) {
      const d = pending;
      pending = lost = null;
      try {
        if (!d.to.trim() && !d.cc?.trim() && !d.bcc?.trim() && !d.subject.trim() && !withoutSig(d.text).trim() && !d.files?.length) {
          if (id) { const gone = id; id = ''; await api('POST', 'api/inbox/drafts/delete', {draft: gone}); forgetDraft(gone); }
          show('', s);
        } else {
          show('Saving…', s);
          const saved = await api('POST', 'api/inbox/drafts', {...d, draft: id}, true);
          if (discarded) { if (!id) id = saved.id; break; }
          id = saved.id;
          keepDraft(saved);
          show('Draft saved', s);
        }
      } catch (e) { if (!discarded) { lost = d; show(`Couldn't save the draft: ${e.message}`, s); } }
    }
    running = null;
  }
  return s;
}
// ---------- Formatting: a small, safe Markdown ----------
// A message stays plain text, as Nostr expects, written in Markdown: other
// apps show the marks, Ona shows the formatting. Everything is escaped
// first; only these tags are made, and links go only to web, mail and
// nostr: addresses.
const SAFE_LINK = /^(https?:\/\/|mailto:|nostr:)/i;
const FORWARDED = /^-{5,} Forwarded message -{5,}$/;
// A signature follows a "-- " line, as in email, up to a forwarded message
const SIG_RE = /(^|\n)-- \n[\s\S]*?(?=\n-{5,} Forwarded message -{5,}|$)/;
const withoutSig = t => String(t ?? '').replace(/\r\n?/g, '\n').replace(SIG_RE, '');
const hasSig = t => SIG_RE.test(String(t ?? '').replace(/\r\n?/g, '\n'));

function mdInline(src, links = true) {
  const kept = [];
  const hold = html => `\u0000${kept.push(html) - 1}\u0000`;
  let s = String(src).replace(/\u0000/g, '');
  s = s.replace(/`([^`\n]+)`/g, (_, c) => hold(`<code>${esc(c)}</code>`));
  if (links) {
    s = s.replace(/\[([^\]\n]+)\]\(<?([^()\s<>]+)>?\)/g, (all, text, url) =>
      SAFE_LINK.test(url) ? hold(`<a href="${esc(url)}" target="_blank" rel="noopener noreferrer">${mdInline(text, false)}</a>`) : all);
    s = s.replace(/\bhttps?:\/\/[^\s<>"\u0000]*[^\s<>".,:;!?)\]'*_~\u0000]/g, url =>
      hold(`<a href="${esc(url)}" target="_blank" rel="noopener noreferrer">${esc(url)}</a>`));
  }
  s = esc(s)
    .replace(/\*\*(?=\S)([^\n]*?\S)\*\*/g, '<strong>$1</strong>')
    .replace(/(^|\W)__(?=\S)([^\n]*?\S)__(?!\w)/g, '$1<strong>$2</strong>')
    .replace(/(^|[^*\w])\*(?=[^\s*])([^\n]*?[^\s*])\*(?![*\w])/g, '$1<em>$2</em>')
    .replace(/(^|[^\w])_(?=[^\s_])([^\n]*?[^\s_])_(?!\w)/g, '$1<em>$2</em>')
    .replace(/~~(?=\S)([^\n]*?\S)~~/g, '<del>$1</del>')
    .replace(/\^([^\s^]+)\^/g, '<sup>$1</sup>');
  return s.replace(/\u0000(\d+)\u0000/g, (_, i) => kept[i]);
}

const LIST_RE = /^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$/;
const RULE_RE = /^\s*([-*_])(\s*\1){2,}\s*$/;
const TABLE_RULE = /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$/;
const cellsOf = l => l.trim().replace(/^\|/, '').replace(/(?<!\\)\|$/, '').split(/(?<!\\)\|/).map(c => c.trim().replace(/\\\|/g, '|'));

// edit: for writing in, each line its own div, as an editable view makes
// them, and a blank line an empty one, except the one Markdown needs next to
// a block (a list, a quote, a table), which shows as the block's own gap
const BLANK = '<div><br></div>';
function md(text, depth = 0, edit = false) {
  const lines = String(text ?? '').replace(/\r\n?/g, '\n').split('\n');
  const out = [];
  let para = [], after = false;
  const flush = () => {
    if (para.length) out.push(edit ? para.map(l => `<div>${mdInline(l) || '<br>'}</div>`).join('') : `<p>${para.map(l => mdInline(l)).join('\n')}</p>`);
    para = [];
  };
  const blk = html => { flush(); if (edit && out.at(-1) === BLANK) out.pop(); out.push(html); after = true; };
  for (let i = 0; i < lines.length; i++) {
    const l = lines[i];
    let m;
    if (!depth && l === '-- ') {
      flush();
      const sig = [];
      for (i++; i < lines.length && !FORWARDED.test(lines[i]); i++) sig.push(lines[i]);
      i--;
      if (sig.join('').trim()) out.push(`<div class="sig">${md(sig.join('\n'), depth + 1, edit)}</div>`);
      after = false;
      continue;
    }
    if ((m = /^\s*(`{3,}|~{3,})[\w+#.-]*\s*$/.exec(l))) {
      flush();
      const end = new RegExp(`^\\s*${m[1][0] === '`' ? '`' : '~'}{${m[1].length},}\\s*$`), code = [];
      for (i++; i < lines.length && !end.test(lines[i]); i++) code.push(lines[i]);
      blk(`<pre><code>${esc(code.join('\n'))}</code></pre>`);
      continue;
    }
    if (!l.trim()) { flush(); if (edit && !after) out.push(BLANK); after = false; continue; }
    if (l.includes('|') && i + 1 < lines.length && TABLE_RULE.test(lines[i + 1]) && lines[i + 1].includes('-')) {
      flush();
      const head = cellsOf(l);
      const align = cellsOf(lines[i + 1]).map(c => c.endsWith(':') ? (c.startsWith(':') ? ' class="al-c"' : ' class="al-r"') : '');
      const rows = [];
      for (i += 2; i < lines.length && lines[i].includes('|') && lines[i].trim(); i++) rows.push(cellsOf(lines[i]));
      i--;
      const cell = (tag, c, j) => `<${tag}${align[j] || ''}>${mdInline(c ?? '')}</${tag}>`;
      blk(`<div class="table"><table><thead><tr>${head.map((c, j) => cell('th', c, j)).join('')}</tr></thead><tbody>${
        rows.map(r => `<tr>${head.map((_, j) => cell('td', r[j], j)).join('')}</tr>`).join('')}</tbody></table></div>`);
      continue;
    }
    if (/^\s*>/.test(l)) {
      flush();
      const q = [];
      for (; i < lines.length && /^\s*>/.test(lines[i]); i++) q.push(lines[i].replace(/^\s*> ?/, ''));
      i--;
      blk(depth < 6 ? `<blockquote>${md(q.join('\n'), depth + 1, edit)}</blockquote>` : `<p>${q.map(x => mdInline(x)).join('\n')}</p>`);
      continue;
    }
    if (RULE_RE.test(l)) { blk('<hr>'); continue; }
    if ((m = /^(#{1,6})\s+(.*?)(\s+#+)?\s*$/.exec(l))) {
      flush();
      const n = Math.min(m[1].length + 2, 6);
      blk(`<h${n}>${mdInline(m[2])}</h${n}>`);
      continue;
    }
    if ((m = LIST_RE.exec(l))) {
      flush();
      const ordered = /\d/.test(m[2]), items = [];
      for (; i < lines.length; i++) {
        const x = LIST_RE.exec(lines[i]);
        if (x && /\d/.test(x[2]) === ordered && !RULE_RE.test(lines[i])) items.push(x[3]);
        else if (items.length && /^\s{2,}\S/.test(lines[i])) items[items.length - 1] += '\n' + lines[i].trim();
        else break;
      }
      i--;
      const start = ordered ? parseInt(m[2], 10) : 1;
      const tag = ordered ? 'ol' : 'ul';
      blk(`<${tag}${start !== 1 ? ` start="${start}"` : ''}>${items.map(t => `<li>${t.split('\n').map(x => mdInline(x)).join(edit ? '<br>' : '\n')}</li>`).join('')}</${tag}>`);
      continue;
    }
    para.push(l);
    after = false;
  }
  flush();
  return out.join('');
}

// The text without its marks, for one-line previews
function plain(text) {
  return withoutSig(text)
    .replace(/^\s*(`{3,}|~{3,}).*$/gm, '')
    .replace(/^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$/gm, '')
    .replace(/^\s*(#{1,6}|>+|[-*+]|\d{1,9}[.)])\s+/gm, '')
    .replace(/^\s*\||\|\s*$/gm, '')
    .replace(/\[([^\]\n]+)\]\([^)\s]+\)/g, '$1')
    .replace(/(\*\*|__|~~|`)(?=\S)([^\n]*?\S)\1/g, '$2')
    .replace(/(^|[^\w*])[*_](?=[^\s*_])([^\n*_]*?[^\s*_])?[*_](?![\w*])/g, '$1$2')
    .replace(/\^([^\s^]+)\^/g, '$1');
}

// ---------- The formatting bar, over a message being written ----------
const FMT = [
  ['bold', 'Bold', 'Ctrl+B'], ['italic', 'Italic', 'Ctrl+I'], ['strike', 'Strikethrough'], ['sup', 'Superscript'], '|',
  ['link', 'Link', 'Ctrl+K'], ['ul', 'Bulleted list'], ['ol', 'Numbered list'], ['quote', 'Quote'], '|',
  ['code', 'Code'], ['codeblock', 'Code block'], ['table', 'Table'], '|',
  ['emoji', 'Emoji'], ['sign', 'Signature'], ['source', 'Show the Markdown'],
];
const GLYPHS = {bold: '<b>B</b>', italic: '<i>I</i>', strike: '<s>S</s>', sup: 'x<sup>2</sup>'};
// A message's font and text size: names the server knows (cc.go), "" for
// Ona's own font and the usual size
const FONTS = [['', 'Default'], ['arial', 'Arial'], ['georgia', 'Georgia'], ['times', 'Times New Roman'], ['verdana', 'Verdana'], ['courier', 'Courier New']];
const SIZES = [['small', 'Small'], ['', 'Normal'], ['large', 'Large'], ['huge', 'Huge']];
const lookClass = (font, size) => `${font ? ` mf-${font}` : ''}${size ? ` ms-${size}` : ''}`;
// Sets the font and size of a message being written (its box from wireFmt)
function setLook(ta, font = '', size = '') {
  ta.look = {font, size};
  if (ta.rich) ta.rich.className = `rich md${lookClass(font, size)}`;
  for (const sel of ta.lookBar?.querySelectorAll('[data-look]') || []) sel.value = sel.dataset.look === 'font' ? font : size;
}
function fmtBar(withSign = true, look = withSign) {
  const pick = (kind, label, list) => `<select class="fmt-sel" data-look="${kind}" aria-label="${label}" title="${label}">${list.map(([v, name]) => `<option value="${v}"${v === '' ? ' selected' : ''}>${name}</option>`).join('')}</select>`;
  return `<div class="fmt" role="toolbar" aria-label="Formatting">${look ? `${pick('font', 'Font', FONTS)}${pick('size', 'Text size', SIZES)}<span class="sep"></span>` : ''}${FMT.filter(f => withSign || f[0] !== 'sign').map(f => f === '|' ? '<span class="sep"></span>' :
    `<button type="button" class="icon-btn" data-fmt="${f[0]}" title="${f[1]}${f[2] ? ` (${f[2]})` : ''}" aria-label="${f[1]}"${f[0] === 'source' ? ' aria-pressed="false"' : ''}>${
      GLYPHS[f[0]] ? `<span class="g">${GLYPHS[f[0]]}</span>` : icon('f-' + f[0])}</button>`).join('')}</div>`;
}

// Replaces start..end with text, keeping the undo history where the
// browser can, then selects text[from..to]
function putText(ta, start, end, text, from = text.length, to = from) {
  if (ta.isRich?.()) {
    const v = ta.value;
    ta.value = v.slice(0, start) + text + v.slice(end);
    ta.dispatchEvent(new Event('input', {bubbles: true}));
    return;
  }
  ta.focus();
  ta.setSelectionRange(start, end);
  if (!document.execCommand('insertText', false, text) || ta.value.slice(start, start + text.length) !== text) {
    ta.setRangeText(text, start, end, 'end');
    ta.dispatchEvent(new Event('input', {bubbles: true}));
  }
  ta.setSelectionRange(start + from, start + to);
}

// Marks around the selection (each line of it), or takes them off
function wrapIn(ta, left, right, placeholder) {
  const v = ta.value;
  let a = ta.selectionStart, b = ta.selectionEnd;
  while (a < b && /\s/.test(v[a])) a++;
  while (b > a && /\s/.test(v[b - 1])) b--;
  const sel = v.slice(a, b);
  if (sel && v.slice(a - left.length, a) === left && v.slice(b, b + right.length) === right) {
    putText(ta, a - left.length, b + right.length, sel, 0, sel.length);
    return;
  }
  if (sel.length > left.length + right.length && sel.startsWith(left) && sel.endsWith(right)) {
    const inner = sel.slice(left.length, sel.length - right.length);
    putText(ta, a, b, inner, 0, inner.length);
    return;
  }
  if (!sel) { putText(ta, a, b, left + placeholder + right, left.length, left.length + placeholder.length); return; }
  // Superscript is one word at a time; the rest, one line at a time
  const parts = left === '^' ? sel.split(/(\s+)/) : sel.split('\n');
  const text = parts.map(p => {
    if (!p.trim()) return p;
    const m = /^(\s*(?:(?:[-*+]|\d{1,9}[.)]|>)\s+)?)(.*?)(\s*)$/.exec(p);
    return m[2] ? `${m[1]}${left}${m[2]}${right}${m[3]}` : p;
  }).join(left === '^' ? '' : '\n');
  putText(ta, a, b, text, parts.length === 1 ? left.length : 0, parts.length === 1 ? text.length - right.length : text.length);
}

// The selected lines become list items or a quote, or stop being them
function eachLine(ta, kind) {
  const v = ta.value;
  const a = v.lastIndexOf('\n', ta.selectionStart - 1) + 1;
  let b = v.indexOf('\n', Math.max(ta.selectionStart, ta.selectionEnd - (ta.selectionEnd > ta.selectionStart && v[ta.selectionEnd - 1] === '\n' ? 1 : 0)));
  if (b < 0) b = v.length;
  const lines = v.slice(a, b).split('\n');
  const re = {ul: /^\s*[-*+]\s+/, ol: /^\s*\d{1,9}[.)]\s+/, quote: /^\s*> ?/}[kind];
  const full = lines.filter(x => x.trim());
  const undo = full.length > 0 && full.every(x => re.test(x));
  let n = 0;
  const text = lines.map(x => {
    if (undo) return x.replace(re, '');
    if (!x.trim() && lines.length > 1) return x;
    if (kind === 'quote') return `> ${x}`;
    const bare = x.replace(/^\s*([-*+]|\d{1,9}[.)])\s+/, '');
    return kind === 'ul' ? `- ${bare}` : `${++n}. ${bare}`;
  }).join('\n');
  // A list or quote after a paragraph needs a blank line before it in most apps
  const gap = !undo && a > 1 && v[a - 2] !== '\n' && !re.test(v.slice(v.lastIndexOf('\n', a - 2) + 1, a - 1)) ? '\n' : '';
  putText(ta, a, b, gap + text);
}

// Puts a block (a code block, a table) on lines of its own
function putBlock(ta, text, from, to) {
  const v = ta.value, a = ta.selectionStart, b = ta.selectionEnd;
  const before = a === 0 ? '' : v[a - 1] !== '\n' ? '\n\n' : a > 1 && v[a - 2] !== '\n' ? '\n' : '';
  const after = b >= v.length ? '\n' : v[b] !== '\n' ? '\n\n' : '';
  putText(ta, a, b, before + text + after, before.length + from, before.length + to);
}

function format(ta, what, button) {
  const v = ta.value, sel = v.slice(ta.selectionStart, ta.selectionEnd);
  switch (what) {
    case 'bold': return wrapIn(ta, '**', '**', 'bold text');
    case 'italic': return wrapIn(ta, '*', '*', 'italic text');
    case 'strike': return wrapIn(ta, '~~', '~~', 'struck text');
    case 'sup': return wrapIn(ta, '^', '^', 'sup');
    case 'code':
      if (sel.includes('\n')) return format(ta, 'codeblock');
      return wrapIn(ta, '`', '`', 'code');
    case 'codeblock': {
      const code = sel.replace(/\n$/, '') || 'code';
      return putBlock(ta, '```\n' + code + '\n```', 4, 4 + code.length);
    }
    case 'table': {
      const t = '| Column 1 | Column 2 |\n| --- | --- |\n| Cell | Cell |';
      return putBlock(ta, t, 2, 10);
    }
    case 'link': {
      const s = sel.trim();
      if (s && !/\s/.test(s) && SAFE_LINK.test(s)) return putText(ta, ta.selectionStart, ta.selectionEnd, `[link text](${s})`, 1, 10);
      const label = sel.replace(/\n/g, ' ') || 'link text';
      return putText(ta, ta.selectionStart, ta.selectionEnd, `[${label}](https://)`, label.length + 3, label.length + 11);
    }
    case 'ul': case 'ol': case 'quote': return eachLine(ta, what);
    case 'emoji': return emojiPicker(ta, button);
    case 'sign': return openSignature(ta);
  }
}

// ---------- Writing with the formatting shown ----------
// The text box stays the message, in Markdown, as NIP-17 sends it. Over it
// an editable view shows the formatting, and each change there writes the
// Markdown back; the bar's last button shows the Markdown itself.
const BLOCK_TAGS = new Set(['DIV', 'P', 'UL', 'OL', 'LI', 'BLOCKQUOTE', 'PRE', 'TABLE', 'HR', 'H1', 'H2', 'H3', 'H4', 'H5', 'H6', 'SECTION', 'ARTICLE', 'HEADER', 'FOOTER', 'MAIN', 'NAV', 'ASIDE', 'FIGURE']);
const isBlockEl = n => n.nodeType === 1 && BLOCK_TAGS.has(n.tagName);
let pasting = false; // pasted HTML: its line breaks are only layout

// One node, inside a line
function inl(n) {
  if (n.nodeType === 3) {
    let t = n.data.replace(/​/g, '');
    if (pasting) t = t.replace(/[ \t\r\n]+/g, ' ');
    return t.replace(/ /g, ' ');
  }
  if (n.nodeType !== 1 || ['IMG', 'SCRIPT', 'STYLE', 'META', 'LINK', 'TITLE', 'svg'].includes(n.tagName)) return '';
  const t = n.tagName;
  if (t === 'BR') return '\n';
  if (t === 'PRE') return preText(n);
  if (isBlockEl(n)) return '\n' + inlineMd(n) + '\n';
  if (t === 'CODE') {
    const c = n.textContent.replace(/ /g, ' ').replace(/\n/g, ' ');
    return c ? '`' + c.replace(/`/g, '‘') + '`' : '';
  }
  const inner = inlineMd(n);
  const wrap = mark => {
    const x = /^(\s*)([\s\S]*?)(\s*)$/.exec(inner);
    return x[2] ? x[1] + mark + x[2] + mark + x[3] : inner;
  };
  const st = n.style || {};
  if (st.fontWeight === 'normal' || st.fontWeight === '400') return inner; // Google Docs wraps everything in <b>
  if (t === 'B' || t === 'STRONG' || (t === 'SPAN' && (st.fontWeight === 'bold' || +st.fontWeight >= 600))) return wrap('**');
  if (t === 'I' || t === 'EM' || (t === 'SPAN' && st.fontStyle === 'italic')) return wrap('*');
  if (t === 'S' || t === 'DEL' || t === 'STRIKE') return wrap('~~');
  if (t === 'SUP') return wrap('^');
  if (t === 'A') {
    const href = n.getAttribute('href') || '';
    if (!SAFE_LINK.test(href) || !inner.trim()) return inner;
    return inner === href ? href : `[${inner.replace(/\n/g, ' ').replace(/[[\]]/g, '')}](${href.replace(/[()\s]/g, encodeURIComponent)})`;
  }
  return inner;
}
const inlineMd = el => [...el.childNodes].map(inl).join('');
// A line's own trailing <br> only ends it
const lineOf = el => { const s = inlineMd(el); return el.lastChild?.nodeName === 'BR' ? s.replace(/\n$/, '') : s; };

function preText(n) {
  let s = '';
  for (const c of n.childNodes) {
    if (c.nodeType === 3) s += c.data;
    else if (c.nodeName === 'BR') s += '\n';
    else if (isBlockEl(c)) s += (s && !s.endsWith('\n') ? '\n' : '') + preText(c) + '\n';
    else s += preText(c);
  }
  return s.replace(/ /g, ' ');
}

function tableMd(t) {
  const rows = [...t.querySelectorAll('tr')].map(r => [...r.children].map(c => inlineMd(c).replace(/\s+/g, ' ').trim().replace(/\|/g, '\\|')));
  if (!rows.length) return '';
  const n = Math.max(...rows.map(r => r.length));
  const line = r => `| ${Array.from({length: n}, (_, i) => r[i] || ' ').join(' | ')} |`;
  return [line(rows[0]), `| ${Array(n).fill('---').join(' | ')} |`, ...rows.slice(1).map(line)].join('\n');
}

function listMd(list) {
  const ordered = list.tagName === 'OL';
  let i = ordered ? (parseInt(list.getAttribute('start'), 10) || 1) : 1;
  const lines = [];
  for (const li of list.children) {
    if (li.tagName === 'UL' || li.tagName === 'OL') { lines.push(...listMd(li).split('\n').map(x => '  ' + x)); continue; }
    const subs = [...li.children].filter(c => c.tagName === 'UL' || c.tagName === 'OL');
    const own = document.createElement('div');
    for (const c of li.childNodes) if (!subs.includes(c)) own.append(c.cloneNode(true));
    const text = lineOf(own).replace(/\n{2,}/g, '\n').replace(/^\n+|\n+$/g, '').split('\n');
    const marker = ordered ? `${i++}.` : '-';
    lines.push(`${marker} ${text[0]}`, ...text.slice(1).map(x => '  ' + x));
    for (const s of subs) lines.push(...listMd(s).split('\n').map(x => '  ' + x));
  }
  return lines.join('\n');
}

// The blocks of an element: {t, block}; a block gets a blank line around it
function blockMd(el) {
  const out = [];
  let line = null, br = false;
  const flush = () => {
    if (line === null) return;
    if (br) line = line.replace(/\n$/, '');
    if (!pasting || line.trim()) out.push(...line.split('\n').map(t => ({t})));
    line = null;
  };
  for (const n of el.childNodes) {
    // An inline wrapper around blocks (Google Docs pastes all in a <b>) only holds them
    if (n.nodeType === 1 && !isBlockEl(n) && n.tagName !== 'PRE' && [...n.querySelectorAll('*')].some(isBlockEl)) { flush(); out.push(...blockMd(n)); continue; }
    if (!isBlockEl(n)) {
      if (n.nodeType === 3 && pasting && !n.data.trim()) continue;
      line = (line ?? '') + inl(n);
      br = n.nodeName === 'BR';
      continue;
    }
    flush();
    const t = n.tagName;
    if (n.classList.contains('sig')) out.push({t: '-- \n' + joinMd(blockMd(n))});
    else if (n.classList.contains('table') || t === 'TABLE') { const x = tableMd(n); if (x) out.push({t: x, block: true}); }
    else if (t === 'UL' || t === 'OL') out.push({t: listMd(n), block: true});
    else if (t === 'BLOCKQUOTE') out.push({t: joinMd(blockMd(n)).split('\n').map(x => x ? `> ${x}` : '>').join('\n'), block: true});
    else if (t === 'PRE') out.push({t: '```\n' + preText(n).replace(/\n$/, '') + '\n```', block: true});
    else if (t === 'HR') out.push({t: '---', block: true});
    else if (/^H[1-6]$/.test(t)) out.push({t: '#'.repeat(Math.max(1, +t[1] - 2)) + ' ' + lineOf(n).replace(/\n/g, ' ').trim(), block: true});
    else if ([...n.childNodes].some(isBlockEl)) out.push(...blockMd(n));
    else {
      const s = lineOf(n);
      if (pasting && !s.trim()) continue;
      if (t === 'P') out.push({t: s, block: true});
      else out.push(...s.split('\n').map(x => ({t: x})));
    }
  }
  flush();
  return out;
}

function joinMd(parts) {
  const lines = [];
  parts.forEach((p, i) => {
    if (p.block && lines.length && lines.at(-1) !== '') lines.push('');
    lines.push(...p.t.split('\n'));
    const next = parts[i + 1];
    if (p.block && next && !(next.t === '' && !next.block)) lines.push('');
  });
  return lines.join('\n');
}
const toMd = el => joinMd(blockMd(el));

// Puts text at the caret of the box being written in, in either view
function insertText(ta, text) {
  if (ta.richInsert && ta.isRich()) return ta.richInsert(text);
  putText(ta, ta.selectionStart, ta.selectionEnd, text);
}

const inside = (ed, tag) => {
  const n = getSelection().anchorNode;
  const el = (n?.nodeType === 1 ? n : n?.parentElement)?.closest(tag);
  return el && ed.contains(el) ? el : null;
};

// The bar's buttons, on the formatting shown
function formatRich(ta, ed, what, button) {
  keep(ed);
  const sel = getSelection().toString();
  const html = h => document.execCommand('insertHTML', false, h);
  switch (what) {
    case 'bold': return document.execCommand('bold');
    case 'italic': return document.execCommand('italic');
    case 'strike': return document.execCommand('strikeThrough');
    case 'sup': return document.execCommand('superscript');
    case 'ul': return document.execCommand('insertUnorderedList');
    case 'ol': return document.execCommand('insertOrderedList');
    case 'quote': return document.execCommand('formatBlock', false, inside(ed, 'blockquote') ? 'div' : 'blockquote');
    case 'code': {
      const c = inside(ed, 'code');
      if (c && !c.closest('pre')) { c.replaceWith(...c.childNodes); ed.dispatchEvent(new Event('input')); return; }
      if (sel.includes('\n')) return formatRich(ta, ed, 'codeblock');
      return html(`<code>${esc(sel || 'code')}</code>&#8203;`);
    }
    case 'codeblock': return html(`<pre><code>${esc(sel.replace(/\n$/, '') || 'code')}</code></pre><div><br></div>`);
    case 'table': return html('<div class="table"><table><thead><tr><th>Column 1</th><th>Column 2</th></tr></thead><tbody><tr><td>Cell</td><td>Cell</td></tr></tbody></table></div><div><br></div>');
    case 'link': return linkPop(ed, button);
    case 'emoji': return emojiPicker(ta, button);
    case 'sign': return openSignature(ta);
  }
}

// A link: the address for the words chosen, or for a new link
function linkPop(ed, button) {
  keep(ed);
  closeEmoji(false);
  let pop = $('link-pop');
  if (!pop) {
    pop = document.createElement('form');
    pop.id = 'link-pop';
    pop.className = 'emoji-pop link-pop';
    pop.setAttribute('role', 'dialog');
    pop.setAttribute('aria-label', 'Link');
    pop.innerHTML = `<label class="search">${icon('f-link')}<input id="link-url" type="text" inputmode="url" placeholder="https://" aria-label="Link address" autocomplete="off" spellcheck="false"></label>
      <div class="row"><button type="button" class="plain" id="link-off">Remove link</button><button class="act" id="link-ok">Add link</button></div>`;
    document.body.append(pop);
    const close = () => { pop.hidden = true; const e = pop.ed; pop.ed = null; if (e) { e.focus(); restore(e); } };
    pop.close = close;
    pop.onkeydown = e => { if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); close(); } };
    document.addEventListener('pointerdown', e => { if (!pop.hidden && !pop.contains(e.target) && !e.target.closest('[data-fmt="link"]')) { pop.hidden = true; pop.ed = null; } });
    pop.onsubmit = e => {
      e.preventDefault();
      let url = $('link-url').value.trim();
      if (url && !SAFE_LINK.test(url)) url = /^[^\s@/]+@[^\s@/]+\.[^\s@/]+$/.test(url) ? 'mailto:' + url : 'https://' + url.replace(/^\/+/, '');
      const ed = pop.ed;
      close();
      if (!ed || !url || /\s/.test(url)) return;
      const a = inside(ed, 'a');
      if (a) { a.setAttribute('href', url); ed.dispatchEvent(new Event('input')); }
      else if (getSelection().isCollapsed) document.execCommand('insertHTML', false, `<a href="${esc(url)}">${esc(url)}</a>&#8203;`);
      else document.execCommand('createLink', false, url);
    };
    $('link-off').onclick = () => {
      const ed = pop.ed;
      close();
      const a = ed && inside(ed, 'a');
      if (!a) return;
      const r = document.createRange();
      r.selectNodeContents(a);
      getSelection().removeAllRanges();
      getSelection().addRange(r);
      document.execCommand('unlink');
    };
  }
  if (!pop.hidden && pop.ed === ed) return pop.close();
  const a = inside(ed, 'a');
  pop.ed = ed;
  $('link-url').value = a ? a.getAttribute('href') : '';
  $('link-off').hidden = !a;
  $('link-ok').textContent = a ? 'Change link' : 'Add link';
  pop.hidden = false;
  const r = (button || ed).getBoundingClientRect(), w = pop.offsetWidth, h = pop.offsetHeight;
  pop.style.left = `${Math.max(8, Math.min(innerWidth - w - 8, r.left))}px`;
  pop.style.top = `${r.bottom + 4 + h > innerHeight - 8 ? Math.max(8, r.top - h - 4) : r.bottom + 4}px`;
  $('link-url').focus();
}

// Where the caret was in each editable view, for what's put in from outside
document.addEventListener('selectionchange', () => {
  const s = getSelection();
  if (!s.rangeCount) return;
  const n = s.anchorNode, ed = (n?.nodeType === 1 ? n : n?.parentElement)?.closest?.('.rich');
  if (ed) ed.saved = s.getRangeAt(0).cloneRange();
});
// Keeps where the caret is now, before something else takes the focus
function keep(ed) {
  const s = getSelection();
  if (s.rangeCount && ed.contains(s.anchorNode)) ed.saved = s.getRangeAt(0).cloneRange();
}
function restore(ed) {
  if (!ed.saved || !ed.contains(ed.saved.startContainer)) return;
  getSelection().removeAllRanges();
  getSelection().addRange(ed.saved);
}

// Wires a bar to its text box: the formatting shown, which writes the
// Markdown into the box, or the Markdown itself, with the bar's buttons,
// Ctrl+B/I/K and lists that go on with Enter in both
function wireFmt(bar, ta) {
  document.execCommand('defaultParagraphSeparator', false, 'div');
  document.execCommand('styleWithCSS', false, false);
  const ed = document.createElement('div');
  ed.className = 'rich md';
  ed.contentEditable = 'true';
  ed.setAttribute('role', 'textbox');
  ed.setAttribute('aria-multiline', 'true');
  ed.setAttribute('aria-label', ta.getAttribute('aria-label') || 'Message');
  if (ta.placeholder) ed.dataset.placeholder = ta.placeholder;
  ta.after(ed);
  ta.classList.add('src');
  ta.rich = ed;
  ta.lookBar = bar;
  setLook(ta);
  bar.onchange = e => {
    const sel = e.target.closest('[data-look]');
    if (!sel) return;
    const look = {...ta.look, [sel.dataset.look]: sel.value};
    setLook(ta, look.font, look.size);
    ta.dispatchEvent(new Event('input', {bubbles: true}));
    ta.focus();
  };
  const own = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value');
  let writing = false;
  const draw = () => {
    const v = own.get.call(ta);
    ed.innerHTML = v.trim() ? md(v, 0, true) : '';
  };
  // Whatever sets the box's text, the view shows it
  Object.defineProperty(ta, 'value', {configurable: true, get() { return own.get.call(ta); }, set(v) { own.set.call(ta, v); if (!writing) draw(); }});
  ed.addEventListener('input', () => {
    writing = true;
    own.set.call(ta, toMd(ed));
    writing = false;
    ta.dispatchEvent(new Event('input', {bubbles: true}));
  });
  const focusBox = HTMLTextAreaElement.prototype.focus;
  ta.isRich = () => !ed.hidden;
  ta.focus = o => ed.hidden ? focusBox.call(ta, o) : ed.focus(o);
  ta.richInsert = text => { ed.focus(); restore(ed); document.execCommand('insertText', false, text); };
  const button = bar.querySelector('[data-fmt="source"]');
  const source = (on, focus = true) => {
    ed.hidden = on;
    ta.hidden = !on;
    button.classList.toggle('on', on);
    button.setAttribute('aria-pressed', on);
    button.title = on ? 'Show the formatting' : 'Show the Markdown';
    if (!on) draw();
    if (focus) ta.focus();
  };
  source(localStorage.getItem('ona-markdown') === '1', false);
  draw();
  bar.onmousedown = e => { if (e.target.closest('[data-fmt]')) e.preventDefault(); }; // keeps the selection
  bar.onclick = e => {
    const b = e.target.closest('[data-fmt]');
    if (!b || b.disabled) return;
    if (b.dataset.fmt === 'source') {
      const on = !ed.hidden;
      localStorage.setItem('ona-markdown', on ? '1' : '');
      return source(on);
    }
    if (ed.hidden) return format(ta, b.dataset.fmt, b);
    if (document.activeElement !== ed) { ed.focus(); restore(ed); }
    formatRich(ta, ed, b.dataset.fmt, b);
  };
  ed.addEventListener('keydown', e => {
    const k = e.key.toLowerCase();
    if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && k === 'k') { e.preventDefault(); linkPop(ed, bar.querySelector('[data-fmt="link"]')); }
  });
  // What's pasted keeps its formatting as Markdown has it, and nothing else
  ed.addEventListener('paste', e => {
    const html = e.clipboardData.getData('text/html'), text = e.clipboardData.getData('text/plain');
    e.preventDefault();
    if (!html) return document.execCommand('insertText', false, text);
    pasting = true;
    let m;
    try { m = toMd(new DOMParser().parseFromString(html, 'text/html').body).replace(/^\n+|\n+$/g, ''); }
    finally { pasting = false; }
    if (!m.includes('\n')) document.execCommand('insertHTML', false, mdInline(m) || esc(text));
    else document.execCommand('insertHTML', false, md(m, 1, true));
  });
  ta.addEventListener('keydown', e => {
    const k = e.key.toLowerCase();
    if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && (k === 'b' || k === 'i' || k === 'k')) {
      e.preventDefault();
      return format(ta, {b: 'bold', i: 'italic', k: 'link'}[k]);
    }
    if (e.key !== 'Enter' || e.shiftKey || e.ctrlKey || e.metaKey || e.altKey || e.isComposing || ta.selectionStart !== ta.selectionEnd) return;
    const v = ta.value, at = ta.selectionStart, start = v.lastIndexOf('\n', at - 1) + 1;
    const m = /^(\s*)([-*+]|(\d{1,9})([.)])|>)(\s+)(.*)$/.exec(v.slice(start, at));
    if (!m) return;
    e.preventDefault();
    if (!m[6].trim() && v.slice(at, (v.indexOf('\n', at) + 1 || v.length + 1) - 1).trim() === '') {
      putText(ta, start, at, ''); // Enter on an empty item ends the list
      return;
    }
    const marker = m[3] ? `${parseInt(m[3], 10) + 1}${m[4]}` : m[2];
    putText(ta, at, at, `\n${m[1]}${marker}${m[5]}`);
  });
}

// ---------- Emoji ----------
// Every emoji there is (Unicode's, as of 15.1), each with its name and the
// words a search finds it by: the everyday ones first, then the rest, which
// a search reaches as well as scrolling down. Made from Python's Unicode
// names and Node's list of the emoji that phones and browsers draw.
const EMOJI = `
😀 grinning face|smile happy
😃 smiling face with open mouth|smiley happy joy
😄 smiling face with open mouth and smiling eyes|smile happy laugh
😁 grinning face with smiling eyes|grin beaming teeth happy
😆 smiling face with open mouth and tightly-closed eyes|laughing squint haha happy
😅 smiling face with open mouth and cold sweat|smile relief nervous
😂 face with tears of joy|laughing lol cry
🤣 rolling on the floor laughing|rofl lol
😊 smiling face with smiling eyes|blush happy warm
😇 smiling face with halo|innocent angel
🙂 slightly smiling face|slight smile ok
🙃 upside-down face|upside down silly irony
😉 winking face|wink flirt joke
😌 relieved face|calm content
😍 smiling face with heart-shaped eyes|heart love crush
🥰 smiling face with smiling eyes and three hearts|love adore affection
😘 face throwing a kiss|blow love
😋 face savouring delicious food|yum tasty tongue
😛 face with stuck-out tongue|playful
😜 face with stuck-out tongue and winking eye|wink crazy joke
🤪 grinning face with one large and one small eye|zany crazy goofy wild
🤗 hugging face|hug warm
🤭 smiling face with smiling eyes and hand covering mouth|giggle oops
🤫 face with finger covering closed lips|shush quiet secret
🤔 thinking face|hmm wonder
🤨 face with one eyebrow raised|doubt skeptical
😐 neutral face|meh blank
😑 expressionless face|annoyed
😶 face without mouth|speechless no silent
😏 smirking face|smirk sly
😒 unamused face|bored meh
🙄 face with rolling eyes|eye roll whatever
😬 grimacing face|grimace awkward yikes
😔 pensive face|sad down
😪 sleepy face|tired
😴 sleeping face|zzz tired
😷 face with medical mask|sick ill
🤒 face with thermometer|sick fever ill
🤧 sneezing face|sneeze cold sick tissue
🥵 overheated face|hot heat sweat summer
🥶 freezing face|cold winter
🤯 shocked face with exploding head|mind blown shock wow
🤠 face with cowboy hat|yeehaw
🥳 face with party horn and party hat|celebrate birthday
😎 smiling face with sunglasses|cool
🤓 nerd face|geek glasses
🧐 face with monocle|curious inspect
😕 confused face|unsure
😟 worried face|concerned
🙁 slightly frowning face|frown sad
😮 face with open mouth|surprised wow
😲 astonished face|shocked
😳 flushed face|embarrassed
🥺 face with pleading eyes|puppy please
😢 crying face|cry sad tear
😭 loudly crying face|sob sad
😱 face screaming in fear|scream shock horror
😖 confounded face|frustrated
😣 persevering face|persevere struggle
😞 disappointed face|sad
😓 face with cold sweat|downcast
😩 weary face|tired fed up
😫 tired face|exhausted
🥱 yawning face|yawn bored sleepy
😤 face with look of triumph|huff steam
😠 angry face|mad
😡 pouting face|rage furious angry red
👍 thumbs up sign|yes ok like good agree
👎 thumbs down sign|no dislike bad
👌 ok hand sign|perfect fine
✌️ victory hand|peace two
🤞 hand with index and middle fingers crossed|luck hope
🤝 handshake|deal agree
👏 clapping hands sign|clap applause bravo
🙌 person raising both hands in celebration|raised celebrate hooray
🙏 person with folded hands|pray please thanks hope
💪 flexed biceps|muscle strong flex
👋 waving hand sign|wave hello hi bye
🤙 call me hand|shaka
👀 eyes|look see watch
🫶 heart hands|love
❤️ heavy black heart|red love
🧡 orange heart|love
💛 yellow heart|love
💚 green heart|love
💙 blue heart|love
💜 purple heart|love
🖤 black heart|
🤍 white heart|
💔 broken heart|sad
💯 hundred points symbol|perfect score
✨ sparkles|shine magic new
🔥 fire|hot lit
⭐ white medium star|favourite favorite
⚡ high voltage sign|lightning zap fast power
🎉 party popper|celebrate tada
🎊 confetti ball|celebrate
🎁 wrapped present|gift
🎂 birthday cake|
☕ hot beverage|coffee tea drink
🍻 clinking beer mugs|beers cheers drink
🥂 clinking glasses|champagne toast cheers
🍕 slice of pizza|food
🍔 hamburger|burger food
🍣 sushi|food
🍝 spaghetti|pasta food
🥐 croissant|breakfast
🍎 red apple|fruit
🍷 wine glass|drink
🍺 beer mug|drink
🌍 earth globe europe-africa|world
☀️ black sun with rays|sunny weather
🌙 crescent moon|night
🌧️ cloud with rain|weather
❄️ snowflake|snow cold winter
🌈 rainbow|
🌊 water wave|sea ocean
🌸 cherry blossom|flower spring
🌹 rose|flower
🌻 sunflower|flower
🍀 four leaf clover|luck
🌳 deciduous tree|nature
🐶 dog face|puppy pet
🐱 cat face|kitten pet
🐦 bird|
🦊 fox face|
🐻 bear face|
🐼 panda face|
🐢 turtle|slow
✅ white heavy check mark|done yes ok
❌ cross mark|no wrong cancel
⚠️ warning sign|caution
❓ black question mark ornament|
❗ heavy exclamation mark symbol|important
💡 electric light bulb|idea
📌 pushpin|pin
📎 paperclip|attach
📧 e-mail symbol|email mail
✉️ envelope|letter mail
📅 calendar|date
⏰ alarm clock|time
⏳ hourglass with flowing sand|waiting time
🔒 lock|secure private
🔑 key|password
🚀 rocket|launch fast ship
💻 personal computer|laptop
📱 mobile phone|
🏠 house building|home
🏖️ beach with umbrella|holiday vacation
✈️ airplane|plane travel flight
🚲 bicycle|bike
🚗 automobile|car drive
🎵 musical note|music song
🎸 guitar|music
⚽ soccer ball|football
📷 camera|photo
📚 books|read study
✏️ pencil|write
💬 speech balloon|chat message
🤖 robot face|bot
👻 ghost|boo
💩 pile of poo|poop
🎯 direct hit|target goal bullseye
🏆 trophy|win prize
💰 money bag|
🗳️ ballot box with ballot|vote
©️ copyright sign
®️ registered sign
‼️ double exclamation mark
⁉️ exclamation question mark
™️ trade mark sign
ℹ️ information source
↔️ left right arrow
↕️ up down arrow
↖️ north west arrow
↗️ north east arrow
↘️ south east arrow
↙️ south west arrow
↩️ leftwards arrow with hook
↪️ rightwards arrow with hook
⌚ watch
⌛ hourglass
⌨️ keyboard
⏏️ eject symbol
⏩ black right-pointing double triangle
⏪ black left-pointing double triangle
⏫ black up-pointing double triangle
⏬ black down-pointing double triangle
⏭️ black right-pointing double triangle with vertical bar
⏮️ black left-pointing double triangle with vertical bar
⏯️ black right-pointing triangle with double vertical bar
⏱️ stopwatch
⏲️ timer clock
⏸️ double vertical bar
⏹️ black square for stop
⏺️ black circle for record
Ⓜ️ circled latin capital letter m
▪️ black small square
▫️ white small square
▶️ black right-pointing triangle
◀️ black left-pointing triangle
◻️ white medium square
◼️ black medium square
◽ white medium small square
◾ black medium small square
☁️ cloud
☂️ umbrella
☃️ snowman
☄️ comet
☎️ black telephone
☑️ ballot box with check
☔ umbrella with rain drops
☘️ shamrock
☝️ white up pointing index
☠️ skull and crossbones
☢️ radioactive sign
☣️ biohazard sign
☦️ orthodox cross
☪️ star and crescent
☮️ peace symbol
☯️ yin yang
☸️ wheel of dharma
☹️ white frowning face
☺️ white smiling face
♀️ female sign
♂️ male sign
♈ aries
♉ taurus
♊ gemini
♋ cancer
♌ leo
♍ virgo
♎ libra
♏ scorpius
♐ sagittarius
♑ capricorn
♒ aquarius
♓ pisces
♟️ black chess pawn
♠️ black spade suit
♣️ black club suit
♥️ black heart suit
♦️ black diamond suit
♨️ hot springs
♻️ black universal recycling symbol
♾️ permanent paper sign
♿ wheelchair symbol
⚒️ hammer and pick
⚓ anchor
⚔️ crossed swords
⚕️ staff of aesculapius
⚖️ scales
⚗️ alembic
⚙️ gear
⚛️ atom symbol
⚜️ fleur-de-lis
⚧️ male with stroke and male and female sign
⚪ medium white circle
⚫ medium black circle
⚰️ coffin
⚱️ funeral urn
⚾ baseball
⛄ snowman without snow
⛅ sun behind cloud
⛈️ thunder cloud and rain
⛎ ophiuchus
⛏️ pick
⛑️ helmet with white cross
⛓️ chains
⛔ no entry
⛩️ shinto shrine
⛪ church
⛰️ mountain
⛱️ umbrella on ground
⛲ fountain
⛳ flag in hole
⛴️ ferry
⛵ sailboat
⛷️ skier
⛸️ ice skate
⛹️ person with ball
⛺ tent
⛽ fuel pump
✂️ black scissors
✊ raised fist
✋ raised hand
✍️ writing hand
✒️ black nib
✔️ heavy check mark
✖️ heavy multiplication x
✝️ latin cross
✡️ star of david
✳️ eight spoked asterisk
✴️ eight pointed black star
❇️ sparkle
❎ negative squared cross mark
❔ white question mark ornament
❕ white exclamation mark ornament
❣️ heavy heart exclamation mark ornament
➕ heavy plus sign
➖ heavy minus sign
➗ heavy division sign
➡️ black rightwards arrow
➰ curly loop
➿ double curly loop
⤴️ arrow pointing rightwards then curving upwards
⤵️ arrow pointing rightwards then curving downwards
⬅️ leftwards black arrow
⬆️ upwards black arrow
⬇️ downwards black arrow
⬛ black large square
⬜ white large square
⭕ heavy large circle
〰️ wavy dash
〽️ part alternation mark
㊗️ circled ideograph congratulation
㊙️ circled ideograph secret
🀄 mahjong tile red dragon
🃏 playing card black joker
🅰️ negative squared latin capital letter a
🅱️ negative squared latin capital letter b
🅾️ negative squared latin capital letter o
🅿️ negative squared latin capital letter p
🆎 negative squared ab
🆑 squared cl
🆒 squared cool
🆓 squared free
🆔 squared id
🆕 squared new
🆖 squared ng
🆗 squared ok
🆘 squared sos
🆙 squared up with exclamation mark
🆚 squared vs
🈁 squared katakana koko
🈂️ squared katakana sa
🈚 squared cjk unified ideograph-7121
🈯 squared cjk unified ideograph-6307
🈲 squared cjk unified ideograph-7981
🈳 squared cjk unified ideograph-7a7a
🈴 squared cjk unified ideograph-5408
🈵 squared cjk unified ideograph-6e80
🈶 squared cjk unified ideograph-6709
🈷️ squared cjk unified ideograph-6708
🈸 squared cjk unified ideograph-7533
🈹 squared cjk unified ideograph-5272
🈺 squared cjk unified ideograph-55b6
🉐 circled ideograph advantage
🉑 circled ideograph accept
🌀 cyclone
🌁 foggy
🌂 closed umbrella
🌃 night with stars
🌄 sunrise over mountains
🌅 sunrise
🌆 cityscape at dusk
🌇 sunset over buildings
🌉 bridge at night
🌋 volcano
🌌 milky way
🌎 earth globe americas
🌏 earth globe asia-australia
🌐 globe with meridians
🌑 new moon symbol
🌒 waxing crescent moon symbol
🌓 first quarter moon symbol
🌔 waxing gibbous moon symbol
🌕 full moon symbol
🌖 waning gibbous moon symbol
🌗 last quarter moon symbol
🌘 waning crescent moon symbol
🌚 new moon with face
🌛 first quarter moon with face
🌜 last quarter moon with face
🌝 full moon with face
🌞 sun with face
🌟 glowing star
🌠 shooting star
🌡️ thermometer
🌤️ white sun with small cloud
🌥️ white sun behind cloud
🌦️ white sun behind cloud with rain
🌨️ cloud with snow
🌩️ cloud with lightning
🌪️ cloud with tornado
🌫️ fog
🌬️ wind blowing face
🌭 hot dog
🌮 taco
🌯 burrito
🌰 chestnut
🌱 seedling
🌲 evergreen tree
🌴 palm tree
🌵 cactus
🌶️ hot pepper
🌷 tulip
🌺 hibiscus
🌼 blossom
🌽 ear of maize
🌾 ear of rice
🌿 herb
🍁 maple leaf
🍂 fallen leaf
🍃 leaf fluttering in wind
🍄 mushroom
🍅 tomato
🍆 aubergine
🍇 grapes
🍈 melon
🍉 watermelon
🍊 tangerine
🍋 lemon
🍌 banana
🍍 pineapple
🍏 green apple
🍐 pear
🍑 peach
🍒 cherries
🍓 strawberry
🍖 meat on bone
🍗 poultry leg
🍘 rice cracker
🍙 rice ball
🍚 cooked rice
🍛 curry and rice
🍜 steaming bowl
🍞 bread
🍟 french fries
🍠 roasted sweet potato
🍡 dango
🍢 oden
🍤 fried shrimp
🍥 fish cake with swirl design
🍦 soft ice cream
🍧 shaved ice
🍨 ice cream
🍩 doughnut
🍪 cookie
🍫 chocolate bar
🍬 candy
🍭 lollipop
🍮 custard
🍯 honey pot
🍰 shortcake
🍱 bento box
🍲 pot of food
🍳 cooking
🍴 fork and knife
🍵 teacup without handle
🍶 sake bottle and cup
🍸 cocktail glass
🍹 tropical drink
🍼 baby bottle
🍽️ fork and knife with plate
🍾 bottle with popping cork
🍿 popcorn
🎀 ribbon
🎃 jack-o-lantern
🎄 christmas tree
🎅 father christmas
🎆 fireworks
🎇 firework sparkler
🎈 balloon
🎋 tanabata tree
🎌 crossed flags
🎍 pine decoration
🎎 japanese dolls
🎏 carp streamer
🎐 wind chime
🎑 moon viewing ceremony
🎒 school satchel
🎓 graduation cap
🎖️ military medal
🎗️ reminder ribbon
🎙️ studio microphone
🎚️ level slider
🎛️ control knobs
🎞️ film frames
🎟️ admission tickets
🎠 carousel horse
🎡 ferris wheel
🎢 roller coaster
🎣 fishing pole and fish
🎤 microphone
🎥 movie camera
🎦 cinema
🎧 headphone
🎨 artist palette
🎩 top hat
🎪 circus tent
🎫 ticket
🎬 clapper board
🎭 performing arts
🎮 video game
🎰 slot machine
🎱 billiards
🎲 game die
🎳 bowling
🎴 flower playing cards
🎶 multiple musical notes
🎷 saxophone
🎹 musical keyboard
🎺 trumpet
🎻 violin
🎼 musical score
🎽 running shirt with sash
🎾 tennis racquet and ball
🎿 ski and ski boot
🏀 basketball and hoop
🏁 chequered flag
🏂 snowboarder
🏃 runner
🏄 surfer
🏅 sports medal
🏇 horse racing
🏈 american football
🏉 rugby football
🏊 swimmer
🏋️ weight lifter
🏌️ golfer
🏍️ racing motorcycle
🏎️ racing car
🏏 cricket bat and ball
🏐 volleyball
🏑 field hockey stick and ball
🏒 ice hockey stick and puck
🏓 table tennis paddle and ball
🏔️ snow capped mountain
🏕️ camping
🏗️ building construction
🏘️ house buildings
🏙️ cityscape
🏚️ derelict house building
🏛️ classical building
🏜️ desert
🏝️ desert island
🏞️ national park
🏟️ stadium
🏡 house with garden
🏢 office building
🏣 japanese post office
🏤 european post office
🏥 hospital
🏦 bank
🏧 automated teller machine
🏨 hotel
🏩 love hotel
🏪 convenience store
🏫 school
🏬 department store
🏭 factory
🏮 izakaya lantern
🏯 japanese castle
🏰 european castle
🏳️ waving white flag
🏴 waving black flag
🏵️ rosette
🏷️ label
🏸 badminton racquet and shuttlecock
🏹 bow and arrow
🏺 amphora
🐀 rat
🐁 mouse
🐂 ox
🐃 water buffalo
🐄 cow
🐅 tiger
🐆 leopard
🐇 rabbit
🐈 cat
🐉 dragon
🐊 crocodile
🐋 whale
🐌 snail
🐍 snake
🐎 horse
🐏 ram
🐐 goat
🐑 sheep
🐒 monkey
🐓 rooster
🐔 chicken
🐕 dog
🐖 pig
🐗 boar
🐘 elephant
🐙 octopus
🐚 spiral shell
🐛 bug
🐜 ant
🐝 honeybee
🐞 lady beetle
🐟 fish
🐠 tropical fish
🐡 blowfish
🐣 hatching chick
🐤 baby chick
🐥 front-facing baby chick
🐧 penguin
🐨 koala
🐩 poodle
🐪 dromedary camel
🐫 bactrian camel
🐬 dolphin
🐭 mouse face
🐮 cow face
🐯 tiger face
🐰 rabbit face
🐲 dragon face
🐳 spouting whale
🐴 horse face
🐵 monkey face
🐷 pig face
🐸 frog face
🐹 hamster face
🐺 wolf face
🐽 pig nose
🐾 paw prints
🐿️ chipmunk
👁️ eye
👂 ear
👃 nose
👄 mouth
👅 tongue
👆 white up pointing backhand index
👇 white down pointing backhand index
👈 white left pointing backhand index
👉 white right pointing backhand index
👊 fisted hand sign
👐 open hands sign
👑 crown
👒 womans hat
👓 eyeglasses
👔 necktie
👕 t-shirt
👖 jeans
👗 dress
👘 kimono
👙 bikini
👚 womans clothes
👛 purse
👜 handbag
👝 pouch
👞 mans shoe
👟 athletic shoe
👠 high-heeled shoe
👡 womans sandal
👢 womans boots
👣 footprints
👤 bust in silhouette
👥 busts in silhouette
👦 boy
👧 girl
👨 man
👩 woman
👪 family
👫 man and woman holding hands
👬 two men holding hands
👭 two women holding hands
👮 police officer
👯 woman with bunny ears
👰 bride with veil
👱 person with blond hair
👲 man with gua pi mao
👳 man with turban
👴 older man
👵 older woman
👶 baby
👷 construction worker
👸 princess
👹 japanese ogre
👺 japanese goblin
👼 baby angel
👽 extraterrestrial alien
👾 alien monster
👿 imp
💀 skull
💁 information desk person
💂 guardsman
💃 dancer
💄 lipstick
💅 nail polish
💆 face massage
💇 haircut
💈 barber pole
💉 syringe
💊 pill
💋 kiss mark
💌 love letter
💍 ring
💎 gem stone
💏 kiss
💐 bouquet
💑 couple with heart
💒 wedding
💓 beating heart
💕 two hearts
💖 sparkling heart
💗 growing heart
💘 heart with arrow
💝 heart with ribbon
💞 revolving hearts
💟 heart decoration
💠 diamond shape with a dot inside
💢 anger symbol
💣 bomb
💤 sleeping symbol
💥 collision symbol
💦 splashing sweat symbol
💧 droplet
💨 dash symbol
💫 dizzy symbol
💭 thought balloon
💮 white flower
💱 currency exchange
💲 heavy dollar sign
💳 credit card
💴 banknote with yen sign
💵 banknote with dollar sign
💶 banknote with euro sign
💷 banknote with pound sign
💸 money with wings
💹 chart with upwards trend and yen sign
💺 seat
💼 briefcase
💽 minidisc
💾 floppy disk
💿 optical disc
📀 dvd
📁 file folder
📂 open file folder
📃 page with curl
📄 page facing up
📆 tear-off calendar
📇 card index
📈 chart with upwards trend
📉 chart with downwards trend
📊 bar chart
📋 clipboard
📍 round pushpin
📏 straight ruler
📐 triangular ruler
📑 bookmark tabs
📒 ledger
📓 notebook
📔 notebook with decorative cover
📕 closed book
📖 open book
📗 green book
📘 blue book
📙 orange book
📛 name badge
📜 scroll
📝 memo
📞 telephone receiver
📟 pager
📠 fax machine
📡 satellite antenna
📢 public address loudspeaker
📣 cheering megaphone
📤 outbox tray
📥 inbox tray
📦 package
📨 incoming envelope
📩 envelope with downwards arrow above
📪 closed mailbox with lowered flag
📫 closed mailbox with raised flag
📬 open mailbox with raised flag
📭 open mailbox with lowered flag
📮 postbox
📯 postal horn
📰 newspaper
📲 mobile phone with rightwards arrow at left
📳 vibration mode
📴 mobile phone off
📵 no mobile phones
📶 antenna with bars
📸 camera with flash
📹 video camera
📺 television
📻 radio
📼 videocassette
📽️ film projector
📿 prayer beads
🔀 twisted rightwards arrows
🔁 clockwise rightwards and leftwards open circle arrows
🔂 clockwise rightwards and leftwards open circle arrows with circled one overlay
🔃 clockwise downwards and upwards open circle arrows
🔄 anticlockwise downwards and upwards open circle arrows
🔅 low brightness symbol
🔆 high brightness symbol
🔇 speaker with cancellation stroke
🔈 speaker
🔉 speaker with one sound wave
🔊 speaker with three sound waves
🔋 battery
🔌 electric plug
🔍 left-pointing magnifying glass
🔎 right-pointing magnifying glass
🔏 lock with ink pen
🔐 closed lock with key
🔓 open lock
🔔 bell
🔕 bell with cancellation stroke
🔖 bookmark
🔗 link symbol
🔘 radio button
🔙 back with leftwards arrow above
🔚 end with leftwards arrow above
🔛 on with exclamation mark with left right arrow above
🔜 soon with rightwards arrow above
🔝 top with upwards arrow above
🔞 no one under eighteen symbol
🔟 keycap ten
🔠 input symbol for latin capital letters
🔡 input symbol for latin small letters
🔢 input symbol for numbers
🔣 input symbol for symbols
🔤 input symbol for latin letters
🔦 electric torch
🔧 wrench
🔨 hammer
🔩 nut and bolt
🔪 hocho
🔫 pistol
🔬 microscope
🔭 telescope
🔮 crystal ball
🔯 six pointed star with middle dot
🔰 japanese symbol for beginner
🔱 trident emblem
🔲 black square button
🔳 white square button
🔴 large red circle
🔵 large blue circle
🔶 large orange diamond
🔷 large blue diamond
🔸 small orange diamond
🔹 small blue diamond
🔺 up-pointing red triangle
🔻 down-pointing red triangle
🔼 up-pointing small red triangle
🔽 down-pointing small red triangle
🕉️ om symbol
🕊️ dove of peace
🕋 kaaba
🕌 mosque
🕍 synagogue
🕎 menorah with nine branches
🕐 clock face one oclock
🕑 clock face two oclock
🕒 clock face three oclock
🕓 clock face four oclock
🕔 clock face five oclock
🕕 clock face six oclock
🕖 clock face seven oclock
🕗 clock face eight oclock
🕘 clock face nine oclock
🕙 clock face ten oclock
🕚 clock face eleven oclock
🕛 clock face twelve oclock
🕜 clock face one-thirty
🕝 clock face two-thirty
🕞 clock face three-thirty
🕟 clock face four-thirty
🕠 clock face five-thirty
🕡 clock face six-thirty
🕢 clock face seven-thirty
🕣 clock face eight-thirty
🕤 clock face nine-thirty
🕥 clock face ten-thirty
🕦 clock face eleven-thirty
🕧 clock face twelve-thirty
🕯️ candle
🕰️ mantelpiece clock
🕳️ hole
🕴️ man in business suit levitating
🕵️ sleuth or spy
🕶️ dark sunglasses
🕷️ spider
🕸️ spider web
🕹️ joystick
🕺 man dancing
🖇️ linked paperclips
🖊️ lower left ballpoint pen
🖋️ lower left fountain pen
🖌️ lower left paintbrush
🖍️ lower left crayon
🖐️ raised hand with fingers splayed
🖕 reversed hand with middle finger extended
🖖 raised hand with part between middle and ring fingers
🖥️ desktop computer
🖨️ printer
🖱️ three button mouse
🖲️ trackball
🖼️ frame with picture
🗂️ card index dividers
🗃️ card file box
🗄️ file cabinet
🗑️ wastebasket
🗒️ spiral note pad
🗓️ spiral calendar pad
🗜️ compression
🗝️ old key
🗞️ rolled-up newspaper
🗡️ dagger knife
🗣️ speaking head in silhouette
🗨️ left speech bubble
🗯️ right anger bubble
🗺️ world map
🗻 mount fuji
🗼 tokyo tower
🗽 statue of liberty
🗾 silhouette of japan
🗿 moyai
😈 smiling face with horns
😗 kissing face
😙 kissing face with smiling eyes
😚 kissing face with closed eyes
😝 face with stuck-out tongue and tightly-closed eyes
😥 disappointed but relieved face
😦 frowning face with open mouth
😧 anguished face
😨 fearful face
😯 hushed face
😰 face with open mouth and cold sweat
😵 dizzy face
😸 grinning cat face with smiling eyes
😹 cat face with tears of joy
😺 smiling cat face with open mouth
😻 smiling cat face with heart-shaped eyes
😼 cat face with wry smile
😽 kissing cat face with closed eyes
😾 pouting cat face
😿 crying cat face
🙀 weary cat face
🙅 face with no good gesture
🙆 face with ok gesture
🙇 person bowing deeply
🙈 see-no-evil monkey
🙉 hear-no-evil monkey
🙊 speak-no-evil monkey
🙋 happy person raising one hand
🙍 person frowning
🙎 person with pouting face
🚁 helicopter
🚂 steam locomotive
🚃 railway car
🚄 high-speed train
🚅 high-speed train with bullet nose
🚆 train
🚇 metro
🚈 light rail
🚉 station
🚊 tram
🚋 tram car
🚌 bus
🚍 oncoming bus
🚎 trolleybus
🚏 bus stop
🚐 minibus
🚑 ambulance
🚒 fire engine
🚓 police car
🚔 oncoming police car
🚕 taxi
🚖 oncoming taxi
🚘 oncoming automobile
🚙 recreational vehicle
🚚 delivery truck
🚛 articulated lorry
🚜 tractor
🚝 monorail
🚞 mountain railway
🚟 suspension railway
🚠 mountain cableway
🚡 aerial tramway
🚢 ship
🚣 rowboat
🚤 speedboat
🚥 horizontal traffic light
🚦 vertical traffic light
🚧 construction sign
🚨 police cars revolving light
🚩 triangular flag on post
🚪 door
🚫 no entry sign
🚬 smoking symbol
🚭 no smoking symbol
🚮 put litter in its place symbol
🚯 do not litter symbol
🚰 potable water symbol
🚱 non-potable water symbol
🚳 no bicycles
🚴 bicyclist
🚵 mountain bicyclist
🚶 pedestrian
🚷 no pedestrians
🚸 children crossing
🚹 mens symbol
🚺 womens symbol
🚻 restroom
🚼 baby symbol
🚽 toilet
🚾 water closet
🚿 shower
🛀 bath
🛁 bathtub
🛂 passport control
🛃 customs
🛄 baggage claim
🛅 left luggage
🛋️ couch and lamp
🛌 sleeping accommodation
🛍️ shopping bags
🛎️ bellhop bell
🛏️ bed
🛐 place of worship
🛑 octagonal sign
🛒 shopping trolley
🛕 hindu temple
🛖 hut
🛗 elevator
🛜 wireless
🛝 playground slide
🛞 wheel
🛟 ring buoy
🛠️ hammer and wrench
🛡️ shield
🛢️ oil drum
🛣️ motorway
🛤️ railway track
🛥️ motor boat
🛩️ small airplane
🛫 airplane departure
🛬 airplane arriving
🛰️ satellite
🛳️ passenger ship
🛴 scooter
🛵 motor scooter
🛶 canoe
🛷 sled
🛸 flying saucer
🛹 skateboard
🛺 auto rickshaw
🛻 pickup truck
🛼 roller skate
🟠 large orange circle
🟡 large yellow circle
🟢 large green circle
🟣 large purple circle
🟤 large brown circle
🟥 large red square
🟦 large blue square
🟧 large orange square
🟨 large yellow square
🟩 large green square
🟪 large purple square
🟫 large brown square
🟰 heavy equals sign
🤌 pinched fingers
🤎 brown heart
🤏 pinching hand
🤐 zipper-mouth face
🤑 money-mouth face
🤕 face with head-bandage
🤘 sign of the horns
🤚 raised back of hand
🤛 left-facing fist
🤜 right-facing fist
🤟 i love you hand sign
🤡 clown face
🤢 nauseated face
🤤 drooling face
🤥 lying face
🤦 face palm
🤩 grinning face with star eyes
🤬 serious face with symbols covering mouth
🤮 face with open mouth vomiting
🤰 pregnant woman
🤱 breast-feeding
🤲 palms up together
🤳 selfie
🤴 prince
🤵 man in tuxedo
🤶 mother christmas
🤷 shrug
🤸 person doing cartwheel
🤹 juggling
🤺 fencer
🤼 wrestlers
🤽 water polo
🤾 handball
🤿 diving mask
🥀 wilted flower
🥁 drum with drumsticks
🥃 tumbler glass
🥄 spoon
🥅 goal net
🥇 first place medal
🥈 second place medal
🥉 third place medal
🥊 boxing glove
🥋 martial arts uniform
🥌 curling stone
🥍 lacrosse stick and ball
🥎 softball
🥏 flying disc
🥑 avocado
🥒 cucumber
🥓 bacon
🥔 potato
🥕 carrot
🥖 baguette bread
🥗 green salad
🥘 shallow pan of food
🥙 stuffed flatbread
🥚 egg
🥛 glass of milk
🥜 peanuts
🥝 kiwifruit
🥞 pancakes
🥟 dumpling
🥠 fortune cookie
🥡 takeout box
🥢 chopsticks
🥣 bowl with spoon
🥤 cup with straw
🥥 coconut
🥦 broccoli
🥧 pie
🥨 pretzel
🥩 cut of meat
🥪 sandwich
🥫 canned food
🥬 leafy green
🥭 mango
🥮 moon cake
🥯 bagel
🥲 smiling face with tear
🥴 face with uneven eyes and wavy mouth
🥷 ninja
🥸 disguised face
🥹 face holding back tears
🥻 sari
🥼 lab coat
🥽 goggles
🥾 hiking boot
🥿 flat shoe
🦀 crab
🦁 lion face
🦂 scorpion
🦃 turkey
🦄 unicorn face
🦅 eagle
🦆 duck
🦇 bat
🦈 shark
🦉 owl
🦋 butterfly
🦌 deer
🦍 gorilla
🦎 lizard
🦏 rhinoceros
🦐 shrimp
🦑 squid
🦒 giraffe face
🦓 zebra face
🦔 hedgehog
🦕 sauropod
🦖 t-rex
🦗 cricket
🦘 kangaroo
🦙 llama
🦚 peacock
🦛 hippopotamus
🦜 parrot
🦝 raccoon
🦞 lobster
🦟 mosquito
🦠 microbe
🦡 badger
🦢 swan
🦣 mammoth
🦤 dodo
🦥 sloth
🦦 otter
🦧 orangutan
🦨 skunk
🦩 flamingo
🦪 oyster
🦫 beaver
🦬 bison
🦭 seal
🦮 guide dog
🦯 probing cane
🦴 bone
🦵 leg
🦶 foot
🦷 tooth
🦸 superhero
🦹 supervillain
🦺 safety vest
🦻 ear with hearing aid
🦼 motorized wheelchair
🦽 manual wheelchair
🦾 mechanical arm
🦿 mechanical leg
🧀 cheese wedge
🧁 cupcake
🧂 salt shaker
🧃 beverage box
🧄 garlic
🧅 onion
🧆 falafel
🧇 waffle
🧈 butter
🧉 mate drink
🧊 ice cube
🧋 bubble tea
🧌 troll
🧍 standing person
🧎 kneeling person
🧏 deaf person
🧑 adult
🧒 child
🧓 older adult
🧔 bearded person
🧕 person with headscarf
🧖 person in steamy room
🧗 person climbing
🧘 person in lotus position
🧙 mage
🧚 fairy
🧛 vampire
🧜 merperson
🧝 elf
🧞 genie
🧟 zombie
🧠 brain
🧢 billed cap
🧣 scarf
🧤 gloves
🧥 coat
🧦 socks
🧧 red gift envelope
🧨 firecracker
🧩 jigsaw puzzle piece
🧪 test tube
🧫 petri dish
🧬 dna double helix
🧭 compass
🧮 abacus
🧯 fire extinguisher
🧰 toolbox
🧱 brick
🧲 magnet
🧳 luggage
🧴 lotion bottle
🧵 spool of thread
🧶 ball of yarn
🧷 safety pin
🧸 teddy bear
🧹 broom
🧺 basket
🧻 roll of paper
🧼 bar of soap
🧽 sponge
🧾 receipt
🧿 nazar amulet
🩰 ballet shoes
🩱 one-piece swimsuit
🩲 briefs
🩳 shorts
🩴 thong sandal
🩵 light blue heart
🩶 grey heart
🩷 pink heart
🩸 drop of blood
🩹 adhesive bandage
🩺 stethoscope
🩻 x-ray
🩼 crutch
🪀 yo-yo
🪁 kite
🪂 parachute
🪃 boomerang
🪄 magic wand
🪅 pinata
🪆 nesting dolls
🪇 maracas
🪈 flute
🪐 ringed planet
🪑 chair
🪒 razor
🪓 axe
🪔 diya lamp
🪕 banjo
🪖 military helmet
🪗 accordion
🪘 long drum
🪙 coin
🪚 carpentry saw
🪛 screwdriver
🪜 ladder
🪝 hook
🪞 mirror
🪟 window
🪠 plunger
🪡 sewing needle
🪢 knot
🪣 bucket
🪤 mouse trap
🪥 toothbrush
🪦 headstone
🪧 placard
🪨 rock
🪩 mirror ball
🪪 identification card
🪫 low battery
🪬 hamsa
🪭 folding hand fan
🪮 hair pick
🪯 khanda
🪰 fly
🪱 worm
🪲 beetle
🪳 cockroach
🪴 potted plant
🪵 wood
🪶 feather
🪷 lotus
🪸 coral
🪹 empty nest
🪺 nest with eggs
🪻 hyacinth
🪼 jellyfish
🪽 wing
🪿 goose
🫀 anatomical heart
🫁 lungs
🫂 people hugging
🫃 pregnant man
🫄 pregnant person
🫅 person with crown
🫎 moose
🫏 donkey
🫐 blueberries
🫑 bell pepper
🫒 olive
🫓 flatbread
🫔 tamale
🫕 fondue
🫖 teapot
🫗 pouring liquid
🫘 beans
🫙 jar
🫚 ginger root
🫛 pea pod
🫠 melting face
🫡 saluting face
🫢 face with open eyes and hand over mouth
🫣 face with peeking eye
🫤 face with diagonal mouth
🫥 dotted line face
🫦 biting lip
🫧 bubbles
🫨 shaking face
🫰 hand with index finger and thumb crossed
🫱 rightwards hand
🫲 leftwards hand
🫳 palm down hand
🫴 palm up hand
🫵 index pointing at the viewer
🫷 leftwards pushing hand
🫸 rightwards pushing hand
⛓️‍💥 chains collision symbol
⛹️‍♀️ woman person with ball
⛹️‍♂️ man person with ball
❤️‍🔥 heavy black heart fire
❤️‍🩹 heavy black heart adhesive bandage
🍄‍🟫 mushroom large brown square
🍋‍🟩 lemon large green square
🏃‍♀️ woman runner
🏃‍♂️ man runner
🏃‍➡️ runner black rightwards arrow
🏄‍♀️ woman surfer
🏄‍♂️ man surfer
🏊‍♀️ woman swimmer
🏊‍♂️ man swimmer
🏋️‍♀️ woman weight lifter
🏋️‍♂️ man weight lifter
🏌️‍♀️ woman golfer
🏌️‍♂️ man golfer
🏳️‍⚧️ waving white flag male with stroke and male and female sign
🏳️‍🌈 waving white flag rainbow
🏴‍☠️ waving black flag skull and crossbones
🐈‍⬛ cat black large square
🐕‍🦺 dog safety vest
🐦‍⬛ bird black large square
🐦‍🔥 bird fire
🐻‍❄️ bear face snowflake
👁️‍🗨️ eye left speech bubble
👨‍⚕️ man staff of aesculapius
👨‍⚖️ man scales
👨‍✈️ man airplane
👨‍🌾 man ear of rice
👨‍🍳 man cooking
👨‍🍼 man baby bottle
👨‍🎓 man graduation cap
👨‍🎤 man microphone
👨‍🎨 man artist palette
👨‍🏫 man school
👨‍🏭 man factory
👨‍👦 man boy
👨‍👧 man girl
👨‍💻 man personal computer
👨‍💼 man briefcase
👨‍🔧 man wrench
👨‍🔬 man microscope
👨‍🚀 man rocket
👨‍🚒 man fire engine
👨‍🦯 man probing cane
👨‍🦼 man motorized wheelchair
👨‍🦽 man manual wheelchair
👩‍⚕️ woman staff of aesculapius
👩‍⚖️ woman scales
👩‍✈️ woman airplane
👩‍🌾 woman ear of rice
👩‍🍳 woman cooking
👩‍🍼 woman baby bottle
👩‍🎓 woman graduation cap
👩‍🎤 woman microphone
👩‍🎨 woman artist palette
👩‍🏫 woman school
👩‍🏭 woman factory
👩‍👦 woman boy
👩‍👧 woman girl
👩‍💻 woman personal computer
👩‍💼 woman briefcase
👩‍🔧 woman wrench
👩‍🔬 woman microscope
👩‍🚀 woman rocket
👩‍🚒 woman fire engine
👩‍🦯 woman probing cane
👩‍🦼 woman motorized wheelchair
👩‍🦽 woman manual wheelchair
👮‍♀️ woman police officer
👮‍♂️ man police officer
👯‍♀️ woman woman with bunny ears
👯‍♂️ man woman with bunny ears
👰‍♀️ woman bride with veil
👰‍♂️ man bride with veil
👱‍♀️ woman person with blond hair
👱‍♂️ man person with blond hair
👳‍♀️ woman man with turban
👳‍♂️ man man with turban
👷‍♀️ woman construction worker
👷‍♂️ man construction worker
💁‍♀️ woman information desk person
💁‍♂️ man information desk person
💂‍♀️ woman guardsman
💂‍♂️ man guardsman
💆‍♀️ woman face massage
💆‍♂️ man face massage
💇‍♀️ woman haircut
💇‍♂️ man haircut
🕵️‍♀️ woman sleuth or spy
🕵️‍♂️ man sleuth or spy
😮‍💨 face with open mouth dash symbol
😵‍💫 dizzy face dizzy symbol
😶‍🌫️ face without mouth fog
🙂‍↔️ slightly smiling face left right arrow
🙂‍↕️ slightly smiling face up down arrow
🙅‍♀️ woman face with no good gesture
🙅‍♂️ man face with no good gesture
🙆‍♀️ woman face with ok gesture
🙆‍♂️ man face with ok gesture
🙇‍♀️ woman person bowing deeply
🙇‍♂️ man person bowing deeply
🙋‍♀️ woman happy person raising one hand
🙋‍♂️ man happy person raising one hand
🙍‍♀️ woman person frowning
🙍‍♂️ man person frowning
🙎‍♀️ woman person with pouting face
🙎‍♂️ man person with pouting face
🚣‍♀️ woman rowboat
🚣‍♂️ man rowboat
🚴‍♀️ woman bicyclist
🚴‍♂️ man bicyclist
🚵‍♀️ woman mountain bicyclist
🚵‍♂️ man mountain bicyclist
🚶‍♀️ woman pedestrian
🚶‍♂️ man pedestrian
🚶‍➡️ pedestrian black rightwards arrow
🤦‍♀️ woman face palm
🤦‍♂️ man face palm
🤵‍♀️ woman man in tuxedo
🤵‍♂️ man man in tuxedo
🤷‍♀️ woman shrug
🤷‍♂️ man shrug
🤸‍♀️ woman person doing cartwheel
🤸‍♂️ man person doing cartwheel
🤹‍♀️ woman juggling
🤹‍♂️ man juggling
🤼‍♀️ woman wrestlers
🤼‍♂️ man wrestlers
🤽‍♀️ woman water polo
🤽‍♂️ man water polo
🤾‍♀️ woman handball
🤾‍♂️ man handball
🦸‍♀️ woman superhero
🦸‍♂️ man superhero
🦹‍♀️ woman supervillain
🦹‍♂️ man supervillain
🧍‍♀️ woman standing person
🧍‍♂️ man standing person
🧎‍♀️ woman kneeling person
🧎‍♂️ man kneeling person
🧎‍➡️ kneeling person black rightwards arrow
🧏‍♀️ woman deaf person
🧏‍♂️ man deaf person
🧑‍⚕️ adult staff of aesculapius
🧑‍⚖️ adult scales
🧑‍✈️ adult airplane
🧑‍🌾 adult ear of rice
🧑‍🍳 adult cooking
🧑‍🍼 adult baby bottle
🧑‍🎄 adult christmas tree
🧑‍🎓 adult graduation cap
🧑‍🎤 adult microphone
🧑‍🎨 adult artist palette
🧑‍🏫 adult school
🧑‍🏭 adult factory
🧑‍💻 adult personal computer
🧑‍💼 adult briefcase
🧑‍🔧 adult wrench
🧑‍🔬 adult microscope
🧑‍🚀 adult rocket
🧑‍🚒 adult fire engine
🧑‍🦯 adult probing cane
🧑‍🦼 adult motorized wheelchair
🧑‍🦽 adult manual wheelchair
🧑‍🧒 adult child
🧔‍♀️ woman bearded person
🧔‍♂️ man bearded person
🧖‍♀️ woman person in steamy room
🧖‍♂️ man person in steamy room
🧗‍♀️ woman person climbing
🧗‍♂️ man person climbing
🧘‍♀️ woman person in lotus position
🧘‍♂️ man person in lotus position
🧙‍♀️ woman mage
🧙‍♂️ man mage
🧚‍♀️ woman fairy
🧚‍♂️ man fairy
🧛‍♀️ woman vampire
🧛‍♂️ man vampire
🧜‍♀️ woman merperson
🧜‍♂️ man merperson
🧝‍♀️ woman elf
🧝‍♂️ man elf
🧞‍♀️ woman genie
🧞‍♂️ man genie
🧟‍♀️ woman zombie
🧟‍♂️ man zombie
🇦🇨 flag ascension island ac
🇦🇩 flag andorra ad
🇦🇪 flag united arab emirates ae
🇦🇫 flag afghanistan af
🇦🇬 flag antigua & barbuda ag
🇦🇮 flag anguilla ai
🇦🇱 flag albania al
🇦🇲 flag armenia am
🇦🇴 flag angola ao
🇦🇶 flag antarctica aq
🇦🇷 flag argentina ar
🇦🇸 flag american samoa as
🇦🇹 flag austria at
🇦🇺 flag australia au
🇦🇼 flag aruba aw
🇦🇽 flag åland islands ax
🇦🇿 flag azerbaijan az
🇧🇦 flag bosnia & herzegovina ba
🇧🇧 flag barbados bb
🇧🇩 flag bangladesh bd
🇧🇪 flag belgium be
🇧🇫 flag burkina faso bf
🇧🇬 flag bulgaria bg
🇧🇭 flag bahrain bh
🇧🇮 flag burundi bi
🇧🇯 flag benin bj
🇧🇱 flag st. barthélemy bl
🇧🇲 flag bermuda bm
🇧🇳 flag brunei bn
🇧🇴 flag bolivia bo
🇧🇶 flag caribbean netherlands bq
🇧🇷 flag brazil br
🇧🇸 flag bahamas bs
🇧🇹 flag bhutan bt
🇧🇻 flag bouvet island bv
🇧🇼 flag botswana bw
🇧🇾 flag belarus by
🇧🇿 flag belize bz
🇨🇦 flag canada ca
🇨🇨 flag cocos (keeling) islands cc
🇨🇩 flag congo - kinshasa cd
🇨🇫 flag central african republic cf
🇨🇬 flag congo - brazzaville cg
🇨🇭 flag switzerland ch
🇨🇮 flag côte d’ivoire ci
🇨🇰 flag cook islands ck
🇨🇱 flag chile cl
🇨🇲 flag cameroon cm
🇨🇳 flag china cn
🇨🇴 flag colombia co
🇨🇵 flag clipperton island cp
🇨🇶 flag sark cq
🇨🇷 flag costa rica cr
🇨🇺 flag cuba cu
🇨🇻 flag cape verde cv
🇨🇼 flag curaçao cw
🇨🇽 flag christmas island cx
🇨🇾 flag cyprus cy
🇨🇿 flag czechia cz
🇩🇪 flag germany de
🇩🇬 flag diego garcia dg
🇩🇯 flag djibouti dj
🇩🇰 flag denmark dk
🇩🇲 flag dominica dm
🇩🇴 flag dominican republic do
🇩🇿 flag algeria dz
🇪🇦 flag ceuta & melilla ea
🇪🇨 flag ecuador ec
🇪🇪 flag estonia ee
🇪🇬 flag egypt eg
🇪🇭 flag western sahara eh
🇪🇷 flag eritrea er
🇪🇸 flag spain es
🇪🇹 flag ethiopia et
🇪🇺 flag european union eu
🇫🇮 flag finland fi
🇫🇯 flag fiji fj
🇫🇰 flag falkland islands fk
🇫🇲 flag micronesia fm
🇫🇴 flag faroe islands fo
🇫🇷 flag france fr
🇬🇦 flag gabon ga
🇬🇧 flag united kingdom gb
🇬🇩 flag grenada gd
🇬🇪 flag georgia ge
🇬🇫 flag french guiana gf
🇬🇬 flag guernsey gg
🇬🇭 flag ghana gh
🇬🇮 flag gibraltar gi
🇬🇱 flag greenland gl
🇬🇲 flag gambia gm
🇬🇳 flag guinea gn
🇬🇵 flag guadeloupe gp
🇬🇶 flag equatorial guinea gq
🇬🇷 flag greece gr
🇬🇸 flag south georgia & south sandwich islands gs
🇬🇹 flag guatemala gt
🇬🇺 flag guam gu
🇬🇼 flag guinea-bissau gw
🇬🇾 flag guyana gy
🇭🇰 flag hong kong sar china hk
🇭🇲 flag heard & mcdonald islands hm
🇭🇳 flag honduras hn
🇭🇷 flag croatia hr
🇭🇹 flag haiti ht
🇭🇺 flag hungary hu
🇮🇨 flag canary islands ic
🇮🇩 flag indonesia id
🇮🇪 flag ireland ie
🇮🇱 flag israel il
🇮🇲 flag isle of man im
🇮🇳 flag india in
🇮🇴 flag british indian ocean territory io
🇮🇶 flag iraq iq
🇮🇷 flag iran ir
🇮🇸 flag iceland is
🇮🇹 flag italy it
🇯🇪 flag jersey je
🇯🇲 flag jamaica jm
🇯🇴 flag jordan jo
🇯🇵 flag japan jp
🇰🇪 flag kenya ke
🇰🇬 flag kyrgyzstan kg
🇰🇭 flag cambodia kh
🇰🇮 flag kiribati ki
🇰🇲 flag comoros km
🇰🇳 flag st. kitts & nevis kn
🇰🇵 flag north korea kp
🇰🇷 flag south korea kr
🇰🇼 flag kuwait kw
🇰🇾 flag cayman islands ky
🇰🇿 flag kazakhstan kz
🇱🇦 flag laos la
🇱🇧 flag lebanon lb
🇱🇨 flag st. lucia lc
🇱🇮 flag liechtenstein li
🇱🇰 flag sri lanka lk
🇱🇷 flag liberia lr
🇱🇸 flag lesotho ls
🇱🇹 flag lithuania lt
🇱🇺 flag luxembourg lu
🇱🇻 flag latvia lv
🇱🇾 flag libya ly
🇲🇦 flag morocco ma
🇲🇨 flag monaco mc
🇲🇩 flag moldova md
🇲🇪 flag montenegro me
🇲🇫 flag st. martin mf
🇲🇬 flag madagascar mg
🇲🇭 flag marshall islands mh
🇲🇰 flag north macedonia mk
🇲🇱 flag mali ml
🇲🇲 flag myanmar (burma) mm
🇲🇳 flag mongolia mn
🇲🇴 flag macao sar china mo
🇲🇵 flag northern mariana islands mp
🇲🇶 flag martinique mq
🇲🇷 flag mauritania mr
🇲🇸 flag montserrat ms
🇲🇹 flag malta mt
🇲🇺 flag mauritius mu
🇲🇻 flag maldives mv
🇲🇼 flag malawi mw
🇲🇽 flag mexico mx
🇲🇾 flag malaysia my
🇲🇿 flag mozambique mz
🇳🇦 flag namibia na
🇳🇨 flag new caledonia nc
🇳🇪 flag niger ne
🇳🇫 flag norfolk island nf
🇳🇬 flag nigeria ng
🇳🇮 flag nicaragua ni
🇳🇱 flag netherlands nl
🇳🇴 flag norway no
🇳🇵 flag nepal np
🇳🇷 flag nauru nr
🇳🇺 flag niue nu
🇳🇿 flag new zealand nz
🇴🇲 flag oman om
🇵🇦 flag panama pa
🇵🇪 flag peru pe
🇵🇫 flag french polynesia pf
🇵🇬 flag papua new guinea pg
🇵🇭 flag philippines ph
🇵🇰 flag pakistan pk
🇵🇱 flag poland pl
🇵🇲 flag st. pierre & miquelon pm
🇵🇳 flag pitcairn islands pn
🇵🇷 flag puerto rico pr
🇵🇸 flag palestinian territories ps
🇵🇹 flag portugal pt
🇵🇼 flag palau pw
🇵🇾 flag paraguay py
🇶🇦 flag qatar qa
🇷🇪 flag réunion re
🇷🇴 flag romania ro
🇷🇸 flag serbia rs
🇷🇺 flag russia ru
🇷🇼 flag rwanda rw
🇸🇦 flag saudi arabia sa
🇸🇧 flag solomon islands sb
🇸🇨 flag seychelles sc
🇸🇩 flag sudan sd
🇸🇪 flag sweden se
🇸🇬 flag singapore sg
🇸🇭 flag st. helena sh
🇸🇮 flag slovenia si
🇸🇯 flag svalbard & jan mayen sj
🇸🇰 flag slovakia sk
🇸🇱 flag sierra leone sl
🇸🇲 flag san marino sm
🇸🇳 flag senegal sn
🇸🇴 flag somalia so
🇸🇷 flag suriname sr
🇸🇸 flag south sudan ss
🇸🇹 flag são tomé & príncipe st
🇸🇻 flag el salvador sv
🇸🇽 flag sint maarten sx
🇸🇾 flag syria sy
🇸🇿 flag eswatini sz
🇹🇦 flag tristan da cunha ta
🇹🇨 flag turks & caicos islands tc
🇹🇩 flag chad td
🇹🇫 flag french southern territories tf
🇹🇬 flag togo tg
🇹🇭 flag thailand th
🇹🇯 flag tajikistan tj
🇹🇰 flag tokelau tk
🇹🇱 flag timor-leste tl
🇹🇲 flag turkmenistan tm
🇹🇳 flag tunisia tn
🇹🇴 flag tonga to
🇹🇷 flag türkiye tr
🇹🇹 flag trinidad & tobago tt
🇹🇻 flag tuvalu tv
🇹🇼 flag taiwan tw
🇹🇿 flag tanzania tz
🇺🇦 flag ukraine ua
🇺🇬 flag uganda ug
🇺🇲 flag u.s. outlying islands um
🇺🇳 flag united nations un
🇺🇸 flag united states us
🇺🇾 flag uruguay uy
🇺🇿 flag uzbekistan uz
🇻🇦 flag vatican city va
🇻🇨 flag st. vincent & grenadines vc
🇻🇪 flag venezuela ve
🇻🇬 flag british virgin islands vg
🇻🇮 flag u.s. virgin islands vi
🇻🇳 flag vietnam vn
🇻🇺 flag vanuatu vu
🇼🇫 flag wallis & futuna wf
🇼🇸 flag samoa ws
🇽🇰 flag kosovo xk
🇾🇪 flag yemen ye
🇾🇹 flag mayotte yt
🇿🇦 flag south africa za
🇿🇲 flag zambia zm
🇿🇼 flag zimbabwe zw
🏴󠁧󠁢󠁥󠁮󠁧󠁿 flag england
🏴󠁧󠁢󠁳󠁣󠁴󠁿 flag scotland
🏴󠁧󠁢󠁷󠁬󠁳󠁿 flag wales
#️⃣ keycap number hash
*️⃣ keycap asterisk star
0️⃣ keycap 0
1️⃣ keycap 1
2️⃣ keycap 2
3️⃣ keycap 3
4️⃣ keycap 4
5️⃣ keycap 5
6️⃣ keycap 6
7️⃣ keycap 7
8️⃣ keycap 8
9️⃣ keycap 9
`.trim().split('\n').map(l => {
  const at = l.indexOf(' '), [title, more = ''] = l.slice(at + 1).split('|');
  return {e: l.slice(0, at), title, words: `${title} ${more}`.split(/[\s-]+/).filter(Boolean)};
});
const emojiButton = x => `<button type="button" aria-label="${x.e} ${esc(x.title)}" title="${esc(x.title)}">${x.e}</button>`;
// Drawn a few hundred at a time, more as the grid scrolls: all at once
// takes a second and a half
let emojiList = [], emojiShown = 0;
function moreEmoji() {
  const next = emojiList.slice(emojiShown, emojiShown + 240);
  emojiShown += next.length;
  if (next.length) $('emoji-grid').insertAdjacentHTML('beforeend', next.map(emojiButton).join(''));
}
// For a textarea, the emoji goes into it; for a function (a reaction), to it
let emojiFor = null, emojiAt = null;
const QUICK = ['👍', '❤️', '😂', '😮', '😢', '🙏'];
function emojiPicker(ta, button) {
  let pop = $('emoji-pop');
  if (!pop) {
    pop = document.createElement('div');
    pop.id = 'emoji-pop';
    pop.className = 'emoji-pop';
    pop.setAttribute('role', 'dialog');
    pop.setAttribute('aria-label', 'Emoji');
    pop.innerHTML = `<div class="quick" id="emoji-quick">${QUICK.map(e => `<button type="button" aria-label="${e}">${e}</button>`).join('')}</div><label class="search">${icon('search')}<input type="search" id="emoji-q" placeholder="Search emoji" aria-label="Search emoji" autocomplete="off" spellcheck="false"></label><div class="emoji-grid" id="emoji-grid"></div>`;
    document.body.append(pop);
    // The text keeps its place while choosing; only the search takes the focus
    pop.onmousedown = e => { if (e.target.id !== 'emoji-q') e.preventDefault(); };
    const q = $('emoji-q');
    q.oninput = () => showEmoji(q.value);
    $('emoji-grid').onscroll = () => { const g = $('emoji-grid'); if (g.scrollTop + g.clientHeight > g.scrollHeight - 160) moreEmoji(); };
    q.onkeydown = e => {
      const first = $('emoji-grid').querySelector('button');
      if (e.key === 'Enter') { e.preventDefault(); first?.click(); }
      else if (e.key === 'ArrowDown' && first) { e.preventDefault(); first.focus(); }
    };
    pop.onclick = e => {
      const b = e.target.closest('button');
      if (!b || !emojiFor) return;
      const pick = emojiFor;
      if (typeof pick === 'function') { closeEmoji(false); pick(b.textContent); return; }
      insertText(pick, b.textContent);
      closeEmoji();
    };
    pop.onkeydown = e => { if (e.key === 'Escape') { e.stopPropagation(); closeEmoji(); } };
    document.addEventListener('pointerdown', e => { if (!pop.hidden && !pop.contains(e.target) && !e.target.closest('[data-fmt="emoji"], [data-react]')) closeEmoji(false); });
    if ($('link-pop')) $('link-pop').hidden = true;
    pop.hidden = true;
  }
  if (!pop.hidden && emojiAt === button) return closeEmoji(typeof ta !== 'function');
  emojiFor = ta;
  emojiAt = button;
  $('emoji-quick').hidden = typeof ta !== 'function';
  $('emoji-q').value = '';
  showEmoji('');
  pop.hidden = false;
  const r = button.getBoundingClientRect(), w = pop.offsetWidth, h = pop.offsetHeight;
  pop.style.left = `${Math.max(8, Math.min(innerWidth - w - 8, r.left))}px`;
  pop.style.top = `${r.bottom + 4 + h > innerHeight - 8 ? Math.max(8, r.top - h - 4) : r.bottom + 4}px`;
  // With a mouse, type to search at once; on a phone the keyboard waits for a tap
  if (matchMedia('(pointer: fine)').matches) $('emoji-q').focus();
}
// Every word typed must start one of the emoji's words
function showEmoji(query) {
  const want = query.toLowerCase().split(/[\s-]+/).filter(Boolean);
  emojiList = want.length ? EMOJI.filter(x => want.every(w => x.words.some(word => word.startsWith(w)))) : EMOJI;
  emojiShown = 0;
  $('emoji-grid').innerHTML = emojiList.length ? '' : '<p class="none">No emoji found.</p>';
  $('emoji-grid').scrollTop = 0;
  moreEmoji();
}
function closeEmoji(focus = true) {
  if ($('emoji-pop')) $('emoji-pop').hidden = true;
  if (emojiFor && focus) (typeof emojiFor === 'function' ? emojiAt : emojiFor).focus();
  emojiFor = emojiAt = null;
}

// ---------- The signature ----------
// It's kept with the inbox's state, so every device has it, and added to
// new messages and replies after a "-- " line, where it can still be changed.
function addSignature(ta) {
  if (!S.signature || hasSig(ta.value)) return;
  const v = ta.value.replace(/\r\n?/g, '\n');
  const fwd = v.search(/\n-{5,} Forwarded message -{5,}/);
  const head = (fwd >= 0 ? v.slice(0, fwd) : v).replace(/\s+$/, '');
  const tail = fwd >= 0 ? '\n' + v.slice(fwd) : '';
  ta.value = `${head}\n\n-- \n${S.signature}${tail}`;
  ta.setSelectionRange(head.length, head.length);
}
// After the signature changed: the message being written gets the new one
function swapSignature(ta) {
  const v = ta.value.replace(/\r\n?/g, '\n');
  if (!hasSig(v)) {
    if (!S.signature) return;
    const fwd = v.search(/\n-{5,} Forwarded message -{5,}/);
    const head = (fwd >= 0 ? v.slice(0, fwd) : v).replace(/\s+$/, '');
    return putText(ta, head.length, fwd >= 0 ? fwd : v.length, `\n\n-- \n${S.signature}${fwd >= 0 ? '\n' : ''}`, 0);
  }
  const m = SIG_RE.exec(v);
  const start = m.index + m[1].length;
  putText(ta, start, start + m[0].length - m[1].length, S.signature ? `-- \n${S.signature}` : '', 0);
}

function openSignature(ta) {
  closeEmoji();
  let back = $('sig-back');
  if (!back) {
    back = document.createElement('div');
    back.id = 'sig-back';
    back.className = 'sheet-back';
    back.innerHTML = `<form class="sheet" role="dialog" aria-modal="true" aria-labelledby="sig-h">
      <h2 id="sig-h">Your signature</h2>
      <p>Added to the end of every new message and reply, after a “-- ” line, on all your devices. You can still change it in each message.</p>
      ${fmtBar(false)}<textarea id="sig-text" aria-label="Signature" maxlength="2000" placeholder="Ana Puig&#10;hola@galetaire"></textarea>
      <div class="row"><span class="result" id="sig-result"></span><button type="button" class="plain" id="sig-cancel">Cancel</button><button class="act" id="sig-save">Save</button></div></form>`;
    document.body.append(back);
    wireFmt(back.querySelector('.fmt'), $('sig-text'));
    const close = () => { back.hidden = true; closeEmoji(); const t = back.for; back.for = null; if (t && !t.hidden) t.focus(); backToSettings(back); };
    $('sig-cancel').onclick = close;
    back.onmousedown = e => { if (e.target === back) close(); };
    back.onkeydown = e => { if (e.key === 'Escape' && !$('emoji-pop')?.contains(e.target)) { e.preventDefault(); close(); } };
    back.querySelector('form').onsubmit = async e => {
      e.preventDefault();
      $('sig-save').disabled = true;
      $('sig-result').textContent = 'Saving…';
      try {
        S = await api('PUT', 'api/inbox/signature', {signature: $('sig-text').value});
        const t = back.for;
        close();
        if (t) swapSignature(t);
        toast(S.signature ? 'Signature saved.' : 'Signature removed.');
      } catch (err) { $('sig-result').innerHTML = `<span class="bad">${esc(err.message)}</span>`; }
      $('sig-save').disabled = false;
    };
  }
  back.for = ta || null;
  $('sig-text').value = S.signature || '';
  $('sig-result').textContent = '';
  back.hidden = false;
  $('sig-text').focus();
}

// Signature and Picture live in Settings, whose links open them here
// (./#signature, ./#picture) on their own; closing goes back to Settings
function openFromSettings() {
  // The Windows app's tray and notifications, when another page was showing
  const go = /^#(write|open=([0-9a-f]{64}))$/.exec(location.hash);
  if (go) { history.replaceState(null, '', location.pathname); window.onaGo(go[2] ? 'open' : 'write', go[2]); return; }
  // A write window of the new page's, asking for Settings, after this one
  // was chosen again
  if (location.hash === '#settings') return location.replace('setup');
  const open = {'#signature': openSignature, '#picture': openPicture}[location.hash];
  if (!open) return;
  // Alone, the address forgets it, so a reload shows the inbox; in the frame it stays
  if (!EMBED) history.replaceState(null, '', location.pathname);
  open();
  const back = $(open === openSignature ? 'sig-back' : 'pic-back');
  back.classList.add('solo');
  if (EMBED) fitFrame(back);
}
// Tells the Settings page how tall the editor is, so its frame fits it (with
// the emoji picker, which may reach past the editor, while it's open)
function fitFrame(back) {
  let was = 0;
  const tell = () => {
    const pop = $('emoji-pop');
    const h = Math.ceil(Math.max(document.body.scrollHeight, pop && !pop.hidden ? pop.getBoundingClientRect().bottom + 8 : 0));
    if (h !== was) { was = h; parent.postMessage({onaFrame: h}, location.origin); }
  };
  new ResizeObserver(tell).observe(back);
  setInterval(tell, 300);
  tell();
}
function backToSettings(back) {
  if (!back.classList.contains('solo')) return;
  // In the Settings page's frame it stays: there is nowhere to go back to
  if (EMBED) { back.hidden = false; back.querySelector('.result').textContent = ''; return; }
  // Back to the Settings page it came from, so Back doesn't return here (the
  // pages send no referrer, so the history says whether there is one)
  if (history.length > 1) history.back();
  else location.replace('setup');
}

// ---------- your picture ----------
// It goes in your _nostr record as pic=<address>. Ona stores it on your relay
// (or on your Blossom servers, from the phone) and shows the exact text to
// add; it doesn't change the record. Made square and small here first, which
// also leaves out what the camera wrote into the file (where, when, which phone).
// Not secret: the ordinary clipboard. Over plain http (the Umbrel at
// umbrel.local) the page may not use it, so a hidden text box is copied.
async function copyText(text) {
  try { await navigator.clipboard.writeText(text); return; } catch (e) {}
  const area = document.createElement('textarea');
  area.value = text;
  area.setAttribute('readonly', '');
  area.style.cssText = 'position: fixed; top: 0; left: 0; opacity: 0';
  document.body.append(area);
  const was = document.activeElement;
  area.select();
  const ok = document.execCommand('copy');
  area.remove();
  was?.focus?.();
  if (!ok) throw new Error('not copied');
}
async function squarePicture(file) {
  const img = await createImageBitmap(file);
  const side = Math.min(img.width, img.height), size = Math.min(256, side);
  const c = document.createElement('canvas');
  c.width = c.height = size;
  c.getContext('2d').drawImage(img, (img.width - side) / 2, (img.height - side) / 2, side, side, 0, 0, size, size);
  img.close?.();
  for (const [type, q] of [['image/webp', .85], ['image/jpeg', .85], ['image/jpeg', .6]]) {
    const b = await new Promise(r => c.toBlob(r, type, q));
    if (b && b.type === type && b.size <= 250 * 1024) return b;
  }
  throw new Error("That picture didn't fit in 256 KB. Try another.");
}
function openPicture() {
  closeEmoji();
  let back = $('pic-back');
  if (!back) {
    back = document.createElement('div');
    back.id = 'pic-back';
    back.className = 'sheet-back';
    back.innerHTML = `<form class="sheet" role="dialog" aria-modal="true" aria-labelledby="pic-h">
      <h2 id="pic-h">Your picture</h2>
      <p>People who know you see it next to your name, instead of your first letter. It lives in your _nostr record, as pic= and an address.</p>
      <div class="pic-now"><span id="pic-av"></span><p id="pic-state"></p></div>
      <input type="file" id="pic-file" accept="image/png,image/jpeg,image/webp,image/gif" hidden>
      <div id="pic-out"></div>
      <div class="row"><span class="result" id="pic-result"></span><button type="button" class="plain" id="pic-cancel">Close</button><button type="button" class="act" id="pic-choose">Choose a picture</button></div></form>`;
    document.body.append(back);
    const close = () => { back.hidden = true; backToSettings(back); };
    $('pic-cancel').onclick = close;
    back.onmousedown = e => { if (e.target === back) close(); };
    back.onkeydown = e => { if (e.key === 'Escape') { e.preventDefault(); close(); } };
    back.querySelector('form').onsubmit = e => e.preventDefault();
    $('pic-choose').onclick = () => $('pic-file').click();
    $('pic-file').onchange = async () => {
      const file = $('pic-file').files[0];
      $('pic-file').value = '';
      if (!file) return;
      $('pic-choose').disabled = true;
      $('pic-result').textContent = 'Uploading…';
      try {
        const blob = await squarePicture(file);
        const res = await fetch('api/inbox/picture', {method: 'POST', cache: 'no-store', headers: {'X-Ona': '1', 'Content-Type': blob.type}, body: blob});
        let data = {};
        try { data = await res.json(); } catch (e) {}
        if (!res.ok) throw new Error(data.error || `Error ${res.status}`);
        $('pic-result').textContent = '';
        $('pic-out').innerHTML = `<p class="small">Uploaded. Add this at the end of your _nostr record${data.record ? `, <b>${esc(data.record)}</b>` : ''}, with its “;” and no spaces. If the record already has a <b>pic=</b>, take the old one out first:</p>
          <div class="pic-field"><code id="pic-text">${esc(data.field)}</code><button type="button" class="plain" id="pic-copy">Copy</button></div>
          <p class="muted small">Ona reads records again every day, so people see it within a day of the change. A record on the Handshake chain itself takes about 6 hours to change.</p>`;
        $('pic-copy').onclick = async () => {
          try { await copyText(data.field); toast('Copied.'); }
          catch (e) { getSelection().selectAllChildren($('pic-text')); toast("Couldn't copy it: it's selected, so copy it yourself."); }
        };
      } catch (err) { $('pic-result').innerHTML = `<span class="bad">${esc(err.message)}</span>`; }
      $('pic-choose').disabled = false;
    };
  }
  const id = S.avatars?.[S.pubkey];
  $('pic-av').innerHTML = avatar(S.pubkey);
  // Still loading: shown here too once it's in
  pictureLinks.get(id)?.then?.(() => { if (!back.hidden) $('pic-av').innerHTML = avatar(S.pubkey); });
  $('pic-state').textContent = id ? 'This is the picture in your record.'
    : S.picture ? "Your record has a picture. Ona is still fetching it, or it didn't load: the address check in Settings says why."
    : "Your record has no picture yet, so people see your first letter.";
  $('pic-out').innerHTML = '';
  $('pic-result').textContent = '';
  back.hidden = false;
  $('pic-choose').focus();
}

// ---------- custom emoji ----------
// NIP-30: ":name:" with a picture. Ona fetches the pictures (emoji.go), only
// for people you know, when the mail arrives; the page gets them from Ona by
// id, never from where they're hosted. Until one is here, ":name:" stays text.
const pictureLinks = new Map(); // id -> a blob link, or the promise of one
function emojiPic(id) {
  const v = pictureLinks.get(id);
  if (typeof v === 'string') return v;
  if (!v) pictureLinks.set(id, (async () => {
    const res = await fetch(`api/inbox/emoji/${encodeURIComponent(id)}`, {headers: {'X-Ona': '1'}, cache: 'no-store'});
    if (!res.ok) throw new Error(`Error ${res.status}`);
    pictureLinks.set(id, URL.createObjectURL(await res.blob()));
    render();
  })().catch(() => setTimeout(() => pictureLinks.delete(id), 60000)));
  return '';
}
function emojiImg(name, id) {
  const src = emojiPic(id);
  return src ? `<img class="emo" src="${src}" alt=":${esc(name)}:" title=":${esc(name)}:">` : '';
}
// Each :name: in a message's text with a picture here, outside code
function withEmoji(html, emoji) {
  if (!emoji) return html;
  let code = 0;
  return html.split(/(<[^>]*>)/).map(part => {
    if (part.startsWith('<')) {
      if (/^<(code|pre)\b/i.test(part)) code++;
      else if (/^<\/(code|pre)>/i.test(part)) code = Math.max(0, code - 1);
      return part;
    }
    return code ? part : part.replace(/:([A-Za-z0-9_-]+):/g, (all, name) => (Object.hasOwn(emoji, name) && emojiImg(name, emoji[name])) || all);
  }).join('');
}

// ---------- reactions ----------
// NIP-25 reactions, sealed and wrapped for the people in the conversation
// like the mail (reactions.go): one per person per message, the newest.
// Choosing yours again takes it back. "+" is a like; a custom emoji shows
// its picture once Ona has it, and its :name: until then.
const reactionFace = e => e === '+' ? '👍' : e === '-' ? '👎' : e;
const reactButton = m => `<button type="button" class="icon-btn" data-react="${esc(m.id)}" aria-label="React" title="React">${icon('react')}</button>`;
// The button to add one comes after them, unless the page has it elsewhere
function reactionsOf(m, canReact, button = canReact) {
  const groups = new Map();
  for (const r of S.reactions || []) {
    if (r.target !== m.id) continue;
    const face = reactionFace(r.emoji), picture = r.picture || '';
    const key = `${face}|${picture}`;
    if (!groups.has(key)) groups.set(key, {face, picture, who: []});
    groups.get(key).who.push(r.from);
  }
  if (!groups.size && !button) return '';
  const chips = [...groups.values()].map(({face, picture, who}) => {
    const on = who.includes(S.pubkey);
    const names = who.map(k => k === S.pubkey ? 'You' : nameOf(k)).join(', ');
    const label = `${names}: ${face}`;
    const custom = /^:[\w-]+:$/.test(face);
    const shownFace = (custom && picture && emojiImg(face.slice(1, -1), picture)) || (custom ? `<span class="code">${esc(face)}</span>` : esc(face));
    const inner = `${shownFace}${who.length > 1 ? `<span class="n">${who.length}</span>` : ''}`;
    return canReact
      ? `<button type="button" class="chip${on ? ' on' : ''}" data-target="${esc(m.id)}" data-emoji="${esc(face)}" data-picture="${esc(picture)}" title="${esc(label)}${on ? ' (choose it again to take yours back)' : ''}" aria-label="${esc(label)}${on ? ', yours: take it back' : ''}" aria-pressed="${on}">${inner}</button>`
      : `<span class="chip${on ? ' on' : ''}" title="${esc(label)}" aria-label="${esc(label)}">${inner}</span>`;
  }).join('');
  return `<div class="reactions">${chips}${button ? reactButton(m) : ''}</div>`;
}
function wireReactions(box) {
  for (const b of box.querySelectorAll('[data-react]')) b.onclick = () => emojiPicker(e => react(b.dataset.react, e), b);
  for (const b of box.querySelectorAll('button.chip')) b.onclick = () => react(b.dataset.target, b.dataset.emoji, b.dataset.picture);
}
// Shown at once; put back if it can't be sent. Your own again takes it back.
async function react(target, emoji, picture = '') {
  if (!S.address) return toast('Add your address first: Ona sends only from your Handshake name.');
  const before = S.reactions || [];
  const mine = before.find(r => r.target === target && r.from === S.pubkey);
  if (mine && reactionFace(mine.emoji) === emoji && (mine.picture || '') === picture) emoji = picture = '';
  if (!emoji && !mine) return;
  S.reactions = [...before.filter(r => r !== mine), ...emoji ? [{id: '', from: S.pubkey, target, emoji, picture, createdAt: Math.floor(Date.now() / 1000)}] : []];
  render();
  try {
    const r = await api('POST', 'api/inbox/react', {target, emoji, picture});
    const failed = r.deliveries.filter(d => d.label !== 'your copy' && !d.results.some(x => x.ok));
    if (failed.length) toast(`Your reaction didn't reach ${failed.map(d => d.label).join(', ')}.`);
  } catch (e) {
    S.reactions = before;
    toast(e.message);
  }
  try { S = await api('GET', 'api/inbox'); } catch {}
  render();
}

// ---------- marks, blocking, accepting ----------

function putMarks({ids, change}) {
  for (const id of ids) {
    const m = {...S.marks[id]};
    if (change.folder === 'inbox') { delete m.folder; delete m.at; delete m.box; }
    else if (change.folder) { m.folder = isBox(change.folder) ? 'archive' : change.folder; if (isBox(change.folder)) m.box = change.folder.slice(4); else delete m.box; }
    if ('read' in change) m.read = change.read;
    if ('starred' in change) m.starred = change.starred;
    if ('pinned' in change) m.pinned = change.pinned;
    S.marks[id] = m;
  }
}
// The changes still on their way to the server. A state that arrives
// meanwhile doesn't have them yet: they're made again on it.
const marksOut = new Set();
const keepMarks = () => { if (S.marks) for (const out of marksOut) putMarks(out); };
const MARKS_AT_ONCE = 2000; // messages in one request, which the server limits
// Changes marks at once on the page, then on the server
async function setMarks(list, change, redraw = true) {
  const out = {ids: list.map(m => m.id), change};
  const before = Object.fromEntries(out.ids.map(id => [id, S.marks[id]]));
  marksOut.add(out);
  putMarks(out);
  if (redraw) render();
  const body = isBox(change.folder) ? {...change, folder: 'archive', box: change.folder.slice(4)} : change;
  let done = 0;
  try {
    for (; done < out.ids.length; done += MARKS_AT_ONCE) S = await api('POST', 'api/inbox/marks', {ids: out.ids.slice(done, done + MARKS_AT_ONCE), ...body});
  } catch (e) { for (const id of out.ids.slice(done)) before[id] ? S.marks[id] = before[id] : delete S.marks[id]; toast(e.message); }
  marksOut.delete(out);
  keepMarks();
  render();
}

const pinnedIn = list => list.filter(m => mk(m).pinned);

const lastReceived = list => list.filter(fromOthers).at(-1);

// Blocks senders: their mail goes to Trash, now and later. Undo unblocks
// them and puts each message back where it was.
async function block(keys) {
  const names = keys.map(nameOf).join(', ');
  if (!confirm(`Block ${names}? Their mail goes to Trash, now and from now on, and Trash deletes it after 30 days.`)) return;
  const was = S.messages.filter(m => keys.includes(m.from)).map(m => [m, mk(m).folder || 'inbox']);
  try { S = await api('POST', 'api/inbox/block', {keys, block: true}); } catch (e) { return toast(e.message); }
  closeThread();
  toast(`Blocked ${names}.`, async () => {
    try { S = await api('POST', 'api/inbox/block', {keys, block: false}); } catch (e) { return toast(e.message); }
    const back = new Map();
    for (const [m, f] of was) back.set(f, [...(back.get(f) || []), m]);
    for (const [f, list] of back) await setMarks(list, {folder: f});
  });
}
// Forgets someone: their conversations (group ones too) go to Trash, and Ona
// forgets their name, your alias for them and that you accepted them, so
// they leave People. Undo
// puts it all back, naming them again from their record.
async function forget(p) {
  const convs = threads().filter(t => t.people.includes(p.key) && t.messages.some(m => !forgot(p.key, m)));
  const live = convs.filter(t => t.messages.some(m => !['trash', 'deleted'].includes(mk(m).folder)));
  const groups = live.filter(t => t.people.filter(k => k !== S.pubkey).length > 1).length;
  const what = !live.length ? '' : ` ${live.length === 1 ? 'Your conversation' : `Your ${live.length} conversations`} with them${groups ? ` (${groups === live.length ? (groups === 1 ? 'with other people in it too' : 'all with other people in them too') : `${groups} with other people in them too`})` : ''} ${live.length === 1 ? 'goes' : 'go'} to Trash, which deletes ${live.length === 1 ? 'it' : 'them'} after 30 days.`;
  if (!confirm(`Forget ${p.name}?${what} Ona forgets their name, your alias for them and that you accepted them, on all your devices. If they write again, their mail waits in Requests.`)) return;
  const list = live.flatMap(t => t.messages).filter(m => !['trash', 'deleted'].includes(mk(m).folder));
  const was = list.map(m => [m, mk(m).folder || 'inbox']);
  const name = S.contacts?.[p.key], alias = aliasOf(p.key), accepted = !!S.accepted?.[p.key];
  try { S = await api('POST', 'api/inbox/forget', {keys: [p.key], ids: list.map(m => m.id), forget: true}); } catch (e) { return toast(e.message); }
  closeThread();
  render();
  toast(`Forgot ${p.name}.`, async () => {
    try {
      S = await api('POST', 'api/inbox/forget', {keys: [p.key], forget: false});
      const back = new Map();
      for (const [m, f] of was) back.set(f, [...(back.get(f) || []), m]);
      for (const [f, l] of back) await setMarks(l, {folder: f});
      if (accepted) S = await api('POST', 'api/inbox/accept', {keys: [p.key], accept: true});
      if (alias) S = await api('PUT', 'api/inbox/alias', {pubkey: p.key, alias});
      if (name) S = await api('POST', 'api/inbox/contacts', {pubkey: p.key, address: name});
    } catch (e) { toast(e.message); }
    render();
  });
}
async function unblock(keys) {
  try { S = await api('POST', 'api/inbox/block', {keys, block: false}); render(); toast(`Unblocked ${keys.map(nameOf).join(', ')}. Their new mail arrives as before.`); }
  catch (e) { toast(e.message); }
}

// Checks the senders' names again; their mail leaves Unverified once one is confirmed
async function recheck(keys) {
  if (!keys.length) return;
  try {
    S = await api('POST', 'api/inbox/recheck', {keys});
    render();
    toast(keys.length > 1 ? 'Checking their names again…' : `Checking ${nameOf(keys[0])}'s name again…`);
    setTimeout(async () => { try { S = await api('GET', 'api/inbox'); render(); } catch {} }, 2500);
  } catch (e) { toast(e.message); }
}

// Accepts everyone who wrote in t: their mail moves to the Inbox, now and later
async function accept(t) {
  const keys = strangers(t);
  if (!keys.length) return;
  const set = async on => {
    for (const k of keys) on ? (S.known[k] = true) : delete S.known[k];
    render();
    try { S = await api('POST', 'api/inbox/accept', {keys, accept: on}); } catch (e) { toast(e.message); }
    render();
  };
  S.known ||= {};
  await set(true);
  toast(`Accepted ${keys.map(nameOf).join(', ')}. Their mail now goes to your Inbox.`, () => set(false));
}
// ---------- folders in Archive ----------
// One sheet for naming a folder and for picking where to move: Archive and
// your folders, or a new one made there and then. done gets the place.
function boxSheet({heading, name = '', button, pick, here = '', done}) {
  closeEmoji();
  $('box-back')?.remove();
  const back = document.createElement('div');
  back.id = 'box-back';
  back.className = 'sheet-back';
  const places = pick ? archives().filter(f => f !== here) : [];
  back.innerHTML = `<form class="sheet" role="dialog" aria-modal="true" aria-labelledby="box-h">
    <h2 id="box-h">${esc(heading)}</h2>
    ${places.length ? `<div class="dests">${places.map(f => `<button type="button" class="dest${isBox(f) ? ' box' : ''}" data-place="${esc(f)}">${icon(isBox(f) ? 'folder' : 'archive')}<span>${esc(folderTitle(f))}</span></button>`).join('')}</div>` : ''}
    <input class="name" id="box-name" maxlength="60" autocomplete="off" spellcheck="false" aria-label="${pick ? 'A new folder' : 'Name'}" placeholder="${pick ? 'Or a new folder, such as Bills' : 'Such as Bills'}" value="${esc(name)}">
    <div class="row"><span class="result" id="box-result"></span><button type="button" class="plain" id="box-cancel">Cancel</button><button class="act" id="box-save">${esc(button)}</button></div></form>`;
  document.body.append(back);
  const was = document.activeElement;
  const close = () => { back.remove(); if (was?.isConnected) was.focus?.(); };
  $('box-cancel').onclick = close;
  back.onmousedown = e => { if (e.target === back) close(); };
  back.onkeydown = e => { if (e.key === 'Escape') { e.preventDefault(); close(); } };
  for (const b of back.querySelectorAll('[data-place]')) b.onclick = () => { close(); done(b.dataset.place); };
  back.querySelector('form').onsubmit = async e => {
    e.preventDefault();
    $('box-save').disabled = true;
    try { await done(null, $('box-name').value); close(); }
    catch (err) { $('box-result').innerHTML = `<span class="bad">${esc(err.message)}</span>`; $('box-save').disabled = false; }
  };
  (places.length ? back.querySelector('[data-place]') : $('box-name')).focus();
}
async function makeBox(name, id) {
  const res = await api('POST', 'api/inbox/folders', id ? {id, name} : {name});
  S = res;
  return 'box:' + res.folder;
}
function newBox() {
  boxSheet({heading: 'New folder', button: 'Create', done: async (_, name) => {
    const f = await makeBox(name);
    render();
    toast(`Folder ${folderTitle(f)} made, in Archive.`);
  }});
}
// Where to move: done gets 'archive' or 'box:<id>', a new folder included
function pickBox(here, done) {
  boxSheet({heading: 'Move to', button: 'Create and move', pick: true, here, done: async (place, name) => done(place || await makeBox(name))});
}
function renameBox(f) {
  boxSheet({heading: 'Rename folder', name: folderTitle(f), button: 'Rename', done: async (_, name) => {
    await makeBox(name, f.slice(4));
    render();
    toast(`Renamed to ${folderTitle(f)}.`);
  }});
}
async function deleteBox(f) {
  const n = threads().filter(t => shown(t, f)).length;
  if (!confirm(`Delete the folder ${folderTitle(f)}? ${n ? `${n === 1 ? 'The conversation' : `The ${n} conversations`} in it stay in Archive.` : "It's empty."}`)) return;
  try { S = await api('POST', 'api/inbox/folders', {id: f.slice(4), delete: true}); V.folder = 'archive'; closeThread(); toast('Folder deleted. Its mail is in Archive.'); }
  catch (e) { toast(e.message); }
}

async function emptyTrash() {
  const n = threads().filter(t => shown(t, 'trash')).length;
  if (!confirm(`Delete ${n === 1 ? 'the conversation' : `all ${n} conversations`} in Trash for good? Ona deletes ${n === 1 ? 'it' : 'them'} from your relay, and you can't undo it.`)) return;
  try { S = await api('POST', 'api/inbox/empty-trash'); closeThread(); toast('Trash emptied.'); }
  catch (e) { toast(e.message); }
}

// ---------- sending ----------

// Waits for a draft save still on its way, with Send off meanwhile, so a
// second tap doesn't send it twice; resolves with the draft's id
async function holding(saver, button, out) {
  button.disabled = true;
  const slow = setTimeout(() => { out.textContent = 'Finishing saving the draft…'; }, 300);
  try { return await saver.hold(); }
  finally { clearTimeout(slow); button.disabled = false; }
}

// Sends; returns the result when at least one recipient's relay took it
async function send(body, button, out) {
  if (!withoutSig(body.text).trim() && !body.files?.length) { out.innerHTML = '<span class="bad">Write something or attach a file first.</span>'; return null; }
  if (!S.address) { out.innerHTML = '<span class="bad">Add your address first: Ona sends only from your Handshake name.</span>'; return null; }
  button.disabled = true;
  out.textContent = 'Looking up the names and sealing it…';
  try {
    const r = await api('POST', 'api/inbox/send', body);
    const others = r.deliveries.filter(d => d.label !== 'your copy');
    const failed = others.filter(d => !d.results.some(x => x.ok));
    if (failed.length) {
      out.innerHTML = `<span class="bad">Not delivered to ${failed.map(d => esc(d.label)).join(', ')}:</span><ul class="deliveries">${failed.flatMap(d => d.results.map(x => `<li>${esc(x.relay)}: ${esc(x.message)}</li>`)).join('')}</ul>`;
    } else {
      out.textContent = '';
      toast(`Sent to ${others.map(d => d.label).join(', ')}.`);
    }
    S = await api('GET', 'api/inbox');
    return r.delivered ? r : null;
  } catch (e) {
    out.innerHTML = `<span class="bad">${esc(e.message)}</span>`;
    return null;
  } finally {
    button.disabled = false;
  }
}

// ---------- words ----------

function when(ts, full) {
  const d = new Date(ts * 1000), now = new Date();
  const year = d.getFullYear() === now.getFullYear() ? undefined : 'numeric';
  if (full) return d.toLocaleString([], {weekday: 'short', day: 'numeric', month: 'short', year, hour: '2-digit', minute: '2-digit'});
  if (d.toDateString() === now.toDateString()) return d.toLocaleTimeString([], {hour: '2-digit', minute: '2-digit'});
  return d.toLocaleDateString([], {day: 'numeric', month: 'short', year});
}

const EMPTY = {
  inbox: 'No mail yet. Mail to your address lands here.',
  requests: "No requests. Mail from people you haven't written to or accepted waits here, so your Inbox stays yours.",
  unverified: "Nothing here. Mail from senders without a Handshake name that Ona can confirm waits here, and never reaches your Inbox or Requests.",
  starred: 'Nothing starred. Star a conversation to find it here.',
  sent: 'Nothing sent yet.',
  archive: 'Nothing archived. Archiving takes a conversation out of your Inbox without deleting it.',
  box: 'Nothing in this folder. Open a conversation and use Move to folder to put it here.',
  trash: 'Trash is empty.',
  people: "Nobody yet. The people you write to, and the ones who write to you, show up here.",
  drafts: 'No drafts. What you write saves itself here until you send it.',
  search: 'Nothing matches. Search looks at subjects, messages and names, in every folder but Trash.',
};

// On the phone the first look can take a while (the Handshake chain is
// synced when the app starts): say which step it's at
function syncing() {
  const [done, total] = S.progress, [read, relays] = S.relays || [0, 0];
  switch (S.stage) {
    case 'handshake': return 'Syncing with the Handshake network…';
    case 'home': return 'Reading your relay…';
    case 'address': return 'Checking your address…';
    case 'relays': return relays > 1 ? `Reading your inbox relays (${read} of ${relays})…` : 'Reading your inbox relay…';
    case 'opening': return total ? `Opening ${done} of ${total}…` : 'Opening your mail…';
    case 'senders': return 'Checking who wrote to you…';
    case 'finishing': return 'Almost done…';
  }
  return 'Looking for mail…';
}

let toastTimer;
function toast(text, undo) {
  const el = $('toast');
  el.innerHTML = `<span>${esc(text)}</span>${undo ? '<button id="undo">Undo</button>' : ''}`;
  if (undo) $('undo').onclick = () => { el.hidden = true; undo(); };
  el.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { el.hidden = true; }, undo ? 8000 : 5000);
}

// ---------- the first screen ----------
// Making keys, using your own, or connecting Clau: a page draws it in #root
// while welcoming() says so, and styles it (.welcome).

// The keys just made, shown until you use them or go back. Nothing is kept
// until then; while the secret key is on the screen, Android keeps it out of
// screenshots and the recent apps.
let newKeys = null, welcomed = '';
// Whether the first screen is already there as key says: what's typed in it
// survives the polling
function welcomedAs(key) {
  const there = welcomed === key && $('welcome');
  welcomed = key;
  return !!there;
}
// Whether to show it instead of the mail. Connecting Clau again
// (V.reconnect) goes back to the inbox once the new link has worked.
function welcoming() {
  if (V.reconnect && V.reconnectSent && !S.connecting && !S.connectError && S.connected && !S.signerForgotten) V.reconnect = V.reconnectSent = false;
  return !S.connected || !!V.reconnect || !!newKeys;
}
const secretShown = on => { try { window.OnaSecret?.protect(on); } catch (e) {} };
async function copySecret(text) {
  // The app marks it sensitive, so the clipboard doesn't preview it, and
  // clears it a minute later
  if (window.OnaSecret) return window.OnaSecret.copy(text);
  await navigator.clipboard.writeText(text);
}
function renderNewKeys() {
  if (welcomedAs('new-keys')) return;
  secretShown(true);
  $('root').innerHTML = `<div class="welcome" id="welcome"><div class="card keys">
    <img src="ona.svg" alt="">
    <h1>Your new keys</h1>
    <p>Ona keeps them on this ${DEVICE} once you start, encrypted with ${KEPT}.</p>
    <h2>Public key</h2>
    <p>Share it: people write to you with it. Put it in your Handshake name's <code>_nostr</code> record so they can write to your name.</p>
    <div class="key">${esc(newKeys.npub)}</div>
    <h2>Secret key</h2>
    <p>Keep a copy somewhere safe, such as a password manager. It's the only way back into this account if you lose this ${DEVICE} or reinstall Ona: nobody can recover it for you. Anyone who has it can read your mail and write as you, so never share it.</p>
    <div class="key secret" id="new-nsec">${esc(newKeys.nsec)}</div>
    <div class="row"><span class="result" id="copy-msg"></span><button class="plain" id="new-copy" type="button">Copy the secret key</button></div>
    <label class="check"><input type="checkbox" id="new-saved"> <span>I've kept my secret key somewhere safe</span></label>
    <div class="row"><span class="result" id="new-msg"></span><button class="plain" id="new-back" type="button">Back</button><button class="act" id="new-use" type="button" disabled>Start using Ona</button></div>
  </div></div>`;
  $('new-copy').onclick = async () => {
    try { await copySecret(newKeys.nsec); $('copy-msg').textContent = 'Copied. Paste it where you keep it.'; }
    catch (err) { $('copy-msg').innerHTML = `<span class="bad">Couldn't copy it: select it and copy it yourself.</span>`; }
  };
  $('new-saved').onchange = () => { $('new-use').disabled = !$('new-saved').checked; };
  $('new-back').onclick = () => {
    if (!confirm('Go back? These keys are forgotten, and Create your keys makes new ones.')) return;
    newKeys = null; secretShown(false); render();
  };
  $('new-use').onclick = async () => {
    $('new-use').disabled = true;
    try {
      await api('POST', 'api/phone/key', {nsec: newKeys.nsec});
      newKeys = null; secretShown(false);
      S = await api('GET', 'api/inbox'); render();
    } catch (err) { $('new-msg').innerHTML = `<span class="bad">${esc(err.message)}</span>`; $('new-use').disabled = false; }
  };
}

function renderWelcome() {
  if (newKeys) return renderNewKeys();
  const status = S.connecting
    ? `Waiting for Clau…${/^https:\/\//.test(S.authUrl || '') ? ` Clau asks you to approve this: <a href="${esc(S.authUrl)}" target="_blank" rel="noopener">open the approval page</a>.` : ''}`
    : S.connectError ? `<span class="bad">${esc(S.connectError)}</span>` : '';
  const again = S.connected && V.reconnect;
  const key = `welcome:${again}:${S.connecting}:${status}`;
  const draft = $('link')?.value || '';
  if (welcomedAs(key)) return;
  // Most people come without a key: making one is first, then a key you
  // have, then Amber (the phone), then Clau. Connecting Clau again, for
  // someone who uses it, keeps Clau on top and making keys last.
  const clauSteps = `<ol>
      <li>In Clau, open the <strong>Nostr</strong> page and make a <strong>bunker link</strong>. It asks for your passkey.</li>
      <li>Paste the link here. It works once, within 10 minutes.</li>
    </ol>
    <form id="connect"><input id="link" placeholder="bunker://…" autocomplete="off" spellcheck="false" aria-label="Bunker link" ${S.connecting ? 'disabled' : ''}>
      <div class="row"><span class="result" id="connect-msg">${status}</span>${again ? `<button class="plain" id="reconnect-back" type="button">Back to your inbox</button>` : ''}<button class="${again ? 'act' : 'plain'}" ${S.connecting ? 'disabled' : ''}>Connect</button></div></form>`;
  const create = APPS ? `<div class="other"><h2>New to Nostr? Create your keys</h2>
      <p>Ona makes a key pair on this ${DEVICE}: a public key (npub) that people write to, and a secret key (nsec) that signs as you. Nobody else gets a copy.</p>
      <div class="row"><span class="result" id="new-msg"></span><button class="${again ? 'plain' : 'act'}" id="new-key" type="button">Create your keys</button></div></div>` : '';
  const nsec = `<div class="other"><h2>Already have a key? Use your secret key</h2>
      <p>${APPS ? `Paste your nsec and Ona keeps it on this ${DEVICE}, encrypted with ${KEPT}. It's the simplest way, but anything that gets into Ona${DESKTOP ? ', or runs as you on this computer,' : ''} could use your key; ${ANDROID ? 'Clau or Amber keep' : 'Clau keeps'} it apart.`
        : `Paste your nsec and Ona keeps it on this Umbrel, in its own data folder. It's the simplest way, but anyone who can read the Umbrel's disk or its backups could use your key; Clau keeps it apart. Signing out in Settings forgets it.`}</p>
      <form id="key-form"><input id="nsec" type="password" placeholder="nsec1…" autocomplete="off" autocapitalize="off" spellcheck="false" aria-label="Secret key (nsec)">
        <div class="row"><span class="result" id="key-msg"></span><button class="${APPS || again ? 'plain' : 'act'}" id="key-use">Use this key</button></div></form></div>`;
  const amber = ANDROID ? `<div class="other"><h2>Or Amber, on this phone</h2>
      <p>A signer app such as Amber keeps your key on this phone instead. Ona asks it to approve; tell it to remember, and it answers without asking.</p>
      <div class="row"><span class="result" id="amber-msg"></span><button class="plain" id="amber" type="button">Use Amber</button></div></div>` : '';
  $('root').innerHTML = `<div class="welcome" id="welcome"><div class="card">
    <img src="ona.svg" alt="">
    ${again ? `<h1>Connect Clau again</h1>
    <p>Clau no longer knows Ona: its key was entered again, or Ona was removed from its apps. Your mail is safe on your relay. Connect them again with a new link, for the same key:</p>
    ${clauSteps}${amber}${nsec}${create}`
    : `<h1>Welcome to Ona</h1>
    <p>Ona needs a Nostr key to send and read your mail as you. Choose where it comes from.</p>
    ${create}${nsec}${amber}<div class="other"><h2>Or keep your key in Clau</h2>
      <p>Clau holds your key apart, and it never leaves it: Ona asks Clau to sign. Connect them once:</p>
    ${clauSteps}</div>`}
  </div></div>`;
  $('link').value = draft;
  if (ANDROID) $('amber').onclick = async () => {
    $('amber').disabled = true;
    $('amber-msg').textContent = 'Approve in Amber…';
    try { await api('POST', 'api/phone/amber'); S = await api('GET', 'api/inbox'); V.reconnect = false; render(); }
    catch (err) { $('amber-msg').innerHTML = `<span class="bad">${esc(err.message)}</span>`; $('amber').disabled = false; }
  };
  if (APPS) $('new-key').onclick = async () => {
    $('new-key').disabled = true;
    try { newKeys = await api('POST', 'api/phone/key/new'); V.reconnect = false; render(); }
    catch (err) { $('new-msg').innerHTML = `<span class="bad">${esc(err.message)}</span>`; $('new-key').disabled = false; }
  };
  $('key-form').onsubmit = async e => {
    e.preventDefault();
    $('key-use').disabled = true;
    try { await api('POST', APPS ? 'api/phone/key' : 'api/inbox/key', {nsec: $('nsec').value}); $('nsec').value = ''; S = await api('GET', 'api/inbox'); V.reconnect = false; render(); }
    catch (err) { $('key-msg').innerHTML = `<span class="bad">${esc(err.message)}</span>`; $('key-use').disabled = false; }
  };
  if (again) $('reconnect-back').onclick = () => { V.reconnect = V.reconnectSent = false; render(); };
  $('connect').onsubmit = async e => {
    e.preventDefault();
    try { S = await api('POST', 'api/inbox/connect', {link: $('link').value}); $('link').value = ''; V.reconnectSent = V.reconnect; render(); }
    catch (err) { $('connect-msg').innerHTML = `<span class="bad">${esc(err.message)}</span>`; }
  };
}

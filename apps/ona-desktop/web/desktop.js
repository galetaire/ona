// The new window (docs/ona-desktop-ui.md): the folders, the list and the
// message on screen together. It reads mail; writing and organising it are
// still in today's page, at inbox.html. What's shared with that page is
// above, from shared.js. V and render() are among what shared.js asks for.

Object.assign(ICONS, {
  more: '<circle cx="5" cy="12" r=".9"/><circle cx="12" cy="12" r=".9"/><circle cx="19" cy="12" r=".9"/>',
  view: '<path d="M4 6h16M4 12h16M4 18h16"/><circle cx="9" cy="6" r="2"/><circle cx="15" cy="12" r="2"/><circle cx="8" cy="18" r="2"/>',
  sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2.5v2M12 19.5v2M2.5 12h2M19.5 12h2M5.3 5.3l1.4 1.4M17.3 17.3l1.4 1.4M5.3 18.7l1.4-1.4M17.3 6.7l1.4-1.4"/>',
  moon: '<path d="M20 14.5A8.5 8.5 0 0 1 9.5 4a8.5 8.5 0 1 0 10.5 10.5z"/>',
});

// ---------- what the window is showing ----------
// thread: the row chosen in the list, a conversation's key or 'draft:<id>'
const V = {folder: 'inbox', query: '', before: 'inbox', thread: null, peek: false,
  // The open conversation: its unfolded messages, whether the earlier ones
  // show, and the messages already marked read
  viewed: '', unfolded: new Set(), all: false, marked: new Set()};

// How the window looks, kept in desktop.json (prefs.go)
const look = {layout: 'side', list: 'cards', spacing: 'default', hideMessage: false, hideFolders: false, hideBoxes: false, foldersWidth: 218, listWidth: 372, listHeight: 0};
let lookTimer;
function keepLook() {
  clearTimeout(lookTimer);
  lookTimer = setTimeout(() => window.OnaDesktop?.prefs({look}).catch(() => {}), 400);
}
async function loadLook() {
  try { Object.assign(look, (await window.OnaDesktop?.prefs({}))?.look); } catch (e) {}
}
function changeLook(change) { Object.assign(look, change); keepLook(); render(); }

// A row's height, for each kind of list and spacing
const ROW = {cards: {compact: 46, default: 58, relaxed: 70}, table: {compact: 25, default: 31, relaxed: 39}};
const COLS = 26; // the table's header
const rowHeight = () => ROW[look.list][look.spacing];

// Replaces el's content only when it changed, so what's selected, scrolled or
// playing stays; a button with the focus keeps it (data-k names it)
const drawn = new WeakMap();
function put(el, html) {
  if (drawn.get(el) === html) return false;
  const k = el.contains(document.activeElement) && document.activeElement.dataset.k;
  el.innerHTML = html;
  drawn.set(el, html);
  if (k) el.querySelector(`[data-k="${CSS.escape(k)}"]`)?.focus({preventScroll: true});
  return true;
}

// Grouping the mail is worth keeping until there's new mail
let grouped = {};
function conversations() {
  if (grouped.messages !== S.messages || grouped.me !== S.pubkey) grouped = {messages: S.messages, me: S.pubkey, all: threads()};
  return grouped.all;
}
// The folder's rows, pinned conversations first
function listed() {
  if (V.folder === 'drafts') return (S.drafts || []).map(d => ({key: `draft:${d.id}`, draft: d}));
  const rows = conversations().map(t => ({key: t.key, t, list: shown(t, V.folder)})).filter(r => r.list);
  return [...rows.filter(r => pinnedIn(r.list).length), ...rows.filter(r => !pinnedIn(r.list).length)];
}
// Counted once for each drawing: three parts of the window say it
let counts = {};
const unreadCount = f => counts[f] ??= conversations().filter(t => { const list = shown(t, f); return list && unreadIn(list).length; }).length;

// ---------- the window ----------
let built = false, rows = [];
const narrow = () => innerWidth < 640;
function build() {
  built = true;
  $('root').innerHTML = `<div class="win" id="win">
    <nav class="spaces" id="spaces" aria-label="Spaces"></nav>
    <header class="top"><div class="left"><button class="tool" id="fold-folders">${icon('menu')}</button><span class="me cut" id="me"></span></div>
      <label class="find">${icon('search')}<input id="q" type="search" placeholder="Search all mail" aria-label="Search all mail" title="Search all mail (/)" autocomplete="off" spellcheck="false"></label>
      <div class="right"><button class="tool" id="refresh" title="Check for new mail (F5)" aria-label="Check for new mail">${icon('refresh')}</button><button class="tool" id="app-menu" title="Ona’s menu" aria-label="Ona’s menu" aria-haspopup="menu">${icon('more')}</button></div></header>
    <main class="body">
      <nav class="folders" id="folders" aria-label="Folders"></nav>
      <div class="split v" id="fsplit" data-split="folders" role="separator" aria-orientation="vertical" tabindex="0" aria-label="Width of the folders"></div>
      <div class="rest"><div id="notices"></div>
        <div class="panes" id="panes">
          <section class="listp" aria-label="Conversations"><div class="lhead"><h1 class="cut" id="lname"></h1><span class="count" id="lcount"></span><button class="tool" id="view-menu" title="How the list looks" aria-label="How the list looks" aria-haspopup="menu">${icon('view')}</button></div>
            <p class="lnote" id="lnote" hidden></p><div class="rows" id="rows" role="listbox" tabindex="0" aria-labelledby="lname"></div></section>
          <div class="split" id="lsplit" data-split="list" role="separator" tabindex="0" aria-label="Size of the list"></div>
          <section class="readp" id="readp" tabindex="0" aria-label="Message"></section>
        </div></div>
    </main>
    <footer class="status" id="status"></footer></div>`;
  $('q').oninput = () => { clearTimeout(searchTimer); searchTimer = setTimeout(() => setQuery($('q').value), 120); };
  $('rows').onscroll = () => { if (!scrolling) scrolling = requestAnimationFrame(() => { scrolling = 0; drawRows(); }); };
  new ResizeObserver(() => drawRows()).observe($('rows'));
  $('fold-folders').onclick = () => narrow() ? (V.peek = !V.peek, frame()) : changeLook({hideFolders: !look.hideFolders});
  $('refresh').onclick = refresh;
  $('app-menu').onclick = appMenu;
  $('view-menu').onclick = viewMenu;
}
let searchTimer, scrolling = 0;

function render() {
  if (!S) return;
  if (!S.connected) return renderSignIn();
  if (!built) build();
  S.marks ||= {};
  if (!S.refreshing) V.looked = true;
  goThere();
  // A folder deleted on another device: its mail is in Archive
  if (isBox(V.folder) && !S.folders?.[V.folder.slice(4)]) V.folder = 'archive';
  // The conversation you're in follows its sender between Requests and the
  // Inbox, and out of Unverified once their name is confirmed
  const others = {inbox: ['requests'], requests: ['inbox'], unverified: ['requests', 'inbox']}[V.folder];
  const t = others && conversations().find(x => x.key === V.thread);
  const to = t && !shown(t, V.folder) && others.find(f => shown(t, f));
  if (to) V.folder = to;
  read();
  counts = {};
  frame();
  drawSpaces();
  drawFolders();
  drawNotices();
  drawList();
  drawMessage();
  drawStatus();
}

// Showing a conversation reads it. Its unread messages come unfolded, and so
// does its newest. Each is marked once: if Ona can't keep the mark, it isn't
// tried again on every look.
function read() {
  const r = current();
  if (!r?.t || look.hideMessage) return;
  if (V.viewed !== r.key) {
    V.viewed = r.key; V.all = false; V.marked = new Set();
    V.unfolded = new Set([mailsOf(r.list).at(-1)?.id]);
  }
  if (document.hidden) return;
  const fresh = unreadIn(r.list).filter(m => !V.marked.has(m.id));
  if (!fresh.length) return;
  for (const m of fresh) { V.marked.add(m.id); V.unfolded.add((partOf(m) || m).id); }
  setMarks(fresh, {read: true}, false);
}
document.addEventListener('visibilitychange', () => { if (!document.hidden) render(); });

function current() {
  if (!V.thread) return null;
  if (V.thread.startsWith('draft:')) { const d = V.folder === 'drafts' && (S.drafts || []).find(d => `draft:${d.id}` === V.thread); return d ? {key: V.thread, draft: d} : null; }
  const t = conversations().find(x => x.key === V.thread), list = t && shown(t, V.folder);
  return list ? {key: t.key, t, list} : null;
}

// Where the panes go, and how big
function layout() { return look.hideMessage ? 'alone' : innerWidth < 900 ? 'below' : look.layout; }
function frame() {
  const root = document.documentElement, folders = narrow() ? V.peek : !look.hideFolders, l = layout();
  root.dataset.spacing = look.spacing;
  root.style.setProperty('--folders', `${look.foldersWidth}px`);
  root.style.setProperty('--list', `${look.listWidth}px`);
  root.style.setProperty('--top', look.listHeight ? `${look.listHeight}px` : '46%');
  root.style.setProperty('--row', `${rowHeight()}px`);
  $('folders').hidden = $('fsplit').hidden = !folders;
  const b = $('fold-folders'), what = `${folders ? 'Hide' : 'Show'} the folders`;
  b.title = what; b.setAttribute('aria-label', what); b.setAttribute('aria-expanded', folders);
  $('panes').dataset.layout = l;
  $('lsplit').className = `split ${l === 'side' ? 'v' : 'h'}`;
  $('lsplit').setAttribute('aria-orientation', l === 'side' ? 'vertical' : 'horizontal');
  $('lsplit').hidden = $('readp').hidden = l === 'alone';
}
addEventListener('resize', () => { if (built) { shutMenu(); frame(); drawRows(); } });

function drawSpaces() {
  const dark = document.documentElement.dataset.theme === 'dark', theme = dark ? 'Light mode' : 'Dark mode';
  put($('spaces'), `<img src="ona.svg" alt="Ona"><button class="space on" data-k="mail" title="Mail" aria-label="Mail" aria-current="page">${icon('unread')}${unreadCount('inbox') ? '<span class="dot"></span>' : ''}</button>
    <span class="end"></span><button class="space" data-k="theme" title="${theme}" aria-label="${theme}">${icon(dark ? 'sun' : 'moon')}</button><a class="space" data-k="settings" href="setup" title="Settings" aria-label="Settings">${icon('gear')}</a>`);
  $('me').textContent = S.address || shortNpub(S.pubkey);
}
paintTheme = () => { if (built && S?.connected) drawSpaces(); };

const PLACES = [['inbox', 'inbox'], ['drafts', 'draft'], ['sent', 'sent'], ['starred', 'star'], ['archive', 'archive'], ['trash', 'trash'], null, ['requests', 'requests'], ['unverified', 'unverified']];
function drawFolders() {
  const row = (f, i, sub) => {
    const n = f === 'drafts' ? S.drafts?.length || 0 : ['inbox', 'requests', 'unverified'].includes(f) ? unreadCount(f) : 0, on = V.folder === f;
    const what = f === 'drafts' ? `${n} draft${n === 1 ? '' : 's'}` : `${n} unread`;
    return `<button class="f${sub ? ' sub' : ''}${on ? ' on' : ''}${n && f !== 'drafts' ? ' has' : ''}" data-k="${esc(f)}" data-folder="${esc(f)}" title="${esc(folderTitle(f))}"${on ? ' aria-current="page"' : ''}>${icon(i)}<span class="cut">${esc(folderTitle(f))}</span>${n ? `<span class="n${f === 'drafts' ? ' quiet' : ''}" aria-label="${what}">${n}</span>` : ''}</button>`;
  };
  const boxes = boxIds(), open = !look.hideBoxes;
  put($('folders'), PLACES.map(p => {
    if (!p) return '<div class="space-between"></div>';
    if (p[0] !== 'archive' || !boxes.length) return row(...p);
    return `<div class="branch">${row(...p)}<button class="fold" data-k="fold" aria-expanded="${open}" title="${open ? 'Hide' : 'Show'} the folders in Archive" aria-label="${open ? 'Hide' : 'Show'} the folders in Archive">${icon('down')}</button></div>${open ? boxes.map(id => row(`box:${id}`, 'folder', true)).join('') : ''}`;
  }).join(''));
}

function drawNotices() {
  const today = (text, hash = '') => `<a href="inbox.html${hash}">${text}</a>`, notes = [];
  if (S.testKey) notes.push('Signing with the test key in ONA_NSEC, not Clau. Use it for testing only.');
  if (S.signerForgotten) notes.push(`Clau no longer knows Ona, so new mail can't be opened. ${today('Connect Clau again')}`);
  if (!S.isOwner) notes.push(`Mail to your key isn't kept here yet: add <b>${esc(shortNpub(S.pubkey))}</b> as an owner in <a href="setup">Settings</a>.`);
  if (S.addressOk === false) notes.push(`${esc(S.address)}: ${esc(S.addressReason)} Ona won't send from it until that's fixed. ${today('Change it')}`);
  for (const [relay, err] of Object.entries(S.relayErrors || {})) notes.push(`Couldn't read ${esc(relay)}: ${esc(err)}`);
  put($('notices'), notes.map(n => `<p class="notice">${n}</p>`).join(''));
}

function drawStatus() {
  const n = unreadCount('inbox'), bad = V.trouble || Object.keys(S.relayErrors || {}).length;
  const at = S.checkedAt ? new Date(S.checkedAt * 1000).toLocaleTimeString([], {hour: '2-digit', minute: '2-digit'}) : '';
  put($('status'), `<span class="live cut${bad ? ' off' : ''}">${esc(V.trouble ? `Ona isn’t answering: ${V.trouble}` : S.refreshing ? syncing() : at ? `Checked at ${at}` : 'Not checked yet')}</span>${S.failed ? `<span class="cut">${S.failed} couldn’t be opened</span>` : ''}<span class="end">${n ? `${n} unread in Inbox` : 'Nothing unread in Inbox'}</span>`);
}

// ---------- the list ----------
const NOTES = {
  trash: 'Conversations in Trash are deleted for good after 30 days.',
  requests: 'Mail from people you haven’t written to.',
  unverified: 'Ona couldn’t confirm who sent these. It checks again every day, and moves their mail out once a name is confirmed.',
};
function empty() {
  if (V.folder !== 'inbox') return `<div class="none"><span>${esc(V.folder === 'archive' || isBox(V.folder) ? 'Nothing here.' : EMPTY[V.folder])}</span></div>`;
  return V.looked ? '<div class="none"><img src="clear.svg" alt=""><b>Everything clear!</b></div>' : `<div class="none"><span>${esc(syncing())}</span></div>`;
}
let listOf = '';
function drawList() {
  const box = $('rows'), was = rows, place = `${V.folder}|${V.query}`, h = rowHeight(), first = Math.floor(box.scrollTop / h), off = box.scrollTop - first * h;
  rows = listed();
  const one = V.folder === 'drafts' ? 'draft' : 'conversation';
  $('lname').textContent = folderTitle(V.folder);
  $('lcount').textContent = rows.length ? `${rows.length.toLocaleString()} ${one}${rows.length === 1 ? '' : 's'}` : '';
  $('lnote').textContent = NOTES[V.folder] || ''; $('lnote').hidden = !NOTES[V.folder] || !rows.length;
  box.className = `rows ${look.list}`;
  const [who, at] = V.folder === 'sent' || V.folder === 'drafts' ? ['To', V.folder === 'sent' ? 'Sent' : 'Saved'] : ['From', 'Received'];
  if (put(box, rows.length ? `${look.list === 'table' ? `<div class="cols" aria-hidden="true"><span></span><span></span><span>Subject</span><span>${who}</span><span>${at}</span></div>` : ''}<div class="all" id="all" role="presentation"></div>` : empty())) rowEls.clear();
  if (rows.length) $('all').style.height = `${rows.length * h}px`;
  if (listOf !== place) box.scrollTop = 0;
  // New mail on top moves the rows down: what you were looking at stays put
  else if (first > 0 && was[first] && rows[first]?.key !== was[first].key) {
    const i = rows.findIndex(r => r.key === was[first].key);
    if (i >= 0) box.scrollTop = i * h + off;
  }
  listOf = place;
  drawRows();
}

// The rows on screen and a few around them; the rest aren't on the page.
// Each keeps its element while it's there.
const rowEls = new Map(), AROUND = 8;
function drawRows() {
  const all = $('all');
  if (!all) return $('rows')?.removeAttribute('aria-activedescendant');
  const box = $('rows'), h = rowHeight();
  const from = Math.max(0, Math.floor(box.scrollTop / h) - AROUND), to = Math.min(rows.length, Math.ceil((box.scrollTop + box.clientHeight) / h) + AROUND);
  const here = new Set();
  for (let i = from; i < to; i++) here.add(rows[i].key);
  for (const [key, el] of rowEls) if (!here.has(key)) { el.remove(); rowEls.delete(key); }
  let next = all.firstElementChild, on = '';
  for (let i = from; i < to; i++) {
    const r = rows[i];
    let el = rowEls.get(r.key);
    if (!el) {
      rowEls.set(r.key, el = document.createElement('div'));
      el.id = `row-${++rowId}`; el.dataset.key = r.key;
      el.setAttribute('role', 'option');
    }
    const chosen = r.key === V.thread;
    if (chosen) on = el.id;
    el.className = `row${chosen ? ' on' : ''}${isUnread(r) ? ' unread' : ''}`;
    el.style.top = `${i * h}px`;
    el.setAttribute('aria-selected', chosen);
    el.setAttribute('aria-setsize', rows.length);
    el.setAttribute('aria-posinset', i + 1);
    put(el, (look.list === 'cards' ? card : line)(face(r)));
    if (el === next) next = next.nextElementSibling;
    else all.insertBefore(el, next);
  }
  on ? box.setAttribute('aria-activedescendant', on) : box.removeAttribute('aria-activedescendant');
}
let rowId = 0;
const isUnread = r => !!r.t && V.folder !== 'sent' && unreadIn(r.list).length > 0;
// What a row says, whichever way the list looks
function face(r) {
  if (r.draft) {
    const d = r.draft;
    return {av: `<span class="av c3" aria-hidden="true">${icon('draft')}</span>`, who: d.to.trim() ? `To ${d.to}` : 'No recipient yet', subject: d.subject || plain(d.text).replace(/\s+/g, ' ').slice(0, 120) || '(empty)', at: d.updatedAt, clip: d.files?.length > 0, n: 1};
  }
  const {t, list} = r, sent = V.folder === 'sent', last = (sent ? list.filter(m => !fromOthers(m)) : list).at(-1);
  return {av: avatar(t.people[0]), who: sent ? `To ${title(t)}` : title(t), full: addresses(t), at: last.createdAt, n: mailsOf(list).length,
    subject: t.subject || snippet(partOf(last) || last).replace(/\s+/g, ' ').slice(0, 120) || '(no subject)',
    draft: !!draftOf(t), pin: pinnedIn(list).length > 0, clip: list.some(m => m.file), star: list.some(m => mk(m).starred)};
}
const sign = (cls, i, label) => `<span class="${cls}" title="${label}" role="img" aria-label="${label}">${icon(i)}</span>`;
const count = f => f.n > 1 ? `<span class="pill" title="${f.n} messages">${f.n}</span>` : '';
const signs = f => `${f.draft ? '<span class="draft">Draft</span>' : ''}${count(f)}${f.pin ? sign('pin', 'pin', 'Pinned') : ''}`;
const card = f => `${f.av}<span class="from cut"${f.full ? ` title="${esc(f.full)}"` : ''}>${esc(f.who)}</span><span class="when">${esc(when(f.at))}</span><span class="subj cut">${esc(f.subject)}</span><span class="marks">${signs(f)}${f.clip ? sign('clip', 'clip', 'Has attachments') : ''}${f.star ? sign('star', 'star', 'Starred') : ''}</span>`;
const line = f => `${f.star ? sign('star', 'star', 'Starred') : '<span></span>'}${f.clip ? sign('clip', 'clip', 'Has attachments') : '<span></span>'}<span class="subj"><span class="cut">${esc(f.subject)}</span>${signs(f)}</span><span class="from cut"${f.full ? ` title="${esc(f.full)}"` : ''}>${esc(f.who)}</span><span class="when">${esc(when(f.at))}</span>`;

// Chooses a row. Held down, an arrow key passes over rows without opening
// (and reading) each one.
let passing;
function choose(key, held) {
  V.thread = key;
  const i = rows.findIndex(r => r.key === key), box = $('rows'), h = rowHeight(), room = box.clientHeight - (look.list === 'table' ? COLS : 0);
  if (i >= 0) {
    if (i * h < box.scrollTop) box.scrollTop = i * h;
    else if ((i + 1) * h > box.scrollTop + room) box.scrollTop = (i + 1) * h - room;
  }
  clearTimeout(passing);
  if (!held) return render();
  drawRows();
  passing = setTimeout(render, 160);
}
function stepTo(key, held) {
  if (!rows.length) return;
  const at = rows.findIndex(r => r.key === V.thread), page = Math.max(1, Math.floor($('rows').clientHeight / rowHeight()) - 1), last = rows.length - 1;
  const to = key === 'Home' || (at < 0 && key !== 'End') ? 0 : key === 'End' ? last : at + {ArrowDown: 1, ArrowUp: -1, PageDown: page, PageUp: -page}[key];
  choose(rows[Math.max(0, Math.min(last, to))].key, held);
}
// Enter and a double click: into the message, which shows again if it was hidden
function openChosen() {
  if (!V.thread) return;
  if (look.hideMessage) changeLook({hideMessage: false});
  $('readp').focus();
}

function goFolder(f) {
  clearTimeout(searchTimer);
  $('q').value = V.query = ''; V.folder = f; V.thread = null; V.peek = false;
  render();
}
function setQuery(q) {
  V.query = q;
  if (q.trim()) { if (V.folder !== 'search') V.before = V.folder; V.folder = 'search'; }
  else if (V.folder === 'search') V.folder = V.before;
  render();
}
function closeThread() { V.thread = null; render(); }

// ---------- the message ----------
// Oldest first, the newest unfolded at the end; a long conversation starts
// at its last few messages
const LAST = 4;
function drawMessage() {
  const pane = $('readp'), r = current();
  if (look.hideMessage) { put(pane, ''); return; }
  const view = r ? r.key : '', top = pane.scrollTop;
  const changed = put(pane, r ? r.draft ? draftHtml(r.draft) : conversationHtml(r.t, r.list) : `<div class="none"><span>${rows.length ? `Choose a ${V.folder === 'drafts' ? 'draft' : 'conversation'} to read it here.` : ''}</span></div>`);
  if (!changed) return;
  for (const d of pane.querySelectorAll('.mail')) {
    // Pictures load once their message is unfolded
    const show = () => { if (!d.dataset.wired) { d.dataset.wired = 1; wireFiles(d); } };
    if (d.tagName !== 'DETAILS') { show(); continue; }
    d.open = V.unfolded.has(d.dataset.mail);
    if (d.open) show();
    d.ontoggle = () => { d.open ? (V.unfolded.add(d.dataset.mail), show()) : V.unfolded.delete(d.dataset.mail); };
  }
  if (pane.dataset.view === view) { pane.scrollTop = top; return; }
  pane.dataset.view = view;
  pane.scrollTop = 0;
  // The first unread message (or the newest) in view, however long the rest
  const at = pane.querySelector('details[open]');
  if (at && at.offsetTop > pane.clientHeight * .5) pane.scrollTop = at.offsetTop - 60;
}
function conversationHtml(t, list) {
  const mails = mailsOf(list), auto = strangers(t).every(k => S.known?.[k] && !S.blocked?.[k]);
  const opened = mails.findIndex(m => V.unfolded.has(m.id)), from = V.all ? 0 : Math.max(0, Math.min(mails.length - LAST, opened < 0 ? mails.length : opened));
  const today = text => `<a href="inbox.html#open=${esc(list.at(-1).id)}">${text}</a>`;
  const names = keys => `<b>${esc(keys.map(nameOf).join(', '))}</b>`;
  const asking = shown(t, 'requests') ? strangers(t) : [], blocked = strangers(t).filter(k => S.blocked?.[k]), waiting = V.folder === 'unverified' ? heldFrom(list) : [];
  const note = waiting.length ? `<p>Ona couldn’t confirm who sent this, so it waits here and can’t be answered.</p>${waiting.map(k => `<p>${names([k])}: ${esc(S.unverified[k] || 'Checking their name…')}</p>`).join('')}`
    : asking.length ? `<p>${names(asking)} ${asking.length > 1 ? 'aren’t people' : 'isn’t someone'} you’ve written to. For now, accept or block them ${today('in today’s Ona')}.</p>`
    : blocked.length ? `<p>You blocked ${names(blocked)}: their mail goes to Trash, which deletes it after 30 days.</p>` : '';
  return `<article class="conv">${note ? `<div class="note">${note}</div>` : ''}<h2>${esc(t.subject || '(no subject)')}</h2>
    ${from ? `<button class="more" data-more data-k="more">Show ${from} earlier message${from === 1 ? '' : 's'}</button>` : ''}${mails.slice(from).map(m => mailHtml(t, m, list, mails.length === 1, auto)).join('')}</article>`;
}
function mailHtml(t, m, list, alone, auto) {
  const mine = m.from === S.pubkey, own = bareSubject(m.subject), files = filesOf(m, list);
  // Their name's record has the key that wrote this; Ona asks again every day
  const proof = !mine && known(m.from) && !(m.from in (S.unverified || {})) ? `<span class="proof" title="This name’s record has the key that wrote this">${icon('accept')}Name confirmed</span>` : '';
  const head = `${avatar(m.from)}<span class="name"><b title="${esc(toNpub(m.from))}">${esc(mine ? 'Me' : nameOf(m.from))}</b>${!mine && aliasOf(m.from) ? `<span class="alias">${esc(aliasOf(m.from))}</span>` : ''}${proof}</span>
    <span class="date">${esc(when(m.createdAt, true))}</span><span class="sm to">${esc(whoLine(m))}</span><span class="sm start cut">${esc(snippet(m).replace(/\s+/g, ' ').slice(0, 160))}</span>`;
  const inside = `<div class="inside">${own && own.toLowerCase() !== t.subject.toLowerCase() ? `<div class="new-subject">${esc(own)}</div>` : ''}${m.content ? `<div class="md${lookClass(m.font, m.fontSize)}">${withEmoji(md(m.content), m.emoji)}</div>` : ''}${files.length ? `<div class="attached">${files.map(f => fileCard(f, auto)).join('')}</div>` : ''}${reactionsOf(m, false)}</div>`;
  return alone ? `<div class="mail alone" data-mail="${esc(m.id)}"><div class="mhead">${head}</div>${inside}</div>`
    : `<details class="mail" data-mail="${esc(m.id)}"><summary class="mhead">${head}</summary>${inside}</details>`;
}
function draftHtml(d) {
  const to = [d.to.trim() && `to ${d.to}`, d.cc?.trim() && `cc ${d.cc}`, d.bcc?.trim() && `bcc ${d.bcc}`].filter(Boolean).join(' · ') || 'No recipient yet';
  return `<article class="conv"><div class="note"><p>This window can’t write yet. Finish this draft in <a href="inbox.html">today’s Ona</a>, in Drafts.</p></div><h2>${esc(d.subject || '(no subject)')}</h2>
    <div class="mail alone"><div class="mhead">${avatar(S.pubkey)}<span class="name"><b>Draft</b></span><span class="date">Saved ${esc(when(d.updatedAt, true))}</span><span class="sm to">${esc(to)}</span></div>
    <div class="inside"><div class="md${lookClass(d.font, d.fontSize)}">${md(d.text)}</div>${d.files?.length ? `<div class="attached">${d.files.map(f => `<span class="file">${icon('file')}<span class="meta"><span class="nm">${esc(f.name)}</span><span class="sz">${f.size ? size(f.size) : ''}</span></span></span>`).join('')}</div>` : ''}</div></div></article>`;
}

// ---------- menus ----------
// items: {label, run, icon, key, on (a choice: ticked or not)} or null, a line
let menuFrom = null;
function menu(button, items) {
  const again = menuFrom === button;
  shutMenu();
  if (again) return;
  menuFrom = button;
  button.setAttribute('aria-expanded', 'true');
  $('float').innerHTML = `<div class="menu" id="menu" role="menu">${items.map((i, n) => !i ? '<hr>' : `<button role="${'on' in i ? 'menuitemradio' : 'menuitem'}"${'on' in i ? ` aria-checked="${!!i.on}"` : ''} data-n="${n}" tabindex="-1">${'on' in i ? `<span class="tick">${i.on ? icon('accept') : ''}</span>` : i.icon ? icon(i.icon) : ''}<span>${esc(i.label)}</span>${i.key ? `<kbd>${i.key}</kbd>` : ''}</button>`).join('')}</div>`;
  const el = $('menu'), at = button.getBoundingClientRect(), r = el.getBoundingClientRect();
  el.style.left = `${Math.max(4, Math.min(at.right - r.width, innerWidth - r.width - 6))}px`;
  el.style.top = `${Math.max(4, Math.min(at.bottom + 4, innerHeight - r.height - 6))}px`;
  el.onclick = e => { const b = e.target.closest('[data-n]'); if (b) { shutMenu(true); items[b.dataset.n].run(); } };
  el.onkeydown = e => {
    const all = [...el.querySelectorAll('button')], i = all.indexOf(document.activeElement);
    const to = {ArrowDown: i + 1, ArrowUp: i - 1, Home: 0, End: -1}[e.key];
    if (to !== undefined) all.at(to % all.length).focus();
    else if (e.key === 'Escape' || e.key === 'Tab') shutMenu(true);
    else return;
    e.preventDefault();
    e.stopPropagation();
  };
  el.querySelector('button').focus();
}
function shutMenu(back) {
  if (!menuFrom) return;
  menuFrom.removeAttribute('aria-expanded');
  if (back) menuFrom.focus();
  menuFrom = null;
  $('float').innerHTML = '';
}
document.addEventListener('pointerdown', e => { if (menuFrom && !e.target.closest('#menu') && !menuFrom.contains(e.target)) shutMenu(); });
addEventListener('blur', () => shutMenu());

function viewMenu() {
  const pick = (label, change, key) => ({label, key, on: Object.entries(change).every(([k, v]) => look[k] === v), run: () => changeLook(change)});
  menu($('view-menu'), [pick('Cards', {list: 'cards'}), pick('Table', {list: 'table'}), null,
    pick('Message beside the list', {layout: 'side', hideMessage: false}), pick('Message below the list', {layout: 'below', hideMessage: false}), pick('No message', {hideMessage: true}, 'F8'), null,
    pick('Compact', {spacing: 'compact'}), pick('Normal spacing', {spacing: 'default'}), pick('Relaxed', {spacing: 'relaxed'})]);
}
function appMenu() {
  const r = current(), last = r?.t && r.list.at(-1).id;
  menu($('app-menu'), [{label: 'Check for new mail', icon: 'refresh', key: 'F5', run: refresh}, {label: 'Settings', icon: 'gear', run: () => location.assign('setup')}, null,
    {label: 'Write or reply in today’s Ona', icon: 'write', run: () => location.assign(`inbox.html${last ? `#open=${last}` : ''}`)}]);
}

// ---------- the panes' sizes ----------
function resize(which, x, y) {
  if (which === 'folders') look.foldersWidth = Math.round(Math.max(150, Math.min(innerWidth * .4, x - $('folders').getBoundingClientRect().left)));
  else {
    const p = $('panes').getBoundingClientRect();
    if (layout() === 'side') look.listWidth = Math.round(Math.max(220, Math.min(p.width - 280, x - p.left)));
    else look.listHeight = Math.round(Math.max(110, Math.min(p.height - 130, y - p.top)));
  }
  frame();
}
document.addEventListener('pointerdown', e => {
  const s = e.target.closest('[data-split]');
  if (!s || e.button) return;
  e.preventDefault();
  s.focus();
  s.setPointerCapture(e.pointerId);
  s.classList.add('moving'); $('win').classList.add('sizing');
  s.onpointermove = ev => resize(s.dataset.split, ev.clientX, ev.clientY);
  s.onpointerup = s.onpointercancel = () => { s.onpointermove = s.onpointerup = s.onpointercancel = null; s.classList.remove('moving'); $('win').classList.remove('sizing'); keepLook(); };
});

// ---------- clicks and keys ----------
document.addEventListener('click', e => {
  if (!built) return;
  const at = sel => e.target.closest(sel);
  let b;
  if (b = at('[data-folder]')) return goFolder(b.dataset.folder);
  if (at('[data-k="fold"]')) return changeLook({hideBoxes: !look.hideBoxes});
  if (at('[data-k="theme"]')) { localStorage.setItem('ona-theme', document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark'); return applyTheme(); }
  if (at('[data-more]')) { V.all = true; return drawMessage(); }
  if (b = at('.row')) return choose(b.dataset.key);
  if (V.peek && !at('#folders, #fold-folders')) { V.peek = false; frame(); }
});
document.addEventListener('dblclick', e => { if (e.target.closest('.row')) openChosen(); });

document.addEventListener('keydown', e => {
  if (!built || e.altKey) return;
  const el = document.activeElement, run = f => { e.preventDefault(); f(); };
  if (e.key === 'F5') return run(refresh);
  if (e.key === 'F8') return run(() => changeLook({hideMessage: !look.hideMessage}));
  if (e.ctrlKey || e.metaKey || menuFrom) return;
  const arrow = /^(Arrow(Up|Down)|Page(Up|Down)|Home|End)$/.test(e.key);
  if (el === $('q')) {
    if (e.key === 'Escape') return run(() => { clearTimeout(searchTimer); $('q').value = ''; setQuery(''); $('rows').focus(); });
    if (e.key === 'ArrowDown' || e.key === 'Enter') return run(() => { clearTimeout(searchTimer); if (V.query !== $('q').value) setQuery($('q').value); $('rows').focus(); if (!current()) stepTo('Home'); });
    return;
  }
  if (el.matches?.('input, textarea')) return;
  if (el.dataset?.split && /^Arrow/.test(e.key)) return run(() => {
    const r = el.getBoundingClientRect(), by = /Right|Down/.test(e.key) ? 16 : -16;
    resize(el.dataset.split, r.left + by, r.top + by); keepLook();
  });
  if (e.key === '/') return run(() => { $('q').focus(); $('q').select(); });
  if (e.key === 'Escape' && V.peek) return run(() => { V.peek = false; frame(); });
  if (el === document.body || el === $('rows')) {
    if (arrow) return run(() => stepTo(e.key, e.repeat));
    if (e.key === 'Enter') return run(openChosen);
  }
  // Out of the message, back to the list
  if (e.key === 'Escape' && $('readp').contains(el)) run(() => $('rows').focus());
});

// ---------- the app ----------
// A notification's click and the tray's Write (desktop.go's goTo), or the
// address when another page was showing (/#open=…, /#write)
let going = null;
window.onaGo = (what, id) => {
  if (what === 'write') return location.assign('inbox.html#write');
  going = {id, tries: 3};
  if (S) { render(); if (going) poll(); }
};
// Opens what onaGo asked for. Mail so new that the page hasn't heard of it
// gets a few looks.
function goThere() {
  if (!going) return;
  const t = conversations().find(x => x.messages.some(m => m.id === going.id));
  if (!t) { if (!going.tries--) going = null; return; }
  going = null;
  const place = [V.folder, 'inbox', 'requests', 'unverified', ...archives(), 'sent', 'trash'].find(f => shown(t, f));
  if (!place) return;
  if (place !== V.folder) { V.folder = place; V.query = $('q').value = ''; }
  V.thread = t.key;
  look.hideMessage = false;
}
function firstHash() {
  const go = /^#(write|open=([0-9a-f]{64}))$/.exec(location.hash);
  if (!go) return;
  history.replaceState(null, '', location.pathname);
  window.onaGo(go[2] ? 'open' : 'write', go[2]);
}

// Clau, a key or new keys are connected in today's page for now
function renderSignIn() {
  if (built) drawn.delete($('root'));
  built = false;
  shutMenu();
  put($('root'), `<main class="signin"><img src="ona.svg" alt=""><h1>Sign in to Ona</h1><p>This window can’t sign you in yet. Do it in today’s Ona, then choose the logo at its top left to come back here.</p><a class="main-btn" href="inbox.html">Sign in</a></main>`);
}

async function refresh() {
  try { S = await api('POST', 'api/inbox/refresh'); render(); poll(1500); }
  catch (e) { toast(e.message); }
}
let polling;
function poll(after = 0) {
  clearTimeout(polling);
  polling = setTimeout(async () => {
    try { S = await api('GET', 'api/inbox'); V.trouble = ''; }
    catch (e) {
      V.trouble = e.message;
      if (!S) $('root').innerHTML = `<p class="wait bad">${esc(e.message)}</p>`;
    }
    // Before the next look is planned: opening something may ask for one sooner
    poll(going || (S && (S.connecting || S.refreshing)) ? 2000 : 10000);
    render();
  }, after);
}
loadLook().then(() => { firstHash(); poll(); });

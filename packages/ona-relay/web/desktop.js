// The new inbox page for computers (docs/ona-desktop-ui.md), in the desktop
// app and in a browser on the Umbrel: the folders, the list and the message
// on screen together; People and Settings in tabs. Writing is in windows of
// its own (write.js). What's shared with today's page, at inbox.html, is
// above, from shared.js. V and render() are among what shared.js asks for.

Object.assign(ICONS, {
  more: '<circle cx="5" cy="12" r=".9"/><circle cx="12" cy="12" r=".9"/><circle cx="19" cy="12" r=".9"/>',
  view: '<path d="M4 6h16M4 12h16M4 18h16"/><circle cx="9" cy="6" r="2"/><circle cx="15" cy="12" r="2"/><circle cx="8" cy="18" r="2"/>',
  sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2.5v2M12 19.5v2M2.5 12h2M19.5 12h2M5.3 5.3l1.4 1.4M17.3 17.3l1.4 1.4M5.3 18.7l1.4-1.4M17.3 6.7l1.4-1.4"/>',
  replyall: '<path d="M7 14 2 9l5-5"/><path d="m12 14-5-5 5-5"/><path d="M7 9h8a6 6 0 0 1 6 6v4"/>',
  filter: '<path d="M4 5h16l-6.2 7.2V19l-3.6-2v-4.8z"/>',
  moon: '<path d="M20 14.5A8.5 8.5 0 0 1 9.5 4a8.5 8.5 0 1 0 10.5 10.5z"/>',
  key: '<circle cx="8" cy="15.5" r="4.5"/><path d="m11.3 12.2 8.2-8.2M16 7.5l3 3"/>',
  relay: '<circle cx="12" cy="12" r="2"/><path d="M8.5 8.5a5 5 0 0 0 0 7M15.5 8.5a5 5 0 0 1 0 7M5.6 5.6a9 9 0 0 0 0 12.8M18.4 5.6a9 9 0 0 1 0 12.8"/>',
  health: '<path d="M3 12h4l2.5-6 5 12 2.5-6h4"/>',
  bell: '<path d="M6 16v-5a6 6 0 0 1 12 0v5l1.5 2h-15z"/><path d="M10 20.5a2 2 0 0 0 4 0"/>',
});

// ---------- what the window is showing ----------
// thread: the row you're on, a conversation's key or 'draft:<id>'; sel: every
// row selected, that one included; from: where Shift selects from
const V = {folder: 'inbox', query: '', before: 'inbox', thread: null, sel: new Set(), from: null, peek: false,
  // The quick filter: 'unread', 'star', 'clip', and words
  only: new Set(), words: '',
  // Conversations open in tabs, {key, folder}, and the one showing (null:
  // Mail). 'people' and 'settings' are tabs too (PAGES).
  tabs: [], tab: null,
  // In People, who's showing and the words looked for; in Settings, the panel
  person: null, who: '', cat: 'look',
  // How each open conversation is: the list's ('') and each tab's
  views: new Map()};
const pick = key => { V.thread = V.from = key; V.sel = new Set(key ? [key] : []); };

// How the window looks. The desktop app keeps it in desktop.json (prefs.go);
// on the Umbrel, each browser keeps its own.
const look = {layout: 'side', list: 'cards', spacing: 'default', hideMessage: false, hideFolders: false, hideBoxes: false, hideFilter: false, sort: 'at', reverse: false, foldersWidth: 218, listWidth: 372, listHeight: 0};
let lookTimer;
function keepLook() {
  clearTimeout(lookTimer);
  lookTimer = setTimeout(() => {
    if (window.OnaDesktop) return window.OnaDesktop.prefs({look}).catch(() => {});
    try { localStorage.setItem('ona-look', JSON.stringify(look)); } catch (e) {}
  }, 400);
}
async function loadLook() {
  const first = {...look};
  try { Object.assign(look, window.OnaDesktop ? (await window.OnaDesktop.prefs({})).look : JSON.parse(localStorage.getItem('ona-look'))); } catch (e) {}
  if (!ROW[look.list]?.[look.spacing]) Object.assign(look, first);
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
const conv = key => conversations().find(t => t.key === key);
// The folder's rows, through the quick filter and in the order chosen.
// Pinned conversations come first in any order.
const byWords = new Intl.Collator(undefined, {numeric: true, sensitivity: 'base'});
const filtering = () => V.folder !== 'drafts' && !look.hideFilter && (V.only.size > 0 || V.words.trim() !== '');
function passes(r) {
  // One you've just read stays while you're on it
  return !(V.only.has('unread') && !unreadIn(r.list).length && !V.sel.has(r.key))
    && !(V.only.has('star') && !r.list.some(m => mk(m).starred))
    && !(V.only.has('clip') && !r.list.some(m => m.file))
    && (!V.words.trim() || matches(r.t, r.list, V.words));
}
function listed() {
  const folder = V.folder;
  if (folder === 'drafts') return (S.drafts || []).map(d => ({key: `draft:${d.id}`, draft: d, folder}));
  let l = conversations().map(t => ({key: t.key, t, list: shown(t, folder), folder})).filter(r => r.list);
  if (filtering()) l = l.filter(passes);
  if (look.sort !== 'at') {
    const by = r => look.sort === 'who' ? title(r.t) : r.t.subject;
    l = l.map(r => [by(r), r]).sort((a, b) => byWords.compare(a[0], b[0])).map(x => x[1]);
  }
  if (look.reverse) l.reverse();
  return [...l.filter(r => pinnedIn(r.list).length), ...l.filter(r => !pinnedIn(r.list).length)];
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
      <div class="right"><button class="tool" id="write" data-write title="New message (N)" aria-label="New message">${icon('write')}</button><button class="tool" id="refresh" title="Check for new mail${DESKTOP ? ' (F5)' : ''}" aria-label="Check for new mail">${icon('refresh')}</button><button class="tool" id="app-menu" title="Ona’s menu" aria-label="Ona’s menu" aria-haspopup="menu">${icon('more')}</button></div></header>
    <div class="tabs" id="tabs" role="tablist" aria-label="Tabs" hidden></div>
    <main class="body">
      <nav class="folders" id="folders" aria-label="Folders"></nav>
      <div class="split v" id="fsplit" data-split="folders" role="separator" aria-orientation="vertical" tabindex="0" aria-label="Width of the folders"></div>
      <div class="rest" id="mail"><div id="notices"></div>
        <div class="panes" id="panes">
          <section class="listp" aria-label="Conversations"><div class="lhead"><h1 class="cut" id="lname"></h1><span class="count" id="lcount"></span><button class="tool" id="folder-menu" title="This folder" aria-label="This folder" aria-haspopup="menu">${icon('more')}</button><button class="tool" id="filter" title="Quick filter (Ctrl+Shift+K)" aria-label="Quick filter">${icon('filter')}</button><button class="tool" id="view-menu" title="How the list looks" aria-label="How the list looks" aria-haspopup="menu">${icon('view')}</button></div>
            <div class="qf" id="qf" role="group" aria-label="Quick filter">${[['unread', 'Unread', 'unread'], ['star', 'Starred', 'star'], ['clip', 'With attachments', 'clip']].map(([id, label, i]) => `<button class="tool" data-only="${id}" aria-pressed="false" title="${label}">${icon(i)}<span class="lab">${label.replace('With a', 'A')}</span></button>`).join('')}<input id="words" type="search" placeholder="Filter this folder" aria-label="Filter this folder" autocomplete="off" spellcheck="false"></div>
            <p class="lnote" id="lnote" hidden></p><div class="rows" id="rows" role="listbox" aria-multiselectable="true" tabindex="0" aria-labelledby="lname"></div></section>
          <div class="split" id="lsplit" data-split="list" role="separator" tabindex="0" aria-label="Size of the list"></div>
          <section class="readw" id="readw" aria-label="Message"><div class="mbar" id="mbar" role="toolbar" aria-label="What to do with it"></div><div class="readp" id="readp" tabindex="0"></div></section>
        </div></div>
      <section class="people" id="people" aria-label="People" hidden><div class="plist"><input id="who" type="search" placeholder="Search people" aria-label="Search people" title="Search people (/)" autocomplete="off" spellcheck="false"><div class="names" id="names" role="listbox" tabindex="0" aria-label="People"></div></div><div class="page" id="person" tabindex="0"></div></section>
      <section class="settings" id="settings" aria-label="Settings" hidden><nav class="cats" id="cats" aria-label="Settings"></nav><div class="page" id="look" tabindex="0"></div><iframe id="panel" title="Settings" hidden></iframe></section>
    </main>
    <footer class="status" id="status"></footer></div>`;
  $('q').oninput = () => { clearTimeout(searchTimer); searchTimer = setTimeout(() => setQuery($('q').value), 120); };
  $('rows').onscroll = () => { if (!scrolling) scrolling = requestAnimationFrame(() => { scrolling = 0; drawRows(); }); };
  new ResizeObserver(() => drawRows()).observe($('rows'));
  $('fold-folders').onclick = () => narrow() ? (V.peek = !V.peek, frame()) : changeLook({hideFolders: !look.hideFolders});
  $('refresh').onclick = refresh;
  $('app-menu').onclick = appMenu;
  $('view-menu').onclick = viewMenu;
  $('folder-menu').onclick = () => menu($('folder-menu'), folderActions(V.folder));
  $('filter').onclick = () => showFilter(look.hideFilter);
  $('words').oninput = () => { clearTimeout(searchTimer); searchTimer = setTimeout(() => { V.words = $('words').value; render(); }, 120); };
  $('who').oninput = () => { clearTimeout(searchTimer); searchTimer = setTimeout(() => { V.who = $('who').value; drawPeople(); }, 120); };
  $('look').onclick = e => { if (e.target.closest('[data-do="classic"]')) useClassic(); };
  $('look').onchange = e => { const [k, v] = e.target.value.split(':'); k === 'theme' ? setTheme(v) : changeLook(k === 'layout' ? {layout: v === 'none' ? look.layout : v, hideMessage: v === 'none'} : {[k]: v}); };
  $('readp').onscroll = () => { const v = V.views.get(V.tab || ''); if (v?.seen) v.top = $('readp').scrollTop; };
}
let searchTimer, scrolling = 0;

function render() {
  if (!S) return;
  if (welcoming()) return firstScreen();
  if (!built) build();
  S.marks ||= {};
  keepMarks();
  if (!S.refreshing) V.looked = true;
  goThere();
  // A folder deleted on another device: its mail is in Archive
  if (isBox(V.folder) && !S.folders?.[V.folder.slice(4)]) V.folder = 'archive';
  // The conversation you're in follows its sender between Requests and the
  // Inbox, and out of Unverified once their name is confirmed
  const others = {inbox: ['requests'], requests: ['inbox'], unverified: ['requests', 'inbox']}[V.folder];
  const t = others && conv(V.thread);
  const to = t && !shown(t, V.folder) && others.find(f => shown(t, f));
  if (to) { V.folder = to; clearFilter(); }
  // A tab's conversation is wherever it's gone; its tab closes once it's nowhere
  for (const tab of [...V.tabs]) if (!PAGES[tab.key]) {
    const t = conv(tab.key), folder = t && placeIn(t, tab.folder);
    folder ? tab.folder = folder : dropTab(tab.key);
  }
  const was = rows;
  rows = listed();
  // Only what's in the list stays selected
  const here = new Set(rows.map(r => r.key));
  for (const key of V.sel) if (!here.has(key)) V.sel.delete(key);
  if (V.thread && !here.has(V.thread)) pick([...V.sel].at(-1) || null);
  read();
  counts = {};
  frame();
  drawSpaces();
  drawTabs();
  drawFolders();
  drawNotices();
  drawList(was);
  drawMessage();
  drawPeople();
  drawSettings();
  drawStatus();
}
// Where a conversation shows: first, if it's there
const placeIn = (t, first) => [first, 'inbox', 'requests', 'unverified', ...archives(), 'sent', 'trash'].find(f => shown(t, f));

// Showing a conversation reads it. Its unread messages come unfolded, and so
// does its newest. Each is marked once: if Ona can't keep the mark, it isn't
// tried again on every look.
function read() {
  const r = several() ? null : current();
  if (!r?.t || layout() === 'alone') return;
  const v = viewOf(r);
  if (document.hidden) return;
  const fresh = unreadIn(r.list).filter(m => !v.marked.has(m.id));
  if (!fresh.length) return;
  for (const m of fresh) { v.marked.add(m.id); v.unfolded.add((partOf(m) || m).id); }
  setMarks(fresh, {read: true}, false);
}
// An open conversation's own state: its unfolded messages, whether the
// earlier ones show, the messages already marked read, where it's scrolled
function viewOf(r) {
  const id = V.tab || '', was = V.views.get(id);
  if (was?.key === r.key) return was;
  const v = {key: r.key, unfolded: new Set([r.list && mailsOf(r.list).at(-1)?.id]), all: false, marked: new Set(), seen: false, top: 0};
  V.views.set(id, v);
  return v;
}
document.addEventListener('visibilitychange', () => { if (!document.hidden) render(); });

// The conversation or draft on screen, as a row of the list is
function current() {
  if (V.tab) {
    const t = conv(V.tab), folder = V.tabs.find(x => x.key === V.tab)?.folder, list = t && shown(t, folder);
    return list ? {key: t.key, t, list, folder} : null;
  }
  return V.thread ? rows.find(r => r.key === V.thread) || null : null;
}
const several = () => !V.tab && V.sel.size > 1;
// The conversations an action is for: all those selected, or the one on screen
const picked = () => several() ? rows.filter(r => V.sel.has(r.key)) : [current()].filter(Boolean);

// Where the panes go, and how big
function layout() { return V.tab ? 'tab' : look.hideMessage ? 'alone' : innerWidth < 900 ? 'below' : look.layout; }
function frame() {
  const root = document.documentElement, l = layout(), folders = !V.tab && (narrow() ? V.peek : !look.hideFolders);
  root.dataset.spacing = look.spacing;
  root.style.setProperty('--folders', `${look.foldersWidth}px`);
  root.style.setProperty('--list', `${look.listWidth}px`);
  root.style.setProperty('--top', look.listHeight ? `${look.listHeight}px` : '46%');
  root.style.setProperty('--row', `${rowHeight()}px`);
  $('folders').hidden = $('fsplit').hidden = !folders;
  $('write').hidden = folders;
  const b = $('fold-folders'), what = `${folders ? 'Hide' : 'Show'} the folders`;
  b.title = what; b.setAttribute('aria-label', what); b.setAttribute('aria-expanded', folders);
  $('panes').dataset.layout = l;
  $('lsplit').className = `split ${l === 'side' ? 'v' : 'h'}`;
  $('lsplit').setAttribute('aria-orientation', l === 'side' ? 'vertical' : 'horizontal');
  $('mail').hidden = !!PAGES[V.tab];
  $('people').hidden = V.tab !== 'people';
  $('settings').hidden = V.tab !== 'settings';
  $('readw').hidden = l === 'alone';
  $('lsplit').hidden = l === 'alone' || l === 'tab';
  b.hidden = l === 'tab';
  $('filter').hidden = V.folder === 'drafts';
  $('filter').setAttribute('aria-pressed', !look.hideFilter);
  $('qf').hidden = look.hideFilter || V.folder === 'drafts';
  for (const o of $('qf').querySelectorAll('[data-only]')) o.setAttribute('aria-pressed', V.only.has(o.dataset.only));
}
addEventListener('resize', () => { if (built && $('box-back')) return drawRows(); if (built) { shutMenu(); frame(); drawRows(); } });

function drawSpaces() {
  const dark = document.documentElement.dataset.theme === 'dark', theme = dark ? 'Light mode' : 'Dark mode';
  const space = (id, label, i, more = '') => { const on = (PAGES[V.tab] ? V.tab : '') === id; return `<button class="space${on ? ' on' : ''}" data-space="${id}" data-k="space-${id}" title="${label}" aria-label="${label}"${on ? ' aria-current="page"' : ''}>${icon(i)}${more}</button>`; };
  put($('spaces'), `<img src="ona.svg" alt="Ona">${space('', 'Mail', 'unread', unreadCount('inbox') ? '<span class="dot"></span>' : '')}${space('people', ...PAGES.people)}
    <span class="end"></span><button class="space" data-k="theme" title="${theme}" aria-label="${theme}">${icon(dark ? 'sun' : 'moon')}</button>${space('settings', ...PAGES.settings)}`);
  $('me').textContent = S.address || shortNpub(S.pubkey);
}
paintTheme = () => { if (built) { drawSpaces(); drawSettings(); } };
function setTheme(t) { t ? localStorage.setItem('ona-theme', t) : localStorage.removeItem('ona-theme'); applyTheme(); }

// ---------- tabs ----------
// A conversation open in a tab of its own, beside Mail, and these two
const PAGES = {people: ['People', 'people'], settings: ['Settings', 'gear']};
function drawTabs() {
  $('tabs').hidden = !V.tabs.length;
  const tab = (key, label, i) => `<div class="tab${(V.tab || '') === key ? ' on' : ''}" role="presentation"><button role="tab" data-tab="${esc(key)}" data-k="tab-${esc(key)}" aria-selected="${(V.tab || '') === key}" title="${esc(label)}">${icon(i)}<span class="cut">${esc(label)}</span></button>${key ? `<button class="x" data-shut="${esc(key)}" tabindex="-1" title="Close the tab" aria-label="Close the tab: ${esc(label)}">${icon('close')}</button>` : ''}</div>`;
  put($('tabs'), V.tabs.length ? tab('', folderTitle(V.folder), PLACES.find(p => p?.[0] === V.folder)?.[1] || (V.folder === 'search' ? 'search' : 'folder')) + V.tabs.map(x => tab(x.key, ...PAGES[x.key] || [conv(x.key)?.subject || '(no subject)', 'unread'])).join('') : '');
}
function openTab(r) {
  if (!r?.t) return;
  if (!V.tabs.some(x => x.key === r.key)) V.tabs.push({key: r.key, folder: r.folder});
  showTab(r.key);
}
function openPage(key) {
  if (!V.tabs.some(x => x.key === key)) V.tabs.push({key});
  showTab(key);
}
function showTab(key) {
  V.tab = key || null; V.peek = false;
  render();
  $('tabs').querySelector('.tab.on')?.scrollIntoView({block: 'nearest', inline: 'nearest'});
  $({people: 'names', settings: 'look'}[key] || (key ? 'readp' : 'rows')).focus({preventScroll: true});
}
// Takes a tab away; the one before it shows, if it was showing
function dropTab(key) {
  const i = V.tabs.findIndex(x => x.key === key);
  if (i < 0) return;
  V.tabs.splice(i, 1); V.views.delete(key);
  if (key === 'settings') closePanel();
  if (V.tab === key) V.tab = V.tabs[Math.max(0, i - 1)]?.key || null;
}
function shutTab(key) { dropTab(key); showTab(V.tab); }

const PLACES = [['inbox', 'inbox'], ['drafts', 'draft'], ['sent', 'sent'], ['starred', 'star'], ['archive', 'archive'], ['trash', 'trash'], null, ['requests', 'requests'], ['unverified', 'unverified']];
function drawFolders() {
  const row = (f, i, sub) => {
    const n = f === 'drafts' ? S.drafts?.length || 0 : ['inbox', 'requests', 'unverified'].includes(f) ? unreadCount(f) : 0, on = V.folder === f;
    const what = f === 'drafts' ? `${n} draft${n === 1 ? '' : 's'}` : `${n} unread`;
    return `<button class="f${sub ? ' sub' : ''}${on ? ' on' : ''}${n && f !== 'drafts' ? ' has' : ''}" data-k="${esc(f)}" data-folder="${esc(f)}" title="${esc(folderTitle(f))}"${on ? ' aria-current="page"' : ''}>${icon(i)}<span class="cut">${esc(folderTitle(f))}</span>${n ? `<span class="n${f === 'drafts' ? ' quiet' : ''}" aria-label="${what}">${n}</span>` : ''}</button>`;
  };
  const boxes = boxIds(), open = !look.hideBoxes;
  put($('folders'), `<div class="head"><button class="main-btn" data-write data-k="write" title="New message (N)">${icon('write')}New message</button></div>` + PLACES.map(p => {
    if (!p) return '<div class="space-between"></div>';
    if (p[0] !== 'archive' || !boxes.length) return row(...p);
    return `<div class="branch">${row(...p)}<button class="fold" data-k="fold" aria-expanded="${open}" title="${open ? 'Hide' : 'Show'} the folders in Archive" aria-label="${open ? 'Hide' : 'Show'} the folders in Archive">${icon('down')}</button></div>${open ? boxes.map(id => row(`box:${id}`, 'folder', true)).join('') : ''}`;
  }).join(''));
}

function drawNotices() {
  const go = (what, text) => `<button class="link" data-notice="${what}" data-k="notice-${what}">${text}</button>`, notes = [];
  if (S.testKey) notes.push('Signing with the test key in ONA_NSEC, not Clau. Use it for testing only.');
  if (S.signerForgotten) notes.push(`Clau no longer knows Ona, so new mail can't be opened and nothing can be sent. ${go('clau', 'Connect Clau again')}`);
  if (!S.isOwner) notes.push(`Mail to your key isn't kept here yet: add <b>${esc(shortNpub(S.pubkey))}</b> as an owner in ${go('relay', 'Settings')}.`);
  if (!S.address) notes.push(`${go('settings', 'Add your address')} (such as hola@galetaire): Ona sends only from a Handshake name whose record has your key.`);
  if (S.addressOk === false) notes.push(`${esc(S.address)}: ${esc(S.addressReason)} Ona won't send from it until that's fixed. ${go('settings', 'Change it')}`);
  for (const [relay, err] of Object.entries(S.relayErrors || {})) notes.push(`Couldn't read ${esc(relay)}: ${esc(err)}`);
  put($('notices'), notes.map(n => `<p class="notice">${n}</p>`).join(''));
}

function drawStatus() {
  const n = unreadCount('inbox'), bad = V.trouble || Object.keys(S.relayErrors || {}).length;
  const at = S.checkedAt ? new Date(S.checkedAt * 1000).toLocaleTimeString([], {hour: '2-digit', minute: '2-digit'}) : '';
  put($('status'), `<span class="live cut${bad ? ' off' : ''}">${esc(V.trouble ? `Ona isn’t answering: ${V.trouble}` : S.refreshing ? syncing() : at ? `Checked at ${at}` : 'Not checked yet')}</span>${S.failed ? `<span class="cut">${S.failed} couldn’t be opened</span>` : ''}<span class="end">${several() ? `${V.sel.size.toLocaleString()} selected, ` : ''}${n ? `${n} unread in Inbox` : several() ? 'nothing unread in Inbox' : 'Nothing unread in Inbox'}</span>`);
}

// ---------- the list ----------
const NOTES = {
  trash: 'Conversations in Trash are deleted for good after 30 days.',
  requests: 'Mail from people you haven’t written to.',
  unverified: 'Ona couldn’t confirm who sent these. It checks again every day, and moves their mail out once a name is confirmed.',
};
function empty() {
  if (filtering()) return '<div class="none"><b>Nothing matches</b><span>Change the words, or turn off a filter.</span></div>';
  if (V.folder !== 'inbox') return `<div class="none"><span>${esc(V.folder === 'archive' || isBox(V.folder) ? 'Nothing here.' : EMPTY[V.folder])}</span></div>`;
  return V.looked ? '<div class="none"><img src="clear.svg" alt=""><b>Everything clear!</b></div>' : `<div class="none"><span>${esc(syncing())}</span></div>`;
}
let listOf = '';
function drawList(was) {
  const box = $('rows'), place = [V.folder, V.query, look.sort, look.reverse, ...V.only, V.words].join('|'), h = rowHeight(), first = Math.floor(box.scrollTop / h), off = box.scrollTop - first * h;
  const one = V.folder === 'drafts' ? 'draft' : 'conversation';
  $('lname').textContent = folderTitle(V.folder);
  $('lcount').textContent = rows.length ? `${rows.length.toLocaleString()} ${one}${rows.length === 1 ? '' : 's'}` : '';
  $('lnote').textContent = NOTES[V.folder] || ''; $('lnote').hidden = !NOTES[V.folder] || !rows.length;
  $('folder-menu').hidden = !folderActions(V.folder).length;
  box.className = `rows ${look.list}`;
  const [who, at] = V.folder === 'sent' || V.folder === 'drafts' ? ['To', V.folder === 'sent' ? 'Sent' : 'Saved'] : ['From', 'Received'];
  if (put(box, rows.length ? `${look.list === 'table' ? `<div class="cols"><span></span><span></span>${V.folder === 'drafts' ? `<span>Subject</span><span>${who}</span><span>${at}</span>` : [['subject', 'Subject'], ['who', who], ['at', at]].map(([by, label]) => `<button data-by="${by}" data-k="by-${by}" title="Sort by this">${label}${look.sort === by ? `<span class="dir${look.reverse === (by === 'at') ? '' : ' down'}">${icon('down')}</span>` : ''}</button>`).join('')}</div>` : ''}<div class="all" id="all" role="presentation"></div>` : empty())) rowEls.clear();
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
    const chosen = V.sel.has(r.key);
    if (r.key === V.thread) on = el.id;
    el.draggable = !r.draft;
    el.className = `row${chosen ? ' on' : ''}${r.key === V.thread ? ' cur' : ''}${isUnread(r) ? ' unread' : ''}${aimed.has(r.key) ? ' aim' : ''}`;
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
let aimed = new Set(); // the rows a menu or a drag is for, when they aren't those selected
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
// The star is a button: a click changes it and opens nothing
const starred = f => f.draft === undefined ? '<span></span>' : `<button class="starb${f.star ? ' on' : ''}" data-star tabindex="-1" title="${f.star ? 'Remove star' : 'Star'}" aria-label="${f.star ? 'Starred: remove star' : 'Star'}">${icon('star')}</button>`;
const card = f => `${f.av}<span class="from cut"${f.full ? ` title="${esc(f.full)}"` : ''}>${esc(f.who)}</span><span class="when">${esc(when(f.at))}</span><span class="subj cut">${esc(f.subject)}</span><span class="marks">${signs(f)}${f.clip ? sign('clip', 'clip', 'Has attachments') : ''}${starred(f)}</span>`;
const line = f => `${starred(f)}${f.clip ? sign('clip', 'clip', 'Has attachments') : '<span></span>'}<span class="subj"><span class="cut">${esc(f.subject)}</span>${signs(f)}</span><span class="from cut"${f.full ? ` title="${esc(f.full)}"` : ''}>${esc(f.who)}</span><span class="when">${esc(when(f.at))}</span>`;

// Goes to a row: alone, added to those selected (Ctrl) or with all those
// between (Shift). Held down, an arrow key passes over rows without opening
// (and reading) each one.
let passing;
function choose(key, {held, add, range} = {}) {
  const i = rows.findIndex(r => r.key === key), from = rows.findIndex(r => r.key === V.from), box = $('rows'), h = rowHeight(), room = box.clientHeight - (look.list === 'table' ? COLS : 0);
  if (range && from >= 0 && i >= 0) { V.sel = new Set(rows.slice(Math.min(from, i), Math.max(from, i) + 1).map(r => r.key)); V.thread = key; }
  else if (add && V.folder !== 'drafts') {
    V.sel.delete(key) || V.sel.add(key);
    V.thread = V.from = V.sel.has(key) ? key : [...V.sel].at(-1) || null;
  } else pick(key);
  if (i >= 0) {
    if (i * h < box.scrollTop) box.scrollTop = i * h;
    else if ((i + 1) * h > box.scrollTop + room) box.scrollTop = (i + 1) * h - room;
  }
  clearTimeout(passing);
  if (!held) return render();
  drawRows();
  passing = setTimeout(render, 160);
}
function stepTo(key, how) {
  if (!rows.length) return;
  const at = rows.findIndex(r => r.key === V.thread), page = Math.max(1, Math.floor($('rows').clientHeight / rowHeight()) - 1), last = rows.length - 1;
  const to = key === 'Home' || (at < 0 && key !== 'End') ? 0 : key === 'End' ? last : at + {ArrowDown: 1, ArrowUp: -1, PageDown: page, PageUp: -page}[key];
  choose(rows[Math.max(0, Math.min(last, to))].key, how);
}
// Enter and a double click: in a tab, or on with a draft
function openChosen() {
  const r = current();
  if (r?.t) return openTab(r);
  if (r) act('edit');
}

function clearFilter() { V.only.clear(); V.words = ''; if (built) $('words').value = ''; }
function showFilter(on) {
  if (!on) clearFilter();
  changeLook({hideFilter: !on});
  if (on) $('words').focus();
}
function goFolder(f) {
  clearTimeout(searchTimer);
  $('q').value = V.query = ''; V.folder = f; V.tab = null; V.peek = false;
  clearFilter(); pick(null); V.views.delete('');
  render();
}
function setQuery(q) {
  V.query = q; V.tab = null;
  if (q.trim()) { if (V.folder !== 'search') { V.before = V.folder; clearFilter(); } V.folder = 'search'; }
  else if (V.folder === 'search') V.folder = V.before;
  render();
}
// Out of the conversation: its tab, or the one chosen in the list
function closeThread() {
  if (V.tab) { if (!PAGES[V.tab]) dropTab(V.tab); }
  else { pick(null); V.views.delete(''); }
  render();
}

// ---------- the message ----------
// Oldest first, the newest unfolded at the end; a long conversation starts
// at its last few messages
const LAST = 4;
function drawMessage() {
  if (PAGES[V.tab]) return;
  const pane = $('readp'), r = several() ? null : current();
  if (layout() === 'alone') { put(pane, ''); return; }
  drawBar();
  const v = r && viewOf(r), id = r ? `${V.tab ? 'tab' : 'list'}|${r.key}` : '', top = pane.scrollTop;
  const changed = put(pane, r ? r.draft ? draftHtml(r.draft) : conversationHtml(r, v)
    : several() ? `<div class="none"><b>${V.sel.size.toLocaleString()} conversations selected</b><span>What you do now applies to all of them.</span></div>`
    : `<div class="none"><span>${rows.length ? `Choose a ${V.folder === 'drafts' ? 'draft' : 'conversation'} to read it here.` : ''}</span></div>`);
  if (changed) {
    for (const d of pane.querySelectorAll('.mail')) {
      // Pictures load once their message is unfolded
      const show = () => { if (!d.dataset.wired) { d.dataset.wired = 1; wireFiles(d); } };
      if (d.tagName !== 'DETAILS') { show(); continue; }
      d.open = v.unfolded.has(d.dataset.mail);
      if (d.open) show();
      d.ontoggle = () => { d.open ? (v.unfolded.add(d.dataset.mail), show()) : v.unfolded.delete(d.dataset.mail); };
    }
    wireReactions(pane);
  }
  if (pane.dataset.view === id) { if (changed) pane.scrollTop = top; return; }
  pane.dataset.view = id;
  if (!v || v.seen) { pane.scrollTop = v ? v.top : 0; return; }
  // The first unread message (or the newest) in view, however long the rest
  pane.scrollTop = 0;
  const at = pane.querySelector('details[open]');
  if (at && at.offsetTop > pane.clientHeight * .5) pane.scrollTop = at.offsetTop - 60;
  v.seen = true; v.top = pane.scrollTop;
}
// What can be done with what's open or selected, over it
const tool = (a, words) => `<button class="tool${a.lit ? ' lit' : ''}" data-act="${a.id}" data-k="act-${a.id}" title="${esc(a.label)}${a.key ? ` (${a.key})` : ''}" aria-label="${esc(a.label)}"${a.pop ? ' aria-haspopup="menu"' : ''}>${icon(a.icon)}${words ? `<span class="lab">${esc(a.short || a.label)}</span>` : ''}</button>`;
function drawBar() {
  const rs = picked(), acts = actions(rs), some = ids => ids.map(id => acts.find(a => a.id === id)).filter(Boolean);
  $('mbar').hidden = !acts.length;
  put($('mbar'), !acts.length ? '' : some(['edit', 'reply', 'all', 'forward', 'recheck', 'restore', 'archive', 'inbox', 'delete', 'move', 'drop']).map(a => tool(a, true)).join('') + '<span class="far"></span>'
    + some(['read', 'unread', 'star']).map(a => tool(a)).join('') + (several() || V.tab || !rs[0].t ? '' : tool({id: 'tab', label: 'Open in a tab', key: 'Enter', icon: 'plus'}))
    + (rs[0].t ? tool({id: 'more', label: 'More', icon: 'more', pop: true}) : ''));
}
function conversationHtml({t, list, folder}, v) {
  const canReact = folder !== 'trash' && folder !== 'unverified' && !isRequest(t);
  const mails = mailsOf(list), auto = strangers(t).every(k => S.known?.[k] && !S.blocked?.[k]);
  const opened = mails.findIndex(m => v.unfolded.has(m.id)), from = v.all ? 0 : Math.max(0, Math.min(mails.length - LAST, opened < 0 ? mails.length : opened));
  const names = keys => `<b>${esc(keys.map(nameOf).join(', '))}</b>`;
  const asking = shown(t, 'requests') ? strangers(t) : [], blocked = strangers(t).filter(k => S.blocked?.[k]), waiting = folder === 'unverified' ? heldFrom(list) : [];
  const labels = {recheck: 'Check again', accept: 'Accept', delete: 'Delete', block: 'Block', unblock: 'Unblock'};
  const acts = actions([{key: t.key, t, list, folder}]).map(a => a.id);
  const doing = (...ids) => `<div class="doing">${ids.filter(id => acts.includes(id)).map((id, i) => `<button class="${i || id === 'unblock' ? 'btn' : 'main-btn'}" data-act="${id}" data-k="note-${id}">${labels[id]}</button>`).join('')}</div>`;
  const kept = acts.includes('reply') && draftOf(t), start = kept && plain(withoutSig(kept.text)).replace(/\s+/g, ' ').trim().slice(0, 200);
  const note = waiting.length ? `<p>Ona couldn’t confirm who sent this, so it waits here and can’t be answered.</p>${waiting.map(k => `<p>${names([k])}: ${esc(S.unverified[k] || 'Checking their name…')}</p>`).join('')}${doing('recheck', 'delete', 'block')}`
    : asking.length ? `<p>${names(asking)} ${asking.length > 1 ? 'aren’t people' : 'isn’t someone'} you’ve written to. Accept to get their mail in your Inbox from now on, or delete this. Replying accepts them too.</p>${doing('accept', 'delete', 'block')}`
    : blocked.length ? `<p>You blocked ${names(blocked)}: their mail goes to Trash, which deletes it after 30 days.</p>${doing('unblock')}` : '';
  return `<article class="conv">${note ? `<div class="note">${note}</div>` : ''}<h2>${esc(t.subject || '(no subject)')}</h2>
    ${from ? `<button class="more" data-more data-k="more">Show ${from} earlier message${from === 1 ? '' : 's'}</button>` : ''}${mails.slice(from).map(m => mailHtml(t, m, list, mails.length === 1, auto, canReact)).join('')}
    ${kept ? `<div class="note kept"><p><b>Your draft</b>, saved ${esc(when(kept.updatedAt, true))}</p>${start ? `<p class="cut">${esc(start)}</p>` : ''}<div class="doing"><button class="main-btn" data-act="reply" data-k="note-draft">Keep writing</button></div></div>` : ''}</article>`;
}
function mailHtml(t, m, list, alone, auto, canReact) {
  const mine = m.from === S.pubkey, own = bareSubject(m.subject), files = filesOf(m, list);
  // Their name's record has the key that wrote this; Ona asks again every day
  const proof = !mine && known(m.from) && !(m.from in (S.unverified || {})) ? `<span class="proof" title="This name’s record has the key that wrote this">${icon('accept')}Name confirmed</span>` : '';
  const head = `${avatar(m.from)}<span class="name">${mine ? '<b>Me</b>' : `<button type="button" class="whose" data-person="${esc(m.from)}" title="${esc(`${nameOf(m.from)} in People\n${toNpub(m.from)}`)}">${esc(nameOf(m.from))}</button>`}${!mine && aliasOf(m.from) ? `<span class="alias">${esc(aliasOf(m.from))}</span>` : ''}${proof}</span>
    <span class="at">${reactionsOf(m, canReact, false)}<span class="dated">${canReact ? reactButton(m) : ''}<span class="date">${esc(when(m.createdAt, true))}</span></span></span><span class="sm to">${esc(whoLine(m))}</span><span class="sm start cut">${esc(snippet(m).replace(/\s+/g, ' ').slice(0, 160))}</span>`;
  const inside = `<div class="inside">${own && own.toLowerCase() !== t.subject.toLowerCase() ? `<div class="new-subject">${esc(own)}</div>` : ''}${m.content ? `<div class="md${lookClass(m.font, m.fontSize)}">${withEmoji(md(m.content), m.emoji)}</div>` : ''}${files.length ? `<div class="attached">${files.map(f => fileCard(f, auto)).join('')}</div>` : ''}</div>`;
  return alone ? `<div class="mail alone" data-mail="${esc(m.id)}"><div class="mhead">${head}</div>${inside}</div>`
    : `<details class="mail" data-mail="${esc(m.id)}"><summary class="mhead">${head}</summary>${inside}</details>`;
}
function draftHtml(d) {
  const to = [d.to.trim() && `to ${d.to}`, d.cc?.trim() && `cc ${d.cc}`, d.bcc?.trim() && `bcc ${d.bcc}`].filter(Boolean).join(' · ') || 'No recipient yet';
  return `<article class="conv"><h2>${esc(d.subject || '(no subject)')}</h2>
    <div class="mail alone"><div class="mhead">${avatar(S.pubkey)}<span class="name"><b>Draft</b></span><span class="date">Saved ${esc(when(d.updatedAt, true))}</span><span class="sm to">${esc(to)}</span></div>
    <div class="inside"><div class="md${lookClass(d.font, d.fontSize)}">${md(d.text)}</div>${d.files?.length ? `<div class="attached">${d.files.map(f => `<span class="file">${icon('file')}<span class="meta"><span class="nm">${esc(f.name)}</span><span class="sz">${f.size ? size(f.size) : ''}</span></span></span>`).join('')}</div>` : ''}</div></div></article>`;
}

// ---------- writing ----------
// In a window of its own (write.js): 'new', 'to' with someone's key, 'topic',
// 'reply', 'all' or 'forward' with a message, or 'draft' with a draft. The desktop app opens
// it, or brings forward the one it's open in; in a browser its name does.
function write(what = 'new', id = '') {
  if (!S?.connected) return;
  if (DESKTOP) return window.OnaDesktop.write(what, id).catch(e => toast(e.message));
  const address = `write#${what}${id && `=${id}`}`, name = `ona-${what === 'all' ? 'reply' : what}-${id || Date.now()}`;
  if (cwin()?.name === name) return cwin().focus();
  const w = 780, h = 680, at = (from, size, mine) => Math.max(0, Math.round(from + (size - mine) / 2));
  const win = window.open('', name, `popup,width=${w},height=${h},left=${at(screenX, outerWidth, w)},top=${at(screenY, outerHeight, h)}`);
  if (!win || win.closed) return writeInside(name, address);
  // Nothing in it yet: it's a new window, not the one that was open
  if (win.location.href === 'about:blank') win.location.replace(new URL(address, location.href));
  win.focus();
}
// The browser wouldn't open a window: a frame over the page, which you can
// move by its bar. One at a time; the last one's draft is saved first
const cwin = () => $('cwin')?.querySelector('iframe').contentWindow;
async function writeInside(name, address) {
  await cwin()?.onaClose?.();
  if (cwin()) return;
  document.body.insertAdjacentHTML('beforeend', `<section class="cwin" id="cwin" role="dialog" aria-labelledby="cwin-title"><div class="bar"><b class="cut" id="cwin-title">New message</b><button class="tool" title="Save the draft and close (Esc)" aria-label="Save the draft and close">${icon('close')}</button></div><iframe name="${esc(name)}" src="${esc(address)}" title="Write"></iframe></section>`);
  const el = $('cwin'), bar = el.querySelector('.bar');
  bar.querySelector('button').onclick = () => cwin().onaClose ? cwin().onaClose() : window.onaWriteShut();
  bar.onpointerdown = e => {
    if (e.button || e.target.closest('button')) return;
    const r = el.getBoundingClientRect(), dx = e.clientX - r.left, dy = e.clientY - r.top;
    bar.setPointerCapture(e.pointerId);
    bar.onpointermove = ev => Object.assign(el.style, {left: `${Math.max(8 - r.width / 2, Math.min(innerWidth - r.width / 2, ev.clientX - dx))}px`, top: `${Math.max(0, Math.min(innerHeight - 40, ev.clientY - dy))}px`, right: 'auto', bottom: 'auto'});
    bar.onpointerup = bar.onpointercancel = () => { bar.onpointermove = null; };
  };
}
window.onaWriteTitle = t => { if ($('cwin-title')) $('cwin-title').textContent = t; };
window.onaWriteShut = () => { $('cwin')?.remove(); $('rows')?.focus(); };
// What a write window did, from the window itself or passed on by the app
window.onaWrote = m => {
  if (m.did === 'settings') return openSettings('settings');
  if (m.did === 'sent') toast(m.to ? `Sent to ${m.to}.` : 'Sent.');
  poll(m.did === 'left' ? 1500 : 200);
};
if (!DESKTOP) new BroadcastChannel('ona').onmessage = e => window.onaWrote(e.data);

// ---------- people ----------
// Everyone you've written with, by how Ona treats their mail, and a page for
// each
let names = []; // the keys of those listed, in order
function drawPeople() {
  if (V.tab !== 'people') return;
  const words = V.who.trim(), found = peopleFound(words), all = words ? everyone() : found, p = all.find(x => x.key === V.person);
  if (!p) V.person = null;
  names = [];
  const box = $('names'), row = x => { names.push(x.key); return `<div class="who${x.key === V.person ? ' on' : ''}" role="option" id="who-${esc(x.key)}" data-person="${esc(x.key)}" aria-selected="${x.key === V.person}">${avatar(x.key)}<span class="cut">${esc(x.name)}</span><span class="when">${x.at ? esc(when(x.at)) : ''}</span><span class="sub cut">${esc([x.alias, x.convs ? `${x.convs} conversation${x.convs > 1 ? 's' : ''}` : 'No conversations yet'].filter(Boolean).join(', '))}</span></div>`; };
  put(box, Object.entries(GROUPS).map(([g, label]) => {
    const l = found.filter(x => x.status === g), folds = g === 'blocked' && !words, open = !folds || V.showBlocked;
    return !l.length ? '' : `<div role="group" aria-label="${label}">${folds ? `<button class="group" data-blocked data-k="blocked" aria-expanded="${!!open}">${icon('down')}${label} (${l.length})</button>` : `<div class="group" aria-hidden="true">${label}</div>`}${open ? l.map(row).join('') : ''}</div>`;
  }).join('') || `<p class="lnote">${esc(words ? 'Nobody matches.' : EMPTY.people)}</p>`);
  V.person && names.includes(V.person) ? box.setAttribute('aria-activedescendant', `who-${V.person}`) : box.removeAttribute('aria-activedescendant');
  $('people').classList.toggle('open', !!p);
  drawPerson(p);
}
const MANY = 20; // of their conversations on their page; the rest are found in Mail
function drawPerson(p) {
  const page = $('person');
  if (!p) return void put(page, names.length ? '<div class="none"><span>Choose someone to see how Ona treats their mail, give them an alias or find your conversations.</span></div>' : '');
  const named = known(p.key), convs = conversations().filter(t => t.people.includes(p.key) && t.messages.some(m => !forgot(p.key, m)) && placeIn(t, ''));
  // What you're typing outlives the drawing that new mail brings
  const typed = page.dataset.who === p.key ? [...page.querySelectorAll('input')].filter(i => i.value !== i.defaultValue).map(i => [i.id, i.value]) : [];
  const changed = put(page, `<button class="tool back" data-do="list" data-k="p-list">${icon('back')}People</button>
    <header class="face">${avatar(p.key)}<div><h2>${esc(p.name)}</h2><p class="muted">${esc(personProof(p))}</p></div></header>
    <div class="doing">${named ? `<button class="main-btn" data-do="write" data-k="p-write">${icon('write')}Write</button>` : ''}${personActs(p).map(a => `<button class="btn" data-do="${a.id}" data-k="p-${a.id}">${a.label}</button>`).join('')}</div>
    <p>${esc(personHow(p))}${named ? ` Ona checks their name every day: if ${esc(named)} stops naming this key, their mail goes to Unverified.` : ''}</p>
    <h3>Alias</h3><form class="ask" id="p-alias"><input id="p-alias-in" data-k="p-alias-in" maxlength="60" value="${esc(p.alias)}" placeholder="Marc Nadal" autocomplete="off" spellcheck="false" aria-label="Alias" aria-describedby="p-alias-say"><button class="btn" data-k="p-alias-save">Save</button></form><p class="muted" id="p-alias-say">A name of your own for them, which only you see.</p>
    ${named ? '' : `<h3>Their address, if you know it</h3><form class="ask" id="p-check"><input id="p-check-in" data-k="p-check-in" placeholder="hola@their-name" autocomplete="off" spellcheck="false" aria-label="Their address"><button class="btn" data-k="p-check-go">Check</button></form>`}
    <h3>Conversations</h3>${convs.length ? `<div class="convs">${convs.slice(0, MANY).map(t => { const f = placeIn(t, ''), list = shown(t, f); return `<button class="conv-row${unreadIn(list).length ? ' unread' : ''}" data-conv="${esc(t.key)}" data-k="c-${esc(t.key)}"><span class="cut">${esc(t.subject || '(no subject)')}</span><span class="pill">${esc(folderTitle(f))}</span><span class="when">${esc(when(list.at(-1).createdAt))}</span></button>`; }).join('')}</div>${convs.length > MANY ? `<p><button class="link" data-do="find" data-k="p-find">Show all ${convs.length.toLocaleString()} in Mail</button></p>` : ''}` : '<p class="muted">None yet.</p>'}
    <h3>Public key</h3><p class="mono">${esc(toNpub(p.key))}</p><button class="link" data-do="copy" data-k="p-copy">Copy</button>`);
  if (!changed) return;
  if (page.dataset.who !== p.key) page.scrollTop = 0;
  page.dataset.who = p.key;
  for (const [id, value] of typed) if ($(id)) $(id).value = value;
  $('p-alias').onsubmit = e => { e.preventDefault(); keepAlias(p, $('p-alias-in')); };
  if ($('p-check')) $('p-check').onsubmit = e => { e.preventDefault(); checkAddress(p.key, $('p-check-in').value); };
}
function personDo(what) {
  const p = everyone().find(x => x.key === V.person);
  if (what === 'list') return showPerson(null);
  if (!p) return;
  if (what === 'write') return write('to', p.key);
  if (what === 'find') { $('q').value = toNpub(p.key); return setQuery(toNpub(p.key)); }
  if (what === 'copy') return copyText(toNpub(p.key)).then(() => toast('Copied.'), () => { getSelection().selectAllChildren(document.querySelector('#person .mono')); toast("Couldn't copy it: it's selected, so copy it yourself."); });
  personActs(p).find(a => a.id === what)?.run();
}
function showPerson(key) {
  V.person = key;
  drawPeople();
  document.getElementById(`who-${key}`)?.scrollIntoView({block: 'nearest'});
}
function stepPerson(key) {
  if (!names.length) return;
  const at = names.indexOf(V.person), last = names.length - 1;
  const to = key === 'Home' || at < 0 && key !== 'End' ? 0 : key === 'End' ? last : at + {ArrowDown: 1, ArrowUp: -1, PageDown: 8, PageUp: -8}[key];
  showPerson(names[Math.max(0, Math.min(last, to))]);
}
function openPerson(key) {
  clearTimeout(searchTimer);
  V.person = key; V.who = $('who').value = '';
  if (S.blocked?.[key]) V.showBlocked = true;
  openPage('people');
  showPerson(key);
}

// ---------- settings ----------
// Appearance is this page's own. The rest is the settings page at setup, in a
// frame that shows one panel at a time (settings.html's INSIDE).
const CATS = [['look', 'Appearance', 'view'], ['settings', 'Account', 'key'], ['signature', 'Signature', 'f-sign'], ['picture', 'Picture', 'f-pic'], ['relay', 'Relay', 'relay'], ['health', 'Health check', 'health'], ...(DESKTOP ? [['notifications', 'Notifications', 'bell']] : [])];
function openSettings(cat) {
  V.cat = cat;
  if (built) openPage('settings');
  else V.tabs.push({key: V.tab = 'settings'});
}
window.onaSettings = openSettings;
function drawSettings() {
  if (V.tab !== 'settings' || V.cat !== 'settings') hideSecret();
  if (V.tab !== 'settings') return;
  put($('cats'), CATS.map(([id, label, i]) => `<button class="f${V.cat === id ? ' on' : ''}" data-cat="${id}" data-k="cat-${id}"${V.cat === id ? ' aria-current="page"' : ''}>${icon(i)}<span class="cut">${label}</span></button>`).join(''));
  const mine = V.cat === 'look', panel = $('panel');
  $('look').hidden = !mine; panel.hidden = mine;
  if (mine) return void put($('look'), appearance());
  if (panel.dataset.at === V.cat) return;
  const address = new URL(`setup#${V.cat}`, location.href);
  if (panel.dataset.at) panel.contentWindow.location.replace(address);
  else { panel.onload = () => keysFrom(panel); panel.src = address; }
  panel.dataset.at = V.cat;
}
// The window's own keys work while the focus is in a frame, and in the
// editors inside it
function keysFrom(frame) {
  frame.contentWindow.addEventListener('keydown', e => { const key = e.key.length === 1 ? e.key.toLowerCase() : e.key; if (key === 'F5' || (e.ctrlKey || e.metaKey) && !e.shiftKey && ['w', 'n'].includes(key) || e.ctrlKey && key === 'Tab') onKey(e); });
  for (const f of frame.contentDocument.querySelectorAll('iframe')) f.onload = () => keysFrom(f);
}
// Your secret key, if it's on show there, goes once you look elsewhere
function hideSecret() {
  const inside = $('panel')?.contentWindow;
  if (inside?.document.getElementById('shown-key')?.hidden === false) inside.hideKey();
}
function closePanel() { hideSecret(); const old = $('panel'), next = old.cloneNode(); next.removeAttribute('src'); delete next.dataset.at; old.replaceWith(next); }
// Settings changed something: your address, how Ona signs, the relay
window.onaChanged = () => poll(200);
// Each choice as a small drawing: a is what's bright in it
const lines_ = (h, gap) => Array.from({length: Math.floor((56 + gap) / (h + gap))}, (_, i) => `<rect y="${i * (h + gap)}" width="120" height="${h}" rx="2"${i ? '' : ' class="a"'}/>`).join('');
const DRAWN = {
  'layout:side': '<rect width="22" height="56" rx="3"/><rect class="a" x="26" width="34" height="56" rx="3"/><rect class="b" x="64" width="56" height="56" rx="3"/>',
  'layout:below': '<rect width="22" height="56" rx="3"/><rect class="a" x="26" width="94" height="24" rx="3"/><rect class="b" x="26" y="28" width="94" height="28" rx="3"/>',
  'layout:none': '<rect width="22" height="56" rx="3"/><rect class="a" x="26" width="94" height="56" rx="3"/>',
  'list:cards': lines_(16, 4), 'list:table': lines_(7, 3), 'spacing:compact': lines_(6, 2), 'spacing:default': lines_(9, 5), 'spacing:relaxed': lines_(12, 10),
  'theme:': '<path class="day" d="M3 0h65L52 56H3a3 3 0 0 1-3-3V3a3 3 0 0 1 3-3z"/><path class="night" d="M68 0h49a3 3 0 0 1 3 3v50a3 3 0 0 1-3 3H52z"/>', 'theme:light': '<rect class="day" width="120" height="56" rx="3"/>', 'theme:dark': '<rect class="night" width="120" height="56" rx="3"/>',
};
function appearance() {
  const now = {layout: look.hideMessage ? 'none' : look.layout, list: look.list, spacing: look.spacing, theme: localStorage.getItem('ona-theme') || ''};
  const choice = (name, title, opts, more = '') => `<fieldset><legend>${title}</legend><div class="opts">${opts.map(([v, label]) => `<label class="opt"><input type="radio" name="${name}" value="${name}:${v}" data-k="${name}:${v}"${now[name] === v ? ' checked' : ''}><svg viewBox="0 0 120 56" aria-hidden="true">${DRAWN[`${name}:${v}`]}</svg><span>${label}</span></label>`).join('')}</div>${more}</fieldset>`;
  return `<h2>Appearance</h2><p class="muted">How this window looks${DESKTOP ? '' : ', in this browser'}.</p>
    ${choice('theme', 'Colours', [['', `Like ${DESKTOP ? 'the computer' : 'the browser'}`], ['light', 'Light'], ['dark', 'Dark']])}
    ${choice('layout', 'Where the message opens', [['side', 'Beside the list'], ['below', 'Below the list'], ['none', 'Only in a tab']], innerWidth < 900 && !look.hideMessage && look.layout === 'side' ? '<p class="muted">This window is narrow, so for now it opens below the list.</p>' : '')}
    ${choice('list', 'The list', [['cards', 'Cards'], ['table', 'Table']])}
    ${choice('spacing', 'Spacing', [['compact', 'Compact'], ['default', 'Normal'], ['relaxed', 'Relaxed']])}
    <h3>Classic interface</h3><p class="muted">Ona as it was: the list or a message, one at a time. Your mail, drafts and settings are the same in both, and Settings, Appearance brings you back here.${DESKTOP ? '' : ' It changes for every computer that opens this Ona.'}</p>
    <button class="btn" data-do="classic" data-k="classic">Use the classic interface</button>`;
}
// To today's page (inbox.html), once what's being written in this page is
// kept. Write windows of their own stay open.
async function useClassic() {
  await cwin()?.onaClose?.();
  if (cwin()) return;
  try {
    const next = {interface: 'classic'};
    await (DESKTOP ? window.OnaDesktop.prefs(next) : api('PUT', 'api/interface', next));
    location.assign('./');
  } catch (e) { toast(e.message); }
}

// ---------- what can be done ----------
// The actions for rows (all in one place): {id, label, icon, run, key}, for
// the bar over the message, the right-click menu and the keys.
function actions(rs) {
  if (!rs.length) return [];
  const acts = [], n = rs.length, one = n === 1, {folder} = rs[0], add = (id, label, i, run, key, more) => acts.push({id, label, icon: i, run, key, ...more});
  if (rs[0].draft) return [{id: 'edit', label: 'Keep writing', icon: 'write', key: 'Enter', run: () => write('draft', rs[0].draft.id)}, {id: 'drop', label: 'Delete draft', icon: 'trash', key: 'Delete', run: () => deleteDraft(rs[0].draft)}];
  const all = rs.flatMap(r => r.list), them = one ? strangers(rs[0].t).filter(k => !S.blocked?.[k]) : [], blocked = one ? strangers(rs[0].t).filter(k => S.blocked?.[k]) : [];
  const to = (list, f, did, name = '') => () => move(list, f, list.length === 1 ? `${did}${name}.` : `${did} ${list.length.toLocaleString()}${name}.`);
  const block_ = keys => { if (keys.length) add('block', `Block ${keys.map(nameOf).join(', ')}`, 'block', () => block(keys)); };
  const bin = () => add('delete', 'Delete', 'trash', to(rs, 'trash', 'Moved', ' to Trash'), 'Delete');
  if (folder === 'trash') {
    add('restore', 'Move out of Trash', 'restore', to(rs, 'inbox', 'Moved', ' out of Trash'));
    if (blocked.length) add('unblock', `Unblock ${blocked.map(nameOf).join(', ')}`, 'block', () => unblock(blocked));
    return acts;
  }
  if (folder === 'unverified') {
    add('recheck', one ? 'Check their name again' : 'Check their names again', 'refresh', () => recheck([...new Set(rs.flatMap(r => heldFrom(r.list)))]), '', {short: 'Check again'});
    bin();
    if (one) block_(heldFrom(rs[0].list).filter(k => !S.blocked?.[k]));
    return acts;
  }
  if (one) {
    const last = mailsOf(all).at(-1) || all.at(-1);
    // A reply you started goes on, in the window it's open in if there's one
    const kept = draftOf(rs[0].t), everyone = replyPeople(rs[0].t, true), go = what => () => kept && what !== 'forward' ? write('draft', kept.id) : write(what, last.id);
    add('reply', 'Reply', 'reply', go('reply'), 'R');
    if (everyone.to.length + everyone.cc.length > 1) add('all', 'Reply all', 'replyall', go('all'), 'Shift+R');
    add('forward', 'Forward', 'forward', go('forward'), 'F');
    add('topic', 'Write about something else', 'write', () => write('topic', last.id));
  }
  const asking = rs.filter(r => shown(r.t, 'requests')), inbox = rs.filter(r => shown(r.t, 'inbox')), kept = rs.filter(r => !inbox.includes(r) && archives().some(f => shown(r.t, f)));
  if (asking.length) add('accept', 'Accept', 'accept', () => accept({messages: asking.flatMap(r => r.t.messages)}));
  if (inbox.length) add('archive', 'Archive', 'archive', to(inbox, 'archive', 'Archived'), 'A');
  else if (kept.length) add('inbox', 'Move to Inbox', 'inbox', to(kept, 'inbox', 'Moved', ' to Inbox'));
  const moving = [...inbox, ...kept];
  if (moving.length) add('move', 'Move to folder…', 'move', () => pickBox(archives().includes(folder) ? folder : kept.length === 1 && one ? archives().find(f => shown(kept[0].t, f)) : '', f => to(moving, f, 'Moved', ` to ${folderTitle(f)}`)()), 'V', {short: 'Move'});
  bin();
  const unread = rs.flatMap(r => unreadIn(r.list)), received = rs.map(r => lastReceived(r.list)).filter(Boolean);
  if (unread.length) add('read', 'Mark as read', 'read', () => setMarks(unread, {read: true}), 'M');
  // What's open stays unread until you come back to it
  else if (received.length) add('unread', 'Mark as unread', 'unread', () => { for (const v of V.views.values()) for (const m of received) v.marked.add(m.id); setMarks(received, {read: false}); }, 'M');
  const toggle = (name, had) => () => setMarks(had ? all.filter(m => mk(m)[name]) : rs.filter(r => !r.list.some(m => mk(m)[name])).map(r => r.list.at(-1)), {[name]: !had});
  const star = rs.every(r => r.list.some(m => mk(m).starred)), pin = rs.every(r => pinnedIn(r.list).length);
  add('star', star ? 'Remove star' : 'Star', 'star', toggle('starred', star), 'S', {lit: star});
  add('pin', pin ? 'Unpin' : 'Pin to the top', 'pin', toggle('pinned', pin), 'P');
  block_(them);
  if (blocked.length) add('unblock', `Unblock ${blocked.map(nameOf).join(', ')}`, 'block', () => unblock(blocked));
  return acts;
}
const act = (id, rs = picked()) => {
  if (id === 'tab') return openTab(rs[0]);
  if (id === 'more') return menu($('mbar').querySelector('[data-act="more"]'), rowMenu(rs));
  actions(rs).find(a => a.id === id)?.run();
};

// Moves conversations, with an Undo that puts each message back. The next one
// in the list opens in place of the one you were on, if it left.
function move(moved, folder, text) {
  const list = moved.flatMap(r => r.list), before = new Map();
  for (const m of list) before.set(placeOf(m), [...(before.get(placeOf(m)) || []), m]);
  const was = {folder: V.folder, thread: V.thread, sel: new Set(V.sel)}, gone = new Set(moved.map(r => r.key)), at = rows.findIndex(r => gone.has(r.key));
  if (V.tab && gone.has(V.tab)) dropTab(V.tab);
  setMarks(list, {folder}, false);
  const left = new Set(listed().map(r => r.key));
  if (V.thread && !left.has(V.thread)) pick((rows.slice(at).find(r => left.has(r.key)) || rows.slice(0, at).findLast(r => left.has(r.key)))?.key || null);
  render();
  toast(text, () => {
    for (const [f, back] of before) setMarks(back, {folder: f}, false);
    if (V.folder === was.folder) { V.thread = V.from = was.thread; V.sel = was.sel; }
    render();
  });
}
async function deleteDraft(d) {
  if (!confirm('Delete this draft? You can’t undo it.')) return;
  await draftSaver(d.id, () => {}).discard();
}
async function markAll(folder) {
  const list = conversations().flatMap(t => unreadIn(shown(t, folder) || []));
  await setMarks(list, {read: true});
}
function folderActions(f) {
  const l = [], unread = f !== 'drafts' && f !== 'trash' && f !== 'search' && unreadCount(f);
  if (unread) l.push({label: 'Mark all as read', icon: 'read', run: () => markAll(f)});
  if (isBox(f)) l.push({label: 'Rename folder…', icon: 'write', run: () => renameBox(f)}, {label: 'Delete folder…', icon: 'trash', run: () => deleteBox(f)});
  if (f === 'archive' || isBox(f)) l.push({label: 'New folder…', icon: 'plus', run: newBox});
  if (f === 'trash' && conversations().some(t => shown(t, f))) l.push({label: 'Empty Trash…', icon: 'trash', run: emptyTrash});
  return l;
}

// ---------- menus ----------
// items: {label, run, icon, key, on (a choice: ticked or not)} or null, a
// line. from: what opens it, which gets the focus back; at: where, if not
// under it
let menuFrom = null;
function menu(from, items, at) {
  const again = menuFrom === from && !at;
  shutMenu();
  if (again || !items.length) return;
  menuFrom = from;
  if (!at) from.setAttribute('aria-expanded', 'true');
  $('float').innerHTML = `<div class="menu" id="menu" role="menu">${items.map((i, n) => !i ? '<hr>' : `<button role="${'on' in i ? 'menuitemradio' : 'menuitem'}"${'on' in i ? ` aria-checked="${!!i.on}"` : ''} data-n="${n}" tabindex="-1">${'on' in i ? `<span class="tick">${i.on ? icon('accept') : ''}</span>` : i.icon ? icon(i.icon) : ''}<span>${esc(i.label)}</span>${i.key ? `<kbd>${i.key}</kbd>` : ''}</button>`).join('')}</div>`;
  const el = $('menu'), b = from.getBoundingClientRect(), r = el.getBoundingClientRect(), [x, y] = at || [b.right - r.width, b.bottom + 4];
  el.style.left = `${Math.max(4, Math.min(x, innerWidth - r.width - 6))}px`;
  el.style.top = `${Math.max(4, Math.min(y, innerHeight - r.height - 6))}px`;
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
  if (back) menuFrom.focus({preventScroll: true});
  menuFrom = null;
  $('float').innerHTML = '';
  if (aimed.size) { aimed = new Set(); drawRows(); }
}
document.addEventListener('pointerdown', e => { if (menuFrom && !e.target.closest('#menu') && !(menuFrom.contains(e.target) && menuFrom.hasAttribute('aria-expanded'))) shutMenu(); });
addEventListener('blur', () => shutMenu());

// Conversations' own menu: right-click, or More over the message
function rowMenu(rs) {
  const acts = actions(rs), some = (...ids) => ids.map(id => acts.find(a => a.id === id)).filter(Boolean);
  const parts = [[...(rs.length === 1 && rs[0].t && rs[0].key !== V.tab ? [{label: 'Open in a tab', icon: 'plus', key: 'Enter', run: () => openTab(rs[0])}] : []), ...some('edit', 'reply', 'all', 'forward', 'topic')],
    some('accept', 'recheck'), some('read', 'unread', 'star', 'pin'), some('archive', 'inbox', 'restore', 'move', 'delete', 'drop'), some('block', 'unblock')].filter(p => p.length);
  return parts.flatMap((p, i) => i ? [null, ...p] : p);
}
document.addEventListener('contextmenu', e => {
  if (!built) return;
  const row = e.target.closest?.('#rows .row'), f = e.target.closest?.('[data-folder]'), byKey = e.target === $('rows') && document.activeElement === $('rows');
  if (f) { e.preventDefault(); const r = f.getBoundingClientRect(); return menu(f, folderActions(f.dataset.folder), e.button === 2 ? [e.clientX, e.clientY] : [r.left + 24, r.bottom]); }
  if (!row && !byKey) return;
  e.preventDefault();
  const r = row && rows.find(x => x.key === row.dataset.key), rs = !r || several() && V.sel.has(r.key) ? picked() : [r];
  const cur = rowEls.get(V.thread)?.getBoundingClientRect(), at = row ? [e.clientX, e.clientY] : cur && [cur.left + 40, cur.bottom];
  if (!rs.length || !at) return;
  menu($('rows'), rowMenu(rs), at);
  // One that isn't selected is only pointed at: it doesn't open
  if (r && !V.sel.has(r.key)) { aimed = new Set([r.key]); drawRows(); }
});

// ---------- dragging ----------
// Conversations dropped on a folder move there; on Starred, they get a star
let dragged = [];
function dropOn(f) {
  const rs = dragged, from = rs[0]?.folder, can = id => actions(rs).find(a => a.id === id)?.run;
  if (!from || f === from) return null;
  if (f === 'trash') return can('delete');
  if (from === 'unverified') return null;
  if (f === 'starred') return from === 'trash' || rs.every(r => r.list.some(m => mk(m).starred)) ? null : can('star');
  if (f === 'inbox') return can('restore') || (rs.some(r => shown(r.t, 'inbox')) ? null : can('inbox')) || can('accept');
  if (!archives().includes(f)) return null;
  const to = from === 'trash' ? rs : rs.filter(r => !shown(r.t, f) && !shown(r.t, 'requests') && placeIn(r.t, '') !== 'sent');
  return to.length ? () => move(to, f, f === 'archive' ? to.length > 1 ? `Archived ${to.length}.` : 'Archived.' : `Moved ${to.length > 1 ? `${to.length} ` : ''}to ${folderTitle(f)}.`) : null;
}
const unmark = () => { for (const x of document.querySelectorAll('.f.drop')) x.classList.remove('drop'); };
function endDrag() { dragged = []; unmark(); if (aimed.size) { aimed = new Set(); drawRows(); } }
document.addEventListener('dragstart', e => {
  const el = e.target.closest?.('#rows .row'), r = el && rows.find(x => x.key === el.dataset.key);
  if (!r?.t) return;
  dragged = several() && V.sel.has(r.key) ? picked() : [r];
  if (!V.sel.has(r.key)) { aimed = new Set([r.key]); drawRows(); }
  e.dataTransfer.effectAllowed = 'move';
  e.dataTransfer.setData('text/plain', dragged.map(x => x.t.subject || '(no subject)').join('\n'));
  const tag = document.createElement('div');
  tag.className = 'dragtag';
  tag.textContent = dragged.length > 1 ? `${dragged.length} conversations` : r.t.subject || '(no subject)';
  document.body.append(tag);
  e.dataTransfer.setDragImage(tag, -12, -8);
  setTimeout(() => tag.remove());
});
document.addEventListener('dragover', e => {
  if (!dragged.length) return;
  const f = e.target.closest?.('[data-folder]');
  if (f?.classList.contains('drop')) return e.preventDefault();
  unmark();
  if (f && dropOn(f.dataset.folder)) { e.preventDefault(); e.dataTransfer.dropEffect = 'move'; f.classList.add('drop'); }
});
document.addEventListener('drop', e => {
  const f = dragged.length && e.target.closest?.('[data-folder]'), go = f && dropOn(f.dataset.folder);
  if (!go) return;
  e.preventDefault();
  // Now: a row that leaves the list takes its dragend with it
  endDrag();
  go();
});
document.addEventListener('dragend', endDrag);

function viewMenu() {
  const choice = (label, change, key) => ({label, key, on: Object.entries(change).every(([k, v]) => look[k] === v), run: () => changeLook(change)});
  menu($('view-menu'), [choice('Cards', {list: 'cards'}), choice('Table', {list: 'table'}), null,
    choice('Message beside the list', {layout: 'side', hideMessage: false}), choice('Message below the list', {layout: 'below', hideMessage: false}), choice('No message', {hideMessage: true}, 'F8'), null,
    choice('Compact', {spacing: 'compact'}), choice('Normal', {spacing: 'default'}), choice('Relaxed', {spacing: 'relaxed'}), null,
    choice('Sort by date', {sort: 'at'}), choice('Sort by name', {sort: 'who'}), choice('Sort by subject', {sort: 'subject'}),
    choice(look.sort === 'at' ? 'Newest first' : 'A to Z', {reverse: false}), choice(look.sort === 'at' ? 'Oldest first' : 'Z to A', {reverse: true})]);
}
function appMenu() {
  menu($('app-menu'), [{label: 'New message', icon: 'write', key: 'N', run: () => write()}, {label: 'Check for new mail', icon: 'refresh', key: DESKTOP ? 'F5' : '', run: refresh}, null, {label: 'People', icon: 'people', run: () => openPage('people')}, {label: 'Settings', icon: 'gear', run: () => openPage('settings')}]);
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
  if (at('[data-write]')) return write();
  if (b = at('[data-folder]')) return goFolder(b.dataset.folder);
  if (at('[data-k="fold"]')) return changeLook({hideBoxes: !look.hideBoxes});
  if (at('[data-k="theme"]')) return setTheme(document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark');
  if (b = at('[data-space]')) return b.dataset.space ? openPage(b.dataset.space) : showTab(null);
  if (b = at('[data-notice]')) return b.dataset.notice === 'clau' ? connectAgain() : openSettings(b.dataset.notice);
  if (b = at('[data-cat]')) return openSettings(b.dataset.cat);
  if (b = at('[data-person]')) { e.preventDefault(); return b.closest('#names') ? showPerson(b.dataset.person) : openPerson(b.dataset.person); }
  if (b = at('[data-do]')) return personDo(b.dataset.do);
  if (b = at('[data-conv]')) { const t = conv(b.dataset.conv); return openTab({key: t.key, t, folder: placeIn(t, '')}); }
  if (at('[data-more]')) { viewOf(current()).all = true; return drawMessage(); }
  if (b = at('[data-shut]')) return shutTab(b.dataset.shut);
  if (b = at('[data-tab]')) return showTab(b.dataset.tab);
  if (b = at('[data-act]')) return act(b.dataset.act);
  if (b = at('[data-only]')) { const o = b.dataset.only; V.only.delete(o) || V.only.add(o); return render(); }
  if (b = at('[data-by]')) { const by = b.dataset.by; return changeLook(look.sort === by ? {reverse: !look.reverse} : {sort: by, reverse: false}); }
  if (at('[data-blocked]')) { V.showBlocked = !V.showBlocked; return drawPeople(); }
  if (at('[data-star]')) return act('star', [rows.find(r => r.key === at('#rows .row').dataset.key)]);
  if (b = at('#rows .row')) return choose(b.dataset.key, {add: e.ctrlKey || e.metaKey, range: e.shiftKey});
  if (V.peek && !at('#folders, #fold-folders')) { V.peek = false; frame(); }
});
document.addEventListener('dblclick', e => { if (e.target.closest('#rows .row') && !e.target.closest('[data-star]') && !several()) openChosen(); });
// The middle button closes a tab, and opens a conversation in one
document.addEventListener('auxclick', e => {
  if (e.button !== 1) return;
  const tab = e.target.closest('.tab')?.querySelector('[data-shut]'), row = e.target.closest('#rows .row');
  if (tab) shutTab(tab.dataset.shut);
  else if (row) openTab(rows.find(r => r.key === row.dataset.key));
});

// The letters: what each does to what's selected (docs/ona-desktop-ui.md)
const BIN = ['delete', 'drop'];
const KEYS = {a: ['archive'], s: ['star'], m: ['read', 'unread'], v: ['move'], p: ['pin'], Delete: BIN, ...(/Mac/.test(navigator.platform) ? {Backspace: BIN} : {}), r: ['reply'], f: ['forward']};
function onKey(e) {
  if (!built || e.altKey || $('box-back')) return;
  const el = document.activeElement, run = f => { e.preventDefault(); f(); }, ctrl = e.ctrlKey || e.metaKey, key = e.key.length === 1 ? e.key.toLowerCase() : e.key;
  // In a browser, F5 and Ctrl with N, R, L or W are the browser's
  if (key === 'F5' && DESKTOP) return run(refresh);
  if (key === 'F8') return run(() => changeLook({hideMessage: !look.hideMessage}));
  if (ctrl && e.shiftKey && key === 'k') return run(() => { V.tab = null; showFilter(look.hideFilter); });
  if (menuFrom || el.closest?.('#emoji-pop')) return;
  const typing = el.matches?.('input, textarea'), list = !V.tab && (el === document.body || el === $('rows'));
  const does = ids => { const rs = picked(), a = actions(rs).find(a => ids.includes(a.id)); if (a) run(() => { if (!e.repeat) a.run(); }); };
  // With only one person to answer, a reply
  const replyAll = () => does([actions(picked()).some(a => a.id === 'all') ? 'all' : 'reply']);
  if (ctrl) {
    if (key === 'Tab' && V.tabs.length) return run(() => { const all = [null, ...V.tabs.map(x => x.key)]; showTab(all.at((all.indexOf(V.tab) + (e.shiftKey ? -1 : 1)) % all.length)); });
    if (typing) return;
    if (key === 'a' && list && V.folder !== 'drafts') return run(() => { V.sel = new Set(rows.map(r => r.key)); V.thread ||= rows[0]?.key || null; render(); });
    if (key === 'z' && !$('toast').hidden && $('undo')) return run(() => $('undo').click());
    if (!DESKTOP) return;
    if (key === 'r' && e.shiftKey) return run(replyAll);
    if (e.shiftKey) return;
    if (key === 'w') return run(() => { if (V.tab) shutTab(V.tab); });
    if (key === 'n') return run(() => { if (!e.repeat) write(); });
    if (key === 'r') return run(() => does(['reply']));
    if (key === 'l') return run(() => does(['forward']));
    return;
  }
  const arrow = /^(Arrow(Up|Down)|Page(Up|Down)|Home|End)$/.test(key);
  if (el === $('q')) {
    if (key === 'Escape') return run(() => { clearTimeout(searchTimer); $('q').value = ''; setQuery(''); $('rows').focus(); });
    if (key === 'ArrowDown' || key === 'Enter') return run(() => { clearTimeout(searchTimer); if (V.query !== $('q').value) setQuery($('q').value); $('rows').focus(); if (!current()) stepTo('Home'); });
    return;
  }
  if (el === $('words')) {
    if (key === 'Escape') return run(() => { clearTimeout(searchTimer); V.words = $('words').value = ''; render(); $('rows').focus(); });
    if (key === 'ArrowDown' || key === 'Enter') return run(() => { clearTimeout(searchTimer); V.words = $('words').value; render(); $('rows').focus(); if (!current()) stepTo('Home'); });
    return;
  }
  if (el === $('who')) {
    if (key === 'Escape' && el.value) return run(() => { clearTimeout(searchTimer); V.who = el.value = ''; drawPeople(); });
    if (key === 'ArrowDown' || key === 'Enter') return run(() => { clearTimeout(searchTimer); V.who = el.value; drawPeople(); $('names').focus(); stepPerson('Home'); });
    return;
  }
  if (typing) return;
  if (el === $('names') && arrow) return run(() => stepPerson(key));
  if (el === $('names') && key === 'Enter') return run(() => $('person').focus());
  if (el.dataset?.split && /^Arrow/.test(key)) return run(() => {
    const r = el.getBoundingClientRect(), by = /Right|Down/.test(key) ? 16 : -16;
    resize(el.dataset.split, r.left + by, r.top + by); keepLook();
  });
  if (el.dataset?.tab !== undefined && /^Arrow(Left|Right)$/.test(key)) return run(() => { const all = [...$('tabs').querySelectorAll('[data-tab]')]; all.at((all.indexOf(el) + (key === 'ArrowRight' ? 1 : -1)) % all.length).focus(); });
  if (key === '/' && V.tab === 'people') return run(() => { $('who').focus(); $('who').select(); });
  if (key === '/') return run(() => { if (V.tab) showTab(null); $('q').focus(); $('q').select(); });
  if (key === 'n') return run(() => { if (!e.repeat) write(); });
  if (key === 'r' && e.shiftKey) return run(replyAll);
  if (key === 'Escape' && V.peek) return run(() => { V.peek = false; frame(); });
  if (list) {
    if (arrow) return run(() => stepTo(key, {held: e.repeat, range: e.shiftKey && V.folder !== 'drafts'}));
    if (key === 'Enter') return run(openChosen);
    if (key === 'Escape' && several()) return run(() => { pick(V.thread); render(); });
  }
  if (KEYS[key] && !e.shiftKey) return does(KEYS[key]);
  // Out of a tab, or out of the message and back to the list
  if (key === 'Escape' && V.tab) return run(() => shutTab(V.tab));
  if (key === 'Escape' && $('readw').contains(el)) run(() => $('rows').focus());
}
document.addEventListener('keydown', onKey);

// ---------- the app ----------
// A notification's click and the tray's Write (desktop.go's goTo), or the
// address when another page was showing (/#open=…, /#write)
let going = null, writeSoon = false;
window.onaGo = (what, id) => {
  if (what === 'write') return S ? write() : void (writeSoon = true);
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
  const place = placeIn(t, V.folder);
  if (!place) return;
  if (place !== V.folder) { V.folder = place; V.query = $('q').value = ''; }
  V.tab = null; clearFilter(); pick(t.key);
  look.hideMessage = false;
}
function firstHash() {
  const go = /^#(write|settings|open=([0-9a-f]{64}))$/.exec(location.hash);
  if (!go) return;
  history.replaceState(null, '', location.pathname);
  if (go[1] === 'settings') return openSettings('settings');
  window.onaGo(go[2] ? 'open' : 'write', go[2]);
}

// Making keys, using yours or connecting Clau (shared.js draws it), in place
// of everything else. Once it's done, Ona starts on Mail.
function firstScreen() {
  if (built) { shutMenu(); hideSecret(); }
  built = false;
  V.tab = V.person = null; V.tabs = []; V.cat = 'look';
  renderWelcome();
}
function connectAgain() { V.reconnect = true; V.reconnectSent = false; render(); }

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
    if (writeSoon && S) { writeSoon = false; write(); }
  }, after);
}
loadLook().then(() => { firstHash(); poll(); });

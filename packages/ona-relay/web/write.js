// The write window (docs/ona-desktop-ui.md): one message being written, in a
// window of its own beside desktop.js's. In the apps it's a second window of
// Ona's (apps/ona-desktop/write.go); on the Umbrel, a window of the browser,
// or a frame inside the page when the browser won't open one. What's shared
// with the other pages is above, from shared.js.
//
// Its address says what to write: #new, #to=<someone's key>, #topic=<message> (to the same people,
// about something else), #reply=, #all= or #forward=<message>, #draft=<draft>;
// in the apps, &w= and the window's number.

const V = {folder: 'drafts', query: ''};
let [, what, about = '', number = 0] = /^#(new|to|topic|reply|all|forward|draft)(?:=([0-9a-f]{8,64}))?(?:&w=(\d+))?$/.exec(location.hash) || [, 'new'];
const FRAMED = parent !== window; // inside the inbox's page
const pause = ms => new Promise(done => setTimeout(done, ms));

// Tells Ona's main window what happened here: 'saved', 'sent', 'left'. The
// app passes it on, and acts on its own ones: 'ready', 'title', 'busy',
// 'stay', 'close', 'settings' (write.go).
const line = DESKTOP ? null : new BroadcastChannel('ona');
const tell = (did, more) => DESKTOP ? window.OnaDesktop.wrote({window: +number, did, ...more}).catch(() => {}) : Promise.resolve(line.postMessage({did, ...more}));

// ---------- the message ----------
let saver = null, files = null, answering = '', sending = false, done = false, named = '';
const box = name => $(`w-${name}`);
const written = () => ({to: box('to').value, cc: box('cc').value, bcc: box('bcc').value, subject: box('subject').value, text: box('text').value,
  font: box('text').look.font, fontSize: box('text').look.size, replyTo: answering, files: files.ids()});
const changed = () => { if (!done) saver.changed(written()); drawTitle(); };

// What the address asks for, as a draft; null while its message or draft
// isn't here yet
function asked() {
  const people = keys => keys.map(targetOf).join(', ');
  if (what === 'new') return {to: ''};
  if (what === 'to') return {to: targetOf(about)};
  if (what === 'draft') return S.drafts?.find(d => d.id === about) || null;
  const t = threads().find(x => x.messages.some(m => m.id === about));
  if (!t) return null;
  if (what === 'topic') return {to: t.people[0] === S.pubkey ? targetOf(S.pubkey) : people(t.people)};
  if (what === 'forward') return {to: '', ...forwardOf(t.messages.find(m => m.id === about), t.messages), fresh: true};
  // A reply left unfinished goes on
  const kept = draftOf(t);
  if (kept) return kept;
  const p = replyPeople(t, what === 'all');
  return {to: people(p.to), cc: people(p.cc), bccd: p.bccd, subject: t.subject ? `Re: ${t.subject}` : '', replyTo: (partOf(t.last) || t.last).id};
}

function write(d) {
  $('root').innerHTML = `<form class="write" id="write">
    <div class="wbar"><button class="main-btn" id="w-send" title="Send (Ctrl+Enter)">${icon('sent')}<span>Send</span></button>
      <button type="button" class="tool" id="w-attach" title="Attach files, up to 25 MB each. You can also drop them here (Ctrl+Shift+A)">${icon('clip')}<span class="lab">Attach</span></button>
      <button type="button" class="tool" id="w-discard" title="Delete this draft">${icon('trash')}<span class="lab">Discard</span></button>
      <span class="saved cut" id="w-saved" role="status"></span></div>
    <p class="notice" id="w-gate" hidden>Ona sends only from your Handshake name. <a href="./#settings" target="_blank" id="w-address">Add your address</a> to send. Until then, what you write is kept as a draft.</p>
    ${d.bccd ? '<p class="notice">You were Bcc’d: replying to all lets everyone see that you got this.</p>' : ''}
    <div class="heads"><div class="field" id="w-from-row"><span class="lbl">From</span><span class="cut" id="w-from"></span></div>
      <div class="field"><label class="lbl" for="w-to">To</label><input id="w-to" autocomplete="off" spellcheck="false" placeholder="ana@faro, separated by commas"><button type="button" class="tool" id="w-cc-open" title="Add people everyone sees">Cc</button><button type="button" class="tool" id="w-bcc-open" title="Add people nobody else sees">Bcc</button></div>
      <div class="field" id="w-cc-row" hidden><label class="lbl" for="w-cc">Cc</label><input id="w-cc" autocomplete="off" spellcheck="false"></div>
      <div class="field" id="w-bcc-row" hidden><label class="lbl" for="w-bcc" title="Nobody else sees who’s here">Bcc</label><input id="w-bcc" autocomplete="off" spellcheck="false"></div>
      <div class="field"><label class="lbl" for="w-subject">Subject</label><input id="w-subject" autocomplete="off"></div></div>
    ${fmtBar()}<textarea id="w-text" aria-label="Message"></textarea>
    <div class="wfiles" id="w-files"></div><div class="wout" id="w-out" role="alert"></div><input type="file" id="w-file" multiple hidden></form>`;
  const ta = box('text');
  wireFmt($('write').querySelector('.fmt'), ta);
  for (const f of ['to', 'cc', 'bcc']) suggester(box(f));
  saver = draftSaver(d.id || '', saying);
  files = attacher(box('files'), changed);
  wireAttach(box('attach'), box('file'), $('write'), files);
  answering = d.replyTo || '';
  for (const f of ['to', 'cc', 'bcc', 'subject', 'text']) box(f).value = d[f] || '';
  setLook(ta, d.font || '', d.fontSize || '');
  d.fresh ? files.forward(d.files) : files.set(d.files);
  if (!d.id) addSignature(ta);
  for (const f of ['to', 'cc', 'bcc', 'subject', 'text']) box(f).addEventListener('input', changed);
  for (const f of ['cc', 'bcc']) {
    const show = () => { box(`${f}-row`).hidden = false; box(`${f}-open`).hidden = true; };
    if (box(f).value.trim()) show();
    box(`${f}-open`).onclick = () => { show(); box(f).focus(); };
  }
  $('write').onsubmit = e => { e.preventDefault(); if (e.submitter?.id === 'w-send') post(); };
  // A picture copied elsewhere is attached
  $('write').addEventListener('paste', e => {
    if (!e.clipboardData.files.length || e.clipboardData.getData('text/plain')) return;
    e.preventDefault();
    e.stopPropagation();
    files.add([...e.clipboardData.files]);
  }, true);
  box('discard').onclick = discard;
  // In Settings, in the main window; without one, the link opens it
  box('address').onclick = e => {
    const main = FRAMED ? parent : opener;
    if (DESKTOP) tell('settings');
    else if (main?.onaSettings) { main.onaSettings('settings'); main.focus(); }
    else return;
    e.preventDefault();
  };
  if (d.id) isDraft(d.id);
  render();
  if (!box('to').value) box('to').focus();
  else if (!box('subject').value) box('subject').focus();
  else { ta.setSelectionRange(0, 0); ta.focus(); }
  if (d.fresh) changed();
}

// What the saver says; a draft kept is the main window's news too
function saying(text) {
  box('saved').textContent = box('saved').title = text;
  if (text && text !== 'Draft saved') return;
  isDraft(saver.id);
  tell('saved', {draft: saver.id});
}
// From now on this window is that draft's: loading it again opens it, and the
// main window finds it by its name instead of opening another
function isDraft(id) {
  history.replaceState(null, '', `${id ? `#draft=${id}` : '#new'}${number ? `&w=${number}` : ''}`);
  if (!DESKTOP) window.name = id ? `ona-draft-${id}` : '';
}

function drawTitle() {
  const now = box('subject').value.trim() || 'New message';
  if (now === named) return;
  named = now;
  document.title = `${now} – Ona`;
  if (FRAMED) parent.onaWriteTitle?.(now);
  tell('title', {title: now.slice(0, 200)});
}
function render() {
  if (!$('write')) return;
  drawTitle();
  box('gate').hidden = !!S.address;
  box('from-row').hidden = !S.address;
  box('from').textContent = S.address || '';
}
const closeThread = render;

// ---------- sending ----------
const lock = on => { for (const el of $('write').children) if (el !== box('out')) el.inert = on; };
async function post() {
  if (sending || done) return;
  const out = box('out'), d = written();
  if (!`${d.to}${d.cc}${d.bcc}`.trim()) { out.innerHTML = '<span class="bad">Add who it’s for first.</span>'; box('to').focus(); return; }
  if (files.busy) { out.textContent = 'Wait for the attachments to finish uploading.'; return; }
  sending = true;
  // What's typed while it's on its way would be in neither the message nor a draft
  lock(true);
  const draft = await holding(saver, box('send'), out), r = await send({...d, draft}, box('send'), out);
  sending = false;
  if (!r) { lock(false); if (!done) saver.changed(d); return; }
  done = true;
  if (draft) forgetDraft(draft);
  const others = r.deliveries.filter(x => x.label !== 'your copy'), got = others.filter(x => x.results.some(y => y.ok)), to = got.map(x => x.label).join(', ');
  await tell('sent', {to});
  if (got.length === others.length) return leave();
  // Some didn't get it: it stays, to say who. Sending it again would give
  // the others two
  out.insertAdjacentHTML('afterbegin', `<p>Sent to ${esc(to)}.</p>`);
  out.insertAdjacentHTML('beforeend', '<p><button type="button" class="btn" id="w-close">Close</button></p>');
  box('close').onclick = leave;
  box('close').focus();
}

async function discard() {
  if ((saver.id || saver.unsaved) && !confirm('Delete this draft? You can’t undo it.')) return;
  done = true;
  await saver.discard();
  await tell('saved', {draft: ''});
  leave();
}

// ---------- closing ----------
function leave() {
  done = true;
  if (DESKTOP) return tell('close');
  if (FRAMED) return parent.onaWriteShut();
  window.close();
  // A window you opened by its address isn't the page's to close
  setTimeout(() => location.replace('./'), 500);
}
// The window's X, Escape, or Ona quitting: what's written is kept first
let closing = false;
window.onaClose = async () => {
  tell('busy');
  if (closing || sending) return;
  if (done || !saver) return leave();
  closing = true;
  try {
    while (files.busy) { box('saved').textContent = 'Finishing the attachments…'; await pause(200); }
    await saver.flush();
    if (saver.unsaved) {
      await tell('stay');
      if (!confirm(`${box('saved').textContent}\n\nClose anyway, and lose what isn’t saved?`)) return;
    }
    leave();
  } finally { closing = false; }
};
// A browser's window closes at once: its last save goes on alone (api), but
// a long one can't
addEventListener('beforeunload', e => { if (!DESKTOP && !done && saver?.unsaved && box('text').value.length > 15000) { saver.flush(); e.preventDefault(); } });
addEventListener('pagehide', () => { if (!done) saver?.flush(); if (!DESKTOP) tell('left'); });

// ---------- keys ----------
document.addEventListener('keydown', e => {
  if (e.defaultPrevented || e.isComposing || e.altKey) return;
  const ctrl = e.ctrlKey || e.metaKey, key = e.key.toLowerCase(), run = f => { e.preventDefault(); if (!e.repeat) f(); };
  // Esc shuts what's open over the message first
  if (key === 'escape') return $('sig-back')?.hidden === false ? undefined : run(window.onaClose);
  if (DESKTOP && (key === 'f5' || ctrl && key === 'r')) return run(() => {});
  if (!ctrl || !saver) return;
  if (key === 'enter') return run(post);
  if (key === 's' && !e.shiftKey) return run(() => { changed(); saver.flush(); });
  if (key === 'a' && e.shiftKey) return run(() => box('attach').click());
  if (key === 'w' && DESKTOP) return run(window.onaClose);
});

// ---------- opening ----------
const waiting = html => { $('root').innerHTML = `<div class="wait">${html}</div>`; };
(async () => {
  tell('ready');
  for (let tries = 0; ; tries++) {
    try {
      S = await api('GET', 'api/inbox');
      if (!S.connected) waiting('Sign in to Ona first, in its main window.');
      else {
        S.marks ||= {};
        const d = asked();
        if (d) return write(d);
        // Mail so new that it isn't here yet, or gone
        if (tries > 5 && !S.refreshing) return waiting(`This ${what === 'draft' ? 'draft' : 'message'} isn’t here any more.`);
      }
    } catch (e) { waiting(`<span class="bad">${esc(e.message)}</span>`); }
    await pause(1500);
  }
})();
// Your address may have been added meanwhile, in the other window
addEventListener('focus', async () => { if ($('write') && !S.address) try { S = await api('GET', 'api/inbox'); render(); } catch (e) {} });

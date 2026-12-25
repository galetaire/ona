// Tests shared.js on its own, with no page: web_test.go runs it (or
// node --test shared_test.js, in this folder).
const {test} = require('node:test');
const assert = require('node:assert/strict');
const fs = require('fs'), path = require('path'), vm = require('vm');

const code = fs.readFileSync(path.join(__dirname, 'shared.js'), 'utf8');
const ME = 'a1'.repeat(32), ANA = 'b2'.repeat(32), MARC = 'c3'.repeat(32), LAIA = 'd4'.repeat(32);
// shared.js as a page has it, with this status and view
function page(status = {}, view = {}) {
  const document = {documentElement: {dataset: {}}, addEventListener() {}, getElementById: () => null};
  const it = vm.createContext({document, window: {}, EMBED: false, render() {}, closeThread() {}, V: {folder: 'inbox', query: '', ...view}});
  vm.runInContext(code, it);
  it.status = {pubkey: ME, messages: [], marks: {}, contacts: {}, known: {}, folders: {}, ...status};
  vm.runInContext('S = status', it);
  // Plain values out: another context's arrays aren't this one's
  const run = src => { const r = vm.runInContext(src, it); return r === undefined ? r : JSON.parse(JSON.stringify(r)); };
  return Object.assign(run, {it});
}
let at = 1000;
const mail = (id, from, to, subject, more = {}) => ({id, from, to, subject, content: subject, createdAt: at++, ...more});

// ---------- Markdown ----------
const run = page();
const md = text => run(`md(${JSON.stringify(text)})`);

// Every tag and attribute md may make. Anything else in its HTML came from
// the message, which must never happen.
const TAG = new RegExp('^<(?:/?(?:p|strong|em|del|sup|code|pre|ul|li|blockquote|h[3-6]|table|thead|tbody|tr)|/?ol|ol start="\\d+"|hr|br|/?div|div class="(?:sig|table)"|/?t[hd]|t[hd] class="al-[cr]"|/a'
  + '|a href="(?:https?://|mailto:|nostr:)[^"<>]*" target="_blank" rel="noopener noreferrer")>$', 'i');
function safe(text) {
  for (const edit of [false, true]) {
    const html = run(`md(${JSON.stringify(text)}, 0, ${edit})`);
    const rest = html.replace(/<[^<>]*>/g, tag => { assert.match(tag, TAG, `from ${JSON.stringify(text)}`); return ''; });
    assert.doesNotMatch(rest, /[<>]/, `from ${JSON.stringify(text)}: ${html}`);
  }
}

test('Markdown shows as formatting', () => {
  assert.equal(md('**b** *i* ~~s~~ x^2^ `c`'), '<p><strong>b</strong> <em>i</em> <del>s</del> x<sup>2</sup> <code>c</code></p>');
  assert.equal(md('- a\n- b'), '<ul><li>a</li><li>b</li></ul>');
  assert.equal(md('3. a\n4. b'), '<ol start="3"><li>a</li><li>b</li></ol>');
  assert.equal(md('> a\n> > b'), '<blockquote><p>a</p><blockquote><p>b</p></blockquote></blockquote>');
  assert.equal(md('# T'), '<h3>T</h3>');
  assert.equal(md('```\n<b>\n```'), '<pre><code>&lt;b&gt;</code></pre>');
  assert.equal(md('| A |\n| --: |\n| 1 |'), '<div class="table"><table><thead><tr><th class="al-r">A</th></tr></thead><tbody><tr><td class="al-r">1</td></tr></tbody></table></div>');
  assert.equal(md('hi\n\n-- \nAna'), '<p>hi</p><div class="sig"><p>Ana</p></div>');
  // md's own marker characters, sent in a message, are only dropped
  assert.equal(md('\u00005\u0000 `c`'), '<p>5 <code>c</code></p>');
  assert.equal(md('see https://ona.example/a.'), '<p>see <a href="https://ona.example/a" target="_blank" rel="noopener noreferrer">https://ona.example/a</a>.</p>');
});

test('links go only to web, mail and nostr addresses', () => {
  for (const url of ['https://a.example', 'http://a.example', 'mailto:ana@faro', 'nostr:npub1x']) assert.match(md(`[x](${url})`), /<a href="/);
  for (const url of ['javascript:alert(1)', 'JaVaScRiPt:alert(1)', 'data:text/html,x', 'vbscript:x', 'file:///c:/x', '//a.example', '/setup', '\u0001javascript:x', ' javascript:x']) assert.doesNotMatch(md(`[x](${url})`), /<a /, url);
});

test('nothing in a message becomes HTML of its own', () => {
  for (const text of [
    '<script>alert(1)</script>', '<img src=x onerror=alert(1)>', '**<b onclick=x>**', '`<i>`', '# <svg onload=x>', '- <iframe>', '> <style>', '| <b> | x |\n| --- | --- |\n| <i> | "\' |',
    '```"><script>\n<x>\n```', '[<img src=x>](https://a.example)', '[x](https://a.example/"onmouseover="x)', "[x](https://a.example/'x)", 'https://a.example/"onclick="x', 'https://a.example/<script>',
    '[a](https://a.example) `[b](https://b.example)`', '\u00000\u0000', '`a`\u00000\u0000', '[`x`](https://a.example/`y`)', '-- \n<b>', '&lt;b&gt; &amp; &#60;b&#62;', '^<b>^', '~~<b>~~', '__<b>__',
  ]) safe(text);
});

test('nor does any mix of marks and HTML', () => {
  const bits = ['<', '>', '"', "'", '&', '`', '```', '\n', '\n\n', '*', '**', '_', '__', '~~', '^', '[', ']', '(', ')', '](', 'https://a.example/', 'javascript:', 'mailto:', '- ', '1. ', '> ', '# ', '|', '| --- |', '-- \n',
    '<script>', '</p>', '<img src=x onerror=y>', 'onclick=', '\u0000', '0', ' ', 'word', '\\|', '---'];
  let seed = 7;
  const next = n => { seed = seed * 48271 % 2147483647; return seed % n; };
  for (let i = 0; i < 4000; i++) safe(Array.from({length: 1 + next(14)}, () => bits[next(bits.length)]).join(''));
});

test('one-line previews drop the marks and the signature', () => {
  assert.equal(run(`plain('**Hi** [there](https://a.example)\\n\\n-- \\nAna')`).trim(), 'Hi there');
});

// ---------- conversations and folders ----------
test('a key as an npub', () => {
  // NIP-19's own example
  assert.equal(run(`toNpub('7e7e9c42a91bfef19fa929e5fda1b72e0ebc1a4c1141673e2794234d86addf4e')`), 'npub10elfcs4fr0l0r8af98jlmgdh9c8tcxjvz9qkw038js35mp4dma8qzvjptg');
});

test('mail gathers into conversations', () => {
  const messages = [mail('1', ANA, [ME], 'Plans'), mail('2', ME, [ANA], 'Re: plans'), mail('3', MARC, [ME], 'Plans'), mail('4', ANA, [ME, MARC], 'Plans'),
    mail('5', ME, [ANA], 'New name', {replyTo: '1'}), mail('6', ANA, [ME], ''), mail('7', ANA, [ME], '')];
  assert.deepEqual(page({messages})('threads().map(t => t.messages.map(m => m.id).join())'), ['6,7', '1,2,5', '4', '3']);
});

test('each folder shows its own mail', () => {
  const messages = [mail('in', ANA, [ME], 'in'), mail('out', ME, [ANA], 'out'), mail('new', LAIA, [ME], 'new'), mail('odd', MARC, [ME], 'odd'), mail('arch', ANA, [ME], 'arch'), mail('box', ANA, [ME], 'box'),
    mail('lost', ANA, [ME], 'lost'), mail('bin', ANA, [ME], 'bin'), mail('back1', ANA, [ME], 'back'), mail('back2', ANA, [ME], 'back')];
  const marks = {arch: {folder: 'archive'}, box: {folder: 'archive', box: 'b1'}, lost: {folder: 'archive', box: 'gone'}, bin: {folder: 'trash'}, back1: {folder: 'archive'}, in: {starred: true}};
  const it = page({messages, marks, known: {[ANA]: true}, folders: {b1: 'Bills'}, unverified: {[MARC]: 'No name.'}}, {query: 'NÉW'});
  const inside = f => it(`threads().map(t => shown(t, '${f}')).filter(Boolean).flat().map(m => m.id).sort()`);
  assert.deepEqual(inside('inbox'), ['back1', 'back2', 'in']);
  assert.deepEqual(inside('requests'), ['new']);
  assert.deepEqual(inside('unverified'), ['odd']);
  assert.deepEqual(inside('sent'), ['out']);
  assert.deepEqual(inside('starred'), ['in']);
  assert.deepEqual(inside('archive'), ['arch', 'lost']); // its folder is gone, so it's in Archive
  assert.deepEqual(inside('box:b1'), ['box']);
  assert.deepEqual(inside('trash'), ['bin']);
  assert.deepEqual(inside('search'), ['new']);
});

test('a filter has words of its own', () => {
  const it = page({messages: [mail('1', ANA, [ME], 'Harbour maps')]}, {query: 'walk'});
  const matches = words => it(`threads().map(t => matches(t, t.messages${words === undefined ? '' : `, ${JSON.stringify(words)}`}))`)[0];
  assert.equal(matches(), false);
  assert.equal(matches('hárbour MAPS'), true);
  assert.equal(matches('harbour walk'), false);
});

// Archiving two conversations one after another: the first answer, which
// doesn't have the second yet, mustn't bring it back for a moment
test('changes on their way to the server stay made', async () => {
  const run = page({messages: [mail('1', ANA, [ME], 'One'), mail('2', MARC, [ME], 'Two')], marks: {2: {read: true}}});
  const server = {1: {}, 2: {read: true}}, answers = [];
  run.it.toast = text => { run.it.said = text; };
  run.it.fetch = (path, {body}) => new Promise((done, fail) => {
    const {ids, folder} = JSON.parse(body);
    answers.push(ok => {
      if (!ok) return fail(new Error('gone'));
      for (const id of ids) server[id] = {...server[id], folder};
      done({ok: true, status: 200, json: async () => JSON.parse(JSON.stringify({...run.it.status, marks: server}))});
    });
  });
  vm.runInContext("var both = [setMarks([S.messages[0]], {folder: 'archive'}), setMarks([S.messages[1]], {folder: 'archive'})]", run.it);
  const folders = () => run("['1', '2'].map(id => S.marks[id].folder || '')");
  assert.deepEqual(folders(), ['archive', 'archive']);
  answers[0](true);
  await run.it.both[0];
  assert.deepEqual(folders(), ['archive', 'archive']);
  // The second is refused: only that one goes back
  answers[1](false);
  await run.it.both[1];
  assert.deepEqual(folders(), ['archive', '']);
  assert.equal(run('S.marks[2].read'), true);
});

test('People: who, why, and what can be done', () => {
  const ZOE = 'e5'.repeat(32), run = page({
    messages: [mail('1', ANA, [ME], 'a'), mail('2', ME, [ANA], 'b'), mail('3', MARC, [ME], 'c'), mail('4', LAIA, [ME], 'd'), mail('5', ZOE, [ME], 'e')],
    contacts: {[ANA]: 'ana@faro', [MARC]: 'marc@tramuntana', [LAIA]: 'laia@horta'}, known: {[ANA]: true, [MARC]: true},
    accepted: {[MARC]: 1766600000}, unverified: {[ZOE]: 'No record.'}, blocked: {},
  });
  const of = key => run(`(p => [p.status, personActs(p).map(a => a.id).join(' '), personHow(p)])(everyone().find(p => p.key === '${key}'))`);
  const [status, acts, how] = of(ANA);
  assert.deepEqual([status, acts], ['known', 'block forget']);
  assert.match(how, /written to them/);
  // Accepted, never written to: that can be taken back
  assert.deepEqual(of(MARC).slice(0, 2), ['known', 'unaccept block forget']);
  assert.match(of(MARC)[2], /You accepted them on/);
  assert.deepEqual(of(LAIA).slice(0, 2), ['request', 'accept block forget']);
  assert.deepEqual(of(ZOE).slice(0, 2), ['unverified', 'recheck block forget']);
  assert.match(of(ZOE)[2], /No record\./);
  vm.runInContext(`S.blocked['${LAIA}'] = 1`, run.it);
  assert.deepEqual(of(LAIA).slice(0, 2), ['blocked', 'unblock']);
  const found = query => run(`peopleFound(${JSON.stringify(query)}).map(p => p.key)`);
  assert.deepEqual(found('FARO ana'), [ANA]);
  assert.deepEqual(found(run(`toNpub('${ZOE}')`)), [ZOE]);
  assert.equal(found('').length, 4);
  assert.deepEqual(found('faro marc'), []);
});

// The first screen: without a signer, when connecting Clau again, and while
// new keys are shown, wherever they were asked for
test('the first screen shows when it should', () => {
  assert.equal(page({connected: true})('welcoming()'), false);
  assert.equal(page({connected: false})('welcoming()'), true);
  assert.equal(page({connected: true}, {reconnect: true})('welcoming()'), true);
  assert.equal(page({connected: true})('newKeys = {}, welcoming()'), true);
});

test('replies go to the right people', () => {
  const to = (messages, all) => page({messages})(`replyPeople(threads()[0], ${all})`);
  const group = [mail('1', ANA, [ME, MARC, LAIA], 'g', {cc: [LAIA]})];
  assert.deepEqual(to(group, false), {to: [ANA], cc: [], bccd: false});
  assert.deepEqual(to(group, true), {to: [ANA, MARC], cc: [LAIA], bccd: false});
  // Bcc'd: replying to all would tell everyone
  assert.equal(to([mail('1', ANA, [MARC], 'g')], true).bccd, true);
  // Nobody has answered yours yet: to who it was to
  assert.deepEqual(to([mail('1', ME, [ANA], 'g')], true).to, [ANA]);
});

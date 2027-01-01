// Loads the page's scripts without a browser: deno run --allow-read page_test.js <web folder>
const web = Deno.args[0];
const read = (f) => Deno.readTextFileSync(`${web}/${f}`);
let bad = 0;
const check = (ok, what) => { if (!ok) { bad++; console.error(`page: ${what}`); } };

// Just enough of a browser for app.js.
class Node {
  constructor(tag) { Object.assign(this, { tag, children: [], heard: {}, attributes: {}, dataset: {}, className: '', hidden: false, disabled: false, value: '', own: '' }); }
  append(...c) { this.children.push(...c); for (const x of c) if (x.src) x.onload?.(); }
  replaceChildren(...c) { this.own = ''; this.children = c; }
  remove() {} focus() { this.top.activeElement = this; } select() {} setSelectionRange() {}
  setAttribute(k, v) { this.attributes[k] = v; }
  removeAttribute(k) { delete this.attributes[k]; }
  addEventListener(k, f) { this.heard[k] = f; }
  contains(x) { return this.all.includes(x); }
  get classList() { return { toggle() {} }; }
  get all() { return this.children.flatMap((c) => c instanceof Node ? [c, ...c.all] : []); }
  get tagName() { return this.tag.toUpperCase(); }
  // It knows ".name" and ".name tag".
  querySelector(s) {
    const [name, tag] = s.slice(1).split(' '), e = this.all.find((e) => e.className.split(' ').includes(name));
    return (tag ? e?.all.find((x) => x.tag === tag) : e) || null;
  }
  get textContent() { return this.own + this.children.map((c) => c instanceof Node ? c.textContent : String(c)).join('\n'); }
  set textContent(t) { this.children = []; this.own = String(t); }
}
for (const p of ['type', 'href', 'title', 'required', 'maxLength', 'placeholder']) Node.prototype[p] = '';

function start(language) {
  const ids = {}, wanted = [...read('index.html').matchAll(/data-word="(\w+)"/g)].map((m) => Object.assign(new Node('p'), { dataset: { word: m[1] } }));
  const document = {
    head: new Node('head'), body: new Node('body'), documentElement: new Node('html'), hidden: false, activeElement: null,
    getElementById: (id) => ids[id] ||= new Node(id), createElement: (t) => new Node(t),
    querySelectorAll: () => wanted, addEventListener() {}, execCommand: () => true,
  };
  const run = new Function('document', 'navigator', 'location', 'parent', 'addEventListener', 'setTimeout', 'clearTimeout',
    `${read('words.js')}\n${read('app.js')}\nreturn { page, W, WORDS, LANG };`);
  Node.prototype.top = document;
  const app = run(document, { languages: [language] }, { search: '' }, {}, () => {}, () => 0, () => {});
  return { ...app, ids, wanted, document };
}

const now = new Date().toISOString();
const song = (id, state, more) => ({ id, state, title: `Song ${id}`, artists: ['Band'], seconds: 200, list: 'My List', ...more });
const closed = 'the folder of this artist is locked or only a link, so its songs wait';
const status = {
  version: '1', talk: 1, ours: 1, alive: now, now, last: now, next: now, running: false, spotify: true, answers: {}, double: 1,
  lists: [{ name: 'My List', link: 'https://example.com', kind: 'playlist', songs: 5, here: 1, gone: 1 }],
  songs: [song('a', '', { error: closed }), song('b', 'failed', { error: 'download: offline', next: now }), song('c', 'gone'),
    song('d', 'nomatch', { offer: { id: 'x', title: 'Near', artists: ['Else'], seconds: 201 } })],
  filed: [song('e', 'here', { filed: now }), song('f', 'here', { filed: now, doubt: 'a guess', upload: 'Up', uploader: 'Someone' })],
  strange: [song('g', 'here', { file: 'Band/Singles/Live.opus' })],
  twins: [{ title: 'Two', artists: ['Band'], files: [{ path: 'a/b.mp3', seconds: 1, size: 5e6 }, { path: 'a/c.mp3', seconds: 1, size: 5e6 }] }],
};

const { WORDS } = start('en');
const same = (a, b, at) => {
  for (const k of new Set([...Object.keys(a), ...Object.keys(b)])) {
    if (at === 'errors' ? !(k in b) : typeof a[k] !== typeof b[k]) check(false, `${at} ${k} is not in both languages`);
    else if (at !== 'errors' && typeof a[k] === 'object') same(a[k], b[k], k);
    else if (typeof a[k] === 'function' && a[k].length !== b[k].length) check(false, `${k} takes other values in German`);
  }
};
same(WORDS.en, WORDS.de, 'words');

for (const language of ['en', 'de']) {
  const { page, W, LANG, ids, wanted, document } = start(language);
  check(LANG === language, `${language} was asked for, but it speaks ${LANG}`);
  for (const e of wanted) check(typeof W[e.dataset.word] === 'string', `index.html wants the word ${e.dataset.word}`);
  page.show(structuredClone(status));
  const fine = (what) => {
    const text = [ids.state, ids.alarm, ids.tabs, ids.view].map((e) => e.textContent).join('\n');
    check(!/undefined|NaN|\[object|\bnull\b/.test(text), `${language}, ${what}: ${text}`);
    return text;
  };
  const press = (name) => ids.view.all.find((e) => e.tag === 'button' && e.textContent === name)?.heard.click?.({ target: new Node('x') });
  for (const tab of ['decide', 'lists', 'missing', 'filed', 'twins']) {
    const button = ids.tabs.all.find((e) => e.attributes.id === `tab-${tab}` || e.id === `tab-${tab}`);
    check(button, `${language}: no tab ${tab}`);
    button?.heard.click();
    check(ids.view.textContent, `${language}: the tab ${tab} is empty`);
    fine(tab);
  }
  ids.tabs.all.find((e) => (e.attributes.id || e.id) === 'tab-decide').heard.click();
  check(ids.view.textContent.includes('Live.opus'), `${language}: a strange file is not named`);
  press(W.another);
  check(!ids.view.textContent.includes('Live.opus'), `${language}: it still asks about a strange file`);
  ids.tabs.all.find((e) => (e.attributes.id || e.id) === 'tab-missing').heard.click();
  check(fine('missing').includes(W.errors[closed]), `${language}: it does not say why a song waits`);
  check(fine('missing').includes('offline'), `${language}: a failed song does not say why`);
  press(W.retry);
  check(!fine('after retry').includes('offline'), `${language}: the old error stays after a retry`);
  // A form stays while someone types, and goes once it is sent with Enter.
  press(W.own);
  const field = document.activeElement, form = ids.view.querySelector('.edit');
  check(field && form, `${language}: no form opens`);
  page.show(structuredClone(status));
  check(ids.view.querySelector('.edit') === form, `${language}: the form is drawn anew while someone types`);
  field.value = 'https://youtu.be/aaaaaaaaaaa';
  form.heard.submit({ preventDefault() {} });
  const took = { ...status, answers: new Proxy({}, { has: () => true, get: () => '' }) };
  page.show(took); // the helper took it
  check(!ids.view.querySelector('.edit'), `${language}: the form stays after Enter`);
  // The answer to one form leaves the next one alone.
  const opens = () => ids.view.all.filter((e) => e.tag === 'button' && e.textContent === W.own);
  opens()[0].heard.click();
  ids.view.querySelector('.edit').heard.submit({ preventDefault() {} });
  opens().at(-1).heard.click();
  const next = ids.view.querySelector('.edit');
  page.show(took);
  check(next && ids.view.querySelector('.edit') === next, `${language}: another form closes while someone types`);
  ids.view.all.find((e) => e.tag === 'button' && e.textContent === W.cancel).heard.click();
  const empty = Object.keys(W.errors).find((e) => e.includes('-new-library'));
  page.show({ ...status, error: `/data/music: ${empty}` });
  check(ids.alarm.textContent === W.errors[empty], `${language}: an empty library is not explained`);
  // Moving the work from the helper into the plugin.
  for (const inside of [false, true]) { page.show({ ...status, inside, spotify: false }); fine(`inside ${inside}`); page.show({ ...status, inside, refused: true }); fine('refused'); }
  for (const how of ['offer', 'old', 'proxy', 'now', 'done']) {
    page.show({ ...status, move: how });
    check(!ids.move.hidden && ids.move.textContent && !/undefined/.test(ids.move.textContent), `${language}: nothing about the move "${how}"`);
  }
  page.show({ ...status, move: 'offer' });
  ids.move.all.find((e) => e.textContent === W.moveMore).heard.click();
  check(ids.move.textContent.includes(W.moveKey), `${language}: the missing Spotify key is not named`);
  ids.move.all.find((e) => e.textContent === W.move).heard.click();
  check(ids.move.all.find((e) => e.textContent === W.move).disabled, `${language}: the move can be asked for twice`);
  page.show({ ...status, move: '' });
  check(ids.move.hidden, `${language}: the offer stays`);
  for (const t of ['no folder', 'silent', 'unsaved', 'other']) { page.trouble(t); check(ids.alarm.textContent, `${language}: nothing about "${t}"`); fine(t); }
}
if (bad) Deno.exit(1);
console.log('the page speaks both languages');

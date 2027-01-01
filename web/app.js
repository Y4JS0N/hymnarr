'use strict';
// The page may load scripts and nothing else, so it asks for the status with
// script tags; each answer calls one of the functions in `page`.
const $ = (id) => document.getElementById(id);
const STEP = 100; // rows shown at once
const PATIENCE = 20e3; // HolyArrs answers in 10 seconds, also when the plugin does not
const HELPER_QUIET = 2 * 60e3, HELPER_BUSY = 30 * 60e3; // reading a large library takes a while

let status = null, trouble = '', tab = 'decide', query = '', turn = 0, tabChosen = false;
let skew = 0, silent = 0; // how far this clock is ahead of the server's; polls without an answer
const shown = {};          // rows shown per heading
const waiting = new Map(); // note id -> { since, song, done, form }
let showGone = false;      // removed songs are out of the way until asked for
let editing = null;        // { song, kind }: the row with an open form

function el(tag, props = {}, ...children) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (k.startsWith('on')) e.addEventListener(k.slice(2), v);
    else if (k in e) e[k] = v;
    else e.setAttribute(k, v);
  }
  e.append(...children.flat().filter((c) => c !== null && c !== undefined && c !== ''));
  return e;
}

function load(address) {
  return new Promise((ok) => {
    const s = document.createElement('script');
    const end = () => { clearTimeout(late); s.remove(); ok(); };
    // Over a connection that broke, as when a laptop slept, no word comes at all.
    const late = setTimeout(end, PATIENCE);
    s.onload = s.onerror = end;
    s.src = address;
    document.head.append(s);
  });
}

const page = {
  show(s) { heard(s); status = s; trouble = ''; settle(); draw(); },
  same(s) {
    const back = trouble;
    heard(s);
    status.alive = s.alive; trouble = '';
    back ? draw() : head();
    expire();
  },
  trouble(t) { silent = 0; trouble = t; draw(); },
  left(n) {
    if (n.error) finish(n.id, n.error);
    else if (waiting.has(n.id)) waiting.get(n.id).left = true;
  },
};
globalThis.page = page;

function heard(s) {
  silent = 0;
  if (s.now) skew = Date.now() - new Date(s.now);
}
const now = () => Date.now() - skew;

async function poll() {
  const version = /^[0-9a-f]{1,16}$/.test(status?.version) ? status.version : '0';
  silent++; // an answer sets it back, but any page may come in its place
  await load(`status/${version}.${++turn}.js`);
  if (silent === 3) { trouble = 'silent'; draw(); }
  const soon = waiting.size > 0 || status?.running;
  setTimeout(poll, document.hidden ? 15000 : soon ? 1000 : 4000);
}

// Notes to the helper.

function newID() {
  return Array.from(crypto.getRandomValues(new Uint8Array(12)), (b) => (b % 36).toString(36)).join('');
}

function encode(text) {
  let raw = '';
  for (const b of new TextEncoder().encode(text)) raw += String.fromCharCode(b);
  return btoa(raw).replaceAll('+', '-').replaceAll('/', '_').replaceAll('=', '');
}

async function send(ask, then = {}) {
  const id = newID();
  waiting.set(id, { since: Date.now(), song: ask.song || ask.link, ...then });
  if (!then.at) toast(W.sending);
  draw();
  await load(`note/${encode(JSON.stringify({ id, ...ask }))}.js`);
  // Without the plugin's word another page came in its place, such as a login,
  // or this page's address has ended.
  if (waiting.has(id) && !waiting.get(id).left) finish(id, W.silent);
}

function finish(id, error) {
  const w = waiting.get(id);
  if (!w) return;
  waiting.delete(id);
  if (error) toast((w.at ? `${w.at}: ` : '') + (W.errors[error] || error), true);
  else {
    if (!w.at) toast(w.done || W.done);
    w.after?.();
  }
  draw();
}

function settle() {
  for (const id of [...waiting.keys()]) if (id in (status.answers || {})) finish(id, status.answers[id]);
  expire();
}

function expire() {
  // While a song downloads the helper reads no notes, which can take a minute or two.
  for (const [id, w] of waiting) if (Date.now() - w.since > (w.at ? HELPER_BUSY : 5 * 60e3) || Date.now() - w.since > 20e3 && !alive()) finish(id, W.lost);
}

// The helper may take minutes to answer, so a pressed button counts at once. If
// the helper then refuses, the row comes back and the message names it.
const FORESEEN = {
  skip: { state: 'gone', offer: null }, bring: { state: '', error: '', asked: true }, retry: { state: '', error: '', asked: true },
  pick: { state: '', error: '', offer: null, asked: true }, refuse: { state: '', error: '', offer: null }, right: { doubt: false }, same: { file: '' }, other: { file: '' },
};
function foreseen() {
  const pressed = new Map([...waiting.values()].filter((w) => w.at).map((w) => [w.song, w.do]));
  const turned = (x) => pressed.has(x.id) ? { ...x, ...FORESEEN[pressed.get(x.id)] } : x;
  return {
    songs: (status.songs || []).map(turned), filed: (status.filed || []).map(turned),
    strange: (status.strange || []).map(turned).filter((x) => x.file),
    lists: (status.lists || []).filter((l) => pressed.get(l.link) !== 'drop'),
  };
}

const busy = (key) => [...waiting.values()].some((w) => w.song === key);

let toastTimer;
function toast(text, bad = false) {
  const t = $('toast');
  t.textContent = text;
  t.classList.toggle('bad', bad);
  t.hidden = false;
  clearTimeout(toastTimer);
  if (text !== W.sending) toastTimer = setTimeout(() => { t.hidden = true; }, bad ? 12000 : 5000);
}

// Words for times and songs.

const relative = new Intl.RelativeTimeFormat(LANG, { numeric: 'auto' });
function ago(iso) {
  const s = (new Date(iso) - now()) / 1000;
  const [n, unit] = Math.abs(s) < 5400 ? [s / 60, 'minute'] : Math.abs(s) < 129600 ? [s / 3600, 'hour'] : [s / 86400, 'day'];
  return relative.format(Math.round(n), unit);
}
const length = (s) => s ? `${Math.floor(Math.round(s) / 60)}:${String(Math.round(s) % 60).padStart(2, '0')}` : '';
const size = (bytes) => bytes ? `${(bytes / 1e6).toLocaleString(LANG, { minimumFractionDigits: 1, maximumFractionDigits: 1 })} MB` : '';
const name = (x) => x.title ? [(x.artists || []).join(', '), x.title].filter(Boolean).join(' – ') : x.upload || W.unnamed;
const GUIDE = 'https://github.com/Y4JS0N/hymnarr#with-the-helper';
const watch = (id) => `https://www.youtube.com/watch?v=${id}`;

const alive = () => status && now() - new Date(status.alive) < (status.running ? HELPER_BUSY : HELPER_QUIET);

function doing(d) {
  if (d === 'scan') return W.scan;
  if (d === 'unpack') return W.unpack;
  if (d?.startsWith('read ')) return W.reading(d.slice(5));
  if (d?.startsWith('look for ')) return W.seeking(d.slice(9));
  if (d?.startsWith('get ')) return W.getting(d.slice(4));
  return W.busy;
}

function head() {
  const s = status;
  let text = W.loading, alarm = '';
  if (trouble === 'no folder') [text, alarm] = ['', W.noFolder];
  else if (trouble === 'silent') [text, alarm] = ['', W.silent];
  else if (trouble === 'unsaved') [text, alarm] = ['', W.unsaved];
  else if (trouble === 'unreadable') [text, alarm] = ['', W.unreadable];
  else if (trouble === 'begins') text = W.unpack;
  else if (trouble) [text, alarm] = ['', W.errors[trouble] || W.begins(trouble)];
  else if (s && !s.version) text = W.notYetSetUp;
  else if (s && !alive()) [text, alarm] = ['', s.inside ? W.noWork : W.noHelper];
  else if (s) {
    text = s.running ? doing(s.doing) : s.last ? W.idle(ago(s.last), ago(s.next)) : W.never;
    if (s.error) alarm = W.errors[s.error] || W.errors[s.error.replace(/^\/.*?: /, '')] || W.trouble(s.error); // some name a folder first
    else if (s.refused) alarm = s.inside ? W.refused : `${W.refused} ${W.refusedHelper}`;
    else if ((s.talk || 0) < s.ours) alarm = W.oldHelper;
    else if (s.talk > s.ours) alarm = W.oldPlugin;
    else if (s.skipped?.length) alarm = W.skipped(s.skipped.slice(0, 3).join('; ') + (s.skipped.length > 3 ? '; …' : ''));
    else if (!s.spotify) alarm = s.inside ? W.noSpotify : W.noSpotifyHelper;
    if (s.proxy && !s.running) text += ` ${W.proxy}`;
  }
  // Set only what changed, or a screen reader says it again each time.
  if ($('state').textContent !== text) $('state').textContent = text;
  if ($('alarm').textContent !== alarm) $('alarm').textContent = alarm;
  $('alarm').hidden = !alarm;
  $('sync').disabled = Boolean(trouble) || !alive() || s.running || busy('sync');
}

// move offers to do the work here instead of in the helper.
let moving = false;
function move() {
  const s = status, how = trouble ? '' : s?.move;
  const box = $('move'), key = `${how} ${moving} ${busy('move')} ${s?.spotify && !s.key}`;
  box.hidden = !how;
  if (!how || box.dataset.drawn === key) return;
  box.dataset.drawn = key;
  const said = { offer: W.moveOffer, old: W.moveOld, stays: W.moveStays, proxy: W.moveProxy, now: W.moveNow, done: W.moveDone }[how];
  const ask = (next) => () => { moving = next; move(); };
  box.replaceChildren(el('p', {}, said), ...(how !== 'offer' ? [] : moving
    ? [el('p', { className: 'hint' }, W.moveHint), s.spotify && !s.key ? el('p', { className: 'sub bad-text' }, W.moveKey) : null,
      el('div', { className: 'acts' },
        el('button', { type: 'button', disabled: busy('move'), onclick: () => send({ do: 'move' }, { song: 'move', done: W.moveNow }) }, W.move),
        el('button', { type: 'button', className: 'quiet', onclick: ask(false) }, W.cancel))]
    : [el('button', { type: 'button', className: 'quiet', onclick: ask(true) }, W.moveMore)]).filter(Boolean));
}

// Rows.

// at names the row in case the helper refuses.
function act(word, key, ask, at, quiet = true) {
  return el('button', { type: 'button', className: quiet ? 'quiet' : '', disabled: busy(key), onclick: () => {
    if (editing?.song === key) editing = null;
    send(ask, { at, do: ask.do });
  } }, word);
}

function copy(link, e, said) {
  // The clipboard is closed to sandboxed pages; copying a selection works.
  const box = el('textarea', { value: link, className: 'aside' });
  document.body.append(box);
  box.select();
  const ok = document.execCommand('copy');
  box.remove();
  if (!e.detail) e.target.focus(); // pressed with a key
  if (ok) toast(said);
}

function copyButton(link) {
  return el('button', { type: 'button', className: 'quiet', onclick: (e) => copy(link, e, W.copied) }, W.copy);
}

// The frame may open no tab, and a plain click would load the site in the frame,
// where it is blocked. A new tab the person asks the browser for does work.
function outside(link, text) {
  return el('a', { href: link, title: W.newTab, onclick: (e) => {
    if (e.ctrlKey || e.metaKey || e.shiftKey) return;
    e.preventDefault();
    copy(link, e, `${W.copied} ${W.newTab}`);
  } }, text);
}

function offerRow(x) {
  const o = x.offer;
  return el('li', {},
    el('div', { className: 'what' },
      el('dl', { className: 'pair' },
        el('dt', {}, W.wanted), el('dd', { className: 'name' }, `${name(x)} ${length(x.seconds)}`),
        el('dt', {}, W.found), el('dd', {}, `${name(o)} ${length(o.seconds)}`),
        el('dt', {}, 'Link'), el('dd', {}, outside(watch(o.id), `youtu.be/${o.id}`)))),
    el('div', { className: 'acts' },
      act(W.use, x.id, { do: 'pick', song: x.id }, name(x), false),
      act(W.other, x.id, { do: 'refuse', song: x.id }, name(x)),
      act(W.skip, x.id, { do: 'skip', song: x.id }, name(x)),
      copyButton(watch(o.id))));
}

function strangeRow(x) {
  return el('li', {},
    el('div', { className: 'what' },
      el('dl', { className: 'pair' },
        el('dt', {}, W.wanted), el('dd', { className: 'name' }, `${name(x)} ${length(x.seconds)}`),
        el('dt', {}, W.file), el('dd', {}, x.file))),
    el('div', { className: 'acts' },
      act(W.same, x.id, { do: 'same', song: x.id }, name(x), false),
      act(W.another, x.id, { do: 'other', song: x.id }, name(x))));
}

function nameForm(x) {
  const title = el('input', { value: x.title, required: true, maxLength: 200 });
  const artists = el('input', { value: (x.artists || []).join(', '), required: true, maxLength: 200 });
  return el('form', {
    className: 'edit', onsubmit: (e) => {
      e.preventDefault();
      send({ do: 'name', song: x.id, title: title.value, artists: artists.value.split(',').map((a) => a.trim()).filter(Boolean) }, { after: closing() });
    },
  }, el('label', {}, W.songTitle, title), el('label', {}, W.artists, artists), formActs(x));
}

function linkForm(x) {
  const link = el('input', { type: 'url', required: true, placeholder: 'https://www.youtube.com/watch?v=…' });
  return el('form', {
    className: 'edit', onsubmit: (e) => {
      e.preventDefault();
      send({ do: 'pick', song: x.id, link: link.value.trim() }, { after: closing() });
    },
  }, el('label', { style: 'grid-column: 1 / -1' }, W.ownLabel, link), formActs(x));
}

// closing closes the form that is open now, once its answer is there. By then the
// person may be typing in another one.
function closing() {
  const sent = editing;
  return () => { if (editing === sent) editing = null; };
}

const formActs = (x) => el('div', { className: 'acts' },
  el('button', { type: 'submit', disabled: busy(x.id) }, W.save),
  el('button', { type: 'button', className: 'quiet', onclick: () => { editing = null; draw(true); } }, W.cancel));

const open = (x, kind) => () => { editing = { song: x.id, kind }; draw(true); $('view').querySelector('.edit input')?.focus(); };
const isOpen = (x, kind) => editing?.song === x.id && editing.kind === kind;

function filedRow(x) {
  return el('li', {},
    el('div', { className: 'what' },
      el('p', { className: 'name' }, name(x)),
      el('p', { className: 'sub' }, x.doubt ? `${W.upload}: «${x.upload}» ${W.by} ${x.uploader}` : ago(x.filed))),
    isOpen(x, 'name') ? null : el('div', { className: 'acts' },
      x.doubt ? act(W.right, x.id, { do: 'right', song: x.id }, name(x)) : null,
      el('button', { type: 'button', className: 'quiet', disabled: busy(x.id), onclick: open(x, 'name') }, W.edit)),
    isOpen(x, 'name') ? nameForm(x) : null);
}

function missingRow(x) {
  const gone = x.state === 'gone';
  const sub = [length(x.seconds), x.list, gone ? '' : x.asked ? W.asked : x.next ? W.tryAt(ago(x.next)) : ''].filter(Boolean).join(' · ');
  return el('li', {},
    el('div', { className: 'what' },
      el('p', { className: 'name' }, name(x)),
      el('p', { className: 'sub' }, sub),
      x.error && (x.state !== 'gone' && x.state !== 'nomatch') ? el('p', { className: 'sub bad-text' }, W.errors[shortError(x.error)] || shortError(x.error)) : null),
    isOpen(x, 'link') ? linkForm(x) : el('div', { className: 'acts' },
      gone ? act(W.bring, x.id, { do: 'bring', song: x.id }, name(x)) : null,
      x.state === 'failed' || x.state === 'nomatch' ? act(W.retry, x.id, { do: 'retry', song: x.id }, name(x)) : null,
      gone ? null : el('button', { type: 'button', className: 'quiet', disabled: busy(x.id), onclick: open(x, 'link') }, W.own),
      gone ? null : act(W.skip, x.id, { do: 'skip', song: x.id }, name(x))));
}
const shortError = (e) => (e || '').replace(/^download: /, '');

function listRow(l) {
  const one = l.kind === 'track';
  const sub = [one ? (l.here ? W.inLibrary : l.gone ? W.goneTitle : W.notYet) : l.songs ? W.here(l.here, l.songs) : '', !one && l.gone ? W.gone(l.gone) : ''].filter(Boolean).join(' · ');
  return el('li', {},
    el('div', { className: 'what' },
      el('p', { className: 'name' }, l.name || l.link),
      el('p', { className: 'sub' }, sub),
      l.error ? el('p', { className: 'sub bad-text' }, W.errors[l.error] || l.error) : null),
    el('div', { className: 'acts' }, isOpen({ id: l.link }, 'drop')
      ? [el('span', { className: 'sub' }, W.dropSure), act(W.drop, l.link, { do: 'drop', link: l.link }, l.name || l.link, false),
        el('button', { type: 'button', className: 'quiet', onclick: () => { editing = null; draw(true); } }, W.cancel)]
      : el('button', { type: 'button', className: 'plain', onclick: () => { editing = { song: l.link, kind: 'drop' }; draw(true); } }, W.drop)));
}

function twinRow(g) {
  return el('li', {},
    el('div', { className: 'what' },
      el('p', { className: 'name' }, name(g)),
      el('dl', { className: 'pair' }, ...g.files.flatMap((f) => [
        el('dt', {}, [length(f.seconds), size(f.size)].filter(Boolean).join(' · ')), el('dd', {}, f.path)]))));
}

function group(title, hint, rows, row) {
  if (!rows.length) return [];
  const most = shown[title] || STEP;
  return [
    title ? el('h2', {}, `${title} (${rows.length})`) : null,
    hint ? el('p', { className: 'hint' }, hint) : null,
    el('ul', {}, ...rows.slice(0, most).map(row)),
    rows.length > most ? el('button', { type: 'button', className: 'quiet more', onclick: () => { shown[title] = most + STEP; draw(true); } }, W.more(Math.min(STEP, rows.length - most))) : null,
  ].filter(Boolean);
}
const none = (text) => [el('p', { className: 'empty' }, text)];

function views() {
  const { songs, filed, lists, strange } = foreseen();
  // A song a person has just decided on waits for its download, not for them.
  const offers = songs.filter((x) => x.state === 'nomatch' && x.offer), doubts = filed.filter((x) => x.doubt);
  const missing = songs.filter((x) => x.state !== 'gone');
  return {
    decide: { count: offers.length + doubts.length + strange.length, rows: () => {
      const all = [...group(W.offers, W.offersHint, offers, offerRow), ...group(W.doubts, W.doubtsHint, doubts, filedRow),
        ...group(W.strange, W.strangeHint, strange, strangeRow)];
      return all.length ? all : none(W.noDecide);
    } },
    lists: { count: lists.length, rows: () => {
      if (!lists.length) return none(W.noLists);
      const of = (kind) => lists.filter((l) => (l.kind || 'playlist') === kind).reverse(); // newest first
      return Object.entries(W.kinds).flatMap(([kind, title]) => group(title, '', of(kind), listRow));
    } },
    missing: { count: missing.length, rows: () => {
      if (!songs.length) return none(W.noMissing);
      const q = query.toLowerCase();
      const hits = songs.filter((x) => !q || name(x).toLowerCase().includes(q));
      const of = (state) => hits.filter((x) => x.state === state || state === 'waiting' && (x.state === '' || x.state === 'got'));
      const all = [...group(W.failed, '', of('failed'), missingRow), ...group(W.nomatch, '', of('nomatch'), missingRow),
        ...group(W.waiting, '', of('waiting'), missingRow)];
      const gone = of('gone');
      if (!all.length && !q) all.push(...none(W.noMissing));
      if (showGone || q) all.push(...group(W.goneTitle, W.goneHint, gone, missingRow));
      if (gone.length && !q) all.push(el('button', { type: 'button', className: 'plain more', onclick: () => { showGone = !showGone; draw(true); } }, showGone ? W.hideGone : W.showGone(gone.length)));
      return [el('input', { id: 'find', className: 'find', type: 'search', value: query, placeholder: W.find, 'aria-label': W.find,
        oninput: (e) => { query = e.target.value; draw(true); } }), ...(all.length ? all : none(W.nothing))];
    } },
    filed: { count: 0, rows: () => filed.length ? group('', '', filed, filedRow) : none(W.noFiled) },
    twins: { count: status.double || 0, rows: () => {
      const twins = status.twins; // null until the helper has read the library
      if (!twins?.length) return none(twins ? W.noTwins : W.twinsLater);
      const cut = status.double > twins.length ? ` ${W.twinsCut(twins.length, status.double)}` : '';
      return group('', W.twinsHint + cut, twins, twinRow);
    } },
  };
}

// draw paints everything anew. An open form or a search being typed is left
// alone unless the person caused the change.
function draw(asked = false) {
  head();
  move();
  const ready = Boolean(status?.version) && !trouble && !status.moved;
  $('add').hidden = $('tabs').hidden = !ready;
  if (!ready) {
    $('tabs').replaceChildren();
    $('view').removeAttribute('role');
    $('view').removeAttribute('aria-labelledby');
    if (!status || trouble) $('view').replaceChildren();
    else if (status.moved) $('view').replaceChildren();
    else if (!$('view').querySelector('.guide')) { // drawn once, so a selection in it stays
      $('view').replaceChildren(el('p', { className: 'setup' }, W.setUp), el('p', { className: 'guide' }, GUIDE), copyButton(GUIDE));
    }
    return;
  }
  $('view').setAttribute('role', 'tabpanel');
  const v = views();
  if (!tabChosen) tab = v.decide.count ? 'decide' : 'lists';
  $('tabs').replaceChildren(...Object.entries(v).map(([id, { count }]) => el('button', {
    type: 'button', role: 'tab', id: `tab-${id}`, 'aria-selected': String(id === tab), 'aria-controls': 'view',
    onclick: () => { tab = id; tabChosen = true; editing = null; draw(true); },
  }, W[id], count ? el('span', { className: 'count' }, String(count)) : null)));
  $('view').setAttribute('aria-labelledby', `tab-${tab}`);
  const typing = $('view').contains(document.activeElement) && document.activeElement.tagName === 'INPUT' ? document.activeElement : null;
  if (!asked && editing && typing && typing.id !== 'find') return;
  const caret = typing?.id === 'find' ? typing.selectionStart : null;
  $('view').replaceChildren(...v[tab].rows().flat());
  if (caret !== null && $('find')) { $('find').focus(); $('find').setSelectionRange(caret, caret); }
}

for (const e of document.querySelectorAll('[data-word]')) e.textContent = W[e.dataset.word];
document.title = W.title;
function mode(m) { if (m === 'light' || m === 'dark') document.documentElement.dataset.mode = m; }
mode(new URLSearchParams(location.search).get('theme'));
addEventListener('message', (e) => { if (e.source === parent) mode(e.data?.theme); });
$('sync').addEventListener('click', () => send({ do: 'sync' }, { song: 'sync' }));
$('add').addEventListener('submit', (e) => {
  e.preventDefault();
  send({ do: 'add', link: $('link').value.trim() }, { done: W.added, after: () => { $('link').value = ''; } });
});
document.addEventListener('visibilitychange', () => { if (!document.hidden) head(); });
head();
poll();

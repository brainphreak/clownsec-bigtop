'use strict';
// The library page, from Big Top: library tabs, a poster grid with search and filters (type, 3D,
// genre, A-Z, unwatched), a title's details (a show's seasons and episodes, a film's extras), and
// editing a title's info and poster or matching it on TMDB. Watching opens the 3D player (player.js).

const seasonOrder = n => (n || 0) === 0 ? 1e9 : n;   // the specials after the numbered seasons
const $ = s => document.querySelector(s);
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

async function api(method, url, body, raw) {
  const opt = { method, headers: {} };
  if (body !== undefined) {
    if (raw) opt.body = body; else { opt.body = JSON.stringify(body); opt.headers['Content-Type'] = 'application/json'; }
  }
  const r = await fetch(url, opt);
  const t = await r.text();
  if (!r.ok) { let m = t; try { m = JSON.parse(t).error || t; } catch { } throw new Error(m || ('HTTP ' + r.status)); }
  return t ? JSON.parse(t) : null;
}

// each browser keeps its own place in each video (as each 3DS does in Big Top)
const webClient = (() => {
  try { let c = localStorage.getItem('d3.client'); if (!c) { c = 'web-' + Math.random().toString(36).slice(2, 10); localStorage.setItem('d3.client', c); } return c; }
  catch { return 'web'; }
})();
const fmtTime = ms => { const t = Math.max(0, Math.floor(ms / 1000)), h = Math.floor(t / 3600), m = Math.floor(t / 60) % 60, x = String(t % 60).padStart(2, '0');
  return h ? `${h}:${String(m).padStart(2, '0')}:${x}` : `${m}:${x}`; };

let state = null, curLib = localStorage.getItem('d3.lib') || null, libData = { items: [], shows: [], groups: {} }, bust = Date.now();

async function loadState() {
  state = await api('GET', 'api/state');
  const d = state.depth || {};
  const st = [];
  st.push(state.ffmpeg ? 'encoder ' + esc(state.encoder) : '<span style="color:var(--accent)">FFmpeg not found</span>');
  if (d.state) st.push(`depth models: ${esc(d.state)} ${d.total ? Math.round(100 * d.done / d.total) + '%' : ''}`);
  else if (state.ready) st.push('2D→3D on ' + esc(state.device || 'ready'));
  else st.push('2D→3D not set up');
  $('#status').innerHTML = st.join(' · ');

  const sc = state.scan || {};
  $('#scanbtn').textContent = sc.running ? (sc.stopping ? 'Stopping…' : 'Stop scan') : 'Scan for new videos';
  $('#scanbtn').disabled = !!sc.stopping;
  $('#scanbtn').title = sc.running ? 'Stop the scan (what it found so far stays)' : 'Look for new and changed videos in every library';
  $('#scanbar').hidden = !sc.running;
  if (sc.running) {
    $('#scanbar div').style.width = (sc.total ? 100 * sc.done / sc.total : 5) + '%';
    const listing = sc.folder != null && sc.folder !== '' || sc.current === 'Looking for videos...';
    $('#scanline').textContent = (sc.stopping ? 'Stopping the scan…'
      : listing ? `Scanning ${sc.library || ''}: looking for videos, ${sc.found || 0} found  ${sc.folder || ''}`
      : `Scanning ${sc.library || ''}: ${sc.done}/${sc.total}  ${sc.current || ''}`).slice(0, 110);
    $('#scanline').title = sc.folder || sc.current || '';
  } else {
    $('#scanline').textContent = sc.error ? 'Scan problem: ' + sc.error
      : sc.last ? (sc.stopped ? 'Scan stopped ' : 'Last scan ') + new Date(sc.last * 1000).toLocaleTimeString() + (sc.added ? ` · ${sc.added} new` : '') : '';
    $('#scanline').title = '';
  }

  const setup = $('#setup');
  if (!state.ffmpeg) {
    setup.hidden = false;
    setup.innerHTML = 'FFmpeg is needed: on a Mac <code>brew install ffmpeg</code>, on Linux your package manager, on Windows <code>winget install ffmpeg</code>.';
  } else if (d.state) {
    setup.hidden = false;
    setup.innerHTML = `Downloading the depth models: ${esc(d.what || '')} <div class="bar"><div style="width:${d.total ? 100 * d.done / d.total : 3}%"></div></div>`;
  } else if (!state.ready) {
    setup.hidden = false;
    setup.innerHTML = `<div class="row"><span><b>2D to 3D</b> <span class="hint">needs the depth models (about 175 MB, once).</span></span>
      <button class="primary" id="binst" style="flex:none">Download</button></div>`;
    $('#binst').onclick = installDepth;
  } else if (!state.libraries.length) {
    setup.hidden = false;
    setup.innerHTML = `<div class="row"><span>No libraries yet: add the folders where your movies and TV shows are.</span>
      <button class="primary" id="badd" style="flex:none">+ Add a library</button></div>`;
    $('#badd').onclick = () => libDialog(null);
  } else setup.hidden = true;
  if (d.error) setup.innerHTML += `<div class="err">${esc(d.error)}</div>`;

  renderTabs();
  return sc.running || !!d.state;
}

async function installDepth() { await api('POST', 'api/depth/install', {}); poll(); }

const MIRROR = 'mirror', YT = 'youtube';
function renderTabs() {
  const libs = state.libraries.slice();
  if (!libs.some(l => l.id === YT)) libs.push({ id: YT, name: 'YouTube', videos: 0 }); // there once a video is added
  if (curLib !== MIRROR && !libs.some(l => l.id === curLib)) curLib = libs.length ? libs[0].id : null;
  const icon = l => (l.id === YT ? '▶️' : libType(l.type)[1]) + ' ';
  $('#tabs').innerHTML = libs.map(l => `<button data-lib="${l.id}" class="${l.id === curLib ? 'on' : ''}">${icon(l)}${esc(l.name)}
      <span class="hint" style="color:inherit;opacity:.7">${l.videos}</span></button>`).join('') +
    `<button data-lib="${MIRROR}" class="mirror ${curLib === MIRROR ? 'on' : ''}">🖥 Mirror this computer</button>`;
  $('#ytbox').hidden = curLib !== YT;
  $('#tabs').querySelectorAll('button').forEach(b => b.onclick = () => {
    curLib = b.dataset.lib; localStorage.setItem('d3.lib', curLib); renderTabs(); loadLib();
  });
  $('#browseArea').hidden = curLib === MIRROR;
  $('#mirrorArea').hidden = curLib !== MIRROR;
  if (curLib === MIRROR) renderScreens();
}

function renderScreens() {
  $('#screens').innerHTML = (state.screens || []).map(sc => `<div class="card lib">
      <div class="grow"><div class="name">${sc.n === 0 ? 'Main screen' : 'Screen ' + (sc.n + 1)}</div>
        <div class="folders">${sc.w ? sc.w + '×' + sc.h : ''} — shown live, a second or two behind</div></div>
      <div class="wbtns"><button data-scr="${sc.n}" data-m="2d">2D</button>
      <button class="primary" data-scr="${sc.n}" data-m="conv" ${state.ready ? '' : 'disabled'}>2D → 3D</button>
      <button data-scr="${sc.n}" data-m="fsbs" title="A game or player that draws side-by-side 3D">Side-by-side 3D</button></div></div>`).join('') ||
    '<div class="empty">No screens found.</div>';
  $('#screens').querySelectorAll('button').forEach(b => b.onclick = () =>
    openPlayer({ screen: +b.dataset.scr, name: 'Screen ' + (+b.dataset.scr + 1), layout: b.dataset.m === 'fsbs' ? 'fsbs' : '2d' }, b.dataset.m, 0));
}

async function loadLib() {
  if (!curLib || curLib === MIRROR) { $('#grid').innerHTML = ''; return; }
  if (curLib === YT && !state.libraries.some(l => l.id === YT)) { libData = { items: [], shows: [], groups: {} }; renderGrid(); return; }
  libData = await api('GET', `api/libraries/${curLib}/items?client=${encodeURIComponent(webClient)}`);
  renderGrid();
}

// ---------- browsing ----------
const F = Object.assign({ kind: 'all', d3: 'all', unw: false, sort: 'added', genre: 'all', letter: 'all' },
  (() => { try { return JSON.parse(localStorage.getItem('d3.browse') || '{}'); } catch { return {}; } })());
const saveF = () => { try { localStorage.setItem('d3.browse', JSON.stringify(F)); } catch { } };
const KIND = { all: 'All', movie: 'Movies', tvshow: 'TV shows', documentary: 'Documentaries', musicvideo: 'Music videos', short: 'Shorts', home: 'Home videos' };
const KIND1 = { movie: 'Movie', tvshow: 'TV show', documentary: 'Documentary', musicvideo: 'Music video', short: 'Short', home: 'Home video', episode: 'Episode' };
// library types, as the user says what a library holds (like Plex)
const LIBTYPES = [
  ['movies', '🎬', 'Movies', 'Every video is a film, whatever its file name looks like.'],
  ['tv', '📺', 'TV shows', 'Every video is an episode of the show whose folder it is in (Show Name/Season 1/…), whatever its name.'],
  ['docs', '🌍', 'Documentaries', 'Films and series: the file names decide (S01E02 = an episode).'],
  ['music', '🎵', 'Music videos', 'Concerts and clips: no movie lookups.'],
  ['home', '🏠', 'Home videos', 'Your own videos: named by their files, no lookups.'],
  ['', '🗂', 'Mixed', 'Movies and TV shows together: the file names decide.'],
];
const libType = t => LIBTYPES.find(x => x[0] === (t || '')) || LIBTYPES[5];
const LETTERS = ['#', ...'ABCDEFGHIJKLMNOPQRSTUVWXYZ'];
const sortTitle = t => (t || '').replace(/^(the|a|an)\s+/i, '').trim();   // "The Matrix" under M
const letterOf = t => { const c = sortTitle(t).charAt(0).toUpperCase(); return c >= 'A' && c <= 'Z' ? c : '#'; };
const genresOf = g => (g || '').split(',').map(x => x.trim()).filter(Boolean);
const fmtMin = m => m >= 60 ? `${Math.floor(m / 60)} h ${m % 60} min` : `${m} min`;
const is3d = v => ['3d', 'hsbs', 'fsbs', 'hou', 'fou'].includes(v);
const LAYOUT = { hsbs: '3D Half SBS', fsbs: '3D Full SBS', hou: '3D Half OU', fou: '3D Full OU', '3d': '3D' };
const layoutOf = it => is3d(it.info.is3d) ? (it.info.is3d === '3d' ? 'hsbs' : it.info.is3d) : '2d';
const resOf = it => !it.h ? '' : it.h >= 2000 || it.w >= 3800 ? '4K' : it.h >= 1000 || it.w >= 1900 ? 'HD' : 'SD';

function progOf(it) {
  if (it.watched || !it.pos) return 0;
  const d = it.dur || (it.info.runtime || 0) * 60000;
  return d ? Math.min(1, it.pos / d) : 0.02;
}

// every title of the library once: films, and shows (their episodes inside)
function titles() {
  const out = [];
  const G = libData.groups || {};
  for (const it of libData.items) {
    if (it.missing || it.showId || it.extra || it.foreign) continue;   // extras: inside their film
    const g = it.group && G[it.group];
    out.push({ kind: it.kind || 'movie', id: it.id, title: it.info.title || 'Untitled', year: it.info.year || 0,
      extras: g ? g.extras.length : 0, genres: genresOf(it.info.genres), added: it.added || 0,
      runtime: it.info.runtime || Math.round((it.dur || 0) / 60000), is3d: is3d(it.info.is3d), src: it.source,
      poster: it.poster, res: resOf(it), watched: !!it.watched, prog: progOf(it) });
  }
  for (const [gid, g] of Object.entries(G)) {   // extras whose film isn't in any library
    if (g.main || !g.here) continue;
    const xs = libData.items.filter(i => g.extras.includes(i.id) && !i.missing);
    if (!xs.length) continue;
    out.push({ kind: 'movie', id: gid, group: true, title: g.title || 'Extras', year: g.year || 0, genres: [],
      added: Math.max(...xs.map(e => e.added || 0)), runtime: 0, is3d: false, src: 'group', poster: false,
      extras: xs.length, watched: xs.every(e => e.watched), prog: 0 });
  }
  for (const sh of libData.shows) {
    const eps = libData.items.filter(i => i.showId === sh.id && !i.missing);
    if (!eps.length) continue;
    out.push({ kind: 'tvshow', id: sh.id, title: sh.info.title || 'Untitled', year: sh.info.year || 0,
      genres: genresOf(sh.info.genres), added: Math.max(...eps.map(e => e.added || 0)), runtime: 0,
      is3d: eps.some(e => is3d(e.info.is3d)), src: 'show', poster: sh.poster,
      eps: eps.length, seen: eps.filter(e => e.watched).length,
      seasons: new Set(eps.map(e => e.info.season || 0)).size,
      watched: eps.every(e => e.watched), prog: eps.some(e => e.watched || e.pos) ? eps.filter(e => e.watched).length / eps.length : 0 });
  }
  return out;
}

function chip(label, on, data, count) {
  return `<button class="chip ${on ? 'on' : ''}" ${data}>${esc(label)}${count != null ? `<span class="c">${count}</span>` : ''}</button>`;
}

// the grid draws in pages as it scrolls: a library can hold tens of thousands of titles
let shownAll = [], drawn = 0;
const PAGE = 240;

function renderGrid() {
  const all = titles();
  const q = $('#search').value.trim().toLowerCase();
  const words = q.split(/\s+/).filter(Boolean);
  const match = t => words.every(w => t.title.toLowerCase().includes(w) || String(t.year) === w ||
    t.genres.some(g => g.toLowerCase().includes(w)));
  const pass = (t, skip) => (skip === 'kind' || F.kind === 'all' || t.kind === F.kind) &&
    (skip === 'd3' || F.d3 === 'all' || (F.d3 === '3d') === t.is3d) &&
    (!F.unw || !t.watched) &&
    (skip === 'genre' || F.genre === 'all' || t.genres.includes(F.genre)) &&
    (skip === 'letter' || F.letter === 'all' || letterOf(t.title) === F.letter) &&
    (!words.length || match(t));

  const kinds = {}; all.filter(t => pass(t, 'kind')).forEach(t => kinds[t.kind] = (kinds[t.kind] || 0) + 1);
  if (F.kind !== 'all' && !all.some(t => t.kind === F.kind)) F.kind = 'all';
  const kn = Object.keys(KIND).filter(k => k === 'all' || all.some(t => t.kind === k));
  $('#fkind').innerHTML = kn.length > 2 || F.kind !== 'all'
    ? '<span class="lbl">Type</span>' + kn.map(k => chip(KIND[k], F.kind === k, `data-k="${k}"`, k === 'all' ? null : kinds[k] || 0)).join('') : '';

  const d3 = { '3d': 0, '2d': 0 }; all.filter(t => pass(t, 'd3')).forEach(t => d3[t.is3d ? '3d' : '2d']++);
  $('#f3d').innerHTML = [['all', 'All'], ['3d', '3D'], ['2d', '2D']]
    .map(([k, l]) => chip(l, F.d3 === k, `data-d="${k}"`, k === 'all' ? null : d3[k])).join(' ');
  $('#funw').classList.toggle('on', F.unw);

  const gc = {}; all.filter(t => pass(t, 'genre')).forEach(t => t.genres.forEach(g => gc[g] = (gc[g] || 0) + 1));
  const gAll = [...new Set(all.flatMap(t => t.genres))].sort((a, b) => a.localeCompare(b));
  if (F.genre !== 'all' && !gAll.includes(F.genre)) F.genre = 'all';
  $('#fgenre').innerHTML = gAll.length ? '<span class="lbl">Genre</span>' + chip('All', F.genre === 'all', 'data-g=""') +
    gAll.map(g => chip(g, F.genre === g, `data-g="${esc(g)}"`, gc[g] || 0)).join('') : '';

  const lc = {}; all.filter(t => pass(t, 'letter')).forEach(t => { const l = letterOf(t.title); lc[l] = (lc[l] || 0) + 1; });
  $('#fletter').innerHTML = `<button class="${F.letter === 'all' ? 'on' : ''}" data-l="all">All</button>` +
    LETTERS.map(l => `<button class="${F.letter === l ? 'on' : ''}" data-l="${l}" ${lc[l] || F.letter === l ? '' : 'disabled'}>${l}</button>`).join('');
  $('#fsort').value = F.sort;

  const by = {
    added: (a, b) => b.added - a.added,
    title: () => 0,
    year: (a, b) => b.year - a.year,
    yearAsc: (a, b) => (a.year || 9999) - (b.year || 9999),
    runtime: (a, b) => b.runtime - a.runtime,
  }[F.sort] || (() => 0);
  shownAll = all.filter(t => pass(t)).sort((a, b) => by(a, b) || sortTitle(a.title).localeCompare(sortTitle(b.title)));
  const filtered = F.kind !== 'all' || F.d3 !== 'all' || F.unw || F.genre !== 'all' || F.letter !== 'all' || words.length;
  $('#fcount').textContent = filtered ? `${shownAll.length} of ${all.length}` : `${all.length} titles`;
  $('#fclear').hidden = !filtered;

  if (!shownAll.length) { $('#grid').innerHTML = `<div class="empty">${!curLib ? '' : all.length ? 'Nothing matches these filters.' : state.scan && state.scan.running ? 'Scanning…' : 'Nothing here yet.'}</div>`; return; }
  $('#grid').innerHTML = '';
  drawn = 0;
  morePosters();
}

function tileHTML(t) {
  const url = t.kind === 'tvshow' ? `api/shows/${t.id}/poster?w=280&h=400&v=${bust}` : `api/items/${t.id}/poster?w=280&h=400&v=${bust}`;
  const tag = t.src === 'filename' ? '<span class="badge r bfn" title="Only the file name was recognised: Edit info to match it">CHECK</span>'
    : t.res === '4K' ? '<span class="badge r">4K</span>' : '';
  const sub = t.kind === 'tvshow'
    ? [`${t.seasons} season${t.seasons === 1 ? '' : 's'}`, t.seen && !t.watched ? `${t.seen}/${t.eps} watched` : `${t.eps} ep.`].join(' · ')
    : [t.year || '', t.extras ? `+${t.extras} extra${t.extras === 1 ? '' : 's'}` : ''].filter(Boolean).join(' · ');
  return `<div class="tile ${t.watched ? 'watched' : ''}" data-kind="${t.kind === 'tvshow' ? 'show' : t.group ? 'group' : 'item'}" data-id="${t.id}" tabindex="0">
    <div class="art">${t.poster ? `<img src="${url}" alt="" loading="lazy" decoding="async">` : `<div class="none">${esc(t.title)}</div>`}
      ${t.is3d ? '<span class="badge b3d">3D</span>' : ''}${tag}
      ${t.watched ? '<span class="seen" title="Watched">✓</span>' : t.prog ? `<div class="prog"><div style="width:${Math.max(3, t.prog * 100)}%"></div></div>` : ''}</div>
    <div class="t" title="${esc(t.title)}">${esc(t.title)}</div><div class="s">${esc(sub)}</div></div>`;
}

function morePosters() {
  if (drawn >= shownAll.length) return;
  const next = shownAll.slice(drawn, drawn + PAGE);
  drawn += next.length;
  $('#grid').insertAdjacentHTML('beforeend', next.map(tileHTML).join(''));
}
$('#grid').addEventListener('click', ev => {
  const el = ev.target.closest('.tile'); if (!el) return;
  el.dataset.kind === 'show' ? showDetail(el.dataset.id) : el.dataset.kind === 'group' ? groupDetail(el.dataset.id) : itemDetail(el.dataset.id);
});
$('#grid').addEventListener('keydown', ev => { if (ev.key === 'Enter' && ev.target.closest('.tile')) ev.target.closest('.tile').click(); });
window.addEventListener('scroll', () => {
  if (window.innerHeight + window.scrollY > document.body.offsetHeight - 1500) morePosters();
}, { passive: true });

function setF(k, v) { F[k] = v; saveF(); renderGrid(); }
$('#filters').addEventListener('click', ev => {
  const b = ev.target.closest('button'); if (!b) return;
  if (b.dataset.k) setF('kind', b.dataset.k);
  else if (b.dataset.d) setF('d3', b.dataset.d);
  else if (b.dataset.g !== undefined) setF('genre', b.dataset.g || 'all');
  else if (b.dataset.l) setF('letter', b.dataset.l);
  else if (b.id === 'funw') setF('unw', !F.unw);
  else if (b.id === 'fclear') { Object.assign(F, { kind: 'all', d3: 'all', unw: false, genre: 'all', letter: 'all' }); $('#search').value = ''; saveF(); renderGrid(); }
});
$('#fsort').onchange = () => setF('sort', $('#fsort').value);
let searchT = 0;
$('#search').oninput = () => { clearTimeout(searchT); searchT = setTimeout(renderGrid, 150); };

// ---------- detail views ----------
function tagsOf(it) {
  const t = [];
  if (is3d(it.info.is3d)) t.push(`<span class="pill b3d">${LAYOUT[it.info.is3d] || '3D'}</span>`);
  if (it.w) t.push(`<span class="pill">${it.w}×${it.h}</span>`);
  if (it.fmt) t.push(`<span class="pill">${esc(it.fmt)}</span>`);
  return t.join('');
}

function itemDetail(id) {
  const it = libData.items.find(x => x.id === id); if (!it) return;
  const i = it.info;
  const meta = [i.year, it.showId ? `${i.show} · S${i.season || 0} E${i.episode || 0}` : KIND1[it.kind],
    i.runtime ? fmtMin(i.runtime) : it.dur ? fmtMin(Math.round(it.dur / 60000)) : '', genresOf(i.genres).join(', ')].filter(Boolean);
  open(`
    <div class="detail">
      <div class="art">${it.poster ? `<img src="api/items/${id}/poster?w=340&h=486&v=${bust}" alt="">` : ''}</div>
      <div>
        <h3>${esc(i.title || 'Untitled')}</h3>
        <div class="meta">${meta.map(m => `<span>${esc(m)}</span>`).join('')}</div>
        <div class="tags">${tagsOf(it)}</div>
        ${i.summary ? `<p class="sum">${esc(i.summary)}</p>` : ''}
        ${it.path.startsWith('yt:') ? `<div class="path"><a href="https://www.youtube.com/watch?v=${esc(it.path.slice(3))}" target="_blank" rel="noopener">On YouTube</a></div>`
          : `<div class="path">${esc(it.path)}</div>`}
      </div>
    </div>
    ${!it.extra && it.group ? extrasList(it.group) : ''}
    <div class="actions"><button id="dclose" style="margin-right:auto">Close</button><button id="dedit">Edit info</button>
      <button id="dseen">${it.watched ? 'Mark unwatched' : 'Mark watched'}</button>
      ${it.path.startsWith('yt:') ? '<button id="dyt">Remove</button>' : ''}</div>
    <div class="actions" id="dwatch"></div>`);
  $('#dclose').onclick = close;
  $('#dedit').onclick = () => itemDialog(id);
  extrasWire();
  $('#dseen').onclick = async () => { await setWatched(id, !it.watched); itemDetail(id); };
  if ($('#dyt')) $('#dyt').onclick = async () => { await api('DELETE', `api/youtube/items/${id}`); close(); refresh(); };
  watchButtons(it, $('#dwatch'));
}

// ---------- YouTube ----------
let ytFound = [];
const fmtViews = n => n >= 1e6 ? (n / 1e6).toFixed(n >= 1e7 ? 0 : 1) + 'M views' : n >= 1e3 ? Math.round(n / 1e3) + 'K views' : n ? n + ' views' : '';
async function ytSearch() {
  const q = $('#ytq').value.trim(); if (!q) return;
  $('#ytgo').disabled = true;
  $('#ytmsg').textContent = 'Searching…';
  const slow = setTimeout(() => $('#ytmsg').textContent = 'Searching… (the first time, Big Top downloads yt-dlp first: a minute or so)', 4000);
  try {
    ytFound = (await api('GET', 'api/youtube/search?q=' + encodeURIComponent(q))).videos;
    const link = /youtu\.?be/.test(q);
    $('#ytmsg').innerHTML = !ytFound.length ? 'Nothing found.' : link && ytFound.length > 1
      ? `${ytFound.length} videos. <button id="ytall">+ Add them all</button>` : '';
    if ($('#ytall')) $('#ytall').onclick = () => ytAdd(ytFound);
    ytRender();
  } catch (e) { $('#ytmsg').innerHTML = `<span class="err">${esc(e.message)}</span>`; }
  finally { clearTimeout(slow); $('#ytgo').disabled = false; }
}
function ytRender() {
  $('#ytres').innerHTML = ytFound.map((v, i) => `<div class="ytv">
      <div class="thumb" style="background-image:url('${esc(v.thumb)}')">${v.live ? '<span>LIVE</span>' : v.dur ? `<span>${fmtTime(v.dur * 1000)}</span>` : ''}</div>
      <div class="t" title="${esc(v.title)}">${esc(v.title)}</div>
      <div class="s">${esc([v.channel, fmtViews(v.views)].filter(Boolean).join(' · '))}</div>
      <div class="wbtns"><button class="primary" data-yw="${i}">▶ Watch</button>
        <button data-ya="${i}" ${v.item ? 'disabled' : ''}>${v.item ? '✓ Added' : '+ Add'}</button></div></div>`).join('');
  $('#ytres').querySelectorAll('[data-ya]').forEach(b => b.onclick = () => ytAdd([ytFound[+b.dataset.ya]]));
  $('#ytres').querySelectorAll('[data-yw]').forEach(b => b.onclick = async () => {
    const ids = await ytAdd([ytFound[+b.dataset.yw]]);
    if (ids) itemDetail(ids[0]);
  });
}
async function ytAdd(vs) {
  try {
    const r = await api('POST', 'api/youtube/add', { videos: vs });
    vs.forEach((v, i) => v.item = r.items[i]);
    await refresh();
    ytRender();
    return r.items;
  } catch (e) { $('#ytmsg').innerHTML = `<span class="err">${esc(e.message)}</span>`; }
}
$('#ytgo').onclick = ytSearch;
$('#ytq').onkeydown = e => { if (e.key === 'Enter') ytSearch(); };

function extrasList(gid) {
  const g = (libData.groups || {})[gid]; if (!g || !g.extras.length) return '';
  const xs = g.extras.map(x => libData.items.find(i => i.id === x)).filter(x => x && !x.missing);
  if (!xs.length) return '';
  return `<div class="seasons"><h4>Extras</h4>${xs.map(x => epRow(x, esc(x.label || x.info.title || ''), '')).join('')}</div>`;
}
function extrasWire() {
  document.querySelectorAll('[data-epd]').forEach(b => b.onclick = () => itemDetail(b.dataset.epd));
  document.querySelectorAll('[data-epv]').forEach(b => b.onclick = () => {
    const x = libData.items.find(i => i.id === b.dataset.epv);
    vlcItem(x, b.dataset.m, x.pos > 30000 && !x.watched ? x.pos : 0);
  });
  document.querySelectorAll('[data-epw]').forEach(b => b.onclick = () => {
    const x = libData.items.find(i => i.id === b.dataset.epw); close();
    playItem(x, b.dataset.m, x.pos > 30000 && !x.watched ? x.pos : 0);
  });
}
function epRow(x, label, num) {
  const lay = layoutOf(x);
  return `<div class="ep"><span class="ck" title="${x.watched ? 'Watched' : ''}">${x.watched ? '✓' : ''}</span>${num}<span class="x">${label}</span>
    ${progOf(x) ? `<span class="bar2" title="${fmtTime(x.pos)}"><div style="width:${progOf(x) * 100}%"></div></span>` : ''}
    <button class="small" data-epd="${x.id}">Details</button>
    ${lay === '2d' ? `<button class="small play" data-epw="${x.id}" data-m="2d" title="Watch in 2D">▶ 2D</button>
      <button class="small primary play" data-epw="${x.id}" data-m="conv" title="Watch in 3D (converted)">▶ 3D</button>`
      : `<button class="small primary play" data-epw="${x.id}" data-m="${lay}" title="Watch in 3D">▶ 3D</button>`}
    <button class="small play" data-epv="${x.id}" data-m="${lay === '2d' ? 'conv' : lay}" title="3D on the glasses, in VLC">👓</button></div>`;
}

function groupDetail(gid) {
  const g = (libData.groups || {})[gid]; if (!g) return;
  open(`<div class="detail"><div class="art"></div><div><h3>${esc(g.title || 'Extras')}</h3>
      <div class="meta">${[g.year, `${g.extras.length} extra${g.extras.length === 1 ? '' : 's'}`].filter(Boolean).map(m => `<span>${esc(m)}</span>`).join('')}</div>
      <p class="sum">The film these belong to isn't in any library. Add its folder to a library and they will be listed with it.</p></div></div>
    ${extrasList(gid)}
    <div class="actions"><button id="dclose" style="margin-right:auto">Close</button></div>`);
  $('#dclose').onclick = close;
  extrasWire();
}

async function setWatched(id, on) {
  await api('POST', `api/items/${id}/watched?on=${on ? 1 : 0}&client=${encodeURIComponent(webClient)}`);
  await loadLib();
}

// Watch buttons: 2D files can be watched in 2D or converted to 3D; 3D files in 3D. Resume when this
// browser stopped part-way.
function watchButtons(it, box) {
  if (!state.ffmpeg) { box.innerHTML = '<span class="hint">Watching needs FFmpeg on the computer running Big Top.</span>'; return; }
  const lay = layoutOf(it);
  const resume = it.pos > 30000 && !it.watched && (!it.dur || it.pos < it.dur - 60000) ? it.pos : 0;
  const modes = lay === '2d'
    ? [['2d', 'Watch in 2D', ''], ['conv', 'Watch in 3D', state.ready ? '' : 'disabled title="Set up 2D to 3D first"']]
    : [[lay, 'Watch in 3D', '']];
  box.innerHTML = modes.map(([m, l, x], i) => {
    const pri = i === modes.length - 1 ? 'primary' : '';
    return resume
      ? `<button data-w="0" data-m="${m}" ${x}>${l} from the start</button><button class="${pri}" data-w="${resume}" data-m="${m}" ${x}>▶ ${l} — resume ${fmtTime(resume)}</button>`
      : `<button class="${pri}" data-w="0" data-m="${m}" ${x}>▶ ${l}</button>`;
  }).join('');
  const last = modes[modes.length - 1][0];
  box.insertAdjacentHTML('beforeend', `<button data-vlc="${resume}" data-m="${last}" title="On a phone: VLC shows it on the glasses at full size (a web page only mirrors the screen)">👓 Glasses (VLC)${resume ? ' — resume' : ''}</button>`);
  box.querySelectorAll('[data-w]').forEach(b => b.onclick = () => { close(); playItem(it, b.dataset.m, +b.dataset.w); });
  box.querySelectorAll('[data-vlc]').forEach(b => b.onclick = () => vlcItem(it, b.dataset.m, +b.dataset.vlc));
}

function itemName(it) {
  const i = it.info;
  return it.showId ? `${i.show} — S${i.season || 0}E${i.episode || 0}${i.epTitle || i.title ? ' · ' + (i.epTitle || i.title) : ''}` : (i.title || 'Untitled');
}
function vlcItem(it, mode, at) { vlcFromLibrary({ id: it.id, name: itemName(it), layout: layoutOf(it) }, mode, at || 0); }

function playItem(it, mode, at) {
  const i = it.info;
  const name = it.showId ? `${i.show} — S${i.season || 0}E${i.episode || 0}${i.epTitle || i.title ? ' · ' + (i.epTitle || i.title) : ''}` : (i.title || 'Untitled');
  openPlayer({ id: it.id, name, layout: layoutOf(it), dur: it.dur || 0 }, mode, at || 0);
}

function showDetail(sid) {
  const sh = libData.shows.find(x => x.id === sid); if (!sh) return;
  const eps = libData.items.filter(i => i.showId === sid && !i.missing)
    .sort((a, b) => (seasonOrder(a.info.season) - seasonOrder(b.info.season)) || ((a.info.episode || 0) - (b.info.episode || 0)));
  const seasons = [...new Set(eps.map(e => e.info.season || 0))];
  const i = sh.info;
  const meta = [i.year, `${seasons.length} season${seasons.length === 1 ? '' : 's'}`, `${eps.length} episode${eps.length === 1 ? '' : 's'}`, genresOf(i.genres).join(', ')].filter(Boolean);
  // the next one to watch: the first not watched (resuming if started)
  const next = eps.find(e => !e.watched);
  open(`
    <div class="detail">
      <div class="art">${sh.poster ? `<img src="api/shows/${sid}/poster?w=340&h=486&v=${bust}" alt="">` : ''}</div>
      <div>
        <h3>${esc(i.title || 'Untitled')}</h3>
        <div class="meta">${meta.map(m => `<span>${esc(m)}</span>`).join('')}</div>
        ${eps.some(e => is3d(e.info.is3d)) ? '<div class="tags"><span class="pill b3d">3D</span></div>' : ''}
        ${i.summary ? `<p class="sum">${esc(i.summary)}</p>` : ''}
        ${next ? `<div class="hint">Next: S${next.info.season || 0} E${next.info.episode || 0} ${esc(next.info.epTitle || next.info.title || '')}</div><div class="actions" id="dnext" style="justify-content:flex-start"></div>` : ''}
      </div>
    </div>
    <div class="chips scrollrow" id="seasonTabs" style="margin-top:12px">${seasons.length > 1 ? seasons.map((n, k) =>
      `<button class="chip ${k === 0 ? 'on' : ''}" data-sn="${n}">${n ? 'Season ' + n : 'Specials'}</button>`).join('') : ''}</div>
    <div class="seasons" id="seasonEps"></div>
    <div class="actions"><button id="dclose" style="margin-right:auto">Close</button><button id="dedit">Edit show</button>
      <button id="dseen">${eps.every(e => e.watched) ? 'Mark all unwatched' : 'Mark all watched'}</button></div>`);
  const drawSeason = n => {
    $('#seasonEps').innerHTML = `<h4>${n ? 'Season ' + n : 'Specials'}</h4>` + eps.filter(e => (e.info.season || 0) === n)
      .map(x => epRow(x, esc(x.info.epTitle || x.info.title || ''), `<span class="n">E${x.info.episode || 0}</span>`)).join('');
    extrasWire();
  };
  drawSeason(next ? next.info.season || 0 : seasons[0]);
  document.querySelectorAll('[data-sn]').forEach(b => {
    b.classList.toggle('on', +b.dataset.sn === (next ? next.info.season || 0 : seasons[0]));
    b.onclick = () => { document.querySelectorAll('[data-sn]').forEach(x => x.classList.toggle('on', x === b)); drawSeason(+b.dataset.sn); };
  });
  if (next) watchButtons(next, $('#dnext'));
  $('#dseen').onclick = async () => {
    const on = !eps.every(e => e.watched);
    for (const e of eps) if (!!e.watched !== on) await api('POST', `api/items/${e.id}/watched?on=${on ? 1 : 0}&client=${encodeURIComponent(webClient)}`);
    await loadLib(); showDetail(sid);
  };
  $('#dclose').onclick = close;
  $('#dedit').onclick = () => showDialog(sid);
}

// ---------- dialogs ----------
const dlg = $('#dlg');
function open(html) { $('#dlgbody').innerHTML = html; if (!dlg.open) dlg.showModal(); $('#dlgbody').scrollTop = 0; }
function close() { dlg.close(); }
dlg.addEventListener('click', e => { if (e.target === dlg) close(); });

function field(id, labelText, value, placeholder, type = 'text') {
  return `<label for="${id}">${labelText}</label><input id="${id}" type="${type}" value="${esc(value || '')}" placeholder="${esc(placeholder || '')}">`;
}

// Library add (folders, then a name) and edit, with a folder browser.
function libDialog(lib) {
  const folders = lib ? [...lib.folders] : [];
  let name = lib ? lib.name : '', step = lib ? 'edit' : 'folders', at = '';
  let ltype = lib ? (lib.type || '') : 'movies';
  const typeField = () => `<label>What it holds</label>
      <div class="chips" id="ltype" style="flex-wrap:wrap">${LIBTYPES.map(([v, ic, n]) =>
        `<button type="button" class="chip ${ltype === v ? 'on' : ''}" data-t="${v}">${ic} ${n}</button>`).join('')}</div>
      <div class="hint" id="ltypehint">${esc(libType(ltype)[3])}</div>`;
  const base = p => p.replace(/[\\/]+$/, '').split(/[\\/]/).pop() || p;
  const folderList = () => `<div id="flist">${folders.map((f, i) => `<div class="row" style="margin:4px 0"><span style="overflow-wrap:anywhere">${esc(f)}</span>
       <button class="small" style="flex:none" data-rm="${i}">Remove</button></div>`).join('') || '<div class="hint">None yet — browse to a folder and press “Add this folder”.</div>'}</div>`;
  const draw = () => {
    if (step === 'name') open(`
      <h3>Add a library — name it</h3>
      ${field('lname', 'Name', name, 'Movies, TV Shows, 3D Movies…')}
      ${typeField()}
      <label>Folders</label>${folders.map(f => `<div class="hint" style="overflow-wrap:anywhere">${esc(f)}</div>`).join('')}
      <div class="err" id="lerr"></div>
      <div class="actions"><button id="lback" style="margin-right:auto">Back</button>
        <button id="lcancel">Cancel</button><button class="primary" id="lsave">Add and scan</button></div>`);
    else open(`
      <h3>${lib ? 'Edit library' : 'Add a library — choose its folders'}</h3>
      ${lib ? field('lname', 'Name', name, 'Movies, TV Shows…') + typeField() : ''}
      <label>Folders</label>${folderList()}
      <label>Or type a folder (e.g. a network share like \\\\server\\share\\Movies)</label>
      <div class="row"><input id="ltyped" placeholder="Folder path"><button class="small" style="flex:none" id="laddtyped">Add</button></div>
      <div id="browser"></div>
      <div class="err" id="lerr"></div>
      <div class="actions">
        ${lib ? '<button id="ldel" style="margin-right:auto">Remove library</button>' : ''}
        <button id="lcancel">Cancel</button>
        <button class="primary" id="${lib ? 'lsave' : 'lnext'}">${lib ? 'Save' : 'Next'}</button>
      </div>`);
    hook();
    if (step !== 'name') browse(at);
  };
  const hook = () => {
    const ln = $('#lname'); if (ln) ln.oninput = () => { name = ln.value; };
    const lt = $('#ltype'); if (lt) lt.querySelectorAll('[data-t]').forEach(b => b.onclick = () => { ltype = b.dataset.t; lt.querySelectorAll('[data-t]').forEach(x => x.classList.toggle('on', x === b)); $('#ltypehint').textContent = libType(ltype)[3]; });
    const fl = $('#flist');
    if (fl) fl.querySelectorAll('[data-rm]').forEach(b => b.onclick = () => { folders.splice(+b.dataset.rm, 1); draw(); });
    if ($('#laddtyped')) $('#laddtyped').onclick = () => { const v = $('#ltyped').value.trim(); if (v && !folders.includes(v)) folders.push(v); draw(); };
    $('#lcancel').onclick = () => settingsDialog();
    if ($('#lnext')) $('#lnext').onclick = () => {
      if (!folders.length && at) folders.push(at);
      if (!folders.length) { $('#lerr').textContent = 'Choose at least one folder first.'; return; }
      if (!name) name = base(folders[folders.length - 1]);
      if (/(^|[^a-z])(tv|series|shows?)([^a-z]|$)/i.test(name)) ltype = 'tv';
      else if (/documentar|docs?\b/i.test(name)) ltype = 'docs';
      else if (/music|concert/i.test(name)) ltype = 'music';
      else if (/home|family|personal/i.test(name)) ltype = 'home';
      step = 'name'; draw();
    };
    if ($('#lback')) $('#lback').onclick = () => { step = 'folders'; draw(); };
    if (lib && $('#ldel')) $('#ldel').onclick = async () => {
      if (!confirm(`Remove "${lib.name}"? The video files stay where they are.`)) return;
      await api('DELETE', `api/libraries/${lib.id}`); curLib = null; await refresh(); settingsDialog();
    };
    if ($('#lsave')) $('#lsave').onclick = async () => {
      try {
        const body = { name, folders, type: ltype };
        if (lib) await api('PUT', `api/libraries/${lib.id}`, body);
        else { const r = await api('POST', 'api/libraries', body); curLib = r.id; }
        close(); await refresh(); poll();
      } catch (e) { $('#lerr').textContent = e.message; }
    };
  };
  const browse = async path => {
    try {
      const d = await api('GET', 'api/browse?path=' + encodeURIComponent(path));
      at = d.path || '';
      const added = folders.includes(d.path);
      $('#browser').innerHTML = `<div class="card" style="margin-top:10px">
        <div class="row"><b style="overflow-wrap:anywhere">${esc(d.path || 'Choose a drive or folder')}</b>
          ${d.path ? `<button class="small ${added ? '' : 'primary'}" style="flex:none" id="pick" ${added ? 'disabled' : ''}>${added ? 'Added' : 'Add this folder'}</button>` : ''}</div>
        <div class="picker">
          ${d.path ? `<div data-p="${esc(d.parent)}">⬆ Up</div>` : ''}
          ${d.dirs.map(x => `<div data-p="${esc(x.path)}">📁 ${esc(x.name)}</div>`).join('') || '<div>No folders inside.</div>'}
        </div></div>`;
      $('#browser').querySelectorAll('[data-p]').forEach(el => el.onclick = () => browse(el.dataset.p));
      if (d.path && !added) $('#pick').onclick = () => { folders.push(d.path); draw(); };
    } catch (e) { $('#lerr').textContent = e.message; }
  };
  draw();
}

const is3dSel = (v, detected) => {
  const opts = [['2d', '2D'], ['hsbs', '3D Half SBS'], ['fsbs', '3D Full SBS'], ['hou', '3D Half over/under'], ['fou', '3D Full over/under']];
  const name = { '2d': '2D', '3d': '3D', hsbs: '3D Half SBS', fsbs: '3D Full SBS', hou: '3D Half OU', fou: '3D Full OU' };
  return `<select id="e3d"><option value="">As detected (${name[detected] || '2D'})</option>` +
    opts.map(([k, t]) => `<option value="${k}" ${v === k ? 'selected' : ''}>${t}</option>`).join('') + '</select>';
};
const srcText = { filename: 'its file name only', tmdb: 'TMDB', super: 'its own info', catalog: 'the Clownsec catalog' };

function tmdbPicker(boxSel, qSel, goSel, tv, onPick) {
  const search = async () => {
    $(boxSel).innerHTML = '<div class="hint">Searching…</div>';
    try {
      const r = await api('GET', `api/search?${tv ? 'tv=1&' : ''}q=` + encodeURIComponent($(qSel).value));
      $(boxSel).innerHTML = `<div class="picker">${r.map(c => `<div data-c="${esc(c.id)}"><img src="${esc(c.art)}" alt="" loading="lazy">
        <span>${esc(c.title)} (${c.year || '?'})${c.type === 'tvshow' ? ' · TV' : ''}</span></div>`).join('') || '<div>No match on TMDB.</div>'}</div>`;
      $(boxSel).querySelectorAll('[data-c]').forEach(el => el.onclick = async () => {
        $(boxSel).innerHTML = '<div class="hint">Getting its info…</div>';
        try { await onPick(el.dataset.c); } catch (x) { $(boxSel).innerHTML = `<div class="err">${esc(x.message)}</div>`; }
      });
    } catch (x) { $(boxSel).innerHTML = `<div class="err">${esc(x.message)}</div>`; }
  };
  $(goSel).onclick = search;
  $(qSel).onkeydown = ev => { if (ev.key === 'Enter') search(); };
}

function itemDialog(id) {
  const it = libData.items.find(x => x.id === id); if (!it) return;
  const d = it.detected, e = it.edit, ep = !!it.showId;
  const art = it.poster ? `background-image:url('api/items/${id}/poster?w=340&h=486&v=${bust}')` : '';
  open(`
    <h3>${esc(it.info.title || 'Untitled')}</h3>
    <div class="path">${esc(it.path)}</div>
    <div class="hint">Recognised from ${srcText[it.source] || it.source || 'its file name'}. Leave a field empty to use what was detected (shown faded).</div>
    <div class="edit">
      <div><div class="art" style="${art}"></div>
        <p><label class="btn" style="text-align:center;display:block;cursor:pointer">Upload poster…<input type="file" id="pfile" accept="image/*" hidden></label></p>
        <div class="hint">${it.posterBy ? 'Poster from ' + ({ tmdb: 'TMDB', user: 'you', super: 'the file', catalog: 'the catalog' }[it.posterBy] || it.posterBy) : 'No poster'}</div></div>
      <div>
        ${ep ? `<div class="row"><div>${field('eshow', 'Show', e.show, d.show)}</div><div>${field('eseason', 'Season', e.season || '', d.season, 'number')}</div><div>${field('eep', 'Episode', e.episode || '', d.episode, 'number')}</div></div>` : ''}
        <div class="row"><div>${field('etitle', ep ? 'Episode title' : 'Title', ep ? e.epTitle : e.title, ep ? d.epTitle : d.title)}</div>
          ${ep ? '' : `<div style="max-width:110px">${field('eyear', 'Year', e.year || '', d.year, 'number')}</div>`}</div>
        <label for="esum">Summary</label><textarea id="esum" placeholder="${esc(d.summary)}">${esc(e.summary)}</textarea>
        <div class="row"><div>${field('egen', 'Genres', e.genres, d.genres)}</div>
          <div style="max-width:110px">${field('erun', 'Minutes', e.runtime || '', d.runtime, 'number')}</div>
          <div style="max-width:210px"><label for="e3d">3D</label>${is3dSel(e.is3d, d.is3d)}</div></div>
        ${ep ? '' : `<div class="row"><div style="max-width:240px"><label for="ekind">Type</label><select id="ekind">
          <option value="">As detected (${KIND1[d.kind || 'movie']})</option>
          ${['movie', 'documentary', 'short', 'musicvideo', 'home'].map(k => `<option value="${k}" ${e.kind === k ? 'selected' : ''}>${KIND1[k]}</option>`).join('')}</select></div></div>
          <label>Not the right movie? Find it on TMDB (a title, "Title (1994)", or an IMDb id like tt0109040)</label>
          <div class="row"><input id="cq" placeholder="Title, Title (1994), or tt0109040…" value="${esc(it.info.title)}"><button id="cgo" style="flex:none">Search</button></div>
          <div id="cres"></div>`}
      </div>
    </div>
    <div class="err" id="eerr"></div>
    <div class="actions"><button id="ereset" style="margin-right:auto">Clear my edits</button><button id="ecancel">Cancel</button><button class="primary" id="esave">Save</button></div>`);
  const num = v => parseInt(v, 10) || 0;
  const collect = () => ep
    ? { show: $('#eshow').value.trim(), season: num($('#eseason').value), episode: num($('#eep').value),
        epTitle: $('#etitle').value.trim(), title: $('#etitle').value.trim(),
        summary: $('#esum').value.trim(), genres: $('#egen').value.trim(), runtime: num($('#erun').value), is3d: $('#e3d').value }
    : { title: $('#etitle').value.trim(), year: num($('#eyear').value), summary: $('#esum').value.trim(),
        genres: $('#egen').value.trim(), runtime: num($('#erun').value), is3d: $('#e3d').value, kind: $('#ekind').value };
  $('#ecancel').onclick = () => itemDetail(id);
  $('#esave').onclick = async () => { try { await api('PUT', `api/items/${id}`, collect()); await loadLib(); itemDetail(id); } catch (x) { $('#eerr').textContent = x.message; } };
  $('#ereset').onclick = async () => { await api('PUT', `api/items/${id}`, {}); await loadLib(); itemDetail(id); };
  $('#pfile').onchange = async ev => {
    const f = ev.target.files[0]; if (!f) return;
    try { await api('POST', `api/items/${id}/poster`, f, true); bust = Date.now(); await loadLib(); itemDialog(id); }
    catch (x) { $('#eerr').textContent = x.message; }
  };
  if (!ep) tmdbPicker('#cres', '#cq', '#cgo', false, async pick => {
    await api('POST', `api/items/${id}/match?pick=` + encodeURIComponent(pick));
    bust = Date.now(); await loadLib(); itemDialog(id);
  });
}

function showDialog(sid) {
  const sh = libData.shows.find(x => x.id === sid); if (!sh) return;
  const eps = libData.items.filter(i => i.showId === sid && !i.missing)
    .sort((a, b) => (seasonOrder(a.info.season) - seasonOrder(b.info.season)) || ((a.info.episode || 0) - (b.info.episode || 0)));
  const d = sh.detected, e = sh.edit;
  const art = sh.poster ? `background-image:url('api/shows/${sid}/poster?w=340&h=486&v=${bust}')` : '';
  open(`
    <h3>${esc(sh.info.title)}</h3>
    <div class="edit">
      <div><div class="art" style="${art}"></div>
        <p><label class="btn" style="text-align:center;display:block;cursor:pointer">Upload poster…<input type="file" id="pfile" accept="image/*" hidden></label></p></div>
      <div>
        <div class="row"><div>${field('stitle', 'Show title', e.title, d.title)}</div>
          <div style="max-width:110px">${field('syear', 'Year', e.year || '', d.year, 'number')}</div></div>
        <label for="ssum">Summary</label><textarea id="ssum" placeholder="${esc(d.summary)}">${esc(e.summary)}</textarea>
        ${field('sgen', 'Genres', e.genres, d.genres)}
        <label>Not the right show, or no details? Find it on TMDB (a title, or an IMDb id like tt0903747)</label>
        <div class="row"><input id="scq" placeholder="Title, Title (2008), or tt0903747…" value="${esc(sh.info.title)}"><button id="scgo" style="flex:none">Search</button></div>
        <div id="scres"></div>
        <div class="hint">To move an episode to another show, edit the episode's Show field.</div>
      </div>
    </div>
    <div class="eps">${eps.map(x => `<div class="ep"><span class="n">S${x.info.season || 0}·E${x.info.episode || 0}</span>
      <span class="x">${esc(x.info.epTitle || x.info.title || '')}</span><button class="small" data-ep="${x.id}">Edit</button></div>`).join('')}</div>
    <div class="err" id="serr"></div>
    <div class="actions"><button id="scancel">Close</button><button class="primary" id="ssave">Save show</button></div>`);
  $('#scancel').onclick = () => showDetail(sid);
  $('#ssave').onclick = async () => {
    try { await api('PUT', `api/shows/${sid}`, { title: $('#stitle').value.trim(), year: parseInt($('#syear').value, 10) || 0,
      summary: $('#ssum').value.trim(), genres: $('#sgen').value.trim() }); await loadLib(); showDetail(sid); }
    catch (x) { $('#serr').textContent = x.message; }
  };
  $('#pfile').onchange = async ev => {
    const f = ev.target.files[0]; if (!f) return;
    try { await api('POST', `api/shows/${sid}/poster`, f, true); bust = Date.now(); await loadLib(); showDialog(sid); }
    catch (x) { $('#serr').textContent = x.message; }
  };
  document.querySelectorAll('[data-ep]').forEach(b => b.onclick = () => itemDialog(b.dataset.ep));
  tmdbPicker('#scres', '#scq', '#scgo', true, async pick => {
    await api('POST', `api/shows/${sid}/match?pick=` + encodeURIComponent(pick));
    bust = Date.now(); await loadLib(); showDialog(sid);
  });
}

// Settings: libraries, 2D to 3D, quality, TMDB
function settingsDialog() {
  const c = state.config, d = state.depth || {};
  open(`
    <h3>Settings</h3>
    <h2 style="margin-top:12px">Libraries</h2>
    <div class="libs">${state.libraries.map(l => `<div class="card lib">
        <div class="grow"><div class="name">${esc(l.name)} <span class="pill">${libType(l.type)[1]} ${libType(l.type)[2]}</span></div>
          <div class="folders">${l.folders.map(esc).join('<br>')}</div></div>
        <span class="pill">${l.videos} videos${l.missing ? ` · ${l.missing} missing` : ''}</span>
        <button class="small" data-scan="${l.id}" title="Look for new and changed videos in this library only">Scan</button>
        <button class="small" data-edit="${l.id}">Edit</button></div>`).join('') || '<div class="hint">No libraries yet.</div>'}</div>
    <p><button class="primary" id="saddlib">+ Add a library</button> <button id="srescan" title="Read every file's info again (keeps your edits)">Re-read all info</button></p>

    <h2>2D to 3D</h2>
    <div class="row">
      <div><label for="stier">Depth model</label><select id="stier">${(state.models || []).map(m => `<option value="${m.tier}" ${m.tier === c.tier ? 'selected' : ''}>${esc(m.label)}</option>`).join('') || '<option value="-1">(none installed)</option>'}</select></div>
      <div><label for="sheight">Default quality</label><select id="sheight">
        ${[[0, 'Original'], [2160, '2160p (4K)'], [1440, '1440p'], [1080, '1080p'], [720, '720p'], [480, '480p (slow devices)']].map(([v, t]) => `<option value="${v}" ${v === c.height ? 'selected' : ''}>${t}</option>`).join('')}</select></div>
    </div>
    <div class="hint">${state.ready ? 'Runs on ' + esc(state.device || '') + '. ' : ''}A bigger model is sharper and slower; the player shows how fast it keeps up.</div>
    <p><button id="sinstall">${d.installed ? 'Download the models again / update' : 'Download the depth models'}</button></p>

    <h2>Movie and show info</h2>
    <label style="display:flex;gap:8px;align-items:center;font-size:14px;color:var(--ink)"><input type="checkbox" id="stmdb" style="width:auto" ${c.tmdbOn ? 'checked' : ''}> Look up posters and info on TMDB</label>
    ${field('skey', 'Your own TMDB API key (optional)', '', c.tmdbOwnKey ? '(set — type a new one to change, or a space to clear)' : 'Leave empty to look up through clownsec.com')}
    <div class="err" id="serr"></div>
    <div class="actions"><button id="sclose">Close</button><button class="primary" id="ssave">Save</button></div>`);
  document.querySelectorAll('[data-edit]').forEach(b => b.onclick = () => libDialog(state.libraries.find(l => l.id === b.dataset.edit)));
  document.querySelectorAll('[data-scan]').forEach(b => b.onclick = async () => { await api('POST', 'api/scan?lib=' + encodeURIComponent(b.dataset.scan)); close(); poll(); });
  $('#saddlib').onclick = () => libDialog(null);
  $('#srescan').onclick = async () => { await api('POST', 'api/scan?refresh=1'); close(); poll(); };
  $('#sinstall').onclick = async () => { await installDepth(); close(); };
  $('#sclose').onclick = close;
  $('#ssave').onclick = async () => {
    const body = { tier: +$('#stier').value, height: +$('#sheight').value, tmdbOn: $('#stmdb').checked };
    if ($('#skey').value !== '') body.tmdbKey = $('#skey').value;
    try { await api('POST', 'api/config', body); await loadState(); close(); } catch (x) { $('#serr').textContent = x.message; }
  };
}

// ---------- wiring ----------
// the tabbed settings (Big Top's own page): closing them comes back here
$('#setbtn').onclick = () => { location.href = '/?admin&settings'; };
$('#scanbtn').onclick = async () => {
  if (state.scan && state.scan.running) { await api('POST', 'api/scan/stop'); await loadState(); return; }
  await api('POST', 'api/scan'); poll();
};

let polling = false;
async function poll() {
  if (polling) return;
  polling = true;
  try {
    let busy = true;
    while (busy) {
      await new Promise(r => setTimeout(r, 1500));
      busy = await loadState();
    }
    await loadLib();
  } finally { polling = false; }
}
async function refresh() { await loadState(); await loadLib(); }

// the top line, as on Big Top's own page: the home address(es) a 3DS at home can enter, and with
// remote access on, the internet address it uses away from home (asked of clownsec.com at most every
// 10 minutes). Another device without remote admin isn't told them: the line stays hidden.
let netIP = '', netAt = 0;
async function showAddr() {
  let a;
  try { a = await api('GET', '/admin/api/state'); } catch { return; }
  if (a.viewer || !a.addresses) { $('#addr').hidden = true; return; }
  let t = 'Home: ' + (a.addresses.join('  ·  ') || 'no network address');
  let tip = 'At home: if the 3DS does not find this server by itself, enter one of these addresses';
  if (a.remoteOn) {
    if (Date.now() - netAt > 600000) {
      netAt = Date.now();
      try { netIP = (await api('GET', '/admin/api/netcheck')).ip || '(unknown)'; } catch { netIP = '(unknown)'; }
    }
    t += '   ·   Internet: ' + netIP + ':' + a.port;
    tip += '. Away from home: the internet address (the router must forward port ' + a.port + ' to this computer)';
  }
  $('#addr').textContent = t; $('#addr').title = tip; $('#addr').hidden = false;
}
showAddr(); setInterval(showAddr, 60000);

refresh().then(() => { if (state.scan && state.scan.running || state.depth && state.depth.state) poll(); if (window.deepLink) deepLink(); })
  .catch(e => $('#status').textContent = e.message);

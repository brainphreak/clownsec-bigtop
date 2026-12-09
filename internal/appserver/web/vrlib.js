'use strict';
// The library in VR: Big Top's libraries on a big panel in front of you -- posters by page, a
// show's seasons and episodes, a title's details and its Watch buttons -- so something new can be
// picked without taking the headset off. Entering VR from the library page starts here. Uses
// browse.js's state, api and layoutOf, player.js's openPlayer, vr.js's panels.

const LW = 1600, LH = 1000;
const LIB = {
  hw: 0.62, hh: 0.62 * LH / LW, pose: null, tex: null, key: '',
  base0: () => M.of(xr.stage, M.T(0, -0.1 * xr.pk, -1.25 * xr.pk), M.RX(-0.12)),
  shown: () => xr.lib,
  at: (u, v) => {
    const px = u * LW, py = v * LH;
    for (const b of libBtns) if (!b.off && px >= b.x && px <= b.x + b.w && py >= b.y && py <= b.y + b.h) return { id: b.id, btn: b };
    return { panel: true };
  },
  draw: hover => drawLib(hover),
  dirty: () => { LIB.key = ''; },
};
const libCv = document.createElement('canvas');
libCv.width = LW; libCv.height = LH;
const lctx = libCv.getContext('2d');
if (gl) LIB.tex = newTex();
PANELS.push(LIB);

// what the panel shows
const L = {
  lib: null, view: 'grid', page: 0, sort: ls.get('xr.libsort', 'added'),
  data: {}, loading: false, err: '',
  show: null, season: null, epPage: 0, item: null, back: 'grid',
};
const COLS = 7, ROWS = 2, PER = COLS * ROWS, EPS = 7;
let libBtns = [];
const imgs = new Map();
function img(url) {
  let i = imgs.get(url);
  if (!i) {
    i = new Image();
    i.onload = () => { LIB.key = ''; };
    i.src = url;
    imgs.set(url, i);
    if (imgs.size > 400) imgs.delete(imgs.keys().next().value);
  }
  return i.complete && i.naturalWidth ? i : null;
}

function libs() {
  if (!state) return [];
  const out = state.libraries.filter(l => l.id !== MIRROR).map(l => ({ id: l.id, name: l.name }));
  if ((state.screens || []).length) out.push({ id: MIRROR, name: 'Mirror' });
  if (PT.list.some(v => v.id !== P.party)) out.unshift({ id: 'party', name: '👥 Together' });
  return out;
}

async function libLoad(id, again) {
  if (id === 'party') { partyList(); return; }
  if (id === MIRROR || (L.data[id] && !again)) { LIB.key = ''; return; }
  L.loading = true; L.err = ''; LIB.key = '';
  try { L.data[id] = await api('GET', `api/libraries/${id}/items?client=${encodeURIComponent(webClient)}`); }
  catch (e) { L.err = e.message; }
  L.loading = false; LIB.key = '';
}

function libOpen() {
  xr.lib = true; xr.menu = null;
  if (state) {
    const ls_ = libs();
    if (!L.lib || !ls_.some(l => l.id === L.lib)) L.lib = (ls_.find(l => l.id === curLib) || ls_[0] || {}).id || null;
    // fresh progress and anything added since
    if (L.lib) { L.data = {}; libLoad(L.lib); }
  } else loadState().then(() => libOpen()).catch(e => { L.err = e.message; });
  LIB.key = '';
}
function libClose() { if (P.open) { xr.lib = false; xr.ui = true; xr.uiAt = performance.now(); } }
function libBack() {
  if (L.view === 'item') L.view = L.back;
  else if (L.view === 'show') L.view = 'grid';
  else libClose();
  LIB.key = '';
}
function libPage(d) {
  if (L.view === 'grid') { const n = Math.max(1, Math.ceil(libTitles().length / PER)); L.page = clampN(L.page + d, 0, n - 1); }
  else if (L.view === 'show') { const n = Math.max(1, Math.ceil(libEps().length / EPS)); L.epPage = clampN(L.epPage + d, 0, n - 1); }
  LIB.key = '';
}

function libTitles() {
  const d = L.data[L.lib];
  if (!d) return [];
  const out = [];
  for (const it of d.items) {
    if (it.missing || it.showId || it.extra || it.foreign) continue;
    out.push({ kind: 'item', id: it.id, title: it.info.title || 'Untitled', year: it.info.year || 0, added: it.added || 0,
      poster: it.poster, d3: is3d(it.info.is3d), watched: !!it.watched, prog: progOf(it), it });
  }
  for (const sh of d.shows) {
    const eps = d.items.filter(i => i.showId === sh.id && !i.missing);
    if (!eps.length) continue;
    out.push({ kind: 'show', id: sh.id, title: sh.info.title || 'Untitled', year: sh.info.year || 0,
      added: Math.max(...eps.map(e => e.added || 0)), poster: sh.poster, d3: eps.some(e => is3d(e.info.is3d)),
      watched: eps.every(e => e.watched), prog: 0, sh });
  }
  return out.sort(L.sort === 'title'
    ? (a, b) => sortTitle(a.title).localeCompare(sortTitle(b.title))
    : (a, b) => b.added - a.added || sortTitle(a.title).localeCompare(sortTitle(b.title)));
}
function libEps() {
  const d = L.data[L.lib];
  if (!d || !L.show) return [];
  return d.items.filter(i => i.showId === L.show.id && !i.missing && (L.season == null || (i.info.season || 0) === L.season))
    .sort((a, b) => (a.info.season || 0) - (b.info.season || 0) || (a.info.episode || 0) - (b.info.episode || 0));
}

// play it (in VR: the screen changes to it)
function libPlay(it, mode, at) {
  if (P.open) { saveProgress('stopped'); stopStream(); P.open = false; P.starting = false; }
  xr.lib = false; xr.ui = true; xr.uiAt = performance.now(); panelKey = '';
  playItem(it, mode, at);
}
function libScreen(n, mode) {
  if (P.open) { saveProgress('stopped'); stopStream(); P.open = false; P.starting = false; }
  xr.lib = false; xr.ui = true; xr.uiAt = performance.now(); panelKey = '';
  openPlayer({ screen: n, name: n === 0 ? 'Main screen' : 'Screen ' + (n + 1), layout: mode === 'fsbs' ? 'fsbs' : '2d' }, mode, 0);
}

// ---------------------------------------------------------------- drawing
function fitText(c, t, w) {
  if (c.measureText(t).width <= w) return t;
  while (t.length > 1 && c.measureText(t + '…').width > w) t = t.slice(0, -1);
  return t + '…';
}
function wrap(c, t, w, maxLines) {
  const out = [];
  let line = '';
  for (const word of String(t || '').split(/\s+/)) {
    const tryL = line ? line + ' ' + word : word;
    if (c.measureText(tryL).width > w && line) { out.push(line); line = word; if (out.length === maxLines) break; }
    else line = tryL;
  }
  if (out.length < maxLines && line) out.push(line);
  else if (out.length === maxLines) out[maxLines - 1] = fitText(c, out[maxLines - 1] + '…', w);
  return out;
}
function btn(id, label, x, y, w, h, act, o = {}) { libBtns.push({ id, label, x, y, w, h, act, ...o }); }

function drawLib(hover) {
  const key = [PT.list.map(v => v.id + v.members).join(), L.lib, L.view, L.page, L.epPage, L.season, L.sort, L.loading, L.err, P.open, hover && hover.id, imgs.size,
    L.item && L.item.id, L.show && L.show.id, state && state.libraries.length].join('|');
  if (key === LIB.key) return;
  LIB.key = key;
  const c = lctx;
  libBtns = [];
  c.clearRect(0, 0, LW, LH);
  c.fillStyle = 'rgba(16,16,20,0.95)';
  rrect(c, 0, 0, LW, LH, 40); c.fill();
  c.textBaseline = 'middle';

  // the top: Big Top, the libraries, close
  c.font = '800 36px system-ui, sans-serif';
  c.fillStyle = '#e63946'; c.fillText('Big', 40, 62);
  const bw = c.measureText('Big ').width;
  c.fillStyle = '#ffb703'; c.fillText('Top', 40 + bw, 62);
  let x = 40 + bw + c.measureText('Top').width + 36;
  c.font = '600 28px system-ui, sans-serif';
  const right = P.open ? LW - 230 : LW - 40;
  for (const l of libs()) {
    const w = Math.min(260, c.measureText(l.name).width + 48);
    if (x + w > right) break;
    btn('lib-' + l.id, l.name, x, 28, w, 68, () => {
      L.lib = l.id; L.view = 'grid'; L.page = 0; L.season = null; libLoad(l.id);
    }, { sel: () => L.lib === l.id });
    x += w + 10;
  }
  if (P.open) btn('close', '✕  Close', LW - 210, 28, 170, 68, libClose);

  if (L.view === 'grid') drawGrid(c);
  else if (L.view === 'show') drawShow(c);
  else drawItem(c);

  for (const b of libBtns) {
    if (b.draw) { b.draw(c, b, hover && hover.id === b.id); continue; }
    const on = hover && hover.id === b.id && !b.off;
    c.fillStyle = on ? '#e63946' : b.sel && b.sel() ? '#4b4b8f' : b.pri ? '#3d3d7a' : '#2c2c35';
    rrect(c, b.x, b.y, b.w, b.h, 16); c.fill();
    c.fillStyle = b.off ? '#777' : '#fff';
    c.font = `600 ${b.fs || 28}px system-ui, sans-serif`;
    c.textAlign = b.left ? 'left' : 'center';
    c.fillText(fitText(c, b.label, b.w - 30), b.left ? b.x + 22 : b.x + b.w / 2, b.y + b.h / 2 + 1);
    c.textAlign = 'left';
  }
  gl.bindTexture(gl.TEXTURE_2D, LIB.tex);
  gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, libCv);
}

function note(c, t) {
  c.font = '32px system-ui, sans-serif'; c.fillStyle = '#aaa'; c.textAlign = 'center';
  c.fillText(t, LW / 2, LH / 2); c.textAlign = 'left';
}

function drawGrid(c) {
  if (!state) return note(c, 'Loading…');
  if (L.lib === MIRROR) return drawMirror(c);
  if (L.lib === 'party') return drawParties(c);
  if (L.err) return note(c, L.err);
  if (!L.data[L.lib]) return note(c, L.loading ? 'Loading…' : 'Nothing here yet.');
  const all = libTitles();
  if (!all.length) return note(c, L.lib === YT ? 'Nothing added yet: add YouTube videos on the page, the phone apps or the 3DS.' : 'Nothing here yet.');
  const pages = Math.ceil(all.length / PER);
  L.page = clampN(L.page, 0, pages - 1);
  const TW = 200, TH_ = 300, GX = (LW - COLS * TW) / (COLS + 1);
  all.slice(L.page * PER, L.page * PER + PER).forEach((t, i) => {
    const x = GX + (i % COLS) * (TW + GX), y = 128 + Math.floor(i / COLS) * 362;
    btn('t-' + t.id, t.title, x - 8, y - 8, TW + 16, TH_ + 62, () => {
      if (t.kind === 'show') {
        L.show = t.sh; L.view = 'show'; L.epPage = 0;
        const ss = [...new Set(L.data[L.lib].items.filter(i => i.showId === t.id && !i.missing).map(i => i.info.season || 0))].sort((a, b) => seasonOrder(a) - seasonOrder(b));
        L.season = ss[0] ?? null;
      } else { L.item = t.it; L.view = 'item'; L.back = 'grid'; }
    }, { draw: (c, b, on) => drawTile(c, t, x, y, TW, TH_, on) });
  });
  btn('prev', '‹  Previous', 40, 880, 260, 84, () => libPage(-1), { off: L.page === 0 });
  btn('next', 'Next  ›', LW - 300, 880, 260, 84, () => libPage(1), { off: L.page >= pages - 1 });
  btn('sort', L.sort === 'title' ? 'Sorted: A–Z' : 'Sorted: newest', 330, 880, 300, 84, () => {
    L.sort = L.sort === 'title' ? 'added' : 'title'; ls.set('xr.libsort', L.sort); L.page = 0;
  });
  c.font = '28px system-ui, sans-serif'; c.fillStyle = '#999'; c.textAlign = 'center';
  c.fillText(`Page ${L.page + 1} of ${pages}  ·  ${all.length} titles`, (630 + LW - 300) / 2, 922);
  c.textAlign = 'left';
}

function drawTile(c, t, x, y, w, h, on) {
  if (on) { c.fillStyle = '#e63946'; rrect(c, x - 8, y - 8, w + 16, h + 62, 14); c.fill(); }
  const url = t.kind === 'show' ? `api/shows/${t.id}/poster?w=200&h=300&v=${bust}` : `api/items/${t.id}/poster?w=200&h=300&v=${bust}`;
  const im = t.poster ? img(url) : null;
  c.fillStyle = '#26262e'; c.fillRect(x, y, w, h);
  if (im) c.drawImage(im, x, y, w, h);
  else {
    c.fillStyle = '#ccc'; c.font = '600 24px system-ui, sans-serif'; c.textAlign = 'center';
    wrap(c, t.title, w - 24, 5).forEach((l, i) => c.fillText(l, x + w / 2, y + 60 + i * 32));
    c.textAlign = 'left';
  }
  if (t.d3) { c.fillStyle = '#4361ee'; rrect(c, x + 8, y + 8, 56, 32, 8); c.fill(); c.fillStyle = '#fff'; c.font = '700 20px system-ui'; c.fillText('3D', x + 20, y + 25); }
  if (t.watched) { c.fillStyle = 'rgba(0,0,0,.6)'; rrect(c, x + w - 46, y + 8, 38, 34, 8); c.fill(); c.fillStyle = '#7f7'; c.font = '700 24px system-ui'; c.fillText('✓', x + w - 37, y + 26); }
  else if (t.prog) { c.fillStyle = 'rgba(0,0,0,.6)'; c.fillRect(x, y + h - 8, w, 8); c.fillStyle = '#e63946'; c.fillRect(x, y + h - 8, w * Math.max(0.03, t.prog), 8); }
  c.fillStyle = '#eee'; c.font = '600 22px system-ui, sans-serif';
  c.fillText(fitText(c, t.title, w), x, y + h + 22);
  if (t.year) { c.fillStyle = '#999'; c.font = '20px system-ui, sans-serif'; c.fillText(String(t.year), x, y + h + 46); }
}

// watching together: join someone (their stream, their place in it)
function drawParties(c) {
  const ps = PT.list.filter(v => v.id !== P.party);
  if (!ps.length) return note(c, 'Nobody is watching together right now.');
  ps.slice(0, 6).forEach((v, i) => {
    const y = 140 + i * 120;
    c.fillStyle = '#eee'; c.font = '600 32px system-ui, sans-serif';
    c.fillText(fitText(c, v.item.name, 1000), 60, y + 36);
    c.fillStyle = '#999'; c.font = '24px system-ui, sans-serif';
    c.fillText(`${v.members} watching  ·  ${v.playing ? 'playing' : 'paused'} at ${fmtTime(v.posMs)}  ·  ${v.id}`, 60, y + 76);
    btn('join-' + v.id, '👥  Join', LW - 360, y, 300, 100, () => { xr.lib = false; xr.ui = true; partyJoin(v.id); }, { pri: true });
  });
}

function drawMirror(c) {
  const ss = state.screens || [];
  ss.forEach((sc, i) => {
    const y = 140 + i * 130;
    c.fillStyle = '#eee'; c.font = '600 32px system-ui, sans-serif';
    c.fillText(sc.n === 0 ? 'Main screen' : 'Screen ' + (sc.n + 1), 60, y + 42);
    c.fillStyle = '#999'; c.font = '24px system-ui, sans-serif';
    c.fillText(sc.w ? `${sc.w}×${sc.h}` : '', 60, y + 80);
    [['2d', '2D'], ['conv', '2D → 3D'], ['fsbs', 'Side-by-side 3D']].forEach(([m, l], j) =>
      btn(`scr-${sc.n}-${m}`, l, 520 + j * 350, y, 330, 100, () => libScreen(sc.n, m), { off: m === 'conv' && !state.ready, pri: m === 'conv' }));
  });
  if (!ss.length) note(c, 'No screens found.');
}

function drawShow(c) {
  const sh = L.show, d = L.data[L.lib];
  c.fillStyle = '#fff'; c.font = '700 40px system-ui, sans-serif';
  c.fillText(fitText(c, sh.info.title || 'Untitled', 1100), 60, 160);
  btn('back', '‹  Back', LW - 260, 124, 220, 76, libBack);
  const ss = [...new Set(d.items.filter(i => i.showId === sh.id && !i.missing).map(i => i.info.season || 0))].sort((a, b) => seasonOrder(a) - seasonOrder(b));
  let x = 60;
  c.font = '600 26px system-ui, sans-serif';
  for (const s of ss) {
    const l = s === 0 ? 'Specials' : 'Season ' + s, w = c.measureText(l).width + 44;
    if (x + w > LW - 60) break;
    btn('se-' + s, l, x, 218, w, 64, () => { L.season = s; L.epPage = 0; }, { sel: () => L.season === s, fs: 26 });
    x += w + 10;
  }
  const eps = libEps(), pages = Math.max(1, Math.ceil(eps.length / EPS));
  L.epPage = clampN(L.epPage, 0, pages - 1);
  eps.slice(L.epPage * EPS, L.epPage * EPS + EPS).forEach((e, i) => {
    const y = 300 + i * 82, t = e.info.epTitle || e.info.title || '';
    btn('ep-' + e.id, `E${e.info.episode || 0}   ${t}`, 60, y, LW - 120, 72, () => { L.item = e; L.view = 'item'; L.back = 'show'; },
      { left: true, draw: (c, b, on) => {
        c.fillStyle = on ? '#e63946' : '#24242c'; rrect(c, b.x, b.y, b.w, b.h, 14); c.fill();
        c.fillStyle = '#fff'; c.font = '600 28px system-ui, sans-serif';
        c.fillText(fitText(c, b.label, b.w - 260), b.x + 24, b.y + b.h / 2);
        c.textAlign = 'right'; c.font = '24px system-ui, sans-serif';
        const p = progOf(e);
        c.fillStyle = e.watched ? '#7f7' : '#aaa';
        c.fillText(e.watched ? '✓ watched' : p ? Math.round(p * 100) + '% seen' : (e.dur ? fmtTime(e.dur) : ''), b.x + b.w - 24, b.y + b.h / 2);
        c.textAlign = 'left';
      } });
  });
  btn('prev', '‹  Previous', 60, 890, 260, 80, () => libPage(-1), { off: L.epPage === 0 });
  btn('next', 'Next  ›', LW - 320, 890, 260, 80, () => libPage(1), { off: L.epPage >= pages - 1 });
  c.font = '28px system-ui, sans-serif'; c.fillStyle = '#999'; c.textAlign = 'center';
  c.fillText(`${eps.length} episodes  ·  page ${L.epPage + 1} of ${pages}`, LW / 2, 930); c.textAlign = 'left';
}

function drawItem(c) {
  const it = L.item, i = it.info;
  const ep = !!it.showId;
  const url = ep && !it.poster && L.show ? `api/shows/${L.show.id}/poster?w=200&h=300&v=${bust}` : `api/items/${it.id}/poster?w=200&h=300&v=${bust}`;
  const im = (it.poster || ep) ? img(url) : null;
  c.fillStyle = '#26262e'; c.fillRect(60, 130, 400, 600);
  if (im) c.drawImage(im, 60, 130, 400, 600);
  btn('back', '‹  Back', LW - 260, 130, 220, 76, libBack);
  c.fillStyle = '#fff'; c.font = '700 44px system-ui, sans-serif';
  const title = ep ? `${i.show || ''} — S${i.season || 0} E${i.episode || 0}` : (i.title || 'Untitled');
  wrap(c, title, LW - 860, 2).forEach((l, k) => c.fillText(l, 510, 168 + k * 54));
  let y = 290;
  if (ep && (i.epTitle || i.title)) { c.font = '600 32px system-ui, sans-serif'; c.fillStyle = '#ddd'; c.fillText(fitText(c, i.epTitle || i.title, LW - 600), 510, y - 20); y += 30; }
  const lay = layoutOf(it);
  const meta = [i.year || '', it.dur ? fmtTime(it.dur) : i.runtime ? fmtMin(i.runtime) : '', lay !== '2d' ? LAYOUT[lay] || '3D' : '', it.watched ? '✓ watched' : ''].filter(Boolean).join('   ·   ');
  c.font = '28px system-ui, sans-serif'; c.fillStyle = '#aaa'; c.fillText(meta, 510, y);
  c.font = '27px system-ui, sans-serif'; c.fillStyle = '#ccc';
  wrap(c, i.summary, LW - 570, 8).forEach((l, k) => c.fillText(l, 510, y + 60 + k * 38));
  // Watch: as on the page
  const resume = it.pos > 30000 && !it.watched && (!it.dur || it.pos < it.dur - 60000) ? it.pos : 0;
  const modes = lay === '2d' ? [['2d', 'Watch in 2D'], ['conv', 'Watch in 3D']] : [[lay, 'Watch in 3D']];
  const bs = [];
  for (const [m, l] of modes) {
    if (resume) bs.push([m, l + ' — resume ' + fmtTime(resume), resume]);
    bs.push([m, resume ? l + ' from the start' : '▶  ' + l, 0]);
  }
  const w = (LW - 510 - 60 - 16 * (bs.length - 1)) / bs.length;
  bs.forEach(([m, l, at], k) => btn(`w-${m}-${at}`, l, 510 + k * (w + 16), 820, w, 110, () => libPlay(it, m, at),
    { off: m === 'conv' && !state.ready, pri: k === 0, fs: bs.length > 2 ? 24 : 30 }));
}

// the library page's Enter VR (a headset's browser)
xrCheck().then(ok => { const b = byId('libVR'); b.hidden = !ok; b.onclick = () => enterVR().catch(e => alert('VR: ' + e.message)); });

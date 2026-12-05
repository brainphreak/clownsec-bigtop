'use strict';
// Watching together (Big Top's /api/party): several people -- in VR, in browsers, in the apps --
// watch one title at the same moment. Everyone plays the SAME stream (made once on the computer,
// 2D -> 3D included; each device draws its own 3D from it) and follows one clock. Anyone can play,
// pause or seek; the others follow. A seek past what's made starts one new stream, for everyone;
// while anyone is loading, everyone waits for them.

const PT = {
  client: (() => {
    try {
      let c = sessionStorage.getItem('d3.party');
      if (!c) { c = webClient + '-' + Math.random().toString(36).slice(2, 7); sessionStorage.setItem('d3.party', c); }
      return c;
    } catch { return webClient + '-' + Math.random().toString(36).slice(2, 7); }
  })(),
  v: null, got: 0, timer: 0, tick: 0, quiet: 0, waiting: false, waitT: 0, list: [], synced: 0,
};
P.party = null;   // the party's id while in one

// where the party is now (by its last word, and the time since)
function partyPos() {
  const v = PT.v;
  if (!v) return nowMs();
  return v.posMs + (v.playing && !v.held ? performance.now() - PT.got : 0);
}
const applying = () => performance.now() < PT.quiet;
function quietly(f) { PT.quiet = performance.now() + 500; f(); }

async function partySend(body) {
  if (!P.party) return;
  try { partyApply(await api('POST', 'api/party/' + P.party, { client: PT.client, ...body })); }
  catch (e) { partyGone(e); }
}
function partyGone(e) {
  if (!P.party) return;
  P.party = null; PT.v = null;
  clearInterval(PT.timer); clearInterval(PT.tick);
  vid.playbackRate = 1;
  msg('Watching together ended' + (e && e.message ? ': ' + e.message : ''));
  setTimeout(() => msg(''), 4000);
  partyLabel();
}

const itemOf = () => ({ id: P.item.id, name: P.item.name, layout: P.item.layout, dur: P.durMs || P.item.dur || 0 });
// what can be shared: a library title, its stream drawn on each device (not drawn into the
// picture for one device, not a live screen)
function shareable() { return P.open && P.item && P.item.id && P.stream && !P.stream.live && !P.stream.baked; }
const canDraw = () => elemFS && !NOGL;   // this device draws the 3D itself (an iPhone's Safari can't)

async function partyStart() {
  if (!shareable()) {
    msg(P.stream && P.stream.baked ? 'This browser can\'t watch together (on an iPhone use the 2d-to-3d app).' : 'Start a film or episode first.');
    return;
  }
  try {
    const v = await api('POST', 'api/party', { client: PT.client, item: itemOf(), src: P.src, stream: P.stream, posMs: Math.round(nowMs()), playing: !vid.paused });
    partyBegin(v);
    if (v.joined) {   // someone was watching this already: with them, on their stream
      if (v.stream && v.stream.id !== P.stream.id) {
        P.src = v.src; byId('pSrc').value = v.src;
        useStream(v.stream, partyPos());
        partyWaiting(true);
      }
      msg(`Joined ${v.id}: ${v.members} watching together.`);
    } else msg(`Watching together: ${v.id}. Others press 👥 Together on the same title, or 👥 Watch together in the library.`);
    setTimeout(() => msg(''), 6000);
  } catch (e) { msg('Could not start: ' + e.message); }
}

function partyBegin(v) {
  P.party = v.id;
  PT.v = v; PT.got = performance.now(); PT.waiting = false;
  clearInterval(PT.timer); clearInterval(PT.tick);
  PT.timer = setInterval(partyPoll, 1000);
  PT.tick = setInterval(partyTick, 250);
  partyLabel();
}

async function partyJoin(id) {
  let v;
  try { v = await api('GET', `api/party/${id}?client=${encodeURIComponent(PT.client)}`); }
  catch (e) { msg('Could not join: ' + e.message); return; }
  if (!canDraw() && v.src !== '2d') { alert('This browser can\'t draw this 3D itself (on an iPhone use the 2d-to-3d app).'); return; }
  if (P.open) {   // leave what this was playing
    saveProgress('stopped');
    const was = P.party;
    if (was) partyLeave(true);
    stopStream(!!was);
    P.open = false; P.starting = false;
  }
  P.src = v.src;
  partyBegin(v);
  openPlayer(v.item, v.src, partyPos(), v.stream);
  partyWaiting(true);
}

// leaving (closing the player, or another party): the stream goes on for the others
function partyLeave(closing) {
  const id = P.party;
  if (!id) return;
  P.party = null; PT.v = null;
  clearInterval(PT.timer); clearInterval(PT.tick);
  vid.playbackRate = 1;
  fetch(`api/party/${id}?client=${encodeURIComponent(PT.client)}`, { method: 'DELETE', keepalive: true }).catch(() => { });
  if (!closing) partyLabel();
}

async function partyPoll() {
  if (!P.party) return;
  try { partyApply(await api('GET', `api/party/${P.party}?client=${encodeURIComponent(PT.client)}`)); }
  catch (e) { if (/ended|not found|404/i.test(e.message)) partyGone(e); }
}

// the party's word: another title, another stream, the clock
function partyApply(v) {
  if (!P.party || v.id !== P.party) return;
  const before = PT.v;
  PT.v = v; PT.got = performance.now();
  partyLabel(v);
  if (!before || v.ver === before.ver || P.starting) return;
  const sid = v.stream && v.stream.id;
  if (v.item && P.item && v.item.id !== P.item.id) {          // someone picked another title
    stopStream(true);
    P.item = v.item; P.durMs = v.item.dur || 0; P.src = v.src;
    byId('title').textContent = v.item.name; byId('pSrc').value = v.src;
    haveFrame = false;
    useStream(v.stream, partyPos());
    partyWaiting(true);
  } else if (sid && P.stream && sid !== P.stream.id) {          // a seek past what was made, or another video type
    P.src = v.src; byId('pSrc').value = v.src;
    useStream(v.stream, partyPos());
    partyWaiting(true);
  }
}

// four times a second: follow the clock, say when this one is loading
function partyTick() {
  if (!P.party || !PT.v || !P.stream) return;
  const v = PT.v;
  // loading: a new stream starting, or not a second of picture ready where it is
  const loading = P.starting || ahead() < 1;
  if (!loading) { clearTimeout(PT.waitT); PT.waitT = 0; if (PT.waiting) partyWaiting(false); }
  else if (!PT.waiting && !PT.waitT) PT.waitT = setTimeout(() => { PT.waitT = 0; partyWaiting(true); }, 600); // (not every hiccup)
  if (P.starting || P.stream.id !== (v.stream && v.stream.id)) return;
  const exp = partyPos(), d = exp - nowMs();
  if (v.held || !v.playing) {
    if (!vid.paused) quietly(() => vid.pause());
    vid.playbackRate = 1;
    if (Math.abs(d) > 1000) syncTo(exp);
    return;
  }
  if (vid.paused) quietly(() => vid.play().catch(() => msg('Tap to play')));
  if (Math.abs(d) > 2000) { syncTo(exp); vid.playbackRate = 1; }
  else vid.playbackRate = Math.abs(d) > 250 ? 1 + clampN(d / 5000, -0.1, 0.1) : 1;
}
// seconds of picture ready from where it is
function ahead() {
  const b = vid.buffered, t = vid.currentTime;
  for (let i = 0; i < b.length; i++) if (b.start(i) <= t + 0.3 && b.end(i) >= t) return b.end(i) - t;
  return 0;
}
// move within the shared stream (never a new one for this); not again before that has loaded
function syncTo(ms) {
  const now = performance.now();
  if (now - PT.synced < 3000) return;
  const rel = (ms - (P.stream.startMs || 0)) / 1000;
  if (rel >= 0 && Math.abs(vid.currentTime - rel) > 0.5) { PT.synced = now; quietly(() => { vid.currentTime = rel; }); }
}
function partyWaiting(w) {
  clearTimeout(PT.waitT);
  if (PT.waiting === w) return;
  PT.waiting = w;
  partySend({ waiting: w });
}

// this one's own actions go to everyone
vid.addEventListener('play', () => { if (P.party && !applying() && !P.starting) partySend({ playing: true, posMs: Math.round(nowMs()) }); });
vid.addEventListener('pause', () => {
  if (P.party && !applying() && !P.starting && P.open && !vid.ended) partySend({ playing: false, posMs: Math.round(nowMs()) });
});
// (a stream being let go or attached pauses the video: not anyone's doing)
const stopStream0 = stopStream, attach0 = attach;
stopStream = keep => { PT.quiet = performance.now() + 800; stopStream0(keep); };
attach = (st, from) => { PT.quiet = performance.now() + 800; attach0(st, from); };
// a seek: everyone goes there (past what's made: start() makes the new stream and passes it on)
const seekTo0 = seekTo;
seekTo = ms => {
  if (P.party && !applying() && P.stream) {
    const lim = Math.max(0, Math.min(ms, P.durMs ? P.durMs - 1000 : ms));
    const rel = (lim - P.stream.startMs) / 1000, b = vid.buffered;
    const made = b.length ? b.end(b.length - 1) + 1 : 0;
    const restart = !(rel >= 0 && rel <= made);
    PT.waiting = restart;
    partySend(restart ? { posMs: Math.round(lim), waiting: true } : { posMs: Math.round(lim) });
  }
  seekTo0(ms);
};
// start() made a new stream (a seek, another type, another title): everyone moves to it
function partyNewStream(st, atMs) {
  partySend({ stream: st, item: itemOf(), src: P.src, posMs: Math.round(atMs), waiting: true });
  PT.waiting = true;
}

// ---------------------------------------------------------------- the buttons
function partyLabel(v) {
  const b = byId('pParty');
  v = v || PT.v;
  const going = PT.list.filter(x => x.id !== P.party).length;
  b.textContent = P.party && v ? `👥 ${v.id} · ${v.members} watching` : going ? `👥 Together (${going} going: join)` : '👥 Together';
  if (typeof panelKey !== 'undefined') panelKey = '';
}
// 👥 (the player's and the library page's): the parties going (join one), a code to type, start
// one for what's playing, or leave
async function partyDialog() {
  const others = (await partyList()).filter(v => v.id !== P.party);
  open(`<h2>Watch together</h2>` +
    (others.length ? others.map(v => `<div class="card lib"><div class="grow"><div class="name">${esc(v.item.name)}</div>
      <div class="folders">${v.members} watching · ${v.playing ? 'playing' : 'paused'} at ${fmtTime(v.posMs)} · code ${esc(v.id)}</div></div>
      <div class="wbtns"><button class="primary" data-join="${esc(v.id)}">Join</button></div></div>`).join('')
      : '<p class="hint">Nobody else is watching together right now.</p>') +
    `<div class="row" style="margin-top:12px;gap:8px;align-items:center"><span>Join with a code</span>
      <input id="pcode" maxlength="4" placeholder="ABCD" autocapitalize="characters" autocomplete="off"
        style="width:7em;text-transform:uppercase;letter-spacing:3px;font-size:18px">
      <button id="pcodego">Join</button><span class="hint" id="pcodemsg"></span></div>` +
    `<div class="actions" style="margin-top:14px">` +
    (P.party ? `<button data-leave>Leave ${esc(P.party)} (the others carry on)</button>`
      : shareable() ? `<button class="primary" data-new>Start one for ${esc(P.item.name)}</button>`
      : '<span class="hint">To start one: play a film or episode, then press 👥 Together.</span>') +
    `<button data-x>Close</button></div>`);
  const q = s => document.querySelector(s);
  document.querySelectorAll('[data-join]').forEach(b => b.onclick = () => { close(); partyJoin(b.dataset.join); });
  const go = async () => {
    const code = q('#pcode').value.trim().toUpperCase();
    if (code.length !== 4) { q('#pcodemsg').textContent = '4 letters'; return; }
    try { await api('GET', 'api/party/' + code); } catch { q('#pcodemsg').textContent = 'No party with that code'; return; }
    close(); partyJoin(code);
  };
  q('#pcodego').onclick = go;
  q('#pcode').onkeydown = e => { if (e.key === 'Enter') go(); };
  if (q('[data-leave]')) q('[data-leave]').onclick = () => { close(); partyLeave(); };
  if (q('[data-new]')) q('[data-new]').onclick = () => { close(); partyStart(); };
  q('[data-x]').onclick = close;
}
byId('pParty').onclick = partyDialog;

// the library page: who's watching, to join
async function partyList() {
  try { PT.list = (await api('GET', 'api/party')).parties || []; } catch { PT.list = []; }
  const b = byId('libParty');
  const others = PT.list.filter(v => v.id !== P.party);
  b.hidden = false;
  b.textContent = others.length === 1 ? `👥 Join: ${others[0].item.name}` : others.length ? `👥 Watch together (${others.length})` : '👥 Watch together';
  partyLabel();
  if (typeof LIB !== 'undefined') LIB.key = '';
  return PT.list;
}
setInterval(() => { if (!document.hidden) partyList(); }, 8000);
partyList();
byId('libParty').onclick = partyDialog;

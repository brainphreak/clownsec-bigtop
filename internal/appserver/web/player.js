'use strict';
// 2d-to-3d player: a WebGL renderer that draws the two eyes on this device -- from a 3D file's
// halves, or from the picture + depth strip (RGBD) the server sends for 2D to 3D -- as anaglyph,
// side by side (full for Viture-style glasses in 3D mode, or half), over/under, or in WebXR on a
// virtual screen. browse.js (loaded first) has the library, $, esc, api, webClient and state.
//
// iPhones (and anything else that can only put a <video> full screen, never a page): there the
// server draws the 3D view into the picture ("baked"), and the plain video shows it -- so its own
// full-screen button works, as in Big Top.

const byId = id => document.getElementById(id);
const ls = {
  get: (k, d) => { try { const v = localStorage.getItem(k); return v === null ? d : JSON.parse(v); } catch { return d; } },
  set: (k, v) => { try { localStorage.setItem(k, JSON.stringify(v)); } catch { } },
};
const papi = (path, body) => api(body === undefined ? 'GET' : 'POST', path, body);
const fmt = ms => fmtTime(isFinite(ms) ? ms : 0);
// iPhones have the function but it does nothing: ask whether page full screen is allowed at all
const elemFS = !!(document.fullscreenEnabled || document.webkitFullscreenEnabled);

// ---------------------------------------------------------------- renderer
const cv = byId('cv'), vid = byId('vid');
const gl = cv.getContext('webgl', { xrCompatible: true, antialias: false, alpha: false, premultipliedAlpha: false });

// shape (VR, vr.js): half width, half height and distance of the screen in metres, and 1 when it is
// curved (around the viewer); 0 0 0 0 = the picture as it is (the page)
const VS = `attribute vec2 pos; uniform mat4 mvp; uniform vec4 shape; varying vec2 uv;
void main() {
  uv = vec2(pos.x * 0.5 + 0.5, 0.5 - pos.y * 0.5);
  vec4 p = vec4(pos, 0.0, 1.0);
  if (shape.z > 0.0) {
    if (shape.w > 0.5) { float a = pos.x * shape.x / shape.z; p = vec4(shape.z * sin(a), pos.y * shape.y, -shape.z * cos(a), 1.0); }
    else p = vec4(pos.x * shape.x, pos.y * shape.y, -shape.z, 1.0);
  }
  gl_Position = mvp * p;
}`;
const FS = `precision highp float;
varying vec2 uv;
uniform sampler2D tex;
uniform int lay;        // 0 2D, 1 RGBD, 2 SBS, 3 OU
uniform int outEye;     // 0 mono, 1 left, 2 right, 3 anaglyph
uniform int swapEyes;
uniform float cfrac;    // RGBD: the picture's share of the frame height
uniform vec2 texel;     // 1 / frame size
uniform float strength; // disparity at the nearest point, share of the width
uniform float conv;     // depth that sits on the screen
uniform float border;

float depthAt(float x, float y) {
  float v = cfrac + y * (1.0 - cfrac);
  v = clamp(v, cfrac + 1.5 * texel.y, 1.0 - 0.5 * texel.y);
  return texture2D(tex, vec2(x, v)).r;
}
vec3 pic(float x, float y) {   // RGBD: the picture part
  return texture2D(tex, vec2(x, min(y * cfrac, cfrac - 1.5 * texel.y))).rgb;
}
vec3 eye(vec2 p, int e) {
  if (swapEyes == 1 && e > 0) e = 3 - e;
  if (lay == 0) return texture2D(tex, p).rgb;
  if (lay == 2) return texture2D(tex, vec2(p.x * 0.5 + (e == 2 ? 0.5 : 0.0), p.y)).rgb;
  if (lay == 3) return texture2D(tex, vec2(p.x, p.y * 0.5 + (e == 2 ? 0.5 : 0.0))).rgb;
  if (e == 0) return pic(p.x, p.y);
  // RGBD: this eye looks up the picture shifted by half the disparity there (a few fixed-point
  // steps, so the shift is the source pixel's, not the screen pixel's: cleaner outlines)
  float sgn = e == 1 ? -1.0 : 1.0;
  float ramp = clamp(min(p.x, 1.0 - p.x) / border, 0.0, 1.0);
  float sx = p.x;
  for (int i = 0; i < 3; i++) {
    float d = depthAt(sx, p.y);
    sx = p.x + sgn * strength * (d - conv) * ramp * 0.5;
  }
  return pic(clamp(sx, 0.0, 1.0), p.y);
}
void main() {
  if (outEye == 3) {  // anaglyph, red/cyan (Dubois)
    vec3 l = eye(uv, 1), r = eye(uv, 2);
    vec3 c = vec3(dot(l, vec3(0.437, 0.449, 0.164)) + dot(r, vec3(-0.011, -0.032, -0.007)),
                  dot(l, vec3(-0.062, -0.062, -0.024)) + dot(r, vec3(0.377, 0.761, 0.009)),
                  dot(l, vec3(-0.048, -0.050, -0.017)) + dot(r, vec3(-0.026, -0.093, 1.234)));
    gl_FragColor = vec4(clamp(c, 0.0, 1.0), 1.0);
  } else gl_FragColor = vec4(eye(uv, outEye), 1.0);
}`;

function compile(type, src) {
  const s = gl.createShader(type); gl.shaderSource(s, src); gl.compileShader(s);
  if (!gl.getShaderParameter(s, gl.COMPILE_STATUS)) throw new Error(gl.getShaderInfoLog(s));
  return s;
}
// no WebGL (rare; some locked-down browsers): the computer draws the 3D into the picture instead
let prog = null, quad = null, aPos = 0, tex = null;
const U = {};
const NOGL = !gl;
if (gl) {
  prog = gl.createProgram();
  gl.attachShader(prog, compile(gl.VERTEX_SHADER, VS));
  gl.attachShader(prog, compile(gl.FRAGMENT_SHADER, FS));
  gl.linkProgram(prog);
  gl.useProgram(prog);
  ['mvp', 'shape', 'tex', 'lay', 'outEye', 'swapEyes', 'cfrac', 'texel', 'strength', 'conv', 'border'].forEach(n => U[n] = gl.getUniformLocation(prog, n));
  quad = gl.createBuffer();
  gl.bindBuffer(gl.ARRAY_BUFFER, quad);
  gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]), gl.STATIC_DRAW);
  aPos = gl.getAttribLocation(prog, 'pos');
  tex = gl.createTexture();
  gl.bindTexture(gl.TEXTURE_2D, tex);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
}
const I4 = new Float32Array([1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1]);

// ?still=1: draw a frame grabbed from the stream instead of the video (testing, tuning the 3D)
const STILL = new URLSearchParams(location.search).has('still') ? new Image() : null;
const srcW = () => STILL ? STILL.naturalWidth : vid.videoWidth;
const srcH = () => STILL ? STILL.naturalHeight : vid.videoHeight;

let haveFrame = false;
function upload() {
  if (NOGL) return false;
  if (STILL) { if (!STILL.complete || !STILL.naturalWidth) return false; }
  else if (vid.readyState < 2 || !vid.videoWidth) return false;
  gl.bindTexture(gl.TEXTURE_2D, tex);
  gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGB, gl.RGB, gl.UNSIGNED_BYTE, STILL || vid);
  haveFrame = true;
  return true;
}

// the source as the shader sees it, and one eye's shape (width / height)
function srcInfo() {
  const W = srcW() || 16, H = srcH() || 9;
  const s = P.src;
  if (s === 'conv' && P.stream && P.stream.depthH > 0) {
    const ch = P.stream.h, th = P.stream.h + P.stream.depthH;
    return { lay: 1, cfrac: ch / th, ar: W / (H * ch / th), stereo: true };
  }
  switch (s) {
    case 'fsbs': return { lay: 2, ar: W / 2 / H, stereo: true };
    case 'hsbs': return { lay: 2, ar: W / H, stereo: true };
    case 'fou': return { lay: 3, ar: W / (H / 2), stereo: true };
    case 'hou': return { lay: 3, ar: W / H, stereo: true };
  }
  return { lay: 0, ar: W / H, stereo: false };
}

function setCommon(si) {
  gl.useProgram(prog);
  gl.bindBuffer(gl.ARRAY_BUFFER, quad);
  gl.enableVertexAttribArray(aPos);
  gl.vertexAttribPointer(aPos, 2, gl.FLOAT, false, 0, 0);
  gl.activeTexture(gl.TEXTURE0);
  gl.bindTexture(gl.TEXTURE_2D, tex);
  gl.uniform1i(U.tex, 0);
  gl.uniform1i(U.lay, si.lay);
  gl.uniform1i(U.swapEyes, P.swap ? 1 : 0);
  gl.uniform1f(U.cfrac, si.cfrac || 1);
  gl.uniform2f(U.texel, 1 / (srcW() || 1), 1 / (srcH() || 1));
  gl.uniform1f(U.strength, P.strength / 100);
  gl.uniform1f(U.conv, P.conv);
  gl.uniform1f(U.border, 0.04);
  gl.uniform4f(U.shape, 0, 0, 0, 0);
}

// a picture of shape ar fitted (letterboxed) into a box
function fit(x, y, w, h, ar) {
  let fw = w, fh = w / ar;
  if (fh > h) { fh = h; fw = h * ar; }
  return [Math.round(x + (w - fw) / 2), Math.round(y + (h - fh) / 2), Math.round(fw), Math.round(fh)];
}

function drawFlat() {
  if (NOGL) return;
  const dpr = window.devicePixelRatio || 1;
  const cw = Math.round(cv.clientWidth * dpr), ch = Math.round(cv.clientHeight * dpr);
  if (cv.width !== cw || cv.height !== ch) { cv.width = cw; cv.height = ch; }
  gl.bindFramebuffer(gl.FRAMEBUFFER, null);
  gl.viewport(0, 0, cw, ch);
  gl.clearColor(0, 0, 0, 1);
  gl.clear(gl.COLOR_BUFFER_BIT);
  if (!haveFrame) return;
  const si = srcInfo();
  setCommon(si);
  gl.uniformMatrix4fv(U.mvp, false, I4);
  const view = si.stereo ? P.view : '2d';
  const draw = (r, e) => { gl.viewport(r[0], ch - r[1] - r[3], r[2], r[3]); gl.uniform1i(U.outEye, e); gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4); };
  switch (view) {
    case 'anaglyph': draw(fit(0, 0, cw, ch, si.ar), 3); break;
    case 'fsbs': draw(fit(0, 0, cw / 2, ch, si.ar), 1); draw(fit(cw / 2, 0, cw / 2, ch, si.ar), 2); break;
    case 'hsbs': draw(fit(0, 0, cw / 2, ch, si.ar / 2), 1); draw(fit(cw / 2, 0, cw / 2, ch, si.ar / 2), 2); break;
    case 'ou': draw(fit(0, 0, cw, ch / 2, si.ar * 2), 1); draw(fit(0, ch / 2, cw, ch / 2, si.ar * 2), 2); break;
    default: draw(fit(0, 0, cw, ch, si.ar), 0);
  }
}

function loop() {
  if (!P.open) return;
  if (!xr.session) {
    upload();
    drawFlat();
    requestAnimationFrame(loop);
  }
}

// VR (WebXR): vr.js

// ---------------------------------------------------------------- player
const P = {
  open: false, item: null, src: '2d', stream: null, hls: null, durMs: 0,
  view: ls.get('view', 'anaglyph'), strength: ls.get('strength', 2.0), conv: ls.get('conv', 0.6), swap: ls.get('swap', false), edge: ls.get('edge', 3),
  quality: null, statsTimer: 0, starting: false,
};

function msg(t) { const m = byId('msg'); m.textContent = t || ''; m.classList.toggle('on', !!t); }
function setStrength(v) { P.strength = v; byId('pStr').value = v; ls.set('strength', v); sendLook(); }
// the 3D settings the computer uses: all of them when it draws the eyes (baked), the edge fix of the
// depth otherwise (this device draws the eyes from it)
const lookNow = () => ({ strength: P.strength, conv: P.conv, edge: P.edge, swap: P.swap });
let lookT = 0;
function sendLook(id) {
  clearTimeout(lookT);
  lookT = setTimeout(() => {
    const sid = id || (P.stream && P.stream.id);
    if (sid) fetch('api/look/' + sid, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(lookNow()) }).catch(() => { });
  }, 150);
}

// the view drawn into the picture by the server (iPhone), or "" (this device draws it)
function bakeFor() {
  if ((elemFS && !NOGL) || STILL || P.item.screen !== undefined) return '';
  if (P.src === '2d') return '';
  return P.view === '2d' ? '2d' : P.view;
}

// shared: a stream already made (watching together: the party's) -- play it, don't make another
function openPlayer(item, src, atMs, shared) {
  P.item = item; P.src = src; P.open = true; P.durMs = item.dur || 0;
  P.quality = P.quality ?? (state ? state.config.height : 1080);
  byId('pQ').value = P.quality;
  byId('pSrc').value = src;
  byId('pView').value = P.view;
  byId('pStr').value = P.strength;
  byId('pConv').value = P.conv;
  byId('pEdge').value = P.edge;
  byId('title').textContent = item.name;
  byId('player').classList.add('on');
  document.body.style.overflow = 'hidden';
  haveFrame = false;
  if (shared) useStream(shared, atMs || 0); else start(atMs || 0);
  requestAnimationFrame(loop);
  xrCheck().then(ok => byId('pVR').style.display = ok ? '' : 'none');
  wake();
}

async function closePlayer() {
  saveProgress('stopped');
  P.open = false;
  const inParty = !!P.party;
  if (inParty) partyLeave(true);   // (the stream goes on for the others; it ends with the last)
  if (xr.session) xr.session.end();
  if (document.fullscreenElement || document.webkitFullscreenElement) (document.exitFullscreen || document.webkitExitFullscreen).call(document).catch?.(() => { });
  stopStream(inParty);
  byId('player').classList.remove('on');
  document.body.style.overflow = '';
  msg('');
  if (P.item && P.item.id) loadLib();   // the progress bars
}

// this browser's place in the video, for Resume (every 10 s, and on stopping)
function saveProgress(st) {
  if (!P.item || !P.item.id || !P.stream || P.stream.live) return;
  const pos = Math.round(nowMs());
  if (pos < 5000 && st !== 'stopped') return;
  const q = `pos=${pos}&dur=${Math.round(P.durMs)}&state=${st}&client=${encodeURIComponent(webClient)}`;
  const url = `api/items/${P.item.id}/progress?${q}`;
  if (st === 'stopped' && navigator.sendBeacon) navigator.sendBeacon(url); else fetch(url, { method: 'POST' }).catch(() => { });
}
setInterval(() => { if (P.open && !vid.paused) saveProgress('playing'); }, 10000);
window.addEventListener('pagehide', () => { if (P.open) saveProgress('stopped'); });

// keep: the stream goes on on the computer (others are watching it)
function stopStream(keep) {
  clearInterval(P.statsTimer);
  if (P.hls) { P.hls.destroy(); P.hls = null; }
  vid.removeAttribute('src'); vid.load();
  if (P.stream && !keep) { fetch('api/stop/' + P.stream.id, { method: 'POST' }); }
  P.stream = null;
}

async function start(atMs) {
  if (P.starting) return;
  P.starting = true;
  const old = P.stream;
  clearInterval(P.statsTimer);
  if (P.hls) { P.hls.destroy(); P.hls = null; }
  msg(P.src === 'conv' ? 'Starting 2D → 3D …' : 'Starting …');
  try {
    const bake = bakeFor();
    const body = { depth: P.src === 'conv', height: +P.quality, startMs: Math.max(0, Math.round(atMs)), replace: old ? old.id : '',
      layout: P.src === 'conv' ? '2d' : P.src, bake, look: lookNow() };
    if (P.item.screen !== undefined) {
      body.screen = P.item.screen;
      // the least delay (the 3DS's game mode): one continuous stream, 60 pictures a second unless
      // the depth model sets the pace
      if (directOK()) { body.direct = true; if (P.src !== 'conv') body.fps = 60; }
    } else body.id = P.item.id;
    const r = await papi('api/play', body);
    P.stream = r.stream;
    if (r.stream.durMs) P.durMs = r.stream.durMs;
    byId('player').classList.toggle('plain', !!r.stream.baked || (P.src === '2d' && !elemFS));
    if (STILL) STILL.src = 'api/frame/' + r.stream.id; else attach(r.stream);
    P.statsTimer = setInterval(pollStats, 3000);
    msg('');
    if (P.party) partyNewStream(r.stream, atMs);   // everyone watching together moves to it
  } catch (e) {
    msg('Could not play: ' + e.message);
    P.stream = null;
  } finally { P.starting = false; }
}

// a direct stream can play here: Media Source Extensions (not an iPhone, whose own HLS player is
// what reaches its glasses / TV)
function directOK() {
  const MS = window.ManagedMediaSource || window.MediaSource;
  if (!MS) return false;
  if (!elemFS && vid.canPlayType('application/vnd.apple.mpegurl')) return false;
  return MS.isTypeSupported('video/mp4; codecs="avc1.640028,mp4a.40.2"');
}

// directPlay: a direct stream (fragmented MP4 over one connection) into the video, kept as close
// to now as it can be: further behind than a second, it jumps; a little, it plays a little faster.
// Returns {destroy} (kept in P.hls, so stopping works the same).
function directPlay(st) {
  const MS = window.ManagedMediaSource || window.MediaSource;
  const ms = new MS();
  const ctl = new AbortController();
  let sb = null, dead = false;
  const q = [];
  vid.disableRemotePlayback = true;
  vid.src = URL.createObjectURL(ms);
  const pump = () => {
    if (!sb || sb.updating || !q.length || ms.readyState !== 'open') return;
    try { sb.appendBuffer(q[0]); q.shift(); }
    catch (e) {
      if (e.name === 'QuotaExceededError' && vid.currentTime > 2) { sb.remove(0, vid.currentTime - 1); return; }
      console.warn('direct stream:', e); q.length = 0;
    }
  };
  const trim = () => {
    if (!sb || sb.updating || !sb.buffered.length) return false;
    const from = sb.buffered.start(0), to = vid.currentTime - 6;
    if (to - from > 4) { sb.remove(from, to); return true; }
    return false;
  };
  const read = async () => {
    while (!dead) {
      try {
        const res = await fetch(st.url, { signal: ctl.signal, cache: 'no-store' });
        if (res.status === 404 || res.status === 410) { msg('The stream has ended'); return; }
        if (!res.ok) throw new Error('HTTP ' + res.status);
        const rd = res.body.getReader();
        for (;;) {
          const { done, value } = await rd.read();
          if (done) break;
          q.push(value);
          pump();
        }
      } catch (e) { if (dead) return; console.warn('direct stream:', e); }
      await new Promise(r => setTimeout(r, 500)); // the connection dropped: again, from now
    }
  };
  ms.addEventListener('sourceopen', () => {
    const type = 'video/mp4; codecs="' + (st.codecs || 'avc1.640028,mp4a.40.2') + '"';
    try { sb = ms.addSourceBuffer(type); } catch (e) { msg('This browser can\'t play the stream: ' + e.message); return; }
    sb.mode = 'segments';
    sb.addEventListener('updateend', () => { if (!trim()) pump(); });
    read();
  });
  const keep = setInterval(() => {
    if (!sb || !sb.buffered.length || vid.paused) return;
    const end = sb.buffered.end(sb.buffered.length - 1), start = sb.buffered.start(sb.buffered.length - 1);
    const lag = end - vid.currentTime;
    if (lag > 1 || vid.currentTime < start) { vid.currentTime = Math.max(start, end - 0.12); vid.playbackRate = 1; }
    else vid.playbackRate = lag > 0.3 ? 1.08 : 1;
  }, 250);
  return {
    destroy() {
      dead = true; ctl.abort(); clearInterval(keep);
      vid.playbackRate = 1;
      try { if (ms.readyState === 'open') ms.endOfStream(); } catch { }
    },
  };
}

// a stream someone else started (watching together), from atMs
function useStream(st, atMs) {
  clearInterval(P.statsTimer);
  if (P.hls) { P.hls.destroy(); P.hls = null; }
  P.stream = st;
  if (st.durMs) P.durMs = st.durMs;
  byId('player').classList.toggle('plain', !!st.baked || (P.src === '2d' && !elemFS));
  attach(st, Math.max(0, (atMs - (st.startMs || 0)) / 1000));
  P.statsTimer = setInterval(pollStats, 3000);
  msg('');
}
function attach(st, from) {
  const live = st.live;
  if (st.direct) {
    P.hls = directPlay(st);
    vid.play().catch(() => msg('Tap to play'));
    return;
  }
  // iPhone: Safari's own HLS (its full-screen player is what reaches external displays)
  if (!elemFS && vid.canPlayType('application/vnd.apple.mpegurl')) {
    vid.src = st.url;
  } else if (window.Hls && Hls.isSupported()) {
    const h = new Hls(live ? { liveSyncDuration: 1.5, maxLiveSyncPlaybackRate: 1.1, backBufferLength: 10 }
      : { startPosition: from || 0, maxBufferLength: 60, backBufferLength: 60, liveSyncDurationCount: 1e9, liveMaxLatencyDurationCount: Infinity });
    h.loadSource(st.url);
    h.attachMedia(vid);
    h.on(Hls.Events.ERROR, (e, d) => { if (d.fatal) { console.warn(d); if (d.type === Hls.ErrorTypes.MEDIA_ERROR) h.recoverMediaError(); else msg('Stream error: ' + d.details); } });
    P.hls = h;
  } else if (vid.canPlayType('application/vnd.apple.mpegurl')) {
    vid.src = st.url;
  } else { msg('This browser can\'t play HLS.'); return; }
  if (from && !P.hls) vid.addEventListener('loadedmetadata', () => { vid.currentTime = from; }, { once: true });
  vid.play().catch(() => msg('Tap to play'));
}

async function pollStats() {
  if (!P.stream) return;
  try {
    const s = await papi('api/stats/' + P.stream.id);
    let t = `${P.stream.w}×${P.stream.h} · ${P.stream.encoder} · ${(P.stream.kbps / 1000).toFixed(1)} Mb/s`;
    if (P.stream.baked) t += ' · 3D drawn on the computer';
    if (P.stream.depthH || (P.stream.baked && P.src === 'conv')) t += ` · depth ${s.depthMs} ms on ${s.device}${s.every > 1 ? ` (every ${s.every} frames)` : ''} · ${s.speed}× real time`;
    if (s.error) t += ' · ' + s.error;
    byId('stats').textContent = t;
    if (s.speed && s.speed < 0.95 && P.src === 'conv' && !s.finished) byId('stats').innerHTML += ' <span class="warn">— too slow: lower the quality</span>';
  } catch { }
}

// time: the stream starts at startMs, so the video's own clock is offset by that
const nowMs = () => (P.stream ? P.stream.startMs : 0) + (vid.currentTime || 0) * 1000;

function seekTo(ms) {
  if (!P.stream || P.stream.live) return;
  ms = Math.max(0, Math.min(ms, P.durMs ? P.durMs - 1000 : ms));
  const rel = (ms - P.stream.startMs) / 1000;
  const b = vid.buffered;
  // inside what's made already: just move; else a new stream from there
  const made = b.length ? b.end(b.length - 1) + 1 : 0;
  if (rel >= 0 && rel <= made) vid.currentTime = rel;
  else start(ms);
}
const seekBy = d => seekTo(nowMs() + d);

function togglePlay() { if (vid.paused) vid.play(); else vid.pause(); }

vid.addEventListener('play', () => byId('pPlay').textContent = '⏸');
vid.addEventListener('pause', () => byId('pPlay').textContent = '▶');
vid.addEventListener('timeupdate', () => {
  const t = nowMs();
  byId('time').textContent = P.stream && P.stream.live ? 'LIVE' : `${fmt(t)} / ${fmt(P.durMs)}`;
  if (!seeking && P.durMs) byId('seek').value = Math.round(1000 * t / P.durMs);
});
let seeking = false;
byId('seek').addEventListener('input', () => { seeking = true; byId('time').textContent = `${fmt(byId('seek').value / 1000 * P.durMs)} / ${fmt(P.durMs)}`; });
byId('seek').addEventListener('change', () => { seeking = false; seekTo(byId('seek').value / 1000 * P.durMs); });
byId('pPlay').onclick = togglePlay;
// volume (this device's own; kept for next time)
function setVol(v) {
  vid.volume = clampV(v); vid.muted = false;
  byId('pVol').value = vid.volume; ls.set('vol', vid.volume); volIcon();
}
const clampV = v => Math.min(1, Math.max(0, Math.round(v * 20) / 20));
function volIcon() { byId('pMute').textContent = vid.muted || vid.volume === 0 ? '🔇' : vid.volume < 0.5 ? '🔉' : '🔊'; }
vid.volume = clampV(ls.get('vol', 1)); vid.muted = false;
byId('pVol').value = vid.volume; volIcon();
byId('pVol').oninput = e => setVol(+e.target.value);
byId('pMute').onclick = () => { vid.muted = !vid.muted; volIcon(); };
vid.addEventListener('volumechange', volIcon);
// whether any sound has come through (the VR panel says so: a video with no sound, or a browser
// that isn't letting it play)
const soundBytes = () => vid.webkitAudioDecodedByteCount ?? vid.mozDecodedAudioBytes ?? null;
byId('pBack').onclick = closePlayer;
byId('pVR').onclick = () => enterVR().catch(e => msg('VR: ' + e.message));
byId('pFS').onclick = () => {
  const d = document, pl = byId('player');
  if (d.fullscreenElement || d.webkitFullscreenElement) return (d.exitFullscreen || d.webkitExitFullscreen).call(d);
  if (elemFS && pl.requestFullscreen) return pl.requestFullscreen().catch(() => { });
  if (elemFS && pl.webkitRequestFullscreen) return pl.webkitRequestFullscreen();
  // iPhone: only a video goes full screen (and out to glasses / a TV at full size); the 3D is in its picture
  if (vid.webkitEnterFullscreen) { try { vid.webkitEnterFullscreen(); return; } catch (e) { msg('Full screen: ' + e.message); return; } }
  msg('This browser can\'t go full screen here: use the VLC button.');
};
byId('pSwap').onclick = () => { P.swap = !P.swap; ls.set('swap', P.swap); sendLook(); };
byId('pEdge').oninput = e => { P.edge = +e.target.value; ls.set('edge', P.edge); sendLook(); };
byId('pStr').oninput = e => setStrength(+e.target.value);
byId('pConv').oninput = e => { P.conv = +e.target.value; ls.set('conv', P.conv); sendLook(); };
byId('pView').onchange = e => { P.view = e.target.value; ls.set('view', P.view); if (P.stream && !elemFS && bakeFor() !== (P.stream.baked || '')) start(nowMs()); };
byId('pQ').onchange = e => { P.quality = +e.target.value; start(nowMs()); };
byId('pSrc').onchange = e => {
  const was = P.src; P.src = e.target.value;
  if ((was === 'conv') !== (P.src === 'conv') || bakeFor() !== ((P.stream && P.stream.baked) || '')) start(nowMs());  // a new stream
};
cv.addEventListener('click', togglePlay);
vid.addEventListener('click', togglePlay);
vid.addEventListener('ended', () => { saveProgress('stopped'); });
byId('pBack10').onclick = () => seekBy(-10000);
byId('pFwd10').onclick = () => seekBy(10000);

// the controls hide while watching
let idleT = 0;
function wake() { byId('player').classList.remove('idle'); clearTimeout(idleT); idleT = setTimeout(() => { if (!vid.paused) byId('player').classList.add('idle'); }, 3000); }
['mousemove', 'touchstart', 'keydown'].forEach(ev => byId('player').addEventListener(ev, wake));

document.addEventListener('keydown', e => {
  if (!P.open || e.target.tagName === 'INPUT' && e.target.type === 'text') return;
  switch (e.key) {
    case ' ': togglePlay(); e.preventDefault(); break;
    case 'ArrowRight': seekBy(10000); break;
    case 'ArrowLeft': seekBy(-10000); break;
    case 'ArrowUp': seekBy(60000); break;
    case 'ArrowDown': seekBy(-60000); break;
    case 'f': byId('pFS').click(); break;
    case 's': byId('pSwap').click(); break;
    case '[': setStrength(Math.max(0, P.strength - 0.2)); break;
    case ']': setStrength(Math.min(8, P.strength + 0.2)); break;
    case 'v': { const o = [...byId('pView').options].map(x => x.value); P.view = o[(o.indexOf(P.view) + 1) % o.length]; byId('pView').value = P.view; ls.set('view', P.view); break; }
    case 'Escape': if (!document.fullscreenElement) closePlayer(); break;
  }
});

// Play in VLC: a stream of its own with the 3D view drawn into the picture (VLC has no 3D view of
// its own) -- full side by side (3840x1080) for Viture glasses by default. On a phone VLC is the way
// to the glasses: a web page only mirrors the phone's screen, VLC shows the video on them itself.
const VLC_VIEWS = { fsbs: 'Side by side — full (Viture 3D, 3840×1080)', hsbs: 'Side by side — half', ou: 'Over / under', anaglyph: 'Anaglyph (red/cyan)', '2d': '2D' };
const vlcApp = url => {
  const ua = navigator.userAgent;
  const ios = /iPhone|iPad|iPod/i.test(ua) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1);
  return /Android/i.test(ua) ? 'vlc://' + url : ios ? 'vlc-x-callback://x-callback-url/stream?url=' + encodeURIComponent(url) : '';
};
// plain http: VLC won't take the https port's self-made certificate
const httpURL = path => {
  const port = location.protocol === 'https:' ? (+location.port || 443) - 1 : location.port;
  return `http://${location.hostname}${port ? ':' + port : ''}${path}`;
};

// vlcStream starts the stream; item {id|screen, layout}, src = '2d' | 'conv' | the 3D layout.
async function vlcStream(item, src, at, view, replace) {
  const bake = src === '2d' ? '' : view;
  const body = { depth: src === 'conv', height: P.quality ?? (state ? state.config.height : 1080), startMs: Math.max(0, Math.round(at || 0)),
    layout: src === 'conv' ? '2d' : src, bake, replace: replace || '', look: lookNow() };
  if (item.screen !== undefined) body.screen = item.screen; else body.id = item.id;
  const r = await papi('api/play', body);
  return { id: r.stream.id, url: httpURL(r.stream.url), bake };
}

// vlcPanel: what to do with the stream, in box (the player's message or the library's dialog)
function vlcPanel(box, item, src, at, view, st, onBack) {
  const app = vlcApp(st.url);
  const three = src !== '2d';
  box.innerHTML = `<b>Playing in VLC</b>${item.name ? ' — ' + esc(item.name) : ''}<br><br>
    ${three ? `<label style="justify-content:center">3D view <select id="vlcview">${Object.entries(VLC_VIEWS).map(([k, t]) =>
      `<option value="${k}" ${k === view ? 'selected' : ''}>${t}</option>`).join('')}</select></label><br>` : ''}
    ${app ? `<a class="btn" id="vlcopen" href="${esc(app)}">▶ Open VLC</a><br><br>Or in` : 'In'}
    VLC: File › Open Network (Media › Open Network Stream), and paste:<br>
    <input id="vlcurl" readonly value="${esc(st.url)}"> <button id="vlccopy">Copy</button><br>
    <span style="font-size:13px;opacity:.8">Then make VLC full screen on the glasses (in 3D mode for side by side). Keep Big Top running while you watch.</span><br>
    ${src === 'conv' ? `<div class="look">
      <span>3D strength</span><input type="range" id="lkStr" min="0" max="6" step="0.1" value="${P.strength}"><span class="v" id="lkStrV">${P.strength}</span>
      <span>Screen depth</span><input type="range" id="lkConv" min="0" max="1" step="0.01" value="${P.conv}"><span class="v" id="lkConvV">${P.conv}</span>
      <span>Edge fix</span><input type="range" id="lkEdge" min="0" max="8" step="1" value="${P.edge}"><span class="v" id="lkEdgeV">${P.edge}</span>
      <span>Swap eyes</span><span><button id="lkSwap">${P.swap ? 'Swapped' : 'Normal'}</button></span><span></span>
    </div><span style="font-size:12px;opacity:.7">Set the 3D here first, then open VLC: these are remembered for next time.
      (VLC can't show Big Top's controls while it plays: changing them later means coming back here and opening VLC again.)</span><br>` : ''}<br>
    <button id="vlcback">${onBack ? 'Back to this player' : 'Close'}</button>`;
  box.querySelector('#vlccopy').onclick = () => {
    const i = box.querySelector('#vlcurl'); i.select();
    (navigator.clipboard && window.isSecureContext ? navigator.clipboard.writeText(st.url) : Promise.reject()).catch(() => document.execCommand('copy'));
    box.querySelector('#vlccopy').textContent = 'Copied';
  };
  box.querySelector('#vlcback').onclick = () => onBack ? onBack() : close();
  // the 3D settings: the computer draws the eyes, so it takes changes on the stream it is making
  const lk = (sel, key, fmt) => { const el = box.querySelector(sel); if (!el) return;
    el.oninput = () => { P[key] = +el.value; ls.set(key, P[key]); box.querySelector(sel + 'V').textContent = fmt ? fmt(P[key]) : P[key]; sendLook(st.id); }; };
  lk('#lkStr', 'strength'); lk('#lkConv', 'conv'); lk('#lkEdge', 'edge');
  // Open VLC: when the 3D was changed here, a fresh stream with it from the first frame (the one made
  // so far has the old settings in its first seconds)
  const startLook = JSON.stringify(lookNow());
  const op = box.querySelector('#vlcopen');
  if (op) op.onclick = async ev => {
    if (JSON.stringify(lookNow()) === startLook) return;
    ev.preventDefault();
    try { const n = await vlcStream(item, src, at, view, st.id); location.href = vlcApp(n.url); vlcPanel(box, item, src, at, view, n, onBack); }
    catch (e) { box.insertAdjacentHTML('beforeend', `<div class="err">${esc(e.message)}</div>`); }
  };
  const sw = box.querySelector('#lkSwap');
  if (sw) sw.onclick = () => { P.swap = !P.swap; ls.set('swap', P.swap); sw.textContent = P.swap ? 'Swapped' : 'Normal'; sendLook(st.id); };
  const sel = box.querySelector('#vlcview');
  if (sel) sel.onchange = async () => {
    ls.set('vlcView', sel.value);
    try { const n = await vlcStream(item, src, at, sel.value, st.id); vlcPanel(box, item, src, at, sel.value, n, onBack); }
    catch (e) { box.insertAdjacentHTML('beforeend', `<div class="err">${esc(e.message)}</div>`); }
  };
}

// from the library: one tap, no player first (browse.js)
async function vlcFromLibrary(item, src, at) {
  const view = ls.get('vlcView', 'fsbs');
  open('<div id="vlcbox" style="text-align:center">Starting the stream for VLC…</div>');
  const box = byId('vlcbox');
  try { vlcPanel(box, item, src, at, view, await vlcStream(item, src, at, view, '')); }
  catch (e) { box.innerHTML = `<div class="err">${esc(e.message)}</div><button onclick="close()">Close</button>`; }
}

// from the player: from where it is; this player lets go of its stream (VLC's replaces it)
async function openVLC() {
  const at = P.stream && !P.stream.live ? Math.round(nowMs()) : 0;
  const view = P.view !== 'anaglyph' ? P.view : ls.get('vlcView', 'fsbs');
  msg('Starting the stream for VLC…');
  let st;
  try { st = await vlcStream(P.item, P.src, at, view, P.stream ? P.stream.id : ''); } catch (e) { msg('VLC: ' + e.message); return; }
  clearInterval(P.statsTimer);
  if (P.hls) { P.hls.destroy(); P.hls = null; }
  vid.removeAttribute('src'); vid.load();
  P.stream = null; P.vlcAt = at;
  const m = byId('msg'); m.classList.add('on');
  vlcPanel(m, P.item, P.src, at, view, st, () => { msg(''); start(P.vlcAt || 0); });
}
byId('pVLC').onclick = openVLC;


// a link straight to a video: ?play=<id>&src=conv|2d|fsbs|...&view=fsbs|anaglyph|... (bookmarks on a headset)
window.deepLink = async function () {
  const q = new URLSearchParams(location.search);
  if (q.get('view')) { P.view = q.get('view'); ls.set('view', P.view); }
  const id = q.get('play'), scr = q.get('screen');
  if (id) {
    try {
      const it = await papi(`api/items/${id}?client=${encodeURIComponent(webClient)}`);
      const lay = ['hsbs', 'fsbs', 'hou', 'fou'].includes(it.is3d) ? it.is3d : it.is3d === '3d' ? 'hsbs' : '2d';
      openPlayer({ id, name: it.title, layout: lay, dur: it.dur || 0 }, q.get('src') || (lay === '2d' ? 'conv' : lay), +q.get('t') || 0);
    } catch (e) { msg(e.message); }
  } else if (scr !== null) openPlayer({ screen: +scr, name: 'Screen ' + (+scr + 1), layout: '2d' }, q.get('src') || 'conv');
};

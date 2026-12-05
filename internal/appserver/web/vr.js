'use strict';
// VR (WebXR) cinema: the 3D picture on a big screen -- flat or curved -- in a dark room with a
// soft glow on the floor, and a control panel under it worked with the controllers' laser
// pointers (or a pinch, with Quest hand tracking). Each eye gets its own view of the picture, so
// it is real 3D, as in a headset's own player. player.js (loaded first) has the renderer and the
// player; this draws its picture in VR.
//
// Controllers (Quest, Pico): point + trigger on the panel to use it; trigger elsewhere shows /
// hides it. A/X: play / pause. B/Y: back (closes a menu on the panel, else shows / hides the panel).
// Grip (hold): grab the screen -- it follows the controller round, up / down, and pushing or pulling
// it sends it farther / nearer. Thumbstick press: recenter. Right stick: seek (left/right), nearer /
// farther (up/down). Left stick: size (up/down), 3D strength (left/right).
//
// Background (panel > Background): dark room, a few drawn surroundings (a 360° picture made on a
// canvas, no downloads), or passthrough -- the headset's cameras, your own room -- where the
// browser offers it (an 'immersive-ar' session: switching to or from it restarts the session).
//
// ?vrsim=1 draws the same scene for two eyes side by side in the page (no headset: testing); the
// mouse is the pointer. ?vrsim=auto also enters it as the player opens; &aim=u,v points at the
// panel's u,v (0..1) for a screenshot; &menu=src|bg opens a panel menu, &bg=space etc. a background.

const SIM = new URLSearchParams(location.search).get('vrsim');
const xr = {
  session: null, ref: null, floor: false, mode: 'vr', arOK: false, restarting: false,
  dist: ls.get('xr.dist', 3), size: ls.get('xr.size', 4), curved: ls.get('xr.curved', false),
  stage: null, recenter: true,
  syaw: 0, sy: 0,              // the screen moved by a grab: turned round the viewer, raised / lowered
  grab: null,                  // the grip held: {src, d0, p0, syaw0, sy0, dist0}
  bg: ls.get('xr.bg', 'dark'), menu: null,
  ui: true, uiAt: 0, hits: new Map(), btnPrev: new Map(), lastSeek: 0,
};

// ---------------------------------------------------------------- matrices (column-major)
function mul(a, b) {
  const o = new Float32Array(16);
  for (let c = 0; c < 4; c++) for (let r = 0; r < 4; r++) {
    let s = 0; for (let k = 0; k < 4; k++) s += a[k * 4 + r] * b[c * 4 + k]; o[c * 4 + r] = s;
  }
  return o;
}
const M = {
  I: () => new Float32Array([1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1]),
  T: (x, y, z) => new Float32Array([1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, x, y, z, 1]),
  S: (x, y, z) => new Float32Array([x, 0, 0, 0, 0, y, 0, 0, 0, 0, z, 0, 0, 0, 0, 1]),
  RY: a => { const c = Math.cos(a), s = Math.sin(a); return new Float32Array([c, 0, -s, 0, 0, 1, 0, 0, s, 0, c, 0, 0, 0, 0, 1]); },
  RX: a => { const c = Math.cos(a), s = Math.sin(a); return new Float32Array([1, 0, 0, 0, 0, c, s, 0, 0, -s, c, 0, 0, 0, 0, 1]); },
  of: (...ms) => ms.reduce((a, b) => mul(a, b)),
  apply: (m, v) => [0, 1, 2, 3].map(r => m[r] * v[0] + m[4 + r] * v[1] + m[8 + r] * v[2] + m[12 + r] * v[3]),
  persp: (fovy, ar, n, f) => {
    const t = 1 / Math.tan(fovy / 2);
    return new Float32Array([t / ar, 0, 0, 0, 0, t, 0, 0, 0, 0, (f + n) / (n - f), -1, 0, 0, 2 * f * n / (n - f), 0]);
  },
  inv: m => {
    const i = new Float32Array(16);
    i[0] = m[5] * m[10] * m[15] - m[5] * m[11] * m[14] - m[9] * m[6] * m[15] + m[9] * m[7] * m[14] + m[13] * m[6] * m[11] - m[13] * m[7] * m[10];
    i[4] = -m[4] * m[10] * m[15] + m[4] * m[11] * m[14] + m[8] * m[6] * m[15] - m[8] * m[7] * m[14] - m[12] * m[6] * m[11] + m[12] * m[7] * m[10];
    i[8] = m[4] * m[9] * m[15] - m[4] * m[11] * m[13] - m[8] * m[5] * m[15] + m[8] * m[7] * m[13] + m[12] * m[5] * m[11] - m[12] * m[7] * m[9];
    i[12] = -m[4] * m[9] * m[14] + m[4] * m[10] * m[13] + m[8] * m[5] * m[14] - m[8] * m[6] * m[13] - m[12] * m[5] * m[10] + m[12] * m[6] * m[9];
    i[1] = -m[1] * m[10] * m[15] + m[1] * m[11] * m[14] + m[9] * m[2] * m[15] - m[9] * m[3] * m[14] - m[13] * m[2] * m[11] + m[13] * m[3] * m[10];
    i[5] = m[0] * m[10] * m[15] - m[0] * m[11] * m[14] - m[8] * m[2] * m[15] + m[8] * m[3] * m[14] + m[12] * m[2] * m[11] - m[12] * m[3] * m[10];
    i[9] = -m[0] * m[9] * m[15] + m[0] * m[11] * m[13] + m[8] * m[1] * m[15] - m[8] * m[3] * m[13] - m[12] * m[1] * m[11] + m[12] * m[3] * m[9];
    i[13] = m[0] * m[9] * m[14] - m[0] * m[10] * m[13] - m[8] * m[1] * m[14] + m[8] * m[2] * m[13] + m[12] * m[1] * m[10] - m[12] * m[2] * m[9];
    i[2] = m[1] * m[6] * m[15] - m[1] * m[7] * m[14] - m[5] * m[2] * m[15] + m[5] * m[3] * m[14] + m[13] * m[2] * m[7] - m[13] * m[3] * m[6];
    i[6] = -m[0] * m[6] * m[15] + m[0] * m[7] * m[14] + m[4] * m[2] * m[15] - m[4] * m[3] * m[14] - m[12] * m[2] * m[7] + m[12] * m[3] * m[6];
    i[10] = m[0] * m[5] * m[15] - m[0] * m[7] * m[13] - m[4] * m[1] * m[15] + m[4] * m[3] * m[13] + m[12] * m[1] * m[7] - m[12] * m[3] * m[5];
    i[14] = -m[0] * m[5] * m[14] + m[0] * m[6] * m[13] + m[4] * m[1] * m[14] - m[4] * m[2] * m[13] - m[12] * m[1] * m[6] + m[12] * m[2] * m[5];
    i[3] = -m[1] * m[6] * m[11] + m[1] * m[7] * m[10] + m[5] * m[2] * m[11] - m[5] * m[3] * m[10] - m[9] * m[2] * m[7] + m[9] * m[3] * m[6];
    i[7] = m[0] * m[6] * m[11] - m[0] * m[7] * m[10] - m[4] * m[2] * m[11] + m[4] * m[3] * m[10] + m[8] * m[2] * m[7] - m[8] * m[3] * m[6];
    i[11] = -m[0] * m[5] * m[11] + m[0] * m[7] * m[9] + m[4] * m[1] * m[11] - m[4] * m[3] * m[9] - m[8] * m[1] * m[7] + m[8] * m[3] * m[5];
    i[15] = m[0] * m[5] * m[10] - m[0] * m[6] * m[9] - m[4] * m[1] * m[10] + m[4] * m[2] * m[9] + m[8] * m[1] * m[6] - m[8] * m[2] * m[5];
    let d = m[0] * i[0] + m[1] * i[4] + m[2] * i[8] + m[3] * i[12];
    d = d ? 1 / d : 0;
    for (let k = 0; k < 16; k++) i[k] *= d;
    return i;
  },
};

// ---------------------------------------------------------------- the room's own drawing
// (the screen itself is player.js's program: the same 3D as on any other display)
const VS2 = `attribute vec3 p3; attribute vec2 t2; uniform mat4 mvp; varying vec2 uv;
void main() { uv = t2; gl_Position = mvp * vec4(p3, 1.0); }`;
const FS2 = `precision mediump float;
varying vec2 uv;
uniform int mode;      // 0 texture, 1 colour, 2 floor, 3 dot, 4 texture x colour (surroundings)
uniform sampler2D tex;
uniform vec4 color;
uniform float glow;    // floor: the glow's size, in uv
void main() {
  if (mode == 0) { gl_FragColor = texture2D(tex, uv); return; }
  if (mode == 4) { gl_FragColor = texture2D(tex, uv) * color; return; }
  if (mode == 1) { gl_FragColor = color; return; }
  vec2 d = uv - 0.5;
  if (mode == 2) {
    // the screen's light on the floor in front of it, fading into the dark
    float r = length(vec2(d.x, d.y * 1.6)) / glow;
    float fade = 1.0 - smoothstep(0.35, 0.5, length(d));
    gl_FragColor = vec4(vec3(0.018, 0.018, 0.022) + color.rgb * exp(-r * r) * fade, 1.0);
    return;
  }
  float r = length(d) * 2.0;
  gl_FragColor = vec4(color.rgb, color.a * (1.0 - smoothstep(0.7, 1.0, r)));
}`;

const R = {};
if (gl) {
  R.prog = gl.createProgram();
  gl.attachShader(R.prog, compile(gl.VERTEX_SHADER, VS2));
  gl.attachShader(R.prog, compile(gl.FRAGMENT_SHADER, FS2));
  gl.linkProgram(R.prog);
  ['mvp', 'mode', 'tex', 'color', 'glow'].forEach(n => R[n] = gl.getUniformLocation(R.prog, n));
  R.p3 = gl.getAttribLocation(R.prog, 'p3');
  R.t2 = gl.getAttribLocation(R.prog, 't2');
  const buf = data => { const b = gl.createBuffer(); gl.bindBuffer(gl.ARRAY_BUFFER, b); gl.bufferData(gl.ARRAY_BUFFER, new Float32Array(data), gl.STATIC_DRAW); return b; };
  // a unit quad (x, y in -1..1; uv with v down, as the canvas and the video)
  R.quad = buf([-1, -1, 0, 0, 1, 1, -1, 0, 1, 1, -1, 1, 0, 0, 0, 1, 1, 0, 1, 0]);
  // a laser: two crossed thin strips from the controller along -z (scaled to its length)
  const w = 0.0025;
  R.ray = buf([-w, 0, 0, 0, 0, w, 0, 0, 0, 0, -w, 0, -1, 0, 0, w, 0, -1, 0, 0,
    0, -w, 0, 0, 0, 0, w, 0, 0, 0, 0, -w, -1, 0, 0, 0, w, -1, 0, 0]);
  // the screen: a strip of columns (bent by player.js's shader when curved)
  const N = 64, sm = [];
  for (let i = 0; i <= N; i++) { const x = -1 + 2 * i / N; sm.push(x, -1, x, 1); }
  R.screen = buf(sm); R.screenN = sm.length / 2;
  R.panelTex = newTex();
  // the surroundings: a sphere seen from inside, an equirectangular picture on it (u 0.5 straight
  // ahead, where the screen is: the seam is behind you)
  const LA = 24, LO = 48, sv = [], si = [];
  for (let i = 0; i <= LA; i++) {
    const th = Math.PI * i / LA;
    for (let j = 0; j <= LO; j++) {
      const ph = 2 * Math.PI * j / LO;
      sv.push(Math.sin(th) * Math.sin(ph), Math.cos(th), Math.sin(th) * Math.cos(ph), j / LO, i / LA);
    }
  }
  for (let i = 0; i < LA; i++) for (let j = 0; j < LO; j++) {
    const a = i * (LO + 1) + j, b = a + LO + 1;
    si.push(a, b, a + 1, a + 1, b, b + 1);
  }
  R.sph = buf(sv);
  R.sphIdx = gl.createBuffer();
  gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER, R.sphIdx);
  gl.bufferData(gl.ELEMENT_ARRAY_BUFFER, new Uint16Array(si), gl.STATIC_DRAW);
  R.sphN = si.length;
}
function newTex() {
  const t = gl.createTexture();
  gl.bindTexture(gl.TEXTURE_2D, t);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
  return t;
}

// ---------------------------------------------------------------- backgrounds
// drawn once on a 2048x1024 canvas when first chosen (x 1024 = straight ahead, y 512 = the horizon)
const BGS = [
  { id: 'dark', label: 'Dark' },
  { id: 'cinema', label: 'Cinema', dim: 0.85, floor: true },
  { id: 'space', label: 'Space', dim: 1 },
  { id: 'sunset', label: 'Sunset', dim: 0.6 },
  { id: 'pass', label: 'Passthrough' },
];
const bgOf = id => BGS.find(b => b.id === id) || BGS[0];
const envTex = {};
function rnd(seed) { return () => { seed = (seed * 1664525 + 1013904223) >>> 0; return seed / 4294967296; }; }
function vgrad(c, stops) {
  const g = c.createLinearGradient(0, 0, 0, 1024);
  for (const [at, col] of stops) g.addColorStop(at, col);
  c.fillStyle = g; c.fillRect(0, 0, 2048, 1024);
}
function glowAt(c, x, y, r, col) {
  const g = c.createRadialGradient(x, y, 0, x, y, r);
  g.addColorStop(0, col); g.addColorStop(1, 'rgba(0,0,0,0)');
  c.fillStyle = g; c.fillRect(x - r, y - r, 2 * r, 2 * r);
}
const DRAW = {
  cinema(c) {
    vgrad(c, [[0, '#030203'], [0.3, '#0c0405'], [0.42, '#240709'], [0.5, '#2b0a0d'], [0.53, '#0d0506'], [1, '#050303']]);
    for (let x = 0; x < 2048; x += 4) { // curtain folds round the walls
      const s = 0.5 + 0.5 * Math.sin(x / 11) * Math.sin(x / 37 + 1);
      c.fillStyle = `rgba(${90 + 60 * s | 0},${12 + 10 * s | 0},${16 + 10 * s | 0},0.55)`;
      c.fillRect(x, 330, 4, 210);
    }
    glowAt(c, 1024, 450, 330, 'rgba(0,0,0,0.85)'); // no curtain glare round the screen
    const r = rnd(7);
    for (let x = 32; x < 2048; x += 128) glowAt(c, x + r() * 20, 180, 14, 'rgba(255,190,120,0.35)'); // ceiling lights
    for (let y = 600; y < 1000; y += 46) { c.fillStyle = 'rgba(0,0,0,0.5)'; c.fillRect(0, y, 2048, 20); } // seat rows
    for (let x = 0; x < 2048; x += 64) glowAt(c, x, 560, 6, 'rgba(255,170,80,0.7)'); // aisle lights
  },
  space(c) {
    c.fillStyle = '#000'; c.fillRect(0, 0, 2048, 1024);
    glowAt(c, 600, 380, 420, 'rgba(80,30,120,0.28)');
    glowAt(c, 1500, 620, 380, 'rgba(20,60,130,0.25)');
    glowAt(c, 300, 760, 260, 'rgba(130,40,70,0.18)');
    const r = rnd(42);
    for (let i = 0; i < 3500; i++) {
      const y = 1024 * Math.acos(1 - 2 * r()) / Math.PI; // even over the sphere, not crowded at the poles
      const s = r() < 0.03 ? 1.8 : 0.5 + r() * 0.9;
      c.fillStyle = `rgba(255,${235 + r() * 20 | 0},${215 + r() * 40 | 0},${0.35 + r() * 0.65})`;
      c.fillRect(r() * 2048, y, s, s * (1 + Math.abs(y - 512) / 512)); // equirectangular: taller near the poles
    }
    glowAt(c, 1700, 930, 190, 'rgba(60,120,220,0.35)'); // a planet's glow below
  },
  sunset(c) {
    vgrad(c, [[0, '#070a20'], [0.25, '#1b1b45'], [0.4, '#4a2c5e'], [0.46, '#b3503e'], [0.495, '#f0a04a'], [0.5, '#2a1a26'], [0.6, '#120c18'], [1, '#050408']]);
    glowAt(c, 680, 500, 200, 'rgba(255,190,90,0.6)');
    glowAt(c, 680, 500, 40, 'rgba(255,235,180,0.95)');
    const r = rnd(3);
    c.fillStyle = '#0d0912'; c.beginPath(); c.moveTo(0, 512); // hills on the horizon
    for (let x = 0, h = 20; x <= 2048; x += 16) { h = clampN(h + (r() - 0.5) * 14, 4, 48); c.lineTo(x, 512 - h); }
    c.lineTo(2048, 512); c.closePath(); c.fill();
    const g = c.createLinearGradient(0, 512, 0, 760); // the sun on the water
    g.addColorStop(0, 'rgba(255,170,80,0.55)'); g.addColorStop(1, 'rgba(255,170,80,0)');
    c.fillStyle = g;
    for (let y = 514; y < 760; y += 6) { const w = 30 + (y - 512) * 0.35 * r(); c.fillRect(680 - w / 2, y, w, 3); }
  },
};
function bgTexture(id) {
  if (envTex[id] !== undefined) return envTex[id];
  if (!DRAW[id]) return (envTex[id] = null);
  const cv2 = document.createElement('canvas');
  cv2.width = 2048; cv2.height = 1024;
  DRAW[id](cv2.getContext('2d'));
  const t = newTex();
  gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, cv2);
  return (envTex[id] = t);
}
function drawSurroundings(pv) {
  const b = bgOf(xr.bg), t = xr.mode === 'vr' && bgTexture(b.id);
  if (!t) return;
  gl.depthMask(false);
  gl.activeTexture(gl.TEXTURE0);
  gl.bindTexture(gl.TEXTURE_2D, t);
  gl.uniform1i(R.tex, 0);
  roomBuf(R.sph);
  gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER, R.sphIdx);
  gl.uniformMatrix4fv(R.mvp, false, mul(pv, M.of(xr.stage, M.S(50, 50, 50))));
  gl.uniform1i(R.mode, 4);
  const k = b.dim * (vid.paused ? 1 : 0.8);
  gl.uniform4fv(R.color, [k, k, k, 1]);
  gl.drawElements(gl.TRIANGLES, R.sphN, gl.UNSIGNED_SHORT, 0);
  gl.depthMask(true);
}

// choose a background; to or from passthrough the session starts again in the other mode
async function setBg(id) {
  if (id === 'pass' && !xr.arOK) return;
  xr.bg = id; ls.set('xr.bg', id);
  const want = id === 'pass' ? 'ar' : 'vr';
  if (!xr.session || xr.session.sim || want === xr.mode) return;
  xr.restarting = true;
  try { await xr.session.end(); } catch { }
  xr.session = null;
  try { await enterVR(); }
  catch (e) {
    // (the browser may want a fresh button press for a new session)
    if (want === 'ar') { xr.bg = 'dark'; ls.set('xr.bg', 'dark'); }
    msg('VR: press Enter VR again (' + e.message + ')');
    xr.restarting = false;
    requestAnimationFrame(loop);
  } finally { xr.restarting = false; }
}

function useRoom(vp) {
  gl.disableVertexAttribArray(aPos);
  gl.useProgram(R.prog);
  gl.enableVertexAttribArray(R.p3);
  gl.enableVertexAttribArray(R.t2);
  R.vp = vp;
}
function roomBuf(b) {
  gl.bindBuffer(gl.ARRAY_BUFFER, b);
  gl.vertexAttribPointer(R.p3, 3, gl.FLOAT, false, 20, 0);
  gl.vertexAttribPointer(R.t2, 2, gl.FLOAT, false, 20, 12);
}
function roomDone() {
  gl.disableVertexAttribArray(R.p3);
  gl.disableVertexAttribArray(R.t2);
}
function drawQuad(model, mode, color) {
  roomBuf(R.quad);
  gl.uniformMatrix4fv(R.mvp, false, mul(R.vp, model));
  gl.uniform1i(R.mode, mode);
  if (color) gl.uniform4fv(R.color, color);
  gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
}

// ---------------------------------------------------------------- the control panel
// drawn on a canvas (text, buttons) and shown as a texture; buttons in canvas pixels
const PW = 1280, PH = 512;
const panelCv = document.createElement('canvas');
panelCv.width = PW; panelCv.height = PH;
const pctx = panelCv.getContext('2d');
const PANEL = { hw: 0.4, hh: 0.4 * PH / PW, y: -0.53, z: -0.72, tilt: -0.7 };
const BAR = { x: 40, y: 96, w: PW - 80, h: 26 };

function clampN(v, a, b) { return Math.min(b, Math.max(a, v)); }
function setConv(v) { P.conv = clampN(v, 0, 1); byId('pConv').value = P.conv; ls.set('conv', P.conv); sendLook(); }
function saveScreen() { ls.set('xr.dist', xr.dist); ls.set('xr.size', xr.size); ls.set('xr.curved', xr.curved); }

// the video's type, as the page's Source menu (its change handler restarts the stream as needed)
const SRCS = [['conv', '2D → 3D'], ['2d', '2D'], ['fsbs', 'Full SBS'], ['hsbs', 'Half SBS'], ['fou', 'Full OU'], ['hou', 'Half OU']];
function setSrc(v) {
  const el = byId('pSrc');
  if (el.value === v) return;
  el.value = v;
  el.onchange({ target: el });
}
const srcLabel = () => (SRCS.find(s => s[0] === P.src) || ['', P.src])[1];

function layout(rows) {
  const b = [];
  rows.forEach((items, r) => {
    const gap = 12, w = (PW - 80 - gap * (items.length - 1)) / items.length;
    items.forEach((it, i) => b.push({ ...it, x: 40 + i * (w + gap), y: 150 + r * 120, w, h: 100 }));
  });
  return b;
}
const back = { id: 'back', label: '‹  Back', act: () => { xr.menu = null; } };
const MENUS = {
  src: () => layout([
    ...[SRCS.slice(0, 3), SRCS.slice(3)].map(row => row.map(([v, l]) => ({ id: 'src-' + v, label: l, sel: () => P.src === v, act: () => { setSrc(v); xr.menu = null; } }))),
    [back],
  ]),
  bg: () => layout([
    ...[BGS.slice(0, 3), BGS.slice(3)].map(row => row.map(b => ({
      id: 'bg-' + b.id, sel: () => xr.bg === b.id, off: b.id === 'pass' && !xr.arOK,
      label: b.id === 'pass' && !xr.arOK ? 'Passthrough (not here)' : b.label,
      act: () => { setBg(b.id); xr.menu = null; },
    }))),
    [back],
  ]),
  main: () => MAIN,
};
let btnCache = {};
function btns() {
  const k = (xr.menu || 'main') + xr.arOK;
  return btnCache[k] || (btnCache[k] = MENUS[xr.menu || 'main']());
}

const MAIN = (() => {
  const b = [], row = (y, items) => {
    const gap = 12, w = (PW - 80 - gap * (items.length - 1)) / items.length;
    items.forEach((it, i) => b.push({ ...it, x: 40 + i * (w + gap), y, w, h: 100 }));
  };
  row(150, [
    { id: 'b10', label: '−10 s', act: () => seekBy(-10000) },
    { id: 'play', label: () => vid.paused ? '▶  Play' : '❚❚  Pause', act: () => togglePlay(), wide: true },
    { id: 'f10', label: '+10 s', act: () => seekBy(10000) },
    { id: 's-', label: '3D −', act: () => setStrength(clampN(+(P.strength - 0.5).toFixed(1), 0, 8)) },
    { id: 's+', label: '3D +', act: () => setStrength(clampN(+(P.strength + 0.5).toFixed(1), 0, 8)) },
    { id: 'c-', label: 'Pop out', act: () => setConv(P.conv + 0.05) },
    { id: 'c+', label: 'Push in', act: () => setConv(P.conv - 0.05) },
  ]);
  row(270, [
    { id: 'sz-', label: 'Smaller', act: () => { xr.size = clampN(xr.size / 1.15, 1, 20); saveScreen(); } },
    { id: 'sz+', label: 'Bigger', act: () => { xr.size = clampN(xr.size * 1.15, 1, 20); saveScreen(); } },
    { id: 'd-', label: 'Nearer', act: () => { xr.dist = clampN(xr.dist - 0.5, 1, 15); saveScreen(); } },
    { id: 'd+', label: 'Farther', act: () => { xr.dist = clampN(xr.dist + 0.5, 1, 15); saveScreen(); } },
    { id: 'curve', label: () => xr.curved ? 'Flat' : 'Curved', act: () => { xr.curved = !xr.curved; saveScreen(); } },
    { id: 'center', label: 'Recenter', act: () => { xr.recenter = true; } },
    { id: 'exit', label: 'Exit VR', act: () => endVR() },
  ]);
  row(390, [
    { id: 'm-src', label: () => 'Video:  ' + srcLabel() + '  ▾', act: () => { xr.menu = 'src'; } },
    { id: 'm-bg', label: () => 'Background:  ' + bgOf(xr.bg).label + '  ▾', act: () => { xr.menu = 'bg'; } },
  ]);
  return b;
})();

let panelKey = '';
function drawPanel(hover) {
  const t = Math.floor(nowMs() / 1000);
  const key = [t, vid.paused, P.strength, P.conv, xr.size.toFixed(2), xr.dist, xr.curved, P.src, xr.bg, xr.menu, xr.arOK,
    hover && hover.id, hover && hover.bar && Math.round(hover.u * 200)].join('|');
  if (key === panelKey) return;
  panelKey = key;
  const c = pctx;
  c.clearRect(0, 0, PW, PH);
  c.fillStyle = 'rgba(18,18,22,0.93)';
  rrect(c, 0, 0, PW, PH, 36); c.fill();
  c.textBaseline = 'middle';
  c.font = '600 34px system-ui, sans-serif';
  c.fillStyle = '#fff';
  const title = (P.item && P.item.name) || '';
  c.fillText(title.length > 40 ? title.slice(0, 39) + '…' : title, 44, 50);
  c.textAlign = 'right';
  c.font = '30px system-ui, sans-serif';
  c.fillStyle = '#bbb';
  c.fillText(`${fmt(nowMs())} / ${fmt(P.durMs)}`, PW - 44, 50);
  c.textAlign = 'left';
  // progress: watched, and where the pointer would jump to
  const f = P.durMs ? clampN(nowMs() / P.durMs, 0, 1) : 0;
  c.fillStyle = '#3a3a44'; rrect(c, BAR.x, BAR.y, BAR.w, BAR.h, 13); c.fill();
  c.fillStyle = '#e63946'; rrect(c, BAR.x, BAR.y, Math.max(BAR.h, BAR.w * f), BAR.h, 13); c.fill();
  if (hover && hover.bar) {
    const hx = BAR.x + BAR.w * hover.u;
    c.fillStyle = '#fff'; c.fillRect(hx - 2, BAR.y - 10, 4, BAR.h + 20);
    c.font = '26px system-ui, sans-serif'; c.textAlign = 'center';
    c.fillText(fmt(hover.u * P.durMs), clampN(hx, 80, PW - 80), BAR.y - 24 < 70 ? BAR.y + BAR.h + 20 : BAR.y - 24);
    c.textAlign = 'left';
  }
  for (const b of btns()) {
    const on = hover && hover.id === b.id && !b.off;
    c.fillStyle = on ? '#e63946' : b.sel && b.sel() ? '#4b4b8f' : '#2c2c35';
    rrect(c, b.x, b.y, b.w, b.h, 18); c.fill();
    c.fillStyle = b.off ? '#777' : '#fff';
    c.font = '600 30px system-ui, sans-serif';
    c.textAlign = 'center';
    c.fillText(typeof b.label === 'function' ? b.label() : b.label, b.x + b.w / 2, b.y + b.h / 2 + 1);
    c.textAlign = 'left';
  }
  c.font = '24px system-ui, sans-serif'; c.fillStyle = '#888'; c.textAlign = 'center';
  c.fillText(`3D ${P.strength.toFixed(1)} · screen depth ${P.conv.toFixed(2)} · ${xr.size.toFixed(1)} m screen at ${xr.dist.toFixed(1)} m`, PW / 2, 136);
  c.textAlign = 'left';
  gl.bindTexture(gl.TEXTURE_2D, R.panelTex);
  gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, panelCv);
}
function rrect(c, x, y, w, h, r) {
  c.beginPath(); c.moveTo(x + r, y); c.arcTo(x + w, y, x + w, y + h, r); c.arcTo(x + w, y + h, x, y + h, r);
  c.arcTo(x, y + h, x, y, r); c.arcTo(x, y, x + w, y, r); c.closePath();
}

// what canvas point u, v (0..1) is on the panel: a button, the bar, or nothing
function panelAt(u, v) {
  const px = u * PW, py = v * PH;
  if (py >= BAR.y - 22 && py <= BAR.y + BAR.h + 22 && px >= BAR.x - 10 && px <= BAR.x + BAR.w + 10)
    return { bar: true, u: clampN((px - BAR.x) / BAR.w, 0, 1) };
  for (const b of btns()) if (!b.off && px >= b.x && px <= b.x + b.w && py >= b.y && py <= b.y + b.h) return { id: b.id, btn: b };
  return { panel: true };
}

// ---------------------------------------------------------------- the scene
const panelBase = () => M.of(xr.stage, M.T(0, PANEL.y, PANEL.z), M.RX(PANEL.tilt));
const panelModel = () => mul(panelBase(), M.S(PANEL.hw, PANEL.hh, 1));
// the screen's frame: the viewer's, turned and raised as a grab left it (the panel stays by you)
const screenBase = () => M.of(xr.stage, M.RY(xr.syaw), M.T(0, xr.sy, 0));

// recenter: the screen straight ahead of where the head looks now (turning only, never tilting)
function doRecenter(head) {
  const fx = -head[8], fz = -head[10];
  const yaw = Math.atan2(-fx, -fz);
  xr.stage = mul(M.T(head[12], head[13], head[14]), M.RY(yaw));
  xr.headY = head[13];
  xr.syaw = 0; xr.sy = 0;
  xr.recenter = false;
}

// rays: [{key, m (the pointer's pose), hand}] -> what each points at
function aim(rays) {
  const pm = xr.ui ? panelModel() : null, pinv = pm && M.inv(pm);
  xr.hits.clear();
  for (const r of rays) {
    const o = [r.m[12], r.m[13], r.m[14], 1], d = [-r.m[8], -r.m[9], -r.m[10], 0];
    let hit = null;
    if (pinv) {
      const lo = M.apply(pinv, o), ld = M.apply(pinv, d);
      if (Math.abs(ld[2]) > 1e-6) {
        const t = -lo[2] / ld[2];
        const x = lo[0] + t * ld[0], y = lo[1] + t * ld[1];
        if (t > 0 && Math.abs(x) <= 1 && Math.abs(y) <= 1) {
          const wp = M.apply(pm, [x, y, 0, 1]);
          const len = Math.hypot(wp[0] - o[0], wp[1] - o[1], wp[2] - o[2]);
          hit = { x, y, len, ...panelAt((x + 1) / 2, (1 - y) / 2) };
          if (hit.bar) hit.u = panelAt((x + 1) / 2, (1 - y) / 2).u;
        }
      }
    }
    xr.hits.set(r.key, { m: r.m, hit });
    if (hit) xr.uiAt = performance.now();
  }
}

function select(key) {
  const h = xr.hits.get(key);
  const hit = h && h.hit;
  xr.uiAt = performance.now();
  if (!hit) { xr.ui = !xr.ui; xr.menu = null; return; }
  if (hit.bar) seekTo(hit.u * P.durMs);
  else if (hit.btn) hit.btn.act();
  panelKey = '';
}

// views: [{proj, view (world -> eye), eye: 'left'|'right'|'none', vp: [x, y, w, h]}]
function renderScene(fb, views) {
  gl.bindFramebuffer(gl.FRAMEBUFFER, fb);
  // passthrough: clear to see-through, the headset puts the room behind
  if (xr.mode === 'ar') gl.clearColor(0, 0, 0, 0); else gl.clearColor(0, 0, 0, 1);
  gl.clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT);
  upload();
  if (!xr.stage) return;
  const now = performance.now();
  // the panel goes away while it plays and nobody points at it
  let hover = null;
  for (const h of xr.hits.values()) if (h.hit) hover = h.hit;
  if (xr.ui && !vid.paused && !hover && !xr.grab && now - xr.uiAt > 6000) { xr.ui = false; xr.menu = null; }
  if (xr.ui) drawPanel(hover);
  gl.enable(gl.DEPTH_TEST);
  const si = haveFrame ? srcInfo() : null;
  const hw = xr.size / 2, hh = si ? hw / si.ar : hw * 9 / 16;
  const floorY = -(xr.floor ? xr.headY : 1.3);
  for (const v of views) {
    gl.viewport(v.vp[0], v.vp[1], v.vp[2], v.vp[3]);
    const pv = mul(v.proj, v.view);
    useRoom(pv);
    drawSurroundings(pv);
    // floor, lit by the screen (the dark room and the cinema)
    if (xr.mode === 'vr' && (xr.bg === 'dark' || bgOf(xr.bg).floor)) {
      gl.uniform1f(R.glow, (hw * 1.4) / 24);
      drawQuad(M.of(xr.stage, M.RY(xr.syaw), M.T(0, floorY, -xr.dist * 0.75), M.RX(-Math.PI / 2), M.S(12, 12, 1)), 2,
        haveFrame ? [0.16, 0.16, 0.19, 1] : [0.03, 0.03, 0.035, 1]);
    }
    roomDone();
    // the screen: player.js's 3D, this eye's half
    if (si) {
      setCommon(si);
      gl.bindBuffer(gl.ARRAY_BUFFER, R.screen);
      gl.vertexAttribPointer(aPos, 2, gl.FLOAT, false, 0, 0);
      gl.uniform4f(U.shape, hw, hh, xr.dist, xr.curved ? 1 : 0);
      gl.uniformMatrix4fv(U.mvp, false, mul(pv, screenBase()));
      gl.uniform1i(U.outEye, !si.stereo || P.view === '2d' ? 0 : v.eye === 'right' ? 2 : 1);
      gl.drawArrays(gl.TRIANGLE_STRIP, 0, R.screenN);
      gl.uniform4f(U.shape, 0, 0, 0, 0);
    }
    useRoom(pv);
    gl.enable(gl.BLEND);
    gl.blendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA);
    if (xr.ui) {
      gl.activeTexture(gl.TEXTURE0);
      gl.bindTexture(gl.TEXTURE_2D, R.panelTex);
      gl.uniform1i(R.tex, 0);
      drawQuad(panelModel(), 0);
    }
    for (const h of xr.hits.values()) {
      const len = h.hit ? h.hit.len : 4;
      roomBuf(R.ray);
      gl.uniformMatrix4fv(R.mvp, false, mul(pv, mul(h.m, M.S(1, 1, len))));
      gl.uniform1i(R.mode, 1);
      gl.uniform4fv(R.color, h.hit && (h.hit.btn || h.hit.bar) ? [1, 0.35, 0.4, 0.9] : [1, 1, 1, 0.45]);
      gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
      gl.drawArrays(gl.TRIANGLE_STRIP, 4, 4);
      if (h.hit) drawQuad(M.of(panelBase(), M.T(h.hit.x * PANEL.hw, h.hit.y * PANEL.hh, 0.004), M.S(0.012, 0.012, 1)), 3, [1, 1, 1, 0.95]);
    }
    gl.disable(gl.BLEND);
    roomDone();
  }
  gl.disable(gl.DEPTH_TEST);
}

// ---------------------------------------------------------------- controllers
function pollPads(srcs) {
  const now = performance.now();
  for (const src of srcs) {
    const gp = src.gamepad;
    if (!gp) continue;
    const prev = xr.btnPrev.get(src) || [];
    const down = i => gp.buttons[i] && gp.buttons[i].pressed && !prev[i];
    if (down(3)) xr.recenter = true;                          // thumbstick press
    if (down(4)) { togglePlay(); xr.uiAt = now; }              // A / X
    if (down(5)) { back_(); xr.uiAt = now; }                   // B / Y
    xr.btnPrev.set(src, gp.buttons.map(b => b.pressed));
    if (gp.axes.length < 4) continue;
    const x = gp.axes[2], y = gp.axes[3];
    if (src.handedness === 'right') {
      if (Math.abs(x) > 0.8 && now - xr.lastSeek > 600) { xr.lastSeek = now; seekBy(x > 0 ? 10000 : -10000); }
      if (Math.abs(y) > 0.3) { xr.dist = clampN(xr.dist + y * 0.03, 1, 15); saveScreen(); }
    } else if (src.handedness === 'left') {
      if (Math.abs(y) > 0.3) { xr.size = clampN(xr.size - y * 0.05, 1, 20); saveScreen(); }
      if (Math.abs(x) > 0.3) setStrength(clampN(P.strength + x * 0.03, 0, 8));
    }
  }
}

// B / Y: back -- out of a panel menu, else the panel shown / hidden
function back_() {
  if (xr.menu) xr.menu = null;
  else xr.ui = !xr.ui;
  panelKey = '';
}

// the grip held: the screen follows the controller. Its pointing turns the screen round you and
// raises / lowers it; pushing the controller away or pulling it in sends the screen farther / nearer
// (amplified: a hand's reach moves it metres).
function grabPads(srcs, rays) {
  const g = xr.grab;
  if (g && !(g.src.gamepad && g.src.gamepad.buttons[1] && g.src.gamepad.buttons[1].pressed)) { xr.grab = null; saveScreen(); }
  if (!xr.grab) {
    for (const src of srcs) {
      const b = src.gamepad && src.gamepad.buttons[1];
      const r = rays.find(r => r.key === src);
      if (b && b.pressed && !(xr.gripPrev && xr.gripPrev.get(src)) && r) {
        xr.grab = { src, d0: [-r.m[8], -r.m[9], -r.m[10]], p0: [r.m[12], r.m[13], r.m[14]], syaw0: xr.syaw, sy0: xr.sy, dist0: xr.dist };
        xr.uiAt = performance.now();
      }
    }
  }
  xr.gripPrev = new Map(srcs.map(s => [s, !!(s.gamepad && s.gamepad.buttons[1] && s.gamepad.buttons[1].pressed)]));
  const G = xr.grab;
  if (!G) return;
  const r = rays.find(r => r.key === G.src);
  if (!r) return;
  const d = [-r.m[8], -r.m[9], -r.m[10]], p = [r.m[12], r.m[13], r.m[14]];
  const yaw = v => Math.atan2(-v[0], -v[2]);
  xr.syaw = G.syaw0 + (yaw(d) - yaw(G.d0));
  // along where it pointed at first (level): how far the hand moved out / in
  const h = Math.hypot(G.d0[0], G.d0[2]) || 1;
  const push = ((p[0] - G.p0[0]) * G.d0[0] + (p[2] - G.p0[2]) * G.d0[2]) / h;
  xr.dist = clampN(G.dist0 + push * 8, 1, 15);
  xr.sy = clampN(G.sy0 + (d[1] - G.d0[1]) * xr.dist + (p[1] - G.p0[1]), -xr.dist, xr.dist);
}

function xrFrame(t, frame) {
  const s = xr.session;
  if (!s || s.sim) return;
  s.requestAnimationFrame(xrFrame);
  const pose = frame.getViewerPose(xr.ref);
  if (!pose) return;
  if (xr.recenter) doRecenter(pose.transform.matrix);
  pollPads(s.inputSources);
  const rays = [];
  for (const src of s.inputSources) {
    const rp = src.targetRaySpace && frame.getPose(src.targetRaySpace, xr.ref);
    if (rp) rays.push({ key: src, m: rp.transform.matrix });
  }
  grabPads([...s.inputSources], rays);
  aim(rays);
  const layer = s.renderState.baseLayer;
  renderScene(layer.framebuffer, pose.views.map(v => {
    const vp = layer.getViewport(v);
    return { proj: v.projectionMatrix, view: v.transform.inverse.matrix, eye: v.eye, vp: [vp.x, vp.y, vp.width, vp.height] };
  }));
}

// ---------------------------------------------------------------- entering and leaving
async function xrCheck() {
  if (SIM) return true;
  if (!navigator.xr) return false;
  // passthrough: an 'immersive-ar' session (Quest's browser; some Pico versions)
  try { xr.arOK = await navigator.xr.isSessionSupported('immersive-ar'); } catch { xr.arOK = false; }
  btnCache = {};
  try { return await navigator.xr.isSessionSupported('immersive-vr') || xr.arOK; } catch { return xr.arOK; }
}

function vrStarted() {
  xr.recenter = true; xr.ui = true; xr.uiAt = performance.now(); panelKey = '';
  byId('pVR').textContent = 'Exit VR';
  vid.play().catch(() => { });
}
function vrEnded() {
  xr.session = null; xr.hits.clear(); xr.grab = null; xr.menu = null;
  byId('pVR').textContent = 'Enter VR';
  if (!xr.restarting) requestAnimationFrame(loop);
}
function endVR() { if (xr.session) xr.session.end(); }

async function enterVR() {
  if (xr.session) { endVR(); return; }
  if (SIM) { simStart(); return; }
  if (!P.open) return;
  const ar = xr.bg === 'pass' && xr.arOK;
  const s = await navigator.xr.requestSession(ar ? 'immersive-ar' : 'immersive-vr', { optionalFeatures: ['local-floor', 'hand-tracking'] });
  // (a headset with no see-through: 'opaque' -- draw the dark room then)
  xr.mode = ar && s.environmentBlendMode !== 'opaque' ? 'ar' : 'vr';
  await gl.makeXRCompatible();
  s.updateRenderState({ baseLayer: new XRWebGLLayer(s, gl, { depth: true, antialias: true }) });
  try { xr.ref = await s.requestReferenceSpace('local-floor'); xr.floor = true; }
  catch { xr.ref = await s.requestReferenceSpace('local'); xr.floor = false; }
  xr.session = s;
  s.addEventListener('end', vrEnded);
  s.addEventListener('select', e => select(e.inputSource));
  vrStarted();
  s.requestAnimationFrame(xrFrame);
}

// ---------------------------------------------------------------- ?vrsim: the scene in the page
if (SIM && new URLSearchParams(location.search).has('curved')) xr.curved = true;
if (SIM) {
  const q = new URLSearchParams(location.search);
  if (q.get('bg')) xr.bg = q.get('bg');
  if (q.get('menu')) setTimeout(() => { xr.menu = q.get('menu'); panelKey = ''; }, 1500);
}
const sim = { mouse: null, aim: (new URLSearchParams(location.search).get('aim') || '').split(',').map(Number) };
function simStart() {
  const s = { sim: true, ended: false, end() { if (!this.ended) { this.ended = true; vrEnded(); } } };
  xr.session = s; xr.floor = true; xr.mode = 'vr';
  vrStarted();
  const frame = () => {
    if (xr.session !== s) return;
    requestAnimationFrame(frame);
    const dpr = window.devicePixelRatio || 1;
    const cw = Math.round(cv.clientWidth * dpr), ch = Math.round(cv.clientHeight * dpr);
    if (cv.width !== cw || cv.height !== ch) { cv.width = cw; cv.height = ch; }
    const head = M.T(0, 1.6, 0);
    if (xr.recenter) doRecenter(head);
    const fov = 1.6, ar = (cw / 2) / ch, proj = M.persp(fov, ar, 0.05, 100);
    const eyes = [['left', -0.032, 0], ['right', 0.032, cw / 2]];
    // the pointer: a ray from below the head toward the mouse (or at the panel's u, v)
    let m = null;
    if (sim.aim.length === 2 && !sim.mouse) {
      const p = M.apply(panelModel(), [sim.aim[0] * 2 - 1, 1 - sim.aim[1] * 2, 0, 1]);
      m = lookAt([0.15, 1.25, -0.1], p);
    } else if (sim.mouse) {
      const t = Math.tan(fov / 2), dx = sim.mouse[0] * t * ar, dy = sim.mouse[1] * t;
      m = lookAt([0.15, 1.25, -0.1], [-0.032 + dx * 3, 1.6 + dy * 3, -3]);
    }
    aim(m ? [{ key: 'mouse', m }] : []);
    renderScene(null, eyes.map(([eye, ox, x]) => ({ proj, view: M.inv(mul(head, M.T(ox, 0, 0))), eye, vp: [x, 0, cw / 2, ch] })));
  };
  requestAnimationFrame(frame);
}
// a pose at o looking toward p (its -z axis)
function lookAt(o, p) {
  let z = [o[0] - p[0], o[1] - p[1], o[2] - p[2]];
  const n = Math.hypot(...z); z = z.map(v => v / n);
  let x = [z[2], 0, -z[0]]; const xn = Math.hypot(...x) || 1; x = x.map(v => v / xn);
  const y = [z[1] * x[2] - z[2] * x[1], z[2] * x[0] - z[0] * x[2], z[0] * x[1] - z[1] * x[0]];
  return new Float32Array([...x, 0, ...y, 0, ...z, 0, ...o, 1]);
}
if (SIM) {
  cv.addEventListener('mousemove', e => {
    if (!xr.session) return;
    const r = cv.getBoundingClientRect();
    const half = r.width / 2, lx = (e.clientX - r.left) % half;
    sim.mouse = [lx / half * 2 - 1, 1 - (e.clientY - r.top) / r.height * 2];
  });
  cv.addEventListener('click', () => { if (xr.session) select('mouse'); });
}
if (SIM === 'auto') {
  const t = setInterval(() => { if (P.open && haveFrame && !xr.session) { clearInterval(t); enterVR(); } }, 300);
}

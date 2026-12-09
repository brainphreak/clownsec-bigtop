'use strict';
// VR (WebXR) cinema: the 3D picture on a big screen -- flat or curved -- in a dark room with a
// soft glow on the floor, and a control panel under it worked with the controllers' laser
// pointers (or a pinch, with Quest hand tracking). Each eye gets its own view of the picture, so
// it is real 3D, as in a headset's own player. player.js (loaded first) has the renderer and the
// player; this draws its picture in VR.
//
// Controllers (Quest, Pico): point + trigger on the panel to use it; trigger elsewhere shows /
// hides it. A/X: play / pause. B/Y: back (closes a menu on the panel, else shows / hides the panel).
// Grip (hold) pointing at a panel: carry the panel where you want it. Grip elsewhere: grab the
// screen -- it follows the controller round, up / down, and pushing or pulling it sends it farther /
// nearer. Thumbstick press: recenter (the screen and the panels in front of you again). Right
// stick: seek (left/right; in the library: pages), nearer / farther (up/down). Left stick: size
// (up/down), 3D strength (left/right). The library (vrlib.js): pick something to watch without
// leaving VR -- or enter VR from the library page and start there.
//
// Background (panel > Background): dark room, a theater (a modelled cinema: rows of seats rising
// behind you, curtains, wall lights; lit by the picture's own colours, the house lights up when
// paused), a few drawn surroundings (a 360° picture made on a canvas, no downloads), or passthrough -- the headset's cameras, your own room -- where the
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
  syaw: 0, sy: 0, spitch: 0,   // the screen moved by a grab: turned round the viewer, raised / lowered; tilted to face you (recenter looking up / down)
  grab: null,                  // the grip held: {src, d0, p0, syaw0, sy0, dist0}
  bg: ls.get('xr.bg', 'dark'), menu: null,
  ui: true, uiAt: 0, hits: new Map(), btnPrev: new Map(), lastSeek: 0,
  lib: false,                  // the library panel is open (vrlib.js)
  pk: 1,                       // panels this many times farther (same place in view, smaller: glasses see less than a headset)
};
// the panels the pointers work (the controls here; the library in vrlib.js): each
// {hw, hh (half size, metres), base0() (where it is unless carried), pose (carried there), shown(),
//  at(u, v) (what is under canvas point u, v), draw(hover) (its texture up to date), tex}
const PANELS = [];
const pBase = p => p.pose || p.base0();
const pModel = p => mul(pBase(p), M.S(p.hw, p.hh, 1));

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
  { id: 'cinema', label: 'Theater', theater: true },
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
  const b = bgOf(xr.bg), t = xr.mode === 'vr' && !b.theater && bgTexture(b.id);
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

// ---------------------------------------------------------------- the theater
// A cinema built round the screen (in the screen's frame, so it turns with it): you sit in a row
// of red seats, the rows step down toward the stage and up behind you, curtains on the walls and
// round the screen, wall lights and aisle lights. Lit by the picture itself -- its colours, from
// the nearest point of the screen -- and the house lights come up while it's paused.
const VS3 = `attribute vec3 p3; attribute vec3 n3; attribute vec4 c4; uniform mat4 mvp;
varying vec3 vp; varying vec3 vn; varying vec4 vc;
void main() { vp = p3; vn = n3; vc = c4; gl_Position = mvp * vec4(p3, 1.0); }`;
const FS3 = `precision mediump float;
varying vec3 vp; varying vec3 vn; varying vec4 vc;
uniform vec3 lpos;    // the screen's centre
uniform vec2 lsize;   // its half size
uniform vec3 lcol;    // its light (the picture's average colour)
uniform float house;  // the house lights, 0..1
void main() {
  vec3 base = vc.rgb; float pat = vc.a;
  if (pat > 3.5) { gl_FragColor = vec4(base, 1.0); return; }                       // always lit (aisle lights)
  if (pat > 2.5) { gl_FragColor = vec4(base * (0.25 + 0.75 * house), 1.0); return; } // house lamps
  if (pat > 1.5) base *= 0.8 + 0.4 * fract(sin(dot(floor(vp.xz * 30.0), vec2(12.9898, 78.233))) * 43758.5453); // carpet
  else if (pat > 0.5) base *= 0.6 + 0.4 * (0.5 + 0.5 * sin((vp.x + vp.z) * 17.0));  // curtain folds
  vec3 q = vec3(clamp(vp.x, lpos.x - lsize.x, lpos.x + lsize.x), clamp(vp.y, lpos.y - lsize.y, lpos.y + lsize.y), lpos.z);
  vec3 L = q - vp; float d = max(length(L), 0.01); vec3 l = L / d;
  float a = max(lsize.x * lsize.y * 2.0, 5.0);
  float lit = max(dot(normalize(vn), l), 0.0) * (0.25 + 0.75 * clamp(-l.z, 0.0, 1.0)) * a / (a + d * d);
  float amb = 0.13 + 0.17 * house + 0.12 * house * max(vn.y, 0.0);
  gl_FragColor = vec4(base * (amb + (lcol + 0.15) * lit * 3.2), 1.0);
}`;
const TH = { key: '', n: 0, blank: 0, col: [0.5, 0.5, 0.55], want: [0.5, 0.5, 0.55], house: 1, sampled: 0 };
if (gl) {
  TH.prog = gl.createProgram();
  gl.attachShader(TH.prog, compile(gl.VERTEX_SHADER, VS3));
  gl.attachShader(TH.prog, compile(gl.FRAGMENT_SHADER, FS3));
  gl.linkProgram(TH.prog);
  TH.u = {};
  ['mvp', 'lpos', 'lsize', 'lcol', 'house'].forEach(n => TH.u[n] = gl.getUniformLocation(TH.prog, n));
  ['p3', 'n3', 'c4'].forEach(n => TH[n] = gl.getAttribLocation(TH.prog, n));
  TH.buf = gl.createBuffer();
}

// the room's triangles (x, y, z, normal, r, g, b, pattern): D the screen's distance, hw / hh its
// half size, sy its height, fy the floor under you
function buildTheater(D, hw, hh, sy, fy) {
  const v = [];
  const quad = (a, b, c, d, n, col, pat) => { for (const p of [a, b, c, a, c, d]) v.push(p[0], p[1], p[2], n[0], n[1], n[2], col[0], col[1], col[2], pat); };
  const box = (x0, x1, y0, y1, z0, z1, col, pat = 0) => {
    quad([x0, y1, z0], [x1, y1, z0], [x1, y1, z1], [x0, y1, z1], [0, 1, 0], col, pat);
    quad([x0, y0, z1], [x1, y0, z1], [x1, y1, z1], [x0, y1, z1], [0, 0, 1], col, pat);
    quad([x1, y0, z0], [x0, y0, z0], [x0, y1, z0], [x1, y1, z0], [0, 0, -1], col, pat);
    quad([x0, y0, z0], [x0, y0, z1], [x0, y1, z1], [x0, y1, z0], [-1, 0, 0], col, pat);
    quad([x1, y0, z1], [x1, y0, z0], [x1, y1, z0], [x1, y1, z1], [1, 0, 0], col, pat);
  };
  const RED = [0.62, 0.07, 0.09], RED2 = [0.4, 0.04, 0.06], DARK = [0.07, 0.06, 0.06], CARPET = [0.13, 0.05, 0.07];
  const CURTAIN = [0.3, 0.035, 0.05], WALL = [0.045, 0.035, 0.04], LAMP = [1, 0.74, 0.46], AISLE = [1, 0.55, 0.22];
  const W = Math.max(7, hw + 4.6), front = -D - 0.06, back = 4.4;
  const PITCH = 1.2, RISE = 0.3;
  const rowZ = k => -k * PITCH - (k > 0 ? 0.1 : 0);
  const rows = [];
  for (let k = -3; k <= 14; k++) { if (k > 0 && rowZ(k) - 0.6 < front + 2.4) break; rows.push(k); }
  // each row in front low enough that its seat backs stay under your view of the screen's bottom
  // edge (a big or near screen: they step down more steeply)
  const yb = sy - hh, lv = {};
  const lvl = k => {
    if (lv[k] !== undefined) return lv[k];
    let y = fy - k * RISE;
    if (k > 0) {
      const zb = -(rowZ(k) + 0.2), sight = yb * Math.min(zb, D) / D;
      y = Math.min(y, sight - 1.25, lvl(k - 1));
    }
    return (lv[k] = y);
  };
  const kmax = rows[rows.length - 1], low = lvl(Math.max(kmax, 0)), base = low - 0.4;
  const top = Math.max(fy + 7, sy + hh + 2.4);
  // the stepped floor
  for (const k of rows) {
    const z = rowZ(k), z0 = k === kmax ? Math.max(front, z - 0.6) : z - 0.6, z1 = k === rows[0] ? back : z + 0.6;
    box(-W, W, base, lvl(k), z0, z1, CARPET, 2);
    if (k !== rows[0]) for (const ax of [-3.3, 3.3]) if (W > 4) box(ax - 0.1, ax + 0.1, lvl(k) - 0.09, lvl(k) - 0.04, z1 - 0.002, z1 + 0.002, AISLE, 4);
  }
  const last = rowZ(Math.max(kmax, 0)) - 0.6;
  if (last > front) box(-W, W, base, low, front, last, CARPET, 2);
  // the seats: a block in the middle, one each side past the aisles
  const xs = [];
  for (let i = -4; i <= 4; i++) xs.push(i * 0.62);
  for (let x = 4.0; x <= W - 0.7; x += 0.62) xs.push(x, -x);
  const seat = (x, z, y, own) => {
    for (const ax of [x - 0.31, x + 0.31]) {
      box(ax - 0.035, ax + 0.035, y + 0.6, y + 0.67, z - 0.22, z + 0.32, DARK);
      box(ax - 0.025, ax + 0.025, y, y + 0.6, z + 0.12, z + 0.26, DARK);
    }
    if (own) return;
    box(x - 0.12, x + 0.12, y, y + 0.38, z - 0.05, z + 0.2, DARK);
    box(x - 0.27, x + 0.27, y + 0.38, y + 0.5, z - 0.28, z + 0.22, RED);
    box(x - 0.28, x + 0.28, y + 0.45, y + 1.02, z + 0.22, z + 0.32, RED);
    box(x - 0.28, x + 0.28, y + 1.02, y + 1.08, z + 0.2, z + 0.34, RED2);
  };
  for (const k of rows) for (const x of xs) seat(x, rowZ(k), lvl(k), k === 0 && x === 0);
  // walls (curtained), wall lights
  quad([-W, base, back], [-W, base, front], [-W, top, front], [-W, top, back], [1, 0, 0], CURTAIN, 1);
  quad([W, base, front], [W, base, back], [W, top, back], [W, top, front], [-1, 0, 0], CURTAIN, 1);
  quad([-W, base, back], [W, base, back], [W, top, back], [-W, top, back], [0, 0, -1], WALL, 1);
  quad([-W, base, front], [W, base, front], [W, top, front], [-W, top, front], [0, 0, 1], [0.015, 0.015, 0.018], 0);
  quad([-W, top, front], [W, top, front], [W, top, back], [-W, top, back], [0, -1, 0], [0.03, 0.025, 0.03], 0);
  for (let z = back - 1.5; z > front + 1.5; z -= 3.2) for (const sx of [-1, 1]) {
    const x = sx * (W - 0.04);
    box(x - 0.04, x + 0.04, fy + 2.3, fy + 2.75, z - 0.14, z + 0.14, LAMP, 3);
  }
  for (let z = back - 1; z > front + 1; z -= 2.6) for (let x = -W + 1.5; x < W - 1; x += 2.6)
    box(x - 0.07, x + 0.07, top - 0.02, top, z - 0.07, z + 0.07, [0.9, 0.78, 0.6], 3);
  box(-0.9, 0.9, top - 1.6, top - 1.0, back - 0.01, back, [0.25, 0.28, 0.34], 4); // the projection booth's window
  // round the screen: curtains at the sides and above, a stage below
  const cx = hw + 0.18, cz0 = front, cz1 = front + 0.3;
  box(-W, -cx, base, top, cz0, cz1, CURTAIN, 1);
  box(cx, W, base, top, cz0, cz1, CURTAIN, 1);
  box(-cx, cx, sy + hh + 0.18, top, cz0, cz1, CURTAIN, 1);
  const st = Math.min(sy - hh - 0.25, low + 1.0);
  if (st > low + 0.1) {
    box(-W, W, base, st, front, front + 1.0, [0.34, 0.2, 0.12]);
    box(-W, W, st - 0.03, st, front + 1.0, front + 1.004, [0.42, 0.28, 0.14], 3);
  }
  const blank = v.length / 10;
  quad([-hw, sy - hh, front + 0.01], [hw, sy - hh, front + 0.01], [hw, sy + hh, front + 0.01], [-hw, sy + hh, front + 0.01], [0, 0, 1], [0.55, 0.55, 0.58], 0);
  return { data: new Float32Array(v), blank };
}

// the picture's average colour, a few times a second (the room's light)
const thCv = document.createElement('canvas');
thCv.width = thCv.height = 8;
const thCtx = thCv.getContext('2d', { willReadFrequently: true });
function sampleScreen() {
  const now = performance.now();
  if (now - TH.sampled < 200) return;
  TH.sampled = now;
  if (!haveFrame || !vid.videoWidth) { TH.want = [0.5, 0.5, 0.55]; return; }
  try {
    const si = srcInfo(), h = vid.videoHeight * (si.cfrac || 1);
    thCtx.drawImage(vid, 0, 0, vid.videoWidth, h, 0, 0, 8, 8);
    const d = thCtx.getImageData(0, 0, 8, 8).data;
    let r = 0, g = 0, b = 0;
    for (let i = 0; i < d.length; i += 4) { r += d[i]; g += d[i + 1]; b += d[i + 2]; }
    const n = d.length / 4 * 255;
    TH.want = [r / n, g / n, b / n];
  } catch { }
}

function drawTheater(pv, hw, hh, fy, have) {
  if (!TH.prog) return;
  const q = v => Math.round(v * 10) / 10;
  const key = [q(xr.dist), q(hw), q(hh), q(xr.sy), q(fy)].join();
  gl.useProgram(TH.prog);
  gl.bindBuffer(gl.ARRAY_BUFFER, TH.buf);
  if (key !== TH.key) {
    const b = buildTheater(q(xr.dist), q(hw), q(hh), q(xr.sy), q(fy));
    gl.bufferData(gl.ARRAY_BUFFER, b.data, gl.STATIC_DRAW);
    TH.key = key; TH.n = b.data.length / 10; TH.blank = b.blank;
  }
  sampleScreen();
  const k = 0.08;
  for (let i = 0; i < 3; i++) TH.col[i] += (TH.want[i] - TH.col[i]) * k;
  TH.house += ((vid.paused || !have ? 1 : 0) - TH.house) * 0.03;
  gl.disableVertexAttribArray(aPos);
  for (const n of ['p3', 'n3', 'c4']) gl.enableVertexAttribArray(TH[n]);
  gl.vertexAttribPointer(TH.p3, 3, gl.FLOAT, false, 40, 0);
  gl.vertexAttribPointer(TH.n3, 3, gl.FLOAT, false, 40, 12);
  gl.vertexAttribPointer(TH.c4, 4, gl.FLOAT, false, 40, 24);
  gl.uniformMatrix4fv(TH.u.mvp, false, mul(pv, M.of(xr.stage, M.RY(xr.syaw))));
  gl.uniform3f(TH.u.lpos, 0, xr.sy, -xr.dist);
  gl.uniform2f(TH.u.lsize, hw, hh);
  const lum = have ? 1 : 0.25;
  gl.uniform3f(TH.u.lcol, TH.col[0] * lum, TH.col[1] * lum, TH.col[2] * lum);
  gl.uniform1f(TH.u.house, TH.house);
  gl.drawArrays(gl.TRIANGLES, 0, have ? TH.blank : TH.n);
  for (const n of ['p3', 'n3', 'c4']) gl.disableVertexAttribArray(TH[n]);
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
// (glasses keep their own: see less than a headset, so the screen is smaller there)
function saveScreen() { const k = xr.session && xr.session.glasses ? 'gl.' : 'xr.'; ls.set(k + 'dist', xr.dist); ls.set(k + 'size', xr.size); ls.set('xr.curved', xr.curved); }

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
    { id: 'm-lib', label: '☰  Library', act: () => libOpen() },
    { id: 'v-', label: '🔉  −', act: () => setVol(vid.volume - 0.1) },
    { id: 'v+', label: '🔊  +', act: () => setVol(vid.volume + 0.1) },
    { id: 'm-party', label: () => P.party && PT.v ? `👥 ${P.party} · ${PT.v.members}` : '👥  Together', act: () => {
      // others watching: the library's Together tab (join one); else start one / leave
      if (!P.party && PT.list.some(v => v.id !== P.party)) { libOpen(); L.lib = 'party'; L.view = 'grid'; LIB.key = ''; }
      else if (P.party) partyLeave(); else partyStart();
    } },
  ]);
  return b;
})();

let panelKey = '';
function drawPanel(hover) {
  const t = Math.floor(nowMs() / 1000);
  const key = [t, vid.volume, vid.muted, P.party, PT.v && PT.v.members, vid.paused, P.strength, P.conv, xr.size.toFixed(2), xr.dist, xr.curved, P.src, xr.bg, xr.menu, xr.arOK,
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
    const lab = typeof b.label === 'function' ? b.label() : b.label;
    let fs = 30;
    do c.font = `600 ${fs}px system-ui, sans-serif`; while (c.measureText(lab).width > b.w - 24 && --fs > 18);
    c.textAlign = 'center';
    c.fillText(lab, b.x + b.w / 2, b.y + b.h / 2 + 1);
    c.textAlign = 'left';
  }
  c.font = '24px system-ui, sans-serif'; c.fillStyle = '#888'; c.textAlign = 'center';
  const sb = soundBytes(), quiet = sb === 0 && !vid.paused && vid.currentTime > 4;
  const vol = vid.muted ? 'sound off' : `volume ${Math.round(vid.volume * 100)}%` + (quiet ? ' (no sound coming through)' : '');
  c.fillText(`3D ${P.strength.toFixed(1)} · depth ${P.conv.toFixed(2)} · ${xr.size.toFixed(1)} m at ${xr.dist.toFixed(1)} m · ${vol}`, PW / 2, 136);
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
const CTRL = {
  hw: PANEL.hw, hh: PANEL.hh, pose: null, tex: R.panelTex,
  base0: () => M.of(xr.stage, M.T(0, PANEL.y * xr.pk, PANEL.z * xr.pk), M.RX(PANEL.tilt)),
  shown: () => xr.ui && !xr.lib, at: panelAt, draw: drawPanel,
};
PANELS.push(CTRL);
const panelModel = () => pModel(CTRL);
// the screen's frame: the viewer's, turned and raised as a grab left it (the panel stays by you)
const screenBase = () => M.of(xr.stage, M.RY(xr.syaw), M.RX(xr.spitch), M.T(0, xr.sy, 0));

// recenter: the screen straight ahead of where the head looks now (turning only, never tilting)
function doRecenter(head) {
  const fx = -head[8], fz = -head[10];
  const yaw = Math.atan2(-fx, -fz);
  xr.stage = mul(M.T(head[12], head[13], head[14]), M.RY(yaw));
  xr.headY = head[13];
  // up / down too: where you look (lying back, looking down): in the theater the screen moves up
  // or down its wall; elsewhere it also tilts to face you
  const pitch = clampN(Math.asin(clampN(-head[9], -1, 1)), -1.2, 1.2);
  xr.syaw = 0;
  if (Math.abs(pitch) < 0.12) { xr.sy = 0; xr.spitch = 0; }   // (about level: level)
  else if (bgOf(xr.bg).theater && xr.mode === 'vr') { xr.spitch = 0; xr.sy = clampN(xr.dist * Math.tan(pitch), -xr.dist, xr.dist); }
  else { xr.spitch = pitch; xr.sy = 0; }
  for (const p of PANELS) p.pose = null;
  xr.recenter = false;
}

// rays: [{key, m (the pointer's pose), hand}] -> what each points at (the nearest panel)
function aim(rays) {
  const ps = PANELS.filter(p => p.shown()).map(p => { const m = pModel(p); return { p, m, inv: M.inv(m) }; });
  xr.hits.clear();
  for (const r of rays) {
    const o = [r.m[12], r.m[13], r.m[14], 1], d = [-r.m[8], -r.m[9], -r.m[10], 0];
    let hit = null;
    for (const { p, m, inv } of ps) {
      const lo = M.apply(inv, o), ld = M.apply(inv, d);
      if (Math.abs(ld[2]) < 1e-6) continue;
      const t = -lo[2] / ld[2];
      const x = lo[0] + t * ld[0], y = lo[1] + t * ld[1];
      if (t <= 0 || Math.abs(x) > 1 || Math.abs(y) > 1) continue;
      const wp = M.apply(m, [x, y, 0, 1]);
      const len = Math.hypot(wp[0] - o[0], wp[1] - o[1], wp[2] - o[2]);
      if (hit && hit.len <= len) continue;
      hit = { x, y, len, p, ...p.at((x + 1) / 2, (1 - y) / 2) };
    }
    xr.hits.set(r.key, { m: r.m, hit });
    if (hit) xr.uiAt = performance.now();
  }
}

function select(key) {
  const h = xr.hits.get(key);
  const hit = h && h.hit;
  xr.uiAt = performance.now();
  if (!hit) { if (!xr.lib) { xr.ui = !xr.ui; xr.menu = null; } return; }
  if (hit.bar) seekTo(hit.u * P.durMs);
  else if (hit.btn) hit.btn.act();
  panelKey = ''; if (hit.p.dirty) hit.p.dirty();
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
  const hoverOf = p => { for (const h of xr.hits.values()) if (h.hit && h.hit.p === p) return h.hit; return null; };
  let any = false;
  for (const h of xr.hits.values()) if (h.hit) any = true;
  if (xr.ui && !xr.lib && !vid.paused && !any && !xr.grab && now - xr.uiAt > 6000) { xr.ui = false; xr.menu = null; }
  const shown = PANELS.filter(p => p.shown());
  for (const p of shown) p.draw(hoverOf(p));
  gl.enable(gl.DEPTH_TEST);
  const si = haveFrame ? srcInfo() : null;
  const hw = xr.size / 2, hh = si ? hw / si.ar : hw * 9 / 16;
  const floorY = -(xr.floor ? xr.headY : 1.3);
  // the theater: you sit in it -- eyes a seated height above its floor, whatever the headset takes
  // the real floor to be (a low sofa, or a floor set a little off, put the seats at your shoulders)
  const theaterFloor = -clampN(xr.floor ? xr.headY : 1.2, 1.1, 1.3);
  for (const v of views) {
    gl.viewport(v.vp[0], v.vp[1], v.vp[2], v.vp[3]);
    const pv = mul(v.proj, v.view);
    if (xr.mode === 'vr' && bgOf(xr.bg).theater) drawTheater(pv, hw, hh, theaterFloor, !!si);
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
    for (const p of shown) {
      gl.activeTexture(gl.TEXTURE0);
      gl.bindTexture(gl.TEXTURE_2D, p.tex);
      gl.uniform1i(R.tex, 0);
      drawQuad(pModel(p), 0);
    }
    for (const h of xr.hits.values()) {
      const len = h.hit ? h.hit.len : 4;
      roomBuf(R.ray);
      gl.uniformMatrix4fv(R.mvp, false, mul(pv, mul(h.m, M.S(1, 1, len))));
      gl.uniform1i(R.mode, 1);
      gl.uniform4fv(R.color, h.hit && (h.hit.btn || h.hit.bar) ? [1, 0.35, 0.4, 0.9] : [1, 1, 1, 0.45]);
      gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
      gl.drawArrays(gl.TRIANGLE_STRIP, 4, 4);
      if (h.hit) drawQuad(M.of(pBase(h.hit.p), M.T(h.hit.x * h.hit.p.hw, h.hit.y * h.hit.p.hh, 0.004), M.S(0.012, 0.012, 1)), 3, [1, 1, 1, 0.95]);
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
      if (Math.abs(x) > 0.8 && now - xr.lastSeek > 600) { xr.lastSeek = now; if (xr.lib) libPage(x > 0 ? 1 : -1); else seekBy(x > 0 ? 10000 : -10000); }
      if (Math.abs(y) > 0.3) { xr.dist = clampN(xr.dist + y * 0.03, 1, 15); saveScreen(); }
    } else if (src.handedness === 'left') {
      if (Math.abs(y) > 0.3) { xr.size = clampN(xr.size - y * 0.05, 1, 20); saveScreen(); }
      if (Math.abs(x) > 0.3) setStrength(clampN(P.strength + x * 0.03, 0, 8));
    }
  }
}

// B / Y: back -- out of a panel menu, else the panel shown / hidden
function back_() {
  if (xr.lib) libBack();
  else if (xr.menu) xr.menu = null;
  else xr.ui = !xr.ui;
  panelKey = '';
}

// the grip held: the screen follows the controller. Its pointing turns the screen round you and
// raises / lowers it; pushing the controller away or pulling it in sends the screen farther / nearer
// (amplified: a hand's reach moves it metres).
function grabPads(srcs, rays) {
  const g = xr.grab;
  if (g && !(g.src.gamepad && g.src.gamepad.buttons[1] && g.src.gamepad.buttons[1].pressed)) { xr.grab = null; if (!g.panel) saveScreen(); }
  if (!xr.grab) {
    for (const src of srcs) {
      const b = src.gamepad && src.gamepad.buttons[1];
      const r = rays.find(r => r.key === src);
      const on = xr.hits.get(src), hp = on && on.hit && on.hit.p;
      if (b && b.pressed && !(xr.gripPrev && xr.gripPrev.get(src)) && r && hp) {
        // pointing at a panel: carry it (it keeps where it is relative to the hand)
        xr.grab = { src, panel: hp, off: mul(M.inv(r.m), pBase(hp)) };
        xr.uiAt = performance.now();
      } else if (b && b.pressed && !(xr.gripPrev && xr.gripPrev.get(src)) && r) {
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
  if (G.panel) { G.panel.pose = mul(r.m, G.off); xr.uiAt = performance.now(); return; }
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
  if (P.open) vid.play().catch(() => { }); else libOpen();
}
function vrEnded() {
  xr.session = null; xr.hits.clear(); xr.grab = null; xr.menu = null; xr.lib = false;
  byId('pVR').textContent = 'Enter VR';
  if (!xr.restarting) requestAnimationFrame(loop);
}
function endVR() { if (xr.session) xr.session.end(); }

async function enterVR() {
  if (xr.session) { endVR(); return; }
  if (!P.open) xr.lib = true;   // from the library page: start in the library
  if (SIM) { simStart(); return; }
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
const sim = { mouse: null, aim: (new URLSearchParams(location.search).get('aim') || '').split(',').map(Number),
  look: (new URLSearchParams(location.search).get('look') || '0,0').split(',').map(Number) };
function simStart() {
  const s = { sim: true, ended: false, end() { if (!this.ended) { this.ended = true; vrEnded(); } } };
  xr.session = s; xr.floor = true; xr.mode = 'vr';
  byId('player').classList.add('on');   // (the page's canvas shows the eyes)
  vrStarted();
  const frame = () => {
    if (xr.session !== s) return;
    requestAnimationFrame(frame);
    const dpr = window.devicePixelRatio || 1;
    const cw = Math.round(cv.clientWidth * dpr), ch = Math.round(cv.clientHeight * dpr);
    if (cv.width !== cw || cv.height !== ch) { cv.width = cw; cv.height = ch; }
    if (xr.recenter) doRecenter(M.T(0, 1.6, 0));
    const head = M.of(M.T(0, 1.6, 0), M.RY(sim.look[1] || 0), M.RX(sim.look[0] || 0));   // (&look=pitch,yaw: testing)
    const fov = 1.6, ar = (cw / 2) / ch, proj = M.persp(fov, ar, 0.05, 100);
    const eyes = [['left', -0.032, 0], ['right', 0.032, cw / 2]];
    // the pointer: a ray from below the head toward the mouse (or at the panel's u, v)
    let m = null;
    if (sim.aim.length === 2 && !sim.mouse) {
      const ap = PANELS.find(p => p.shown()) || CTRL;
      const p = M.apply(pModel(ap), [sim.aim[0] * 2 - 1, 1 - sim.aim[1] * 2, 0, 1]);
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
const q0 = new URLSearchParams(location.search);
if (SIM === 'auto') {
  const t = setInterval(() => { if ((P.open && haveFrame || q0.has('lib')) && !xr.session && state) { clearInterval(t); enterVR(); } }, 300);
}

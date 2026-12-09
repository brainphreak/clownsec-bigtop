'use strict';
// VITURE glasses plugged into the computer Big Top runs on: the VR theater (vr.js) on them, your
// head turning the view -- the screen stays put in the room while you look round, and on glasses
// that track position too (the Luma Ultra's 6DoF) while you lean in. Big Top reads the head with
// VITURE's library (internal/glasses) and streams it here; this page goes full screen on the
// glasses (switched to their 3D mode: one picture per eye, side by side) and draws each eye.
//
// The mouse is the pointer (the panel under the screen, the library); a click selects. Keys:
// R recenter · Space play / pause · ← → seek · + − screen size · Shift ↑ ↓ nearer / farther ·
// 9 0 field of view (if the room looks too big or small) · 6 head position on / off (6DoF) ·
// Esc leave.

const GL = {
  st: null, es: null, pose: null, good: null,   // the latest pose, and the latest sure position
  six: ls.get('gl.six', true),
  fovAdj: ls.get('gl.fovAdj', 0),               // degrees added to the glasses' own field of view
  mouse: null, s: null,
};

// the glasses' field of view (diagonal, degrees), as VITURE gives it
function glFov(name) {
  const n = (name || '').toLowerCase();
  const d = /luma (ultra|pro|cyber)/.test(n) ? 52 : /luma/.test(n) ? 50 : /beast/.test(n) ? 58 : /pro/.test(n) ? 46 : /one/.test(n) ? 43 : 46;
  return d + GL.fovAdj;
}

async function glCheck() {
  try { GL.st = await api('GET', 'api/glasses'); } catch { GL.st = null; }
  const ok = !!(GL.st && GL.st.supported && GL.st.found);
  for (const id of ['pGl', 'libGl']) { const b = byId(id); if (b) b.hidden = !ok || (id === 'libGl' && !!xr.session); }
  return ok;
}

function quatM(q, p) {
  const [x, y, z, w] = q;
  return new Float32Array([
    1 - 2 * (y * y + z * z), 2 * (x * y + w * z), 2 * (x * z - w * y), 0,
    2 * (x * y - w * z), 1 - 2 * (x * x + z * z), 2 * (y * z + w * x), 0,
    2 * (x * z + w * y), 2 * (y * z - w * x), 1 - 2 * (x * x + y * y), 0,
    p[0], p[1], p[2], 1]);
}

// the screen that is the glasses (a browser that can say which screens there are: Chrome, Edge)
async function glScreen() {
  if (!window.getScreenDetails) return null;
  try {
    const d = await window.getScreenDetails();
    return d.screens.find(s => /viture/i.test(s.label)) || d.screens.find(s => s.width >= 3840 && s.height <= 1200) ||
      d.screens.find(s => !s.isPrimary) || null;
  } catch { return null; }
}

async function enterGlasses() {
  if (xr.session) { endVR(); return; }
  if (!P.open) xr.lib = true;   // from the library page: start in the library
  // full screen first (it has to follow the click), on the glasses when the browser can tell which
  const scr = await glScreen();
  try { await cv.requestFullscreen(scr ? { screen: scr, navigationUI: 'hide' } : { navigationUI: 'hide' }); }
  catch (e) { throw new Error('full screen was refused (' + e.message + '): press Glasses again'); }
  msg(GL.st && !GL.st.installed ? 'Downloading VITURE\'s library (first time, ~10 MB)…' : 'Starting the glasses…');
  try { GL.st = await api('POST', 'api/glasses', { on: true, six: GL.six }); }
  catch (e) { if (document.fullscreenElement) document.exitFullscreen(); throw e; }
  glStart();
}

function glStart() {
  const s = {
    sim: true, glasses: true, ended: false, end() {
      if (this.ended) return;
      this.ended = true;
      if (GL.es) { GL.es.close(); GL.es = null; }
      api('POST', 'api/glasses', { on: false }).catch(() => { });
      if (document.fullscreenElement) document.exitFullscreen().catch(() => { });
      cv.style.cursor = '';
      byId('pGl').textContent = '👓 Glasses';
      GL.s = null;
      if (GL.saved) { xr.dist = GL.saved.dist; xr.size = GL.saved.size; }
      xr.pk = 1;
      vrEnded();
      glCheck();
    },
  };
  GL.s = s; GL.pose = null; GL.good = null;
  // the glasses' own screen size and distance, and the panels farther (all a headset's in view would
  // be too big for the glasses' narrower view); a headset's come back after
  GL.saved = { dist: xr.dist, size: xr.size };
  xr.dist = ls.get('gl.dist', 4); xr.size = ls.get('gl.size', 3); xr.pk = 1.8;
  xr.session = s; xr.floor = true; xr.mode = 'vr';
  byId('player').classList.add('on');
  cv.style.cursor = 'none';
  vrStarted();
  byId('pGl').textContent = '👓 Leave glasses';
  msg(`${GL.st.device || 'Glasses'}: ${GL.st.mode === 6 ? 'head turn and position (6DoF)' : 'head turn (3DoF)'} · R recenter · Esc leave`);
  GL.es = new EventSource('api/glasses/pose');
  GL.es.onmessage = e => {
    const p = JSON.parse(e.data);
    GL.pose = p;
    if (!p.six || p.stable) GL.good = p.p;
  };
  GL.es.addEventListener('off', () => { if (GL.s === s) s.end(); });   // (the glasses were let go)
  const frame = () => {
    if (xr.session !== s) return;
    requestAnimationFrame(frame);
    const dpr = window.devicePixelRatio || 1;
    const cw = Math.round(cv.clientWidth * dpr), ch = Math.round(cv.clientHeight * dpr);
    if (cv.width !== cw || cv.height !== ch) { cv.width = cw; cv.height = ch; }
    const pz = GL.pose;
    // 6DoF unsure of itself (it loses its place now and then): the head turns on, at the last sure place
    const pos = pz ? (pz.six ? (GL.good || [0, 0, 0]) : pz.p) : [0, 0, 0];
    const head = mul(M.T(0, 1.2, 0), quatM(pz ? pz.q : [0, 0, 0, 1], pos));
    if (xr.recenter) doRecenter(head);
    const sbs = cw / ch > 2.4;   // the glasses in 3D mode (3840 wide); else one picture
    const ew = sbs ? cw / 2 : cw, ar = ew / ch;
    const diag = glFov(GL.st && GL.st.device) * Math.PI / 180;
    const fovy = 2 * Math.atan(Math.tan(diag / 2) / Math.hypot(1, ar));
    const proj = M.persp(fovy, ar, 0.05, 100);
    // the pointer: from just below the eyes toward the mouse
    let m = null;
    if (GL.mouse) {
      const ty = Math.tan(fovy / 2), tx = ty * ar;
      const at = M.apply(head, [GL.mouse[0] * tx * 4, GL.mouse[1] * ty * 4, -4, 1]);
      const o = M.apply(head, [0, -0.2, 0, 1]);
      m = lookAt(o, at);
    }
    aim(m ? [{ key: 'mouse', m }] : []);
    const eyes = sbs ? [['left', -0.0315, 0], ['right', 0.0315, ew]] : [['none', 0, 0]];
    renderScene(null, eyes.map(([eye, ox, x]) => ({ proj, view: M.inv(mul(head, M.T(ox, 0, 0))), eye, vp: [x, 0, ew, ch] })));
  };
  requestAnimationFrame(frame);
}

document.addEventListener('fullscreenchange', () => { if (!document.fullscreenElement && GL.s) GL.s.end(); });

cv.addEventListener('mousemove', e => {
  if (!GL.s) return;
  const r = cv.getBoundingClientRect();
  const sbs = r.width / r.height > 2.4, half = sbs ? r.width / 2 : r.width;
  const lx = (e.clientX - r.left) % half;
  GL.mouse = [lx / half * 2 - 1, 1 - (e.clientY - r.top) / r.height * 2];
});
cv.addEventListener('click', () => { if (GL.s) select('mouse'); });

document.addEventListener('keydown', e => {
  if (!GL.s) return;
  const k = e.key;
  if (k === 'r' || k === 'R') { xr.recenter = true; api('POST', 'api/glasses/recenter', {}).catch(() => { }); }
  else if (k === '+' || k === '=') { xr.size = clampN(xr.size * 1.15, 1, 20); saveScreen(); }
  else if (k === '-' || k === '_') { xr.size = clampN(xr.size / 1.15, 1, 20); saveScreen(); }
  else if (e.shiftKey && k === 'ArrowUp') { xr.dist = clampN(xr.dist - 0.5, 1, 15); saveScreen(); e.stopImmediatePropagation(); }
  else if (e.shiftKey && k === 'ArrowDown') { xr.dist = clampN(xr.dist + 0.5, 1, 15); saveScreen(); e.stopImmediatePropagation(); }
  else if (k === '9' || k === '0') { GL.fovAdj = clampN(GL.fovAdj + (k === '0' ? 2 : -2), -20, 30); ls.set('gl.fovAdj', GL.fovAdj); msg('Field of view ' + glFov(GL.st && GL.st.device) + '°'); }
  else if (k === '6' && GL.st && GL.st.sixDoF) {
    GL.six = !GL.six; ls.set('gl.six', GL.six);
    api('POST', 'api/glasses', { on: true, six: GL.six }).then(st => { GL.st = st; GL.good = null; xr.recenter = true; msg(GL.six ? 'Head position on (6DoF)' : 'Head turn only (3DoF)'); }).catch(err => msg('Glasses: ' + err.message));
  }
  else if (!P.open && k === ' ') { e.preventDefault(); }
  else return;
  xr.uiAt = performance.now();
}, true);

byId('pGl').onclick = () => enterGlasses().catch(e => msg('Glasses: ' + e.message));
byId('libGl').onclick = () => enterGlasses().catch(e => alert('Glasses: ' + e.message));
glCheck();
setInterval(() => { if (!GL.s) glCheck(); }, 5000);   // (plugged in later)

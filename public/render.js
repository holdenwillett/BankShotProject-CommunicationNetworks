// render.js: canvas drawing for Bankshot (Holden).
//
// Pure drawing. It reads a "scene" object built by client.js and never touches
// the network or game state, so what's on screen is exactly what client.js
// says it drew (client.js sends bounceDrawn based on that).
//
// Look: two toy tanks set down on a real surface (wooden table, tiled floor or
// woven rug), seen from overhead, inside a molded plastic rim.
//
// Board layout in world units (top to bottom):
//   HUD_H  paper labels: player, big "Bounce #N", round and P2 delay
//   RIM    plastic rim (the top wall)
//   arena  the field, in server world coordinates (origin at its top-left)
//   RIM    plastic rim (the bottom wall)
// The field's edge is the wall: a shell's center touches the wall when it is
// shellRadius from that edge, so the bounce marker lands against the rim.
//
// Performance: the surface, rim and props never change during a round, so
// they are painted once into an offscreen canvas and copied each frame.
// Per-frame work stays a few dozen path calls (Process Log A2).
(function () {
  'use strict';

  const HUD_H = 78;
  const RIM = 12;

  const PAINT = {
    P1: { body: '#2f6fe0', dark: '#1d4596', light: '#7fa8f0' },
    P2: { body: '#f07a1a', dark: '#a3500c', light: '#f8b073' },
    CPU: { body: '#8a8f98', dark: '#555a62', light: '#c4c8ce' },
  };
  const NAMES = { P1: 'Blue P1', P2: 'Orange P2', CPU: 'CPU' };
  const SURFACES = ['wood', 'tile', 'rug'];

  const C = {
    page: '#101317',
    paper: '#f4eedf',
    paperEdge: '#d9cfb6',
    ink: '#2a2420',
    inkSoft: '#6b6155',
    labelBg: '#000000',
    labelText: '#ffe14d',
    marker: '#ffe14d',
    track: '#2b2b2e',
    trackRidge: '#46464b',
    rim: '#e4dccb',
    rimDark: '#b9ad94',
  };

  function paint(id) {
    return PAINT[id] || PAINT.CPU;
  }

  // Deterministic random numbers, so both laptops draw an identical surface.
  function rng(seed) {
    let s = seed >>> 0;
    return function () {
      s = (s + 0x6d2b79f5) >>> 0;
      let t = s;
      t = Math.imul(t ^ (t >>> 15), t | 1);
      t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
      return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
    };
  }

  // ------------------------------------------------------------ surfaces
  // Each painter draws the field (0..w, 0..h) in world units. Detail that
  // sets the toy scale stays near the edges; the middle stays quiet so a
  // moving shell is easy to follow.

  function paintWood(g, w, h) {
    const r = rng(11);
    g.fillStyle = '#b8875a';
    g.fillRect(0, 0, w, h);
    const plank = 68;
    for (let y0 = 0, i = 0; y0 < h; y0 += plank, i++) {
      // Per-plank tone.
      g.fillStyle = r() < 0.5 ? 'rgba(255,236,210,' + (0.04 + r() * 0.06) + ')'
        : 'rgba(70,36,10,' + (0.04 + r() * 0.07) + ')';
      g.fillRect(0, y0, w, plank);
      // Grain: long, gently wavy lines.
      g.lineWidth = 1;
      for (let n = 0; n < 11; n++) {
        const yy = y0 + 4 + r() * (plank - 8);
        const amp = 0.6 + r() * 2.2;
        const freq = 0.004 + r() * 0.012;
        const ph = r() * 6.28;
        g.strokeStyle = 'rgba(80,44,16,' + (0.07 + r() * 0.1) + ')';
        g.beginPath();
        for (let x = 0; x <= w; x += 12) {
          const y = yy + amp * Math.sin(x * freq + ph);
          if (x === 0) g.moveTo(x, y); else g.lineTo(x, y);
        }
        g.stroke();
      }
      // Seam to the next plank, and a staggered butt joint.
      g.strokeStyle = 'rgba(52,28,10,0.5)';
      g.lineWidth = 2;
      g.beginPath();
      g.moveTo(0, y0 + plank); g.lineTo(w, y0 + plank);
      const jx = ((i * 0.37 + 0.15) % 1) * w;
      g.moveTo(jx, y0); g.lineTo(jx, y0 + plank);
      g.stroke();
    }
    // Knot near a corner.
    g.strokeStyle = 'rgba(70,36,12,0.35)';
    g.lineWidth = 1.5;
    for (let n = 0; n < 4; n++) {
      g.beginPath();
      g.ellipse(w * 0.1, h * 0.17, 7 + n * 5, 3 + n * 2.4, 0.1, 0, Math.PI * 2);
      g.stroke();
    }
    // Worn patch of finish, away from the middle.
    const grad = g.createRadialGradient(w * 0.84, h * 0.8, 6, w * 0.84, h * 0.8, 120);
    grad.addColorStop(0, 'rgba(255,238,205,0.28)');
    grad.addColorStop(1, 'rgba(255,238,205,0)');
    g.fillStyle = grad;
    g.beginPath();
    g.ellipse(w * 0.84, h * 0.8, 130, 80, -0.3, 0, Math.PI * 2);
    g.fill();
  }

  function paintTile(g, w, h) {
    const r = rng(23);
    const size = 90;
    const grout = 3;
    g.fillStyle = '#9d968a';
    g.fillRect(0, 0, w, h);
    const cols = Math.ceil(w / size) + 1;
    const x0 = (w - (cols - 1) * size) / 2 - size / 2; // symmetric partial tiles at the sides
    for (let row = 0; row * size < h; row++) {
      for (let col = 0; col < cols; col++) {
        const x = x0 + col * size;
        const y = row * size;
        const tone = 212 + Math.round((r() - 0.5) * 10);
        g.fillStyle = 'rgb(' + tone + ',' + (tone - 5) + ',' + (tone - 18) + ')';
        g.fillRect(x + grout / 2, y + grout / 2, size - grout, size - grout);
        // Faint speckle.
        g.fillStyle = 'rgba(90,80,65,0.09)';
        for (let n = 0; n < 26; n++) g.fillRect(x + 4 + r() * (size - 8), y + 4 + r() * (size - 8), 1.6, 1.6);
        // Soft highlight along each tile's top edge.
        g.fillStyle = 'rgba(255,255,255,0.10)';
        g.fillRect(x + grout / 2, y + grout / 2, size - grout, 3);
      }
    }
    // A chipped corner near the bottom-left.
    g.fillStyle = '#a89f90';
    g.beginPath();
    const cx = x0 + 2 * size - grout / 2;
    const cy = 5 * size - grout / 2;
    g.moveTo(cx, cy); g.lineTo(cx - 12, cy); g.lineTo(cx, cy - 9);
    g.closePath();
    g.fill();
  }

  function paintRug(g, w, h) {
    const r = rng(37);
    g.fillStyle = '#7a3a33';
    g.fillRect(0, 0, w, h);
    // Woven loops: small arcs in rows, slightly irregular.
    const step = 6;
    g.lineWidth = 1.2;
    for (let y = 3, row = 0; y < h; y += step, row++) {
      g.strokeStyle = row % 2 === 0 ? 'rgba(255,215,190,0.07)' : 'rgba(30,8,6,0.10)';
      g.beginPath();
      for (let x = 3 + (row % 2) * 3; x < w; x += step) {
        const jx = (r() - 0.5) * 0.8;
        g.moveTo(x - 2.4 + jx, y + 1);
        g.arc(x + jx, y + 1, 2.4, Math.PI, 0);
      }
      g.stroke();
    }
    // Border band with a diamond pattern; the middle stays plain.
    const band = 30;
    g.fillStyle = 'rgba(25,40,48,0.45)';
    g.fillRect(0, 0, w, band);
    g.fillRect(0, h - band, w, band);
    g.fillRect(0, band, band, h - 2 * band);
    g.fillRect(w - band, band, band, h - 2 * band);
    g.fillStyle = 'rgba(232,196,120,0.35)';
    const diamond = (x, y) => {
      g.beginPath();
      g.moveTo(x, y - 7); g.lineTo(x + 7, y); g.lineTo(x, y + 7); g.lineTo(x - 7, y);
      g.closePath();
      g.fill();
    };
    for (let x = 30; x < w - 15; x += 30) { diamond(x, band / 2); diamond(x, h - band / 2); }
    for (let y = 60; y < h - 45; y += 30) { diamond(band / 2, y); diamond(w - band / 2, y); }
    // A few loose loops sitting up beside the border.
    g.strokeStyle = 'rgba(255,220,200,0.25)';
    g.lineWidth = 1.5;
    for (let n = 0; n < 6; n++) {
      g.beginPath();
      g.arc(w * 0.12 + n * 7, h - band - 10 - (n % 2) * 4, 3, Math.PI, 0);
      g.stroke();
    }
  }

  const PAINTERS = { wood: paintWood, tile: paintTile, rug: paintRug };

  // Solid prop: a painted toy block, edges exactly on its collision bounds.
  // Dark green so it stands apart from both wood and tile and from both tanks.
  function paintObstacle(g, o) {
    g.save();
    g.translate(o.x, o.y);
    g.rotate(o.rotation || 0);
    const L = o.length;
    const W = o.width;
    g.fillStyle = 'rgba(0,0,0,0.32)'; // short, tight shadow
    g.fillRect(-L / 2 + 4, -W / 2 + 5, L, W);
    g.fillStyle = '#2f5d43';
    g.fillRect(-L / 2, -W / 2, L, W);
    g.fillStyle = 'rgba(255,255,255,0.22)'; // molded highlight on the top edge
    g.fillRect(-L / 2, -W / 2, L, 3);
    g.strokeStyle = '#14281d';
    g.lineWidth = 2;
    g.strokeRect(-L / 2 + 1, -W / 2 + 1, L - 2, W - 2);
    g.restore();
  }

  function createRenderer(canvas) {
    const ctx = canvas.getContext('2d', { alpha: false });
    let k = 1; // world → backing-store pixels
    let worldW = 960 + 2 * RIM;
    let worldH = HUD_H + 540 + 2 * RIM;
    let staticLayer = null;
    let staticKey = '';

    // Fit the whole board inside availW × availH CSS pixels, keeping the aspect
    // ratio, and size the backing store for sharp text on camera.
    function layout(availW, availH, arena) {
      worldW = arena.width + 2 * RIM;
      worldH = HUD_H + arena.height + 2 * RIM;
      const cssW = Math.max(1, Math.floor(Math.min(availW, availH * worldW / worldH)));
      const cssH = Math.max(1, Math.floor(cssW * worldH / worldW));
      const dpr = window.devicePixelRatio || 1;
      const pw = Math.round(cssW * dpr);
      const ph = Math.round(cssH * dpr);
      if (canvas.width !== pw || canvas.height !== ph) {
        canvas.width = pw;
        canvas.height = ph;
      }
      k = canvas.width / worldW;
      return { cssW, cssH, fieldTop: (HUD_H + RIM) / worldH, fieldBottom: RIM / worldH };
    }

    function getStatic(scene) {
      const a = scene.arena;
      const obstacles = scene.obstacles || [];
      const key = [scene.surface, a.width, a.height, canvas.width, canvas.height, JSON.stringify(obstacles)].join('|');
      if (key === staticKey && staticLayer) return staticLayer;
      const off = document.createElement('canvas');
      off.width = canvas.width;
      off.height = canvas.height;
      const g = off.getContext('2d');
      g.fillStyle = C.page;
      g.fillRect(0, 0, off.width, off.height);
      g.setTransform(k, 0, 0, k, RIM * k, (HUD_H + RIM) * k);

      // Rim, slightly larger than the field.
      g.fillStyle = C.rim;
      g.fillRect(-RIM, -RIM, a.width + 2 * RIM, a.height + 2 * RIM);
      g.fillStyle = 'rgba(255,255,255,0.45)';
      g.fillRect(-RIM, -RIM, a.width + 2 * RIM, 3);
      g.fillStyle = C.rimDark;
      g.fillRect(-RIM, a.height + RIM - 3, a.width + 2 * RIM, 3);

      // Surface, clipped to the field.
      g.save();
      g.beginPath();
      g.rect(0, 0, a.width, a.height);
      g.clip();
      (PAINTERS[scene.surface] || paintWood)(g, a.width, a.height);
      // Inner shadow cast by the rim onto the surface.
      g.fillStyle = 'rgba(0,0,0,0.22)';
      g.fillRect(0, 0, a.width, 4);
      g.fillRect(0, 0, 4, a.height);
      for (const o of obstacles) paintObstacle(g, o);
      g.restore();

      // Crisp wall line exactly at the field edge.
      g.strokeStyle = 'rgba(40,30,20,0.55)';
      g.lineWidth = 2;
      g.strokeRect(-1, -1, a.width + 2, a.height + 2);

      staticLayer = off;
      staticKey = key;
      return off;
    }

    function draw(scene) {
      const a = scene.arena;
      ctx.setTransform(1, 0, 0, 1, 0, 0);
      ctx.drawImage(getStatic(scene), 0, 0);

      ctx.setTransform(k, 0, 0, k, RIM * k, (HUD_H + RIM) * k);
      const labels = scene.labels || {};
      for (const t of scene.tanks) drawTank(t, a.tankRadius, t.id === scene.you, labels[t.id] || t.id);
      for (const s of scene.shells) drawShell(s, a.shellRadius);
      for (const c of scene.cues) drawMarker(c, a);
      if (scene.fixture) drawFixtureBanner(a);

      ctx.setTransform(k, 0, 0, k, 0, 0);
      drawHud(scene);
    }

    // Overhead toy tank: two molded tracks, a painted hull, a short turret
    // and a projecting barrel so the heading reads at a glance.
    function drawTank(t, r, isYou, label) {
      const p = paint(t.id);
      const alive = t.alive !== false;
      const L = r * 2.1; // hull length along heading
      const Wd = r * 1.8; // overall width including tracks
      const trackW = r * 0.5;
      ctx.save();
      ctx.translate(t.x, t.y);
      ctx.globalAlpha = alive ? 1 : 0.55;

      ctx.save();
      ctx.rotate(t.heading || 0);

      // Tight contact shadow.
      ctx.fillStyle = 'rgba(0,0,0,0.32)';
      roundRect(-L / 2 + 3, -Wd / 2 + 4, L, Wd, 5);
      ctx.fill();

      // Tracks with tread ridges.
      for (const side of [-1, 1]) {
        const ty = side < 0 ? -Wd / 2 : Wd / 2 - trackW;
        ctx.fillStyle = C.track;
        roundRect(-L / 2, ty, L, trackW, 3);
        ctx.fill();
        ctx.strokeStyle = C.trackRidge;
        ctx.lineWidth = 1.4;
        ctx.beginPath();
        for (let x = -L / 2 + 3; x < L / 2 - 1; x += 4) {
          ctx.moveTo(x, ty + 1);
          ctx.lineTo(x, ty + trackW - 1);
        }
        ctx.stroke();
      }

      // Hull between the tracks.
      const hullW = Wd - 2 * trackW + 4;
      ctx.fillStyle = p.body;
      roundRect(-L / 2 + 2, -hullW / 2, L - 4, hullW, 4);
      ctx.fill();
      ctx.strokeStyle = p.dark;
      ctx.lineWidth = 1.5;
      ctx.stroke();
      ctx.fillStyle = 'rgba(255,255,255,0.18)'; // molded highlight
      ctx.fillRect(-L / 2 + 4, -hullW / 2 + 2, L - 8, 3);

      // Barrel, then turret over its base.
      ctx.fillStyle = p.dark;
      ctx.fillRect(0, -3.5, r * 1.75, 7);
      ctx.fillStyle = p.body;
      ctx.fillRect(r * 0.2, -2.2, r * 1.5, 4.4);
      ctx.fillStyle = p.dark;
      ctx.fillRect(r * 1.6, -4, 4, 8); // muzzle ring
      ctx.beginPath();
      ctx.arc(0, 0, r * 0.55, 0, Math.PI * 2);
      ctx.fillStyle = p.body;
      ctx.fill();
      ctx.lineWidth = 2;
      ctx.strokeStyle = p.dark;
      ctx.stroke();
      ctx.beginPath();
      ctx.arc(-2, -2, r * 0.2, 0, Math.PI * 2);
      ctx.fillStyle = p.light;
      ctx.fill();
      ctx.restore();

      if (!alive) {
        ctx.globalAlpha = 1;
        ctx.strokeStyle = '#ffffff';
        ctx.lineWidth = 4;
        ctx.beginPath();
        ctx.moveTo(-r * 0.8, -r * 0.8); ctx.lineTo(r * 0.8, r * 0.8);
        ctx.moveTo(r * 0.8, -r * 0.8); ctx.lineTo(-r * 0.8, r * 0.8);
        ctx.stroke();
      }

      // Label chip under the tracks (screen-aligned, never rotated).
      ctx.globalAlpha = 1;
      const text = label + (isYou ? ' (you)' : '');
      ctx.font = 'bold 13px system-ui, sans-serif';
      const tw = ctx.measureText(text).width + 10;
      const ly = r + 8;
      ctx.fillStyle = isYou ? p.body : C.paper;
      roundRect(-tw / 2, ly, tw, 17, 4);
      ctx.fill();
      ctx.fillStyle = isYou ? '#ffffff' : C.ink;
      ctx.textAlign = 'center';
      ctx.textBaseline = 'middle';
      ctx.fillText(text, 0, ly + 9);
      ctx.restore();
    }

    function drawShell(s, r) {
      const p = paint(s.owner);
      ctx.fillStyle = 'rgba(0,0,0,0.3)';
      ctx.beginPath(); ctx.arc(s.x + 1.5, s.y + 2, r, 0, Math.PI * 2); ctx.fill();
      ctx.fillStyle = p.body;
      ctx.strokeStyle = '#ffffff'; // light outline: visible on grain, grout or wool
      ctx.lineWidth = 1.8;
      ctx.beginPath(); ctx.arc(s.x, s.y, r, 0, Math.PI * 2); ctx.fill(); ctx.stroke();
      ctx.fillStyle = 'rgba(255,255,255,0.7)';
      ctx.beginPath(); ctx.arc(s.x - r * 0.35, s.y - r * 0.35, r * 0.3, 0, Math.PI * 2); ctx.fill();
    }

    // cue: { bounceId, x, y, alpha (0..1), grow (0..1) }
    function drawMarker(c, a) {
      if (c.alpha <= 0) return;
      ctx.save();
      ctx.globalAlpha = c.alpha;
      if (c.grow < 0.25) {
        // Brief contact flash.
        ctx.fillStyle = 'rgba(255,248,200,' + (0.75 * (1 - c.grow / 0.25)) + ')';
        ctx.beginPath(); ctx.arc(c.x, c.y, 16, 0, Math.PI * 2); ctx.fill();
      }
      const ring = 12 + 14 * c.grow;
      ctx.strokeStyle = '#000000';
      ctx.lineWidth = 6;
      ctx.beginPath(); ctx.arc(c.x, c.y, ring, 0, Math.PI * 2); ctx.stroke();
      ctx.strokeStyle = C.marker;
      ctx.lineWidth = 3.5;
      ctx.beginPath(); ctx.arc(c.x, c.y, ring, 0, Math.PI * 2); ctx.stroke();

      // Small "#id" tag, kept inside the field on the side away from the wall.
      const rightHalf = c.x > a.width / 2;
      const tx = c.x + (rightHalf ? -ring - 6 : ring + 6);
      const ty = Math.min(Math.max(c.y, 14), a.height - 14);
      ctx.font = 'bold 18px system-ui, sans-serif';
      ctx.textBaseline = 'middle';
      ctx.textAlign = rightHalf ? 'right' : 'left';
      ctx.lineWidth = 4;
      ctx.strokeStyle = '#000000';
      ctx.strokeText('#' + c.bounceId, tx, ty);
      ctx.fillStyle = C.marker;
      ctx.fillText('#' + c.bounceId, tx, ty);
      ctx.restore();
    }

    // Paper labels above the field. Fixed positions so the camera always finds them.
    function drawHud(scene) {
      const h = scene.hud;
      const top = 6;
      const tagH = HUD_H - 14;

      // Left tag: whose screen this is.
      paperTag(6, top, 300, tagH);
      ctx.textAlign = 'left';
      ctx.textBaseline = 'middle';
      ctx.font = 'bold 25px system-ui, sans-serif';
      ctx.fillStyle = h.nameColor || C.ink;
      ctx.fillText(h.name, 18, top + tagH * 0.36);
      ctx.font = '600 15px system-ui, sans-serif';
      ctx.fillStyle = C.inkSoft;
      ctx.fillText(h.status, 18, top + tagH * 0.76);

      // Right tag: round and the P2 delay latched for it.
      paperTag(worldW - 306, top, 300, tagH);
      ctx.textAlign = 'right';
      ctx.font = 'bold 22px system-ui, sans-serif';
      ctx.fillStyle = C.ink;
      ctx.fillText(h.right1, worldW - 18, top + tagH * 0.32);
      ctx.fillText(h.right2, worldW - 18, top + tagH * 0.74);

      // Center: the camera label. High contrast; stays until the next bounce.
      const label = scene.latestBounceId == null ? 'Bounce —' : 'Bounce #' + scene.latestBounceId;
      ctx.font = 'bold 46px system-ui, sans-serif';
      ctx.textAlign = 'center';
      const w = Math.max(250, ctx.measureText(label).width + 36);
      const cx = worldW / 2;
      ctx.fillStyle = C.labelBg;
      ctx.fillRect(cx - w / 2, top, w, tagH);
      ctx.strokeStyle = C.labelText;
      ctx.lineWidth = 2;
      ctx.strokeRect(cx - w / 2 + 1, top + 1, w - 2, tagH - 2);
      ctx.fillStyle = C.labelText;
      ctx.fillText(label, cx, top + tagH / 2 + 2);
    }

    function paperTag(x, y, w, h) {
      ctx.fillStyle = 'rgba(0,0,0,0.35)';
      ctx.fillRect(x + 3, y + 4, w, h);
      ctx.fillStyle = C.paper;
      ctx.fillRect(x, y, w, h);
      ctx.strokeStyle = C.paperEdge;
      ctx.lineWidth = 1;
      ctx.strokeRect(x + 0.5, y + 0.5, w - 1, h - 1);
    }

    // So fixture footage can never be mistaken for a real run.
    function drawFixtureBanner(a) {
      ctx.save();
      ctx.font = 'bold 15px system-ui, sans-serif';
      ctx.textAlign = 'center';
      ctx.textBaseline = 'bottom';
      ctx.lineWidth = 3;
      ctx.strokeStyle = 'rgba(0,0,0,0.7)';
      ctx.strokeText('OFFLINE FIXTURE (not a real run)', a.width / 2, a.height - 6);
      ctx.fillStyle = '#ff5c75';
      ctx.fillText('OFFLINE FIXTURE (not a real run)', a.width / 2, a.height - 6);
      ctx.restore();
    }

    function roundRect(x, y, w, h, rad) {
      ctx.beginPath();
      ctx.moveTo(x + rad, y);
      ctx.arcTo(x + w, y, x + w, y + h, rad);
      ctx.arcTo(x + w, y + h, x, y + h, rad);
      ctx.arcTo(x, y + h, x, y, rad);
      ctx.arcTo(x, y, x + w, y, rad);
      ctx.closePath();
    }

    return { layout, draw };
  }

  window.BankshotRender = { createRenderer, PAINT, NAMES, SURFACES, HUD_H, RIM };
})();

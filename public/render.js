// render.js: canvas drawing for Bankshot (Holden).
//
// Pure drawing. It reads a "scene" object built by client.js and never touches
// the network or game state, so what's on screen is exactly what client.js
// says it drew (client.js sends bounceDrawn based on that).
//
// Look: two toy tanks set down on a real surface (wooden table or tiled
// floor), seen from overhead, inside a molded plastic rim.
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
  };
  const NEUTRAL = { body: '#8a8f98', dark: '#555a62', light: '#c4c8ce' }; // unknown owner
  const NAMES = { P1: 'Blue P1', P2: 'Orange P2' };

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
    return PAINT[id] || NEUTRAL;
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

  const PAINTERS = { wood: paintWood, tile: paintTile };

  // ------------------------------------------------------------ props
  // Themed props (Holden, Dec 2): household and toy-box things the toy tanks
  // bounce shells off. Each fills exactly its collision box, so a bounce
  // marker lands on the visible edge. Colors, letters and pips come from the
  // prop's position, so both screens draw the same prop the same way.

  function propHash(o) {
    const h = Math.imul(Math.round(o.x) * 73856093 ^ Math.round(o.y) * 19349663, 2654435761) >>> 0;
    return h / 4294967296;
  }

  function rrect(g, x, y, w, h, r) {
    g.beginPath();
    g.moveTo(x + r, y);
    g.arcTo(x + w, y, x + w, y + h, r);
    g.arcTo(x + w, y + h, x, y + h, r);
    g.arcTo(x, y + h, x, y, r);
    g.arcTo(x, y, x + w, y, r);
    g.closePath();
  }

  function pips(g, n, cx, cy, s, color) {
    const at = {
      1: [[0, 0]], 2: [[-1, -1], [1, 1]], 3: [[-1, -1], [0, 0], [1, 1]],
      4: [[-1, -1], [1, -1], [-1, 1], [1, 1]], 5: [[-1, -1], [1, -1], [0, 0], [-1, 1], [1, 1]],
      6: [[-1, -1], [1, -1], [-1, 0], [1, 0], [-1, 1], [1, 1]],
    }[n];
    g.fillStyle = color;
    for (const [px, py] of at) {
      g.beginPath();
      g.arc(cx + px * s, cy + py * s, Math.max(1.6, s * 0.38), 0, Math.PI * 2);
      g.fill();
    }
  }

  // Draws prop kinds in a local frame where the long side runs along x.
  const PROP_PAINTERS = {
    pencil(g, L, W) {
      const tip = Math.min(W * 1.6, L * 0.18);
      g.fillStyle = '#f2c230'; // painted body
      g.fillRect(-L / 2 + W * 0.9, -W / 2, L - tip - W * 0.9, W);
      g.fillStyle = 'rgba(0,0,0,0.12)';
      g.fillRect(-L / 2 + W * 0.9, W / 6, L - tip - W * 0.9, W / 3);
      g.fillStyle = '#c9cdd2'; // ferrule
      g.fillRect(-L / 2 + W * 0.55, -W / 2, W * 0.4, W);
      g.fillStyle = '#ef8fa5'; // eraser end
      rrect(g, -L / 2, -W / 2, W * 0.6, W, 2);
      g.fill();
      g.fillStyle = '#e8c79a'; // sharpened wood
      g.beginPath();
      g.moveTo(L / 2 - tip, -W / 2); g.lineTo(L / 2, 0); g.lineTo(L / 2 - tip, W / 2);
      g.closePath();
      g.fill();
      g.fillStyle = '#3b3b3b'; // graphite point
      g.beginPath();
      g.moveTo(L / 2 - tip * 0.35, -W * 0.18); g.lineTo(L / 2, 0); g.lineTo(L / 2 - tip * 0.35, W * 0.18);
      g.closePath();
      g.fill();
    },
    eraser(g, L, W) {
      g.fillStyle = '#f29bb0';
      rrect(g, -L / 2, -W / 2, L, W, 5);
      g.fill();
      g.fillStyle = '#3d74c9'; // sleeve
      g.fillRect(-L / 2 + L * 0.42, -W / 2, L * 0.58, W);
      g.fillStyle = 'rgba(255,255,255,0.35)';
      g.fillRect(-L / 2 + 3, -W / 2 + 2, L - 6, 3);
    },
    book(g, L, W, h) {
      const covers = ['#8e2b2b', '#2b4f8e', '#2f6b3c', '#6b4a8e', '#a86a1f'];
      g.fillStyle = '#efe7d3'; // page edges
      g.fillRect(-L / 2 + 4, -W / 2 + 3, L - 6, W - 4);
      g.fillStyle = covers[Math.floor(h * covers.length)];
      rrect(g, -L / 2, -W / 2, L - 4, W - 3, 3);
      g.fill();
      g.fillStyle = 'rgba(0,0,0,0.25)'; // spine
      g.fillRect(-L / 2, -W / 2, 8, W - 3);
      g.strokeStyle = 'rgba(255,230,160,0.7)'; // title band
      g.lineWidth = 2;
      g.strokeRect(-L / 2 + 18, -W / 2 + W * 0.3, L * 0.5, W * 0.22);
    },
    dice(g, L, W, h) {
      g.fillStyle = '#fbfaf5';
      rrect(g, -L / 2, -W / 2, L, W, 7);
      g.fill();
      g.strokeStyle = '#b9b4a6';
      g.lineWidth = 1.5;
      g.stroke();
      pips(g, 1 + Math.floor(h * 6), 0, 0, Math.min(L, W) * 0.24, '#222');
    },
    domino(g, L, W, h) {
      g.fillStyle = '#f7f3e8';
      rrect(g, -L / 2, -W / 2, L, W, 5);
      g.fill();
      g.strokeStyle = '#a49e8d';
      g.lineWidth = 1.5;
      g.stroke();
      g.strokeStyle = '#555';
      g.lineWidth = 2;
      g.beginPath(); g.moveTo(0, -W / 2 + 4); g.lineTo(0, W / 2 - 4); g.stroke();
      const s = W * 0.22;
      pips(g, 1 + Math.floor(h * 6), -L / 4, 0, s, '#222');
      pips(g, 1 + Math.floor(h * 36) % 6, L / 4, 0, s, '#222');
    },
    lego(g, L, W, h) {
      const colors = ['#d6322b', '#2c6bd6', '#f2c230', '#2f9e4a', '#f0f0f0'];
      const c = colors[Math.floor(h * colors.length)];
      g.fillStyle = c;
      rrect(g, -L / 2, -W / 2, L, W, 3);
      g.fill();
      g.strokeStyle = 'rgba(0,0,0,0.35)';
      g.lineWidth = 1.5;
      g.stroke();
      const nx = Math.max(1, Math.round(L / (W / 2))); // studs
      const ny = 2;
      const sx = L / nx;
      const sy = W / ny;
      for (let i = 0; i < nx; i++) {
        for (let j = 0; j < ny; j++) {
          const cx = -L / 2 + sx * (i + 0.5);
          const cy = -W / 2 + sy * (j + 0.5);
          g.fillStyle = 'rgba(0,0,0,0.25)';
          g.beginPath(); g.arc(cx + 1, cy + 1.5, Math.min(sx, sy) * 0.3, 0, Math.PI * 2); g.fill();
          g.fillStyle = c;
          g.beginPath(); g.arc(cx, cy, Math.min(sx, sy) * 0.3, 0, Math.PI * 2); g.fill();
          g.fillStyle = 'rgba(255,255,255,0.35)';
          g.beginPath(); g.arc(cx - 1.5, cy - 1.5, Math.min(sx, sy) * 0.1, 0, Math.PI * 2); g.fill();
        }
      }
    },
    block(g, L, W, h) {
      const colors = ['#d6322b', '#2c6bd6', '#2f9e4a', '#e08a1e'];
      g.fillStyle = '#e9cf9c'; // wood
      g.fillRect(-L / 2, -W / 2, L, W);
      g.strokeStyle = colors[Math.floor(h * colors.length)];
      g.lineWidth = 4;
      g.strokeRect(-L / 2 + 5, -W / 2 + 5, L - 10, W - 10);
      g.fillStyle = colors[Math.floor(h * 97) % colors.length];
      g.font = 'bold ' + Math.round(Math.min(L, W) * 0.55) + 'px Georgia, serif';
      g.textAlign = 'center';
      g.textBaseline = 'middle';
      g.fillText('ABCDEFGHJKMNPRSTWXYZ'[Math.floor(h * 20)], 0, 2);
    },
    crayon(g, L, W, h) {
      const colors = ['#d6322b', '#2c6bd6', '#2f9e4a', '#7a3fc2', '#e08a1e'];
      const c = colors[Math.floor(h * colors.length)];
      const tip = Math.min(W * 1.4, L * 0.16);
      g.fillStyle = c;
      rrect(g, -L / 2, -W / 2, L - tip, W, 3);
      g.fill();
      g.fillStyle = 'rgba(255,255,255,0.85)'; // paper wrapper
      g.fillRect(-L / 2 + L * 0.18, -W / 2, L * 0.5, W);
      g.fillStyle = c;
      g.fillRect(-L / 2 + L * 0.3, -W / 2 + 2, L * 0.26, W - 4);
      g.beginPath(); // waxy tip
      g.moveTo(L / 2 - tip, -W / 2 + 2); g.lineTo(L / 2, -W * 0.1); g.lineTo(L / 2, W * 0.1); g.lineTo(L / 2 - tip, W / 2 - 2);
      g.closePath();
      g.fill();
    },
  };

  // Solid prop, edges exactly on its collision bounds.
  function paintObstacle(g, o) {
    g.save();
    g.translate(o.x, o.y);
    g.rotate(o.rotation || 0);
    const L = o.length;
    const W = o.width;
    g.fillStyle = 'rgba(0,0,0,0.32)'; // short, tight shadow
    g.fillRect(-L / 2 + 4, -W / 2 + 5, L, W);
    const painter = PROP_PAINTERS[o.kind];
    if (painter) {
      if (W > L) { // draw the long side along x, then it's the same art
        g.rotate(Math.PI / 2);
        painter(g, W, L, propHash(o));
      } else {
        painter(g, L, W, propHash(o));
      }
    } else { // a plain painted block
      g.fillStyle = '#2f5d43';
      g.fillRect(-L / 2, -W / 2, L, W);
      g.fillStyle = 'rgba(255,255,255,0.22)';
      g.fillRect(-L / 2, -W / 2, L, 3);
      g.strokeStyle = '#14281d';
      g.lineWidth = 2;
      g.strokeRect(-L / 2 + 1, -W / 2 + 1, L - 2, W - 2);
    }
    g.restore();
  }

  // A small heart centered at (x, y), about 2s wide.
  function drawHeart(g, x, y, s, color) {
    g.save();
    g.fillStyle = color;
    g.strokeStyle = 'rgba(0,0,0,0.55)';
    g.lineWidth = 1;
    g.beginPath();
    g.moveTo(x, y + s);
    g.bezierCurveTo(x - s * 1.6, y - s * 0.1, x - s * 0.9, y - s * 1.4, x, y - s * 0.45);
    g.bezierCurveTo(x + s * 0.9, y - s * 1.4, x + s * 1.6, y - s * 0.1, x, y + s);
    g.closePath();
    g.fill();
    g.stroke();
    g.restore();
  }

  // ------------------------------------------------------------ power-ups
  const POWER_NAMES = {
    spray: 'Spray', missile: 'Missile', mega: 'Mega tank',
    gauntlet: 'Gauntlet', speed: 'Speed boost', wall: 'Wall trap',
    nuke: 'NUKE', laser: 'Laser', freeze: 'Freeze ray', mine: 'Mine',
  };
  const POWER_COLORS = {
    spray: '#2c9bd6', missile: '#d6322b', mega: '#7a3fc2',
    gauntlet: '#c99a1e', speed: '#2f9e4a', wall: '#a0522d',
    nuke: '#1f1f1f', laser: '#e8245c', freeze: '#5ec8f2', mine: '#556b2f',
  };

  // A round toy token with a symbol for kind, centered at (x, y), radius r.
  function drawPowerIcon(g, kind, x, y, r) {
    g.save();
    g.translate(x, y);
    g.fillStyle = 'rgba(0,0,0,0.3)';
    g.beginPath(); g.arc(1.5, 2.5, r, 0, Math.PI * 2); g.fill();
    g.fillStyle = POWER_COLORS[kind] || '#777';
    g.beginPath(); g.arc(0, 0, r, 0, Math.PI * 2); g.fill();
    g.strokeStyle = '#ffffff';
    g.lineWidth = Math.max(1.5, r * 0.14);
    g.stroke();
    const s = r * 0.55;
    g.fillStyle = '#ffffff';
    g.strokeStyle = '#ffffff';
    g.lineCap = 'round';
    g.lineJoin = 'round';
    g.lineWidth = Math.max(1.5, r * 0.13);
    switch (kind) {
      case 'spray':
        for (const a of [-0.45, 0, 0.45]) {
          g.beginPath(); g.moveTo(-s * 0.7, 0); g.lineTo(-s * 0.7 + Math.cos(a) * s * 1.4, Math.sin(a) * s * 1.4); g.stroke();
          g.beginPath(); g.arc(-s * 0.7 + Math.cos(a) * s * 1.55, Math.sin(a) * s * 1.55, r * 0.12, 0, Math.PI * 2); g.fill();
        }
        break;
      case 'missile':
        g.beginPath();
        g.moveTo(s, 0); g.lineTo(s * 0.3, -s * 0.38); g.lineTo(-s * 0.8, -s * 0.38);
        g.lineTo(-s, -s * 0.7); g.lineTo(-s, s * 0.7); g.lineTo(-s * 0.8, s * 0.38); g.lineTo(s * 0.3, s * 0.38);
        g.closePath();
        g.fill();
        break;
      case 'mega':
        g.beginPath();
        g.moveTo(0, -s); g.lineTo(s * 0.85, -s * 0.55); g.lineTo(s * 0.7, s * 0.35);
        g.lineTo(0, s); g.lineTo(-s * 0.7, s * 0.35); g.lineTo(-s * 0.85, -s * 0.55);
        g.closePath();
        g.fill();
        g.fillStyle = POWER_COLORS.mega;
        g.font = 'bold ' + Math.round(s) + 'px system-ui, sans-serif';
        g.textAlign = 'center';
        g.textBaseline = 'middle';
        g.fillText('2', 0, s * 0.05);
        break;
      case 'gauntlet': { // a golden glove with six gems
        g.fillStyle = '#ffe9a8';
        rrect(g, -s * 0.75, -s * 0.35, s * 1.5, s * 1.25, s * 0.3);
        g.fill();
        for (let i = 0; i < 4; i++) {
          rrect(g, -s * 0.75 + i * s * 0.39, -s * 1.0, s * 0.33, s * 0.75, s * 0.15);
          g.fill();
        }
        const gems = ['#e23b3b', '#3b6be2', '#e2c63b', '#3be26b', '#b33be2', '#e2873b'];
        gems.forEach((c, i) => {
          g.fillStyle = c;
          g.beginPath();
          const gx = i < 4 ? -s * 0.58 + i * s * 0.39 : (i === 4 ? 0 : s * 0.5);
          const gy = i < 4 ? -s * 0.75 : (i === 4 ? s * 0.25 : -s * 0.05);
          g.arc(gx, gy, s * 0.13, 0, Math.PI * 2);
          g.fill();
        });
        break;
      }
      case 'speed':
        g.beginPath();
        g.moveTo(s * 0.2, -s); g.lineTo(-s * 0.55, s * 0.1); g.lineTo(-s * 0.05, s * 0.1);
        g.lineTo(-s * 0.25, s); g.lineTo(s * 0.6, -s * 0.15); g.lineTo(s * 0.08, -s * 0.15);
        g.closePath();
        g.fill();
        break;
      case 'wall':
        g.lineWidth = Math.max(1, r * 0.09);
        g.strokeRect(-s, -s * 0.75, s * 2, s * 1.5);
        g.beginPath();
        g.moveTo(-s, -s * 0.25); g.lineTo(s, -s * 0.25);
        g.moveTo(-s, s * 0.25); g.lineTo(s, s * 0.25);
        g.moveTo(0, -s * 0.75); g.lineTo(0, -s * 0.25);
        g.moveTo(-s * 0.5, -s * 0.25); g.lineTo(-s * 0.5, s * 0.25);
        g.moveTo(s * 0.5, -s * 0.25); g.lineTo(s * 0.5, s * 0.25);
        g.moveTo(0, s * 0.25); g.lineTo(0, s * 0.75);
        g.stroke();
        break;
      case 'nuke': // radiation trefoil
        g.fillStyle = '#ffd400';
        for (let i = 0; i < 3; i++) {
          const a = -Math.PI / 2 + (i * 2 * Math.PI) / 3;
          g.beginPath(); g.moveTo(0, 0); g.arc(0, 0, s, a - 0.5, a + 0.5); g.closePath(); g.fill();
        }
        g.fillStyle = '#1f1f1f';
        g.beginPath(); g.arc(0, 0, s * 0.3, 0, Math.PI * 2); g.fill();
        g.fillStyle = '#ffd400';
        g.beginPath(); g.arc(0, 0, s * 0.18, 0, Math.PI * 2); g.fill();
        break;
      case 'laser': // a zigzag beam
        g.beginPath();
        g.moveTo(-s, s * 0.6); g.lineTo(-s * 0.2, -s * 0.6); g.lineTo(s * 0.3, s * 0.4); g.lineTo(s, -s * 0.6);
        g.stroke();
        g.beginPath(); g.arc(s, -s * 0.6, r * 0.13, 0, Math.PI * 2); g.fill();
        break;
      case 'freeze': // snowflake
        for (let i = 0; i < 3; i++) {
          const a = (i * Math.PI) / 3;
          g.beginPath(); g.moveTo(Math.cos(a) * s, Math.sin(a) * s); g.lineTo(-Math.cos(a) * s, -Math.sin(a) * s); g.stroke();
        }
        g.beginPath(); g.arc(0, 0, s * 0.25, 0, Math.PI * 2); g.fill();
        break;
      case 'mine':
        g.beginPath(); g.arc(0, s * 0.15, s * 0.6, 0, Math.PI * 2); g.fill();
        for (let i = 0; i < 6; i++) {
          const a = (i * Math.PI) / 3;
          g.beginPath(); g.moveTo(Math.cos(a) * s * 0.6, s * 0.15 + Math.sin(a) * s * 0.6);
          g.lineTo(Math.cos(a) * s * 0.95, s * 0.15 + Math.sin(a) * s * 0.95); g.stroke();
        }
        g.fillStyle = '#ff3b30';
        g.beginPath(); g.arc(0, s * 0.15, s * 0.2, 0, Math.PI * 2); g.fill();
        break;
      default:
        g.font = 'bold ' + Math.round(r) + 'px system-ui, sans-serif';
        g.textAlign = 'center';
        g.textBaseline = 'middle';
        g.fillText('?', 0, 1);
    }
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

    // Screen shake from big explosions (world units).
    function shakeFor(fx, now) {
      let amp = 0;
      for (const f of fx || []) {
        if (f.kind === 'nukeblast' && f.age < 1200) amp = Math.max(amp, 12 * (1 - f.age / 1200));
        if (f.kind === 'tankboom' && f.age < 400) amp = Math.max(amp, 5 * (1 - f.age / 400));
        if (f.kind === 'explosion' && f.age < 250) amp = Math.max(amp, 3 * (1 - f.age / 250));
      }
      return amp ? [Math.sin(now / 17) * amp, Math.cos(now / 13) * amp] : [0, 0];
    }

    function draw(scene) {
      const a = scene.arena;
      const now = scene.now || 0;
      const [sx, sy] = shakeFor(scene.fx, now);
      ctx.setTransform(1, 0, 0, 1, 0, 0);
      ctx.fillStyle = C.page;
      ctx.fillRect(0, 0, canvas.width, canvas.height);
      ctx.drawImage(getStatic(scene), sx * k, sy * k);

      ctx.setTransform(k, 0, 0, k, (RIM + sx) * k, (HUD_H + RIM + sy) * k);
      for (const p of scene.pickups || []) drawPickup(p, now);
      for (const m of scene.mines || []) drawMine(m, now);
      drawWalls(scene.walls || []);
      for (const t of scene.tanks) drawTank(t, a.tankRadius, t.id === scene.you, now);
      for (const s of scene.shells) drawShell(s, a.shellRadius, now);
      for (const f of scene.fx || []) drawFx(f, a, now, scene.tanks);
      for (const c of scene.cues) drawMarker(c, a);
      if (scene.self) drawSelfHud(scene.self, a);
      if (scene.fixture) drawFixtureBanner(a);

      ctx.setTransform(k, 0, 0, k, 0, 0);
      drawHud(scene);
    }

    // A power-up token on the field, bobbing gently so it reads as a pickup.
    function drawPickup(p, now) {
      const bob = Math.sin(now / 300 + p.id) * 1.5;
      ctx.save();
      ctx.globalAlpha = 0.35;
      ctx.fillStyle = POWER_COLORS[p.kind] || '#777';
      ctx.beginPath(); ctx.arc(p.x, p.y, 20 + Math.sin(now / 200 + p.id) * 2, 0, Math.PI * 2); ctx.fill();
      ctx.restore();
      drawPowerIcon(ctx, p.kind, p.x, p.y + bob, 13);
    }

    // Wall power-up: toy brick walls around the trapped tank, with a small
    // turret at each corner aiming inward.
    function drawWalls(walls) {
      for (const w of walls) {
        const x0 = w.x - w.length / 2;
        const y0 = w.y - w.width / 2;
        ctx.fillStyle = 'rgba(0,0,0,0.3)';
        ctx.fillRect(x0 + 2, y0 + 3, w.length, w.width);
        ctx.fillStyle = '#b5452f';
        ctx.fillRect(x0, y0, w.length, w.width);
        ctx.strokeStyle = 'rgba(255,235,210,0.7)'; // mortar
        ctx.lineWidth = 1;
        ctx.beginPath();
        const horiz = w.length >= w.width;
        const run = horiz ? w.length : w.width;
        for (let d = 12; d < run; d += 12) {
          if (horiz) { ctx.moveTo(x0 + d, y0); ctx.lineTo(x0 + d, y0 + w.width); } else { ctx.moveTo(x0, y0 + d); ctx.lineTo(x0 + w.length, y0 + d); }
        }
        ctx.stroke();
        ctx.strokeStyle = '#6e2617';
        ctx.lineWidth = 1.5;
        ctx.strokeRect(x0 + 0.5, y0 + 0.5, w.length - 1, w.width - 1);
      }
      // The cage's turrets are drawn by its `cage` fx (they pop up, then spray).
    }

    // A dropped toy mine: blinks red once armed, faster as it waits.
    function drawMine(m, now) {
      ctx.save();
      ctx.translate(m.x, m.y);
      ctx.fillStyle = 'rgba(0,0,0,0.3)';
      ctx.beginPath(); ctx.arc(1.5, 2, 9, 0, Math.PI * 2); ctx.fill();
      ctx.fillStyle = '#556b2f';
      ctx.beginPath(); ctx.arc(0, 0, 9, 0, Math.PI * 2); ctx.fill();
      ctx.strokeStyle = '#2e3b19';
      ctx.lineWidth = 2;
      for (let i = 0; i < 6; i++) {
        const a = (i * Math.PI) / 3;
        ctx.beginPath(); ctx.moveTo(Math.cos(a) * 9, Math.sin(a) * 9); ctx.lineTo(Math.cos(a) * 12, Math.sin(a) * 12); ctx.stroke();
      }
      const on = m.armed && Math.floor(now / 250) % 2 === 0;
      ctx.fillStyle = on ? '#ff3b30' : '#6b1a15';
      ctx.beginPath(); ctx.arc(0, 0, 3.5, 0, Math.PI * 2); ctx.fill();
      if (on) {
        ctx.fillStyle = 'rgba(255,59,48,0.25)';
        ctx.beginPath(); ctx.arc(0, 0, 14, 0, Math.PI * 2); ctx.fill();
      }
      ctx.restore();
    }

    // A small toy turret at (x, y) aiming at angle a, scaled s (0..1 pop-up).
    function drawTurret(x, y, a, s, recoil) {
      ctx.save();
      ctx.translate(x, y);
      ctx.scale(s, s);
      ctx.fillStyle = 'rgba(0,0,0,0.3)';
      ctx.beginPath(); ctx.arc(2, 3, 10, 0, Math.PI * 2); ctx.fill();
      ctx.fillStyle = '#6b7079';
      ctx.beginPath(); ctx.arc(0, 0, 10, 0, Math.PI * 2); ctx.fill();
      ctx.strokeStyle = '#2a2d32';
      ctx.lineWidth = 2;
      ctx.stroke();
      ctx.rotate(a);
      ctx.fillStyle = '#3d4148';
      ctx.fillRect(4 - recoil, -3, 14, 6);
      ctx.fillStyle = '#ffcc00'; // warning stripe
      ctx.fillRect(-4, -4, 3, 8);
      ctx.restore();
    }

    function tankAt(tanks, id) {
      return (tanks || []).find((t) => t.id === id);
    }

    // One-off effects from `fx` messages. f.age is ms since it arrived.
    function drawFx(f, a, now, tanks) {
      const t = f.age;
      ctx.save();
      switch (f.kind) {
        case 'explosion': {
          if (t > 650) break;
          const u = t / 650;
          const r = 10 + (f.r || 70) * Math.min(1, u * 1.6);
          ctx.globalAlpha = 1 - u;
          const grad = ctx.createRadialGradient(f.x, f.y, 0, f.x, f.y, r);
          grad.addColorStop(0, 'rgba(255,240,170,0.95)');
          grad.addColorStop(0.5, 'rgba(255,140,40,0.8)');
          grad.addColorStop(1, 'rgba(200,40,20,0)');
          ctx.fillStyle = grad;
          ctx.beginPath(); ctx.arc(f.x, f.y, r, 0, Math.PI * 2); ctx.fill();
          ctx.strokeStyle = 'rgba(80,30,10,0.6)';
          ctx.lineWidth = 3;
          ctx.beginPath(); ctx.arc(f.x, f.y, r, 0, Math.PI * 2); ctx.stroke();
          break;
        }
        case 'snap': {
          if (t > 1100) break;
          const u = t / 1100;
          ctx.globalAlpha = 1 - u;
          for (let i = 0; i < 18; i++) {
            const a = i * 2.39996 + 0.5;
            const d = 6 + u * (30 + (i % 5) * 9);
            ctx.fillStyle = i % 3 === 0 ? '#c99a1e' : '#8a7b68';
            ctx.beginPath(); ctx.arc(f.x + Math.cos(a) * d, f.y + Math.sin(a) * d - u * 18, 2.6 - u * 1.5, 0, Math.PI * 2); ctx.fill();
          }
          break;
        }
        case 'hurt': // lost a heart and survived: red flash and "-1"
          if (t > 700) break;
          ctx.globalAlpha = 1 - t / 700;
          ctx.strokeStyle = '#e0334a';
          ctx.lineWidth = 4;
          ctx.beginPath(); ctx.arc(f.x, f.y, 24 + t / 30, 0, Math.PI * 2); ctx.stroke();
          ctx.font = 'bold 17px system-ui, sans-serif';
          ctx.textAlign = 'center';
          ctx.textBaseline = 'middle';
          ctx.lineWidth = 4;
          ctx.strokeStyle = '#000';
          ctx.strokeText('-1', f.x + 26, f.y - 26 - t / 35);
          ctx.fillStyle = '#ff5c70';
          ctx.fillText('-1', f.x + 26, f.y - 26 - t / 35);
          break;
        case 'pickup':
          if (t > 500) break;
          ctx.globalAlpha = 1 - t / 500;
          ctx.strokeStyle = POWER_COLORS[f.power] || '#fff';
          ctx.lineWidth = 3;
          ctx.beginPath(); ctx.arc(f.x, f.y, 14 + t / 18, 0, Math.PI * 2); ctx.stroke();
          break;
        case 'cage': { // 4 turrets pop up on all sides, then spray the trapped tank
          const total = (f.dur || 2.5) * 1000;
          const pop = 500;
          if (t > total + 100) break;
          const half = (f.r || 42) + 16; // turrets sit just outside the walls
          const tk = tankAt(tanks, f.target);
          const tx = tk ? tk.x : f.x;
          const ty = tk ? tk.y : f.y;
          if (t < 300) { // flash as the walls slam down
            ctx.globalAlpha = 0.6 * (1 - t / 300);
            ctx.fillStyle = '#ffffff';
            ctx.fillRect(f.x - f.r, f.y - f.r, 2 * f.r, 2 * f.r);
            ctx.globalAlpha = 1;
          }
          const sides = [[0, -half], [half, 0], [0, half], [-half, 0]];
          sides.forEach(([ox, oy], i) => {
            const u = Math.min(1, Math.max(0, (t - i * 80) / (pop - 240)));
            const s = u < 1 ? 1.25 * Math.sin(u * Math.PI * 0.6) / Math.sin(Math.PI * 0.6) : 1; // overshoot pop
            const ang = Math.atan2(ty - (f.y + oy), tx - (f.x + ox));
            const firing = t > pop;
            const recoil = firing ? (Math.floor((t + i * 37) / 70) % 2) * 3 : 0;
            drawTurret(f.x + ox, f.y + oy, ang, Math.max(0.01, s), recoil);
            if (firing) {
              // Tracers streaming from the muzzle to the tank, plus a muzzle flash.
              const mx = f.x + ox + Math.cos(ang) * 18;
              const my = f.y + oy + Math.sin(ang) * 18;
              const dist = Math.hypot(tx - mx, ty - my);
              for (let b = 0; b < 3; b++) {
                const p = (((t - pop) / 140 + b / 3 + i * 0.13) % 1);
                const bx = mx + Math.cos(ang) * dist * p;
                const by = my + Math.sin(ang) * dist * p;
                ctx.strokeStyle = 'rgba(255,220,90,0.95)';
                ctx.lineWidth = 2.5;
                ctx.beginPath(); ctx.moveTo(bx, by); ctx.lineTo(bx - Math.cos(ang) * 8, by - Math.sin(ang) * 8); ctx.stroke();
              }
              if (Math.floor((t + i * 37) / 70) % 2 === 0) {
                ctx.fillStyle = 'rgba(255,200,60,0.9)';
                ctx.beginPath(); ctx.arc(mx, my, 5, 0, Math.PI * 2); ctx.fill();
              }
              // Sparks on the hull.
              ctx.fillStyle = 'rgba(255,240,180,0.9)';
              for (let k2 = 0; k2 < 2; k2++) {
                const sa = ang + Math.PI + Math.sin(now / 37 + i * 3 + k2) * 1.2;
                ctx.beginPath(); ctx.arc(tx + Math.cos(sa) * 16, ty + Math.sin(sa) * 16, 1.8, 0, Math.PI * 2); ctx.fill();
              }
            }
          });
          break;
        }
        case 'tankboom': { // the caged tank blows up: fireball, ring, debris
          if (t > 1000) break;
          const u = t / 1000;
          ctx.globalAlpha = 1 - u;
          const r = 10 + 60 * Math.min(1, u * 2.2);
          const grad = ctx.createRadialGradient(f.x, f.y, 0, f.x, f.y, r);
          grad.addColorStop(0, 'rgba(255,255,220,1)');
          grad.addColorStop(0.4, 'rgba(255,150,40,0.95)');
          grad.addColorStop(1, 'rgba(120,20,10,0)');
          ctx.fillStyle = grad;
          ctx.beginPath(); ctx.arc(f.x, f.y, r, 0, Math.PI * 2); ctx.fill();
          ctx.strokeStyle = 'rgba(255,255,255,0.8)';
          ctx.lineWidth = 3;
          ctx.beginPath(); ctx.arc(f.x, f.y, 20 + 90 * u, 0, Math.PI * 2); ctx.stroke();
          ctx.fillStyle = '#3d4148';
          for (let i = 0; i < 10; i++) {
            const da = i * 0.63 + 0.3;
            const d = 10 + 110 * u * (0.6 + (i % 3) * 0.2);
            ctx.save();
            ctx.translate(f.x + Math.cos(da) * d, f.y + Math.sin(da) * d);
            ctx.rotate(u * 8 + i);
            ctx.fillRect(-3, -2, 6, 4);
            ctx.restore();
          }
          break;
        }
        case 'nuke': { // warning: siren-red arena and a countdown
          const total = (f.dur || 2) * 1000;
          if (t > total) break;
          const pulse = 0.18 + 0.14 * Math.sin(t / 90);
          ctx.fillStyle = 'rgba(255,0,0,' + pulse + ')';
          ctx.fillRect(0, 0, a.width, a.height);
          ctx.strokeStyle = 'rgba(255,40,40,' + (0.5 + pulse) + ')';
          ctx.lineWidth = 10;
          ctx.strokeRect(5, 5, a.width - 10, a.height - 10);
          const left = Math.ceil((total - t) / 1000);
          ctx.textAlign = 'center';
          ctx.textBaseline = 'middle';
          ctx.font = 'bold 54px system-ui, sans-serif';
          ctx.lineWidth = 6;
          ctx.strokeStyle = '#000';
          ctx.strokeText('☢ NUKE INCOMING ' + left, a.width / 2, a.height / 2);
          ctx.fillStyle = '#ffd400';
          ctx.fillText('☢ NUKE INCOMING ' + left, a.width / 2, a.height / 2);
          break;
        }
        case 'nukeblast': { // the whole arena explodes
          if (t > 1800) break;
          const u = t / 1800;
          if (t < 180) { // white-out
            ctx.fillStyle = 'rgba(255,255,255,' + (1 - t / 180 * 0.3) + ')';
            ctx.fillRect(0, 0, a.width, a.height);
            break;
          }
          const r = (f.r || 1100) * Math.min(1, u * 1.6);
          const grad = ctx.createRadialGradient(f.x, f.y, 0, f.x, f.y, r);
          grad.addColorStop(0, 'rgba(255,255,210,' + (1 - u) + ')');
          grad.addColorStop(0.35, 'rgba(255,170,40,' + (0.95 - u) + ')');
          grad.addColorStop(0.7, 'rgba(200,50,20,' + (0.8 - u * 0.8) + ')');
          grad.addColorStop(1, 'rgba(60,20,10,0)');
          ctx.fillStyle = grad;
          ctx.fillRect(0, 0, a.width, a.height);
          // Mushroom cloud rising from the middle.
          ctx.globalAlpha = Math.max(0, 1 - u * 1.1);
          ctx.fillStyle = '#7a5a48';
          ctx.fillRect(f.x - 18, f.y - 120 * u, 36, 120 * u + 10);
          ctx.fillStyle = '#9a6e55';
          ctx.beginPath(); ctx.ellipse(f.x, f.y - 120 * u, 40 + 90 * u, 25 + 45 * u, 0, 0, Math.PI * 2); ctx.fill();
          ctx.globalAlpha = 1;
          ctx.strokeStyle = 'rgba(255,255,255,' + (0.7 - u * 0.7) + ')';
          ctx.lineWidth = 6;
          ctx.beginPath(); ctx.arc(f.x, f.y, 60 + 700 * u, 0, Math.PI * 2); ctx.stroke();
          break;
        }
        case 'laser': { // glowing ricochet beam that fades
          if (t > 600 || !f.points) break;
          const u = t / 600;
          for (const [w2, col] of [[10, 'rgba(232,36,92,0.35)'], [4, 'rgba(255,90,140,0.9)'], [1.5, '#ffffff']]) {
            ctx.globalAlpha = 1 - u;
            ctx.strokeStyle = col;
            ctx.lineWidth = w2 * (1 + (1 - u) * 0.5);
            ctx.lineJoin = 'round';
            ctx.beginPath();
            f.points.forEach(([px, py], i) => (i ? ctx.lineTo(px, py) : ctx.moveTo(px, py)));
            ctx.stroke();
          }
          ctx.fillStyle = '#ffffff';
          for (const [px, py] of f.points.slice(1)) {
            ctx.beginPath(); ctx.arc(px, py, 5 * (1 - u), 0, Math.PI * 2); ctx.fill();
          }
          break;
        }
        case 'freeze': { // icy burst on the frozen tank
          if (t > 700) break;
          ctx.globalAlpha = 1 - t / 700;
          ctx.strokeStyle = '#bfefff';
          ctx.lineWidth = 2;
          for (let i = 0; i < 8; i++) {
            const da = (i * Math.PI) / 4;
            const d = 18 + t / 12;
            ctx.beginPath();
            ctx.moveTo(f.x + Math.cos(da) * 14, f.y + Math.sin(da) * 14);
            ctx.lineTo(f.x + Math.cos(da) * d, f.y + Math.sin(da) * d);
            ctx.stroke();
          }
          break;
        }
        case 'mine': // a little drop puff
          if (t > 400) break;
          ctx.globalAlpha = 1 - t / 400;
          ctx.strokeStyle = '#d8d0b0';
          ctx.lineWidth = 2;
          ctx.beginPath(); ctx.arc(f.x, f.y, 8 + t / 20, 0, Math.PI * 2); ctx.stroke();
          break;
        case 'use': { // the power-up's name floats up from its user
          if (t > 1200) break;
          if (f.power === 'spray' && t < 150) { // muzzle-flash fan
            const tk = tankAt(tanks, f.owner);
            if (tk) {
              ctx.fillStyle = 'rgba(255,210,80,' + (1 - t / 150) + ')';
              ctx.beginPath();
              ctx.moveTo(tk.x, tk.y);
              ctx.arc(tk.x, tk.y, 60, tk.heading - 0.4, tk.heading + 0.4);
              ctx.closePath();
              ctx.fill();
            }
          }
          if (f.power === 'mega' && t < 600) { // hearts burst outward
            for (let i = 0; i < 6; i++) {
              const da = (i * Math.PI) / 3;
              drawHeart(ctx, f.x + Math.cos(da) * (10 + t / 12), f.y + Math.sin(da) * (10 + t / 12), 5, 'rgba(224,51,74,' + (1 - t / 600) + ')');
            }
          }
          if (f.power === 'gauntlet' && t < 400) { // golden snap flash
            ctx.fillStyle = 'rgba(255,215,80,' + 0.5 * (1 - t / 400) + ')';
            ctx.fillRect(0, 0, a.width, a.height);
          }
          const name = POWER_NAMES[f.power] || f.power;
          ctx.globalAlpha = Math.min(1, 2 - t / 600);
          ctx.font = 'bold 18px system-ui, sans-serif';
          ctx.textAlign = 'center';
          ctx.textBaseline = 'middle';
          const y = f.y - 34 - t / 40;
          ctx.lineWidth = 4;
          ctx.strokeStyle = '#000';
          ctx.strokeText(name + '!', f.x, y);
          ctx.fillStyle = POWER_COLORS[f.power] || '#fff';
          ctx.fillText(name + '!', f.x, y);
          break;
        }
        default:
          break;
      }
      ctx.restore();
    }

    // Bottom-left of this player's own screen: a ring for the 3-shot burst
    // and its 2 s reload, and the held power-up with its E key.
    // self: { ammo, burst, reloadFrac (0..1 done, null when ready), reloadLeft, power, color }
    function drawSelfHud(s, a) {
      const cx = 38;
      const cy = a.height - 38;
      const R = 24;
      ctx.save();
      ctx.fillStyle = 'rgba(244,238,223,0.92)';
      ctx.beginPath(); ctx.arc(cx, cy, R + 7, 0, Math.PI * 2); ctx.fill();
      ctx.strokeStyle = C.paperEdge;
      ctx.lineWidth = 1.5;
      ctx.stroke();
      ctx.lineCap = 'round';
      if (s.reloadFrac != null) {
        ctx.strokeStyle = 'rgba(0,0,0,0.15)';
        ctx.lineWidth = 6;
        ctx.beginPath(); ctx.arc(cx, cy, R, 0, Math.PI * 2); ctx.stroke();
        ctx.strokeStyle = '#e06a1a';
        ctx.beginPath(); ctx.arc(cx, cy, R, -Math.PI / 2, -Math.PI / 2 + Math.PI * 2 * s.reloadFrac); ctx.stroke();
        ctx.fillStyle = C.ink;
        ctx.font = 'bold 15px system-ui, sans-serif';
        ctx.textAlign = 'center';
        ctx.textBaseline = 'middle';
        ctx.fillText(s.reloadLeft.toFixed(1), cx, cy + 1);
      } else {
        // One segment per shot left in the burst.
        const n = s.burst;
        for (let i = 0; i < n; i++) {
          const a0 = -Math.PI / 2 + (i * Math.PI * 2) / n + 0.18;
          const a1 = -Math.PI / 2 + ((i + 1) * Math.PI * 2) / n - 0.18;
          ctx.strokeStyle = i < s.ammo ? s.color : 'rgba(0,0,0,0.15)';
          ctx.lineWidth = 6;
          ctx.beginPath(); ctx.arc(cx, cy, R, a0, a1); ctx.stroke();
        }
        ctx.fillStyle = C.ink;
        ctx.font = 'bold 16px system-ui, sans-serif';
        ctx.textAlign = 'center';
        ctx.textBaseline = 'middle';
        ctx.fillText(String(s.ammo), cx, cy + 1);
      }
      if (s.hearts > 0) { // this player's hearts, just above the ring
        for (let i = 0; i < s.hearts; i++) drawHeart(ctx, cx - R + 4 + i * 13, cy - R - 16, 5, '#e0334a');
      }
      if (s.power) {
        const px = cx + R + 30;
        drawPowerIcon(ctx, s.power, px, cy, 16);
        ctx.fillStyle = 'rgba(244,238,223,0.92)';
        roundRect(px + 20, cy - 13, 22, 22, 4);
        ctx.fill();
        ctx.strokeStyle = C.paperEdge;
        ctx.stroke();
        ctx.fillStyle = C.ink;
        ctx.font = 'bold 14px ui-monospace, monospace';
        ctx.textAlign = 'center';
        ctx.textBaseline = 'middle';
        ctx.fillText('E', px + 31, cy - 1);
      }
      ctx.restore();
    }

    // Overhead toy tank: two molded tracks, a painted hull, a short turret
    // and a projecting barrel so the heading reads at a glance.
    function drawTank(t, r, isYou, now) {
      const p = paint(t.id);
      const alive = t.alive !== false;
      const L = r * 2.1; // hull length along heading
      const Wd = r * 1.8; // overall width including tracks
      const trackW = r * 0.5;
      ctx.save();
      ctx.translate(t.x, t.y);
      ctx.globalAlpha = alive ? 1 : 0.55;

      if (alive && t.boost > 0) { // speed boost: streaks behind the tank
        ctx.save();
        ctx.rotate(t.heading || 0);
        ctx.strokeStyle = 'rgba(47,158,74,0.55)';
        ctx.lineWidth = 2.5;
        ctx.lineCap = 'round';
        for (const dy of [-10, 0, 10]) {
          const off = ((now / 40) + dy) % 12;
          ctx.beginPath(); ctx.moveTo(-L / 2 - 6 - off, dy); ctx.lineTo(-L / 2 - 20 - off, dy); ctx.stroke();
        }
        ctx.restore();
      }
      if (alive && t.hearts > 3) { // mega tank: boosted health, shown as an armor ring
        ctx.strokeStyle = POWER_COLORS.mega;
        ctx.lineWidth = 3;
        ctx.setLineDash([6, 4]);
        ctx.lineDashOffset = -now / 60;
        ctx.beginPath(); ctx.arc(0, 0, r + 9, 0, Math.PI * 2); ctx.stroke();
        ctx.setLineDash([]);
      }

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

      if (alive && t.frozen > 0) { // freeze ray: encased in an ice block
        ctx.fillStyle = 'rgba(180,235,255,0.55)';
        ctx.strokeStyle = 'rgba(255,255,255,0.9)';
        ctx.lineWidth = 2;
        roundRect(-r - 6, -r - 6, 2 * r + 12, 2 * r + 12, 6);
        ctx.fill();
        ctx.stroke();
        ctx.strokeStyle = 'rgba(255,255,255,0.7)';
        ctx.beginPath(); ctx.moveTo(-r, -r + 6); ctx.lineTo(-r + 10, -r - 2); ctx.moveTo(r - 4, r - 12); ctx.lineTo(r + 2, r - 4); ctx.stroke();
      }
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
      const text = t.id + (isYou ? ' (you)' : '');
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
      if (alive && t.hearts > 0) { // hearts left, under the label (Holden, Dec 2)
        const n = t.hearts;
        const gap = 9;
        for (let i = 0; i < n; i++) drawHeart(ctx, -((n - 1) * gap) / 2 + i * gap, ly + 26, 4, '#e0334a');
      }
      ctx.restore();
    }

    function drawShell(s, r, now) {
      const p = paint(s.owner);
      if (s.missile) { // a toy rocket with a flame and a smoke trail
        const sp = Math.hypot(s.vx, s.vy) || 1;
        for (let i = 1; i <= 6; i++) {
          const d = i * 9;
          ctx.fillStyle = 'rgba(200,200,200,' + (0.35 - i * 0.05) + ')';
          ctx.beginPath();
          ctx.arc(s.x - (s.vx / sp) * d + Math.sin((now || 0) / 60 + i) * 1.5, s.y - (s.vy / sp) * d, 3 + i * 0.8, 0, Math.PI * 2);
          ctx.fill();
        }
        ctx.save();
        ctx.translate(s.x, s.y);
        ctx.rotate(Math.atan2(s.vy, s.vx));
        ctx.fillStyle = 'rgba(255,170,40,0.85)';
        ctx.beginPath(); ctx.moveTo(-9, -3); ctx.lineTo(-18 - Math.random() * 5, 0); ctx.lineTo(-9, 3); ctx.closePath(); ctx.fill();
        ctx.fillStyle = '#d6322b';
        ctx.beginPath(); ctx.moveTo(11, 0); ctx.lineTo(5, -4); ctx.lineTo(-9, -4); ctx.lineTo(-9, 4); ctx.lineTo(5, 4); ctx.closePath(); ctx.fill();
        ctx.fillStyle = p.body;
        ctx.fillRect(-9, -6, 5, 12); // fins in the owner's color
        ctx.strokeStyle = '#ffffff';
        ctx.lineWidth = 1.2;
        ctx.strokeRect(-9, -4, 14, 8);
        ctx.restore();
        return;
      }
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

  window.BankshotRender = { createRenderer, PAINT, NAMES, POWER_NAMES, HUD_H, RIM };
})();

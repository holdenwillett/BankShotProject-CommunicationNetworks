// render.js: canvas drawing for Bankshot (Holden).
//
// Pure drawing. It reads a "scene" object built by client.js and never touches
// the network or game state, so what's on screen is exactly what client.js
// says it drew (client.js sends bounceDrawn based on that).
//
// The canvas world is the arena plus a HUD band on top:
//   y in [-HUD_H, 0)        HUD: player, big "Bounce #N" label, round, P2 delay
//   y in [0, arena.height]  arena, in server world coordinates
// The band keeps the camera-facing labels from ever covering a tank or shell.
(function () {
  'use strict';

  const HUD_H = 76;

  const COLORS = {
    page: '#0d1014',
    floor: '#1a1f27',
    grid: '#222a34',
    wall: '#d6dde5',
    P1: '#3b82f6', // blue
    P2: '#f97316', // orange
    unknown: '#9ca3af',
    marker: '#ffe14d',
    labelBg: '#000000',
    labelText: '#ffe14d',
    text: '#e6edf3',
    dim: '#8b98a5',
  };

  const NAMES = { P1: 'Blue P1', P2: 'Orange P2' };

  function playerColor(id) {
    return COLORS[id] || COLORS.unknown;
  }

  function createRenderer(canvas) {
    const ctx = canvas.getContext('2d', { alpha: false });
    let lastAspect = '';

    // Match the backing store to the element's on-screen size × devicePixelRatio
    // so text stays sharp on camera. Returns world→pixel scale.
    function fit(arena) {
      const worldW = arena.width;
      const worldH = arena.height + HUD_H;
      const aspect = worldW + ' / ' + worldH;
      if (aspect !== lastAspect) {
        canvas.style.aspectRatio = aspect;
        lastAspect = aspect;
      }
      const dpr = window.devicePixelRatio || 1;
      const cssW = canvas.clientWidth || worldW;
      const w = Math.max(1, Math.round(cssW * dpr));
      const h = Math.max(1, Math.round((cssW * worldH / worldW) * dpr));
      if (canvas.width !== w || canvas.height !== h) {
        canvas.width = w;
        canvas.height = h;
      }
      return canvas.width / worldW;
    }

    function draw(scene) {
      const a = scene.arena;
      const k = fit(a);

      ctx.setTransform(1, 0, 0, 1, 0, 0);
      ctx.fillStyle = COLORS.page;
      ctx.fillRect(0, 0, canvas.width, canvas.height);

      // World transform: arena origin sits below the HUD band.
      ctx.setTransform(k, 0, 0, k, 0, HUD_H * k);

      drawArena(a);
      for (const t of scene.tanks) drawTank(t, a.tankRadius, t.id === scene.you);
      for (const s of scene.shells) drawShell(s, a.shellRadius);
      for (const c of scene.cues) drawMarker(c, a);
      if (scene.overlay) drawOverlay(scene.overlay, a);

      drawHud(scene, a);
      if (scene.fixture) drawFixtureBanner(a);
    }

    function drawArena(a) {
      ctx.fillStyle = COLORS.floor;
      ctx.fillRect(0, 0, a.width, a.height);

      ctx.strokeStyle = COLORS.grid;
      ctx.lineWidth = 1;
      ctx.beginPath();
      for (let x = 60; x < a.width; x += 60) { ctx.moveTo(x, 0); ctx.lineTo(x, a.height); }
      for (let y = 60; y < a.height; y += 60) { ctx.moveTo(0, y); ctx.lineTo(a.width, y); }
      ctx.stroke();

      // Walls are the arena edges. Stroke straddles the edge; the inner half is visible.
      ctx.strokeStyle = COLORS.wall;
      ctx.lineWidth = 6;
      ctx.strokeRect(0, 0, a.width, a.height);
    }

    function drawTank(t, r, isYou) {
      const color = playerColor(t.id);
      const alive = t.alive !== false;
      const heading = t.heading || 0;
      ctx.save();
      ctx.translate(t.x, t.y);
      ctx.globalAlpha = alive ? 1 : 0.45;

      if (isYou && alive) {
        ctx.strokeStyle = '#ffffff';
        ctx.lineWidth = 2;
        ctx.setLineDash([4, 4]);
        ctx.beginPath();
        ctx.arc(0, 0, r + 7, 0, Math.PI * 2);
        ctx.stroke();
        ctx.setLineDash([]);
      }

      // Barrel along heading.
      ctx.rotate(heading);
      ctx.lineCap = 'round';
      ctx.strokeStyle = '#0b0e12';
      ctx.lineWidth = 9;
      ctx.beginPath(); ctx.moveTo(0, 0); ctx.lineTo(r * 1.7, 0); ctx.stroke();
      ctx.strokeStyle = color;
      ctx.lineWidth = 5;
      ctx.beginPath(); ctx.moveTo(0, 0); ctx.lineTo(r * 1.7, 0); ctx.stroke();

      // Body.
      ctx.fillStyle = color;
      ctx.strokeStyle = '#0b0e12';
      ctx.lineWidth = 3;
      ctx.beginPath(); ctx.arc(0, 0, r, 0, Math.PI * 2); ctx.fill(); ctx.stroke();
      ctx.rotate(-heading);

      if (!alive) {
        ctx.globalAlpha = 1;
        ctx.strokeStyle = '#ffffff';
        ctx.lineWidth = 4;
        ctx.beginPath();
        ctx.moveTo(-r, -r); ctx.lineTo(r, r);
        ctx.moveTo(r, -r); ctx.lineTo(-r, r);
        ctx.stroke();
      }

      ctx.globalAlpha = 1;
      ctx.fillStyle = COLORS.text;
      ctx.font = 'bold 14px system-ui, sans-serif';
      ctx.textAlign = 'center';
      ctx.textBaseline = 'bottom';
      ctx.fillText(t.id + (isYou ? ' (you)' : ''), 0, -r - 9);
      ctx.restore();
    }

    function drawShell(s, r) {
      ctx.fillStyle = playerColor(s.owner);
      ctx.strokeStyle = '#ffffff';
      ctx.lineWidth = 1.5;
      ctx.beginPath(); ctx.arc(s.x, s.y, r, 0, Math.PI * 2); ctx.fill(); ctx.stroke();
    }

    // cue: { bounceId, x, y, alpha (0..1), grow (0..1) }
    function drawMarker(c, a) {
      if (c.alpha <= 0) return;
      ctx.save();
      ctx.globalAlpha = c.alpha;
      ctx.strokeStyle = COLORS.marker;
      ctx.lineWidth = 4;
      const ring = 12 + 14 * c.grow;
      ctx.beginPath(); ctx.arc(c.x, c.y, ring, 0, Math.PI * 2); ctx.stroke();
      ctx.lineWidth = 3;
      ctx.beginPath();
      ctx.moveTo(c.x - 8, c.y); ctx.lineTo(c.x + 8, c.y);
      ctx.moveTo(c.x, c.y - 8); ctx.lineTo(c.x, c.y + 8);
      ctx.stroke();

      // Small "#id" tag, kept inside the arena on the side away from the wall.
      const rightHalf = c.x > a.width / 2;
      const tx = c.x + (rightHalf ? -ring - 6 : ring + 6);
      const ty = Math.min(Math.max(c.y, 14), a.height - 14);
      ctx.font = 'bold 18px system-ui, sans-serif';
      ctx.textBaseline = 'middle';
      ctx.textAlign = rightHalf ? 'right' : 'left';
      ctx.lineWidth = 4;
      ctx.strokeStyle = '#000000';
      ctx.strokeText('#' + c.bounceId, tx, ty);
      ctx.fillStyle = COLORS.marker;
      ctx.fillText('#' + c.bounceId, tx, ty);
      ctx.restore();
    }

    function drawHud(scene, a) {
      ctx.save();
      ctx.fillStyle = COLORS.page;
      ctx.fillRect(0, -HUD_H, a.width, HUD_H - 4);
      const midY = -HUD_H / 2 - 2;

      // Left: seat and status.
      ctx.textBaseline = 'middle';
      ctx.textAlign = 'left';
      ctx.font = 'bold 26px system-ui, sans-serif';
      ctx.fillStyle = scene.you ? playerColor(scene.you) : COLORS.dim;
      ctx.fillText(scene.you ? (NAMES[scene.you] || scene.you) : 'No seat', 12, midY - 12);
      ctx.font = '16px system-ui, sans-serif';
      ctx.fillStyle = COLORS.dim;
      ctx.fillText(scene.hud.status, 12, midY + 16);

      // Right: round and the P2 delay latched for this round.
      ctx.textAlign = 'right';
      ctx.font = 'bold 22px system-ui, sans-serif';
      ctx.fillStyle = COLORS.text;
      ctx.fillText(scene.hud.roundText, a.width - 12, midY - 12);
      ctx.fillText(scene.hud.delayText, a.width - 12, midY + 14);

      // Center: the camera label. High contrast; stays until the next bounce.
      const label = scene.latestBounceId == null ? 'Bounce —' : 'Bounce #' + scene.latestBounceId;
      ctx.font = 'bold 46px system-ui, sans-serif';
      ctx.textAlign = 'center';
      const w = Math.max(250, ctx.measureText(label).width + 36);
      ctx.fillStyle = COLORS.labelBg;
      ctx.fillRect(a.width / 2 - w / 2, -HUD_H + 4, w, HUD_H - 12);
      ctx.strokeStyle = COLORS.labelText;
      ctx.lineWidth = 2;
      ctx.strokeRect(a.width / 2 - w / 2, -HUD_H + 4, w, HUD_H - 12);
      ctx.fillStyle = COLORS.labelText;
      ctx.fillText(label, a.width / 2, midY + 2);
      ctx.restore();
    }

    function drawOverlay(o, a) {
      ctx.save();
      ctx.fillStyle = 'rgba(0, 0, 0, 0.65)';
      ctx.fillRect(a.width / 2 - 300, a.height / 2 - 80, 600, 160);
      ctx.textAlign = 'center';
      ctx.textBaseline = 'middle';
      ctx.font = 'bold 48px system-ui, sans-serif';
      ctx.fillStyle = o.color || COLORS.text;
      ctx.fillText(o.title, a.width / 2, a.height / 2 - 20);
      if (o.subtitle) {
        ctx.font = '22px system-ui, sans-serif';
        ctx.fillStyle = COLORS.text;
        ctx.fillText(o.subtitle, a.width / 2, a.height / 2 + 34);
      }
      ctx.restore();
    }

    // So fixture footage can never be mistaken for a real run.
    function drawFixtureBanner(a) {
      ctx.save();
      ctx.font = 'bold 16px system-ui, sans-serif';
      ctx.textAlign = 'center';
      ctx.textBaseline = 'bottom';
      ctx.fillStyle = '#ff4d6d';
      ctx.fillText('OFFLINE FIXTURE (not a real run)', a.width / 2, a.height - 8);
      ctx.restore();
    }

    return { draw };
  }

  window.BankshotRender = { createRenderer, playerColor, NAMES, HUD_H };
})();

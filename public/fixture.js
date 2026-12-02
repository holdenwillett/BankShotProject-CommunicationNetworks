// fixture.js: OFFLINE TEST FIXTURE ONLY. This is not the game server.
//
// Active only when the page URL has ?fixture. It imitates the server side of
// docs/PROTOCOL.md closely enough to exercise client.js and render.js (drawing,
// controls, bounce cues, bounceDrawn, result, restart) before Henry's server
// exists. Its physics is deliberately simple and is NOT a reference for
// server/game.js. Messages go through the same JSON parse path as a real
// WebSocket so client.js cannot tell the difference.
//
// Scenarios:
//   ?fixture            P1 fires one demo shell at a slight angle; you can drive and fire
//   ?fixture=burst      two bounces in the same tick, then a bounce and the end in the same tick
// Options:
//   &as=p2              be P2 (not host). Server→browser messages are held by &delay=0|100|200
//   &delay=200          starting P2 delay
(function () {
  'use strict';

  const ARENA = { width: 960, height: 540, tankRadius: 18, shellRadius: 5 };
  const TICK_HZ = 60;
  const SNAPSHOT_EVERY = 3; // 20 Hz snapshots
  const TANK_SPEED = 140;
  const TURN_RATE = 2.6;
  const SHELL_SPEED = 320;
  const SHELL_LIFE_MS = 4000;
  const FIRE_COOLDOWN_MS = 400;
  const ALLOWED = [0, 100, 200];

  class FixtureSocket {
    constructor(opts) {
      this.readyState = 0;
      this.onopen = this.onmessage = this.onclose = this.onerror = null;
      this.scenario = opts.scenario || 'bounce';
      this.role = opts.role === 'P2' ? 'P2' : 'P1';
      this.nextDelay = ALLOWED.includes(opts.delayMs) ? opts.delayMs : 0;
      this.activeDelay = 0;
      this.runId = 'fx-' + Date.now().toString(36);
      this.seq = 0;
      this.tick = 0;
      this.roundId = 0;
      this.bounceId = 0;
      this.shellId = 0;
      this.room = 'waiting';
      this.emittedAt = new Map(); // bounceId -> performance.now() when created
      this.confirmations = []; // { bounceId, emitToConfirmMs }
      this.timer = null;
      window.__fixture = this;

      setTimeout(() => {
        this.readyState = 1;
        if (this.onopen) this.onopen({});
        this._send({ type: 'welcome', playerId: this.role, host: this.role === 'P1',
          runId: this.runId, room: 'waiting', nextDelay: this.nextDelay }, false);
        setTimeout(() => this._startRound(), 600); // "opponent joins"
      }, 50);
    }

    // ------------------------------------------------------------ socket API
    send(data) {
      const msg = JSON.parse(data);
      const me = this.role;
      switch (msg.type) {
        case 'input': {
          if (msg.roundId !== this.roundId || this.room !== 'playing') return;
          const t = this._tank(me);
          t.drive = clampUnit(msg.drive);
          t.turn = clampUnit(msg.turn);
          return;
        }
        case 'fire': {
          if (msg.roundId !== this.roundId || this.room !== 'playing') return;
          const t = this._tank(me);
          const now = performance.now();
          if (!t.alive || now - t.lastFire < FIRE_COOLDOWN_MS) return;
          t.lastFire = now;
          this._spawnShell(t);
          return;
        }
        case 'setDelay':
          if (me === 'P1' && this.room !== 'playing' && ALLOWED.includes(msg.delayMs)) {
            this.nextDelay = msg.delayMs;
          }
          this._send({ type: 'lobby', room: this.room, nextDelay: this.nextDelay }, false);
          return;
        case 'restart':
          if (me === 'P1' && this.room === 'finished' && msg.roundId === this.roundId) {
            if (ALLOWED.includes(msg.delayMs)) this.nextDelay = msg.delayMs;
            this._startRound();
          }
          return;
        case 'bounceDrawn': {
          const t0 = this.emittedAt.get(msg.bounceId);
          const ms = t0 === undefined ? NaN : performance.now() - t0;
          this.confirmations.push({ bounceId: msg.bounceId, roundId: msg.roundId, emitToConfirmMs: ms });
          console.info('[fixture] bounceDrawn #' + msg.bounceId + ' r' + msg.roundId
            + '  emit→confirm ' + ms.toFixed(1) + ' ms (delay ' + this.activeDelay + ' ms, role ' + me + ')');
          return;
        }
        default:
          console.warn('[fixture] unknown client message', msg);
      }
    }

    close() {
      if (this.readyState === 3) return;
      this.readyState = 3;
      clearInterval(this.timer);
      if (this.onclose) this.onclose({ code: 1000 });
    }

    // ------------------------------------------------------------ server imitation
    // Serialize at creation (so a held snapshot cannot change), then hold P2's copy.
    _send(obj, gameplay) {
      if (gameplay) obj.seq = ++this.seq;
      const payload = JSON.stringify(obj);
      const hold = gameplay && this.role === 'P2' ? this.activeDelay : 0;
      setTimeout(() => {
        if (this.readyState === 1 && this.onmessage) this.onmessage({ data: payload });
      }, hold);
    }

    _common() {
      return { runId: this.runId, roundId: this.roundId, tick: this.tick, delayMs: this.activeDelay };
    }

    _tank(id) {
      return this.tanks.find((t) => t.id === id);
    }

    _poses() {
      return this.tanks.map((t) => ({ id: t.id, x: r2(t.x), y: r2(t.y), heading: r3(t.heading), alive: t.alive }));
    }

    _shellViews() {
      return this.shells.map((s) => ({ id: s.id, x: r2(s.x), y: r2(s.y), vx: r2(s.vx), vy: r2(s.vy), owner: s.owner }));
    }

    _startRound() {
      this.roundId += 1;
      this.activeDelay = this.nextDelay;
      this.room = 'playing';
      const burst = this.scenario === 'burst';
      this.tanks = [
        { id: 'P1', x: 160, y: burst ? 470 : 270, heading: 0, alive: true, drive: 0, turn: 0, lastFire: -1e9 },
        { id: 'P2', x: 800, y: burst ? 470 : 270, heading: Math.PI, alive: true, drive: 0, turn: 0, lastFire: -1e9 },
      ];
      this.shells = [];
      this.endAfterBounce = null;

      if (burst) {
        // Shells 1 and 2 are both 95 units from a wall → same-tick bounces.
        this._addShell('P1', 100, 300, -SHELL_SPEED, 0);
        this._addShell('P2', 500, 100, 0, -SHELL_SPEED);
        // Shell 3 bounces later; the round ends in the same tick as its bounce.
        this._addShell('P1', 300, 200, -SHELL_SPEED, 0);
        this.endAfterBounce = this.bounceId + 3;
      } else {
        // One demo shell at a slight angle so its reflection passes clear of both tanks.
        const a = -0.35;
        this._addShell('P1', 200, 270, Math.cos(a) * SHELL_SPEED, Math.sin(a) * SHELL_SPEED);
      }

      this._send(Object.assign({ type: 'start' }, this._common(),
        { arena: ARENA, tanks: this._poses(), shells: this._shellViews() }), true);
      if (!this.timer) this.timer = setInterval(() => this._step(), 1000 / TICK_HZ);
    }

    _addShell(owner, x, y, vx, vy) {
      this.shells.push({ id: ++this.shellId, owner, x, y, vx, vy, born: performance.now(), bounced: false });
    }

    _spawnShell(t) {
      const d = ARENA.tankRadius + ARENA.shellRadius + 2;
      const x = clamp(t.x + Math.cos(t.heading) * d, ARENA.shellRadius, ARENA.width - ARENA.shellRadius);
      const y = clamp(t.y + Math.sin(t.heading) * d, ARENA.shellRadius, ARENA.height - ARENA.shellRadius);
      this._addShell(t.id, x, y, Math.cos(t.heading) * SHELL_SPEED, Math.sin(t.heading) * SHELL_SPEED);
    }

    _step() {
      if (this.room !== 'playing') return;
      const dt = 1 / TICK_HZ;
      const R = ARENA.tankRadius;
      const r = ARENA.shellRadius;
      const W = ARENA.width;
      const H = ARENA.height;
      this.tick++;

      for (const t of this.tanks) {
        if (!t.alive) continue;
        t.heading += t.turn * TURN_RATE * dt;
        t.x = clamp(t.x + Math.cos(t.heading) * t.drive * TANK_SPEED * dt, R, W - R);
        t.y = clamp(t.y + Math.sin(t.heading) * t.drive * TANK_SPEED * dt, R, H - R);
      }

      const now = performance.now();
      this.shells = this.shells.filter((s) => now - s.born < SHELL_LIFE_MS);
      let endNow = false;

      for (const s of this.shells) {
        const x0 = s.x;
        const y0 = s.y;
        let nx = s.x + s.vx * dt;
        let ny = s.y + s.vy * dt;
        let hit = false;
        let cx = nx;
        let cy = ny;
        // Approximate contact point (fixture only; the real server sweeps exactly).
        if (nx < r || nx > W - r) {
          const wallX = nx < r ? r : W - r;
          const f = (wallX - x0) / (nx - x0);
          cx = wallX; cy = y0 + (ny - y0) * f;
          nx = 2 * wallX - nx; s.vx = -s.vx; hit = true;
        }
        if (ny < r || ny > H - r) {
          const wallY = ny < r ? r : H - r;
          const f = (wallY - y0) / (ny - y0);
          cy = wallY; if (!hit) cx = x0 + (nx - x0) * f;
          ny = 2 * wallY - ny; s.vy = -s.vy; hit = true;
        }
        s.x = nx;
        s.y = ny;
        if (hit) {
          s.bounced = true;
          const id = ++this.bounceId;
          this.emittedAt.set(id, performance.now());
          this._send(Object.assign({ type: 'bounce' }, this._common(),
            { bounceId: id, shellId: s.id, x: r2(cx), y: r2(cy), vx: r2(s.vx), vy: r2(s.vy) }), true);
          if (this.endAfterBounce === id) endNow = true;
        }
      }

      // Hits: a shell ignores its owner until its first bounce.
      let ended = null;
      for (const s of this.shells) {
        for (const t of this.tanks) {
          if (!t.alive || (s.owner === t.id && !s.bounced)) continue;
          if (Math.hypot(s.x - t.x, s.y - t.y) < R + r) {
            ended = { shooter: s.owner, eliminated: t.id };
            break;
          }
        }
        if (ended) break;
      }
      if (!ended && endNow) ended = { shooter: 'P1', eliminated: 'P2' };

      if (ended) {
        this._tank(ended.eliminated).alive = false;
        this.room = 'finished';
        const winner = ended.eliminated === 'P1' ? 'P2' : 'P1';
        this._send(Object.assign({ type: 'end' }, this._common(),
          { winner, shooter: ended.shooter, eliminated: ended.eliminated,
            tanks: this._poses(), shells: this._shellViews() }), true);
        if (this.role === 'P2') setTimeout(() => this._startRound(), 3000); // stand-in for the host
        return;
      }

      if (this.tick % SNAPSHOT_EVERY === 0) {
        this._send(Object.assign({ type: 'state' }, this._common(),
          { tanks: this._poses(), shells: this._shellViews() }), true);
      }
    }
  }

  function clamp(v, lo, hi) { return Math.min(hi, Math.max(lo, v)); }
  function clampUnit(v) { return v > 0 ? 1 : v < 0 ? -1 : 0; }
  function r2(v) { return Math.round(v * 100) / 100; }
  function r3(v) { return Math.round(v * 1000) / 1000; }

  window.BankshotFixture = { FixtureSocket };
})();

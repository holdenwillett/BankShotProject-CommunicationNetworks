// fixture.js: OFFLINE TEST FIXTURE ONLY. This is not the game server.
//
// Active only when the page URL has ?fixture. It imitates the server side of
// docs/PROTOCOL.md closely enough to exercise client.js and render.js (drawing,
// controls, bounce cues, bounceDrawn, result, restart) before Henry's server
// exists. Its physics is deliberately simple and is NOT a reference for
// server/game.js. Messages go through the same JSON parse path as a real
// WebSocket so client.js cannot tell the difference.
//
// Press Play on the title screen to "connect".
// Scenarios:
//   ?fixture            P1 fires one demo shell at a slight angle; you can drive and fire
//   ?fixture=burst      two bounces in the same tick, then a bounce and the end in the same tick
//   ?fixture=maps       a random map from public/maps.json every round, no immediate repeat
//                       (what docs/PROTOCOL.md asks the server to do); &map=<id> forces one
//   ?fixture=full       the room is full: the title screen explains and no seat is taken
//   ?fixture=leave      the opponent leaves 2.5 s into the round
// Options:
//   &as=p2              be P2 (not host). Server→browser messages are held by &delay=0|100|200
//   &delay=200          starting P2 delay
//   &wait=1500          ms before the "opponent" joins (default 1500); &wait=never stays waiting
//   &end=hit|self|draw  how burst's forced end is reported (default hit)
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
      this.endKind = ['hit', 'self', 'draw'].includes(opts.end) ? opts.end : 'hit';
      this.waitMs = opts.waitMs === 'never' ? null : Number(opts.waitMs || 1500);
      this.forceMap = opts.map || null;
      this.pool = [];
      this.lastMapId = null;
      if (this.scenario === 'maps' || this.scenario === 'props') {
        fetch('maps.json')
          .then((r) => r.json())
          .then((j) => { this.pool = j.maps || []; })
          .catch((e) => console.warn('[fixture] could not load maps.json', e));
      }
      window.__fixture = this;

      setTimeout(() => {
        this.readyState = 1;
        if (this.onopen) this.onopen({});
        if (this.scenario === 'full') {
          this._send({ type: 'full', message: 'The room is full: two players are already playing.' }, false);
          setTimeout(() => this.close(), 20);
          return;
        }
        this._send({ type: 'welcome', playerId: this.role, host: this.role === 'P1',
          runId: this.runId, room: 'waiting', nextDelay: this.nextDelay }, false);
        if (this.waitMs !== null) setTimeout(() => this._startRound(), this.waitMs); // "opponent joins"
      }, 50);
    }

    // The fixture's opponent disconnects: the survivor becomes P1/host in a new run.
    _opponentLeaves() {
      if (this.readyState !== 1 || this.room !== 'playing') return;
      clearInterval(this.timer);
      this.timer = null;
      this.room = 'waiting';
      this.role = 'P1';
      this.runId = 'fx-' + Date.now().toString(36);
      this.seq = 0;
      this.roundId = 0;
      this.bounceId = 0;
      this._send({ type: 'lobby', room: 'waiting', nextDelay: this.nextDelay, playerId: 'P1', host: true,
        runId: this.runId, message: 'Your opponent left. You are now Blue P1 (host). Waiting for a new opponent.' },
      false);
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
    // One first-in, first-out outbox, like the server's delivery queue: a
    // message is released at its due time but never before an earlier one.
    // (Separate setTimeout calls can reorder: Chrome clamps timers started
    // inside the 60 Hz interval to >= 4 ms but not ones started elsewhere.)
    _send(obj, gameplay) {
      if (gameplay) obj.seq = ++this.seq;
      const payload = JSON.stringify(obj);
      const hold = gameplay && this.role === 'P2' ? this.activeDelay : 0;
      (this.outbox || (this.outbox = [])).push({ due: performance.now() + hold, payload });
      if (!this.pumpTimer) this.pumpTimer = setTimeout(() => this._pump(), 0);
    }

    _pump() {
      this.pumpTimer = null;
      const now = performance.now();
      while (this.outbox.length && this.outbox[0].due <= now) {
        const { payload } = this.outbox.shift();
        if (this.readyState === 1 && this.onmessage) this.onmessage({ data: payload });
      }
      if (this.outbox.length) {
        this.pumpTimer = setTimeout(() => this._pump(), Math.max(0, this.outbox[0].due - now));
      }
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

      // `map` on start (docs/PROTOCOL.md). Only the maps scenario sends one, so
      // the other scenarios exercise the client's fallback surface choice.
      this.map = null;
      const def = this._pickMap();
      if (def) {
        this.map = { id: def.id, name: def.name, surface: def.surface, obstacles: this._placeObstacles(def) };
        this.lastMapId = def.id;
        for (const sp of def.spawns) Object.assign(this._tank(sp.id), { x: sp.x, y: sp.y, heading: sp.heading });
        // The demo shell starts just ahead of P1's barrel instead of a fixed spot.
        const p1 = this._tank('P1');
        const s = this.shells[0];
        if (s) {
          const a = p1.heading - 0.35;
          Object.assign(s, { x: p1.x + Math.cos(p1.heading) * 40, y: p1.y + Math.sin(p1.heading) * 40,
            vx: Math.cos(a) * SHELL_SPEED, vy: Math.sin(a) * SHELL_SPEED });
        }
      }

      const start = { arena: ARENA, tanks: this._poses(), shells: this._shellViews() };
      if (this.map) start.map = this.map;
      this._send(Object.assign({ type: 'start' }, this._common(), start), true);
      if (!this.timer) this.timer = setInterval(() => this._step(), 1000 / TICK_HZ);
      if (this.scenario === 'leave') setTimeout(() => this._opponentLeaves(), 2500);
    }

    // This round's obstacles: the map's fixed boxes plus `random.count` boxes at
    // new random positions. Mirrors maps.Place in server/maps (same rules: every
    // opening >= 2R+10, no box within R+30 of a spawn, whole units). Offline
    // only; in a real game the server chooses the layout for both screens.
    _placeObstacles(def) {
      const R = ARENA.tankRadius;
      const gap = 2 * R + 10;
      const spawnClear = R + 30; // server/maps spawnClear: 30 from the tank's edge
      const fixed = (def.obstacles || []).map((o) => Object.assign({}, o));
      const rnd = def.random;
      if (!rnd || !rnd.count) return fixed;
      const edges = (b) => [b.x - b.length / 2, b.x + b.length / 2, b.y - b.width / 2, b.y + b.width / 2];
      const between = (a, b) => {
        const [ax0, ax1, ay0, ay1] = edges(a);
        const [bx0, bx1, by0, by1] = edges(b);
        return Math.hypot(Math.max(0, Math.max(ax0, bx0) - Math.min(ax1, bx1)),
          Math.max(0, Math.max(ay0, by0) - Math.min(ay1, by1)));
      };
      const toSpawn = (s, b) => {
        const [x0, x1, y0, y1] = edges(b);
        return Math.hypot(Math.max(0, x0 - s.x, s.x - x1), Math.max(0, y0 - s.y, s.y - y1));
      };
      const center = (size, span) => {
        const lo = Math.ceil(gap + size / 2);
        const hi = Math.floor(span - gap - size / 2);
        return lo + Math.floor(Math.random() * (hi - lo + 1));
      };
      for (let attempt = 0; attempt < 100; attempt++) {
        const boxes = fixed.slice();
        let ok = true;
        for (let i = 0; i < rnd.count && ok; i++) {
          ok = false;
          for (let t = 0; t < 200 && !ok; t++) {
            const s = rnd.shapes[Math.floor(Math.random() * rnd.shapes.length)];
            let [length, width] = [s.length, s.width];
            if (rnd.turn && Math.random() < 0.5) [length, width] = [width, length];
            const b = { x: center(length, ARENA.width), y: center(width, ARENA.height), length, width, rotation: 0 };
            if (boxes.every((o) => between(b, o) >= gap) && def.spawns.every((sp) => toSpawn(sp, b) >= spawnClear)) {
              boxes.push(b);
              ok = true;
            }
          }
        }
        if (ok) return boxes;
      }
      console.warn('[fixture] could not place random obstacles for', def.id);
      return fixed;
    }

    // Random map from the pool, never the same one twice in a row (if there is a choice).
    _pickMap() {
      if (!this.pool.length) return null;
      if (this.forceMap) return this.pool.find((m) => m.id === this.forceMap) || null;
      const choices = this.pool.length > 1 ? this.pool.filter((m) => m.id !== this.lastMapId) : this.pool;
      return choices[Math.floor(Math.random() * choices.length)];
    }

    // Fixture-only: push a tank back out of any block it drove into.
    _blockTank(t) {
      if (!this.map) return;
      const R = ARENA.tankRadius;
      for (const o of this.map.obstacles) {
        const minX = o.x - o.length / 2 - R;
        const maxX = o.x + o.length / 2 + R;
        const minY = o.y - o.width / 2 - R;
        const maxY = o.y + o.width / 2 + R;
        if (t.x <= minX || t.x >= maxX || t.y <= minY || t.y >= maxY) continue;
        const push = [t.x - minX, maxX - t.x, t.y - minY, maxY - t.y];
        const i = push.indexOf(Math.min(...push));
        if (i === 0) t.x = minX; else if (i === 1) t.x = maxX; else if (i === 2) t.y = minY; else t.y = maxY;
      }
    }

    // Fixture-only: a shell bounces off an axis-aligned block. Returns the
    // contact point or null. (The real server owns obstacle physics.)
    _bounceOffBlocks(s, x0, y0) {
      if (!this.map) return null;
      const r = ARENA.shellRadius;
      for (const o of this.map.obstacles) {
        const minX = o.x - o.length / 2 - r;
        const maxX = o.x + o.length / 2 + r;
        const minY = o.y - o.width / 2 - r;
        const maxY = o.y + o.width / 2 + r;
        if (s.x <= minX || s.x >= maxX || s.y <= minY || s.y >= maxY) continue;
        if (x0 <= minX || x0 >= maxX) {
          const edge = x0 <= minX ? minX : maxX;
          s.x = 2 * edge - s.x;
          s.vx = -s.vx;
          return { x: edge, y: s.y };
        }
        const edge = y0 <= minY ? minY : maxY;
        s.y = 2 * edge - s.y;
        s.vy = -s.vy;
        return { x: s.x, y: edge };
      }
      return null;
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
        this._blockTank(t);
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
        if (!hit) {
          const c = this._bounceOffBlocks(s, x0, y0);
          if (c) { cx = c.x; cy = c.y; hit = true; }
        }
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
      if (!ended && endNow) {
        ended = this.endKind === 'self' ? { shooter: 'P1', eliminated: 'P1' }
          : this.endKind === 'draw' ? { shooter: null, eliminated: null }
            : { shooter: 'P1', eliminated: 'P2' };
      }

      if (ended) {
        this.room = 'finished';
        let winner = null;
        if (ended.eliminated) {
          this._tank(ended.eliminated).alive = false;
          winner = ended.eliminated === 'P1' ? 'P2' : 'P1';
        } else {
          for (const t of this.tanks) t.alive = false; // draw: both hit in one tick
        }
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

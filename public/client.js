// client.js: browser side of Bankshot (Holden).
//
// Responsibilities: the title, waiting and result screens, the WebSocket, the
// render loop, the bounce cue, and sending bounceDrawn once the cue has been
// drawn. The server is authoritative: this file never moves tanks or shells;
// it only draws the latest positions the server sent.
//
// Message contract: docs/PROTOCOL.md. Keyboard bindings: input.js.
//
// URL options:
//   ?debug               timing/diagnostics panel (always on in fixture mode)
//   ?fixture[=scenario]  run against the offline fixture (public/fixture.js), no server
(function () {
  'use strict';

  const R = window.BankshotRender;
  const params = new URLSearchParams(location.search);
  const FIXTURE = params.has('fixture') ? (params.get('fixture') || 'bounce') : null;
  const DEBUG = params.has('debug') || FIXTURE !== null;

  const WS_PATH = '/';
  const ALLOWED_DELAYS = [0, 100, 200];
  const MARKER_FLASH_MS = 700; // marker fades over this long after it is first drawn
  const DEFAULT_ARENA = { width: 960, height: 540, tankRadius: 18, shellRadius: 5 };
  // Surface on the title and waiting screens, before the server sends a map.
  const IDLE_SURFACE = 'wood';
  // Where the toy tanks rest on the title and waiting screens (the spawns).
  const SPAWNS = [
    { id: 'P1', x: 160, y: 270, heading: 0, alive: true },
    { id: 'P2', x: 800, y: 270, heading: Math.PI, alive: true },
  ];

  // ---------------------------------------------------------------- state
  const st = {
    socket: null,
    conn: 'idle', // idle | connecting | open | closed
    leaving: false, // true while "Back to title" closes the socket on purpose
    playerId: null,
    isHost: false,
    runId: null,
    room: 'waiting', // waiting | playing | finished (server's room status)
    nextDelay: 0, // server-echoed delay for the next round
    nextMap: null, // server-echoed map ID or 'random' for the next match; null: no map pool
    nextFirstTo: 3, // server-echoed match length for the next match (first to N round wins)
    notice: '', // latest server message (refused delay, opponent left, ...)
    titleMsg: '',
    screen: null, // title | waiting | playing | result

    roundId: null,
    activeDelay: null, // delay latched for the current round (from start/state)
    arena: Object.assign({}, DEFAULT_ARENA),
    map: null, // the round's { id, name, surface, obstacles } from start
    tanks: [],
    shells: [],
    lastSeq: -1,
    lastTick: -1,
    result: null, // { winner, shooter, eliminated }
    match: null, // { firstTo, score: { P1, P2 }, winner } from the latest start/end
    restartSent: false,

    // Bounce cues. key = runId|roundId|bounceId
    cues: new Map(), // key -> { runId, roundId, bounceId, x, y, recvAt, drawnAt }
    seenBounces: new Set(), // every key ever received in this run (dedup)
    latestBounceId: null,

    // Power-ups (Holden, Dec 2).
    pickups: [], // on the field: { id, kind, x, y }
    mines: [], // dropped mines: { id, owner, x, y, armed }
    walls: [], // wall power-up cage pieces: { x, y, length, width }
    fx: [], // one-off effects to animate: { kind, x, y, r, owner, target, power, recvAt }
    reloadEndsAt: 0, // performance.now() when this player's reload finishes

    axes: { drive: 0, turn: 0 },
    sentInput: { drive: 0, turn: 0 },

    stats: {
      outOfOrder: 0,
      staleDropped: 0,
      dupBounces: 0,
      confirms: [], // last few { bounceId, roundId, recvToSendMs, batch, sent }
      frameMs: 0,
      longFrames: 0,
      framesSeen: 0,
    },
  };

  const $ = (id) => document.getElementById(id);
  const canvas = $('arena');
  const board = $('board');
  const stage = $('stage');
  const renderer = R.createRenderer(canvas);

  const input = window.BankshotInput.createInput({
    onAxes(drive, turn) {
      st.axes = { drive, turn };
      syncInput();
    },
    onFire() {
      if (st.room === 'playing' && st.roundId !== null && !st.result) {
        send({ type: 'fire', roundId: st.roundId });
      }
    },
    onUse() { // E: use the held power-up (the server ignores it with none held)
      if (st.room === 'playing' && st.roundId !== null && !st.result) {
        send({ type: 'use', roundId: st.roundId });
      }
    },
  });

  // ---------------------------------------------------------------- connection
  function connect() {
    if (st.conn === 'connecting' || st.conn === 'open') return;
    st.conn = 'connecting';
    st.leaving = false;
    st.titleMsg = '';
    st.notice = '';
    let sock;
    if (FIXTURE) {
      sock = new window.BankshotFixture.FixtureSocket({
        scenario: FIXTURE,
        role: (params.get('as') || 'p1').toUpperCase(),
        delayMs: Number(params.get('delay') || 0),
        waitMs: params.get('wait'),
        end: params.get('end'),
      });
    } else {
      const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
      sock = new WebSocket(proto + '//' + location.host + WS_PATH);
    }
    st.socket = sock;
    sock.onopen = () => {
      st.conn = 'open';
      updateScreens();
    };
    sock.onmessage = (ev) => {
      let msg;
      try {
        msg = JSON.parse(ev.data);
      } catch (e) {
        console.warn('[bankshot] non-JSON message ignored', ev.data);
        return;
      }
      handleMessage(msg);
    };
    sock.onclose = () => {
      if (st.socket !== sock) return;
      st.socket = null;
      st.conn = 'closed';
      input.clear();
      // A dropped connection ends this pairing for us: no stale cue, input or winner survives.
      resetRun(null);
      st.playerId = null;
      st.isHost = false;
      st.room = 'waiting';
      if (!st.leaving && !st.titleMsg) st.titleMsg = 'Lost the connection to the game server.';
      st.leaving = false;
      updateScreens();
    };
    sock.onerror = () => {
      if (!st.titleMsg) st.titleMsg = 'Could not reach the game server at ' + location.host + '.';
    };
    updateScreens();
  }

  function leaveToTitle() {
    st.leaving = true;
    st.titleMsg = '';
    if (st.socket) st.socket.close();
    else updateScreens();
  }

  function send(obj) {
    const s = st.socket;
    if (!s || s.readyState !== 1) return false;
    s.send(JSON.stringify(obj));
    return true;
  }

  // ---------------------------------------------------------------- messages
  function resetRun(runId) {
    st.runId = runId;
    st.roundId = null;
    st.activeDelay = null;
    st.map = null;
    st.match = null;
    st.tanks = [];
    st.shells = [];
    st.lastSeq = -1;
    st.lastTick = -1;
    st.result = null;
    st.restartSent = false;
    st.cues.clear();
    st.seenBounces.clear();
    st.latestBounceId = null;
    st.sentInput = { drive: 0, turn: 0 };
    st.pickups = [];
    st.walls = [];
    st.mines = [];
    st.fx = [];
    st.reloadEndsAt = 0;
  }

  // Keeps this player's reload countdown smooth between 20 Hz snapshots.
  function trackReload() {
    const me = st.tanks.find((t) => t.id === st.playerId);
    if (!me || typeof me.reload !== 'number') return;
    const ends = performance.now() + me.reload * 1000;
    if (me.reload <= 0) st.reloadEndsAt = 0;
    else if (Math.abs(ends - st.reloadEndsAt) > 120) st.reloadEndsAt = ends;
  }

  // Returns false if the gameplay message is out of order (seq not increasing).
  function checkSeq(msg) {
    if (typeof msg.seq !== 'number') return true;
    if (msg.seq <= st.lastSeq) {
      st.stats.outOfOrder++;
      console.warn('[bankshot] out-of-order seq', msg.type, msg.seq, '<=', st.lastSeq);
      return false;
    }
    st.lastSeq = msg.seq;
    if (typeof msg.tick === 'number') st.lastTick = msg.tick;
    return true;
  }

  function sameRun(msg) {
    return msg.runId === undefined || msg.runId === st.runId;
  }

  function handleMessage(msg) {
    switch (msg.type) {
      case 'welcome':
        if (msg.runId !== st.runId) resetRun(msg.runId);
        st.playerId = msg.playerId;
        st.isHost = !!msg.host;
        if (msg.room) st.room = msg.room;
        if (ALLOWED_DELAYS.includes(msg.nextDelay)) st.nextDelay = msg.nextDelay;
        st.nextMap = typeof msg.nextMap === 'string' ? msg.nextMap : null;
        if (typeof msg.nextFirstTo === 'number') st.nextFirstTo = msg.nextFirstTo;
        st.notice = '';
        break;

      case 'lobby':
        if (msg.runId !== undefined && msg.runId !== st.runId) resetRun(msg.runId);
        if (msg.playerId !== undefined) st.playerId = msg.playerId;
        if (msg.host !== undefined) st.isHost = !!msg.host;
        if (msg.room) {
          if (msg.room === 'waiting' && st.room !== 'waiting') {
            // Opponent left: the round is cancelled. Drop its scene and cues
            // so nothing stale carries into the next pairing.
            st.result = null;
            st.match = null; // the pairing ended, and its match with it
            st.tanks = [];
            st.shells = [];
            st.cues.clear();
            st.latestBounceId = null;
            input.clear();
          }
          st.room = msg.room;
        }
        if (ALLOWED_DELAYS.includes(msg.nextDelay)) st.nextDelay = msg.nextDelay;
        if (typeof msg.nextMap === 'string') st.nextMap = msg.nextMap;
        if (typeof msg.nextFirstTo === 'number') st.nextFirstTo = msg.nextFirstTo;
        st.restartSent = false;
        st.notice = msg.message || '';
        break;

      case 'full':
        // The server closes the connection right after this.
        st.titleMsg = 'Both seats are occupied. Try again when one of the players leaves.';
        console.warn('[bankshot] room full:', msg.message);
        break;

      case 'error':
        st.notice = msg.message || 'Server error.';
        console.warn('[bankshot] error:', st.notice);
        break;

      case 'start': {
        if (!sameRun(msg)) return;
        if (st.roundId !== null && msg.roundId <= st.roundId) {
          st.stats.staleDropped++;
          return;
        }
        checkSeq(msg);
        st.roundId = msg.roundId;
        st.activeDelay = msg.delayMs;
        if (msg.arena) {
          st.arena = Object.assign({}, DEFAULT_ARENA, msg.arena);
          layoutDirty = true;
        }
        st.map = msg.map || null;
        st.match = msg.match || null;
        st.tanks = msg.tanks || [];
        st.shells = msg.shells || [];
        st.pickups = msg.pickups || [];
        st.walls = msg.walls || [];
        st.mines = msg.mines || [];
        st.fx = [];
        trackReload();
        st.result = null;
        st.room = 'playing';
        st.restartSent = false;
        st.notice = '';
        // Cues from the previous round that were already drawn are dropped; any
        // that arrived but have not been drawn yet stay so they still get drawn
        // and confirmed in the next frame.
        for (const [key, c] of st.cues) if (c.drawnAt !== null) st.cues.delete(key);
        st.latestBounceId = null;
        // Server reset held inputs; re-send whatever is still physically held.
        st.sentInput = { drive: 0, turn: 0 };
        syncInput();
        break;
      }

      case 'state':
        if (!sameRun(msg)) return;
        if (st.roundId === null || msg.roundId !== st.roundId) {
          st.stats.staleDropped++;
          return;
        }
        if (!checkSeq(msg)) return; // drop a stale snapshot
        if (st.result) return; // scene is frozen after end
        st.tanks = msg.tanks || st.tanks;
        st.shells = msg.shells || [];
        if (msg.pickups) st.pickups = msg.pickups;
        if (msg.walls) st.walls = msg.walls;
        st.mines = msg.mines || []; // omitted when there are none
        trackReload();
        if (typeof msg.delayMs === 'number') st.activeDelay = msg.delayMs;
        return; // snapshots don't change the screens; skip the DOM update

      case 'fx':
        if (!sameRun(msg) || msg.roundId !== st.roundId) return;
        checkSeq(msg);
        st.fx.push({ kind: msg.kind, x: msg.x, y: msg.y, r: msg.r, owner: msg.owner, target: msg.target,
          power: msg.power, hearts: msg.hearts, dur: msg.dur, points: msg.points, recvAt: performance.now() });
        return; // drawn by the next frames; no DOM work here

      case 'bounce': {
        if (!sameRun(msg)) return;
        checkSeq(msg); // bounces are never dropped for ordering, only counted
        const key = st.runId + '|' + msg.roundId + '|' + msg.bounceId;
        if (st.seenBounces.has(key)) {
          st.stats.dupBounces++;
          return;
        }
        st.seenBounces.add(key);
        st.cues.set(key, {
          runId: st.runId,
          roundId: msg.roundId,
          bounceId: msg.bounceId,
          x: msg.x,
          y: msg.y,
          recvAt: performance.now(),
          drawnAt: null,
        });
        st.latestBounceId = msg.bounceId;
        return; // drawn by the next frame; no DOM work here
      }

      case 'end':
        if (!sameRun(msg)) return;
        if (msg.roundId !== st.roundId) {
          st.stats.staleDropped++;
          return;
        }
        checkSeq(msg);
        st.result = { winner: msg.winner, shooter: msg.shooter, eliminated: msg.eliminated, cause: msg.cause || null };
        if (msg.match) st.match = msg.match;
        if (msg.tanks) st.tanks = msg.tanks;
        if (msg.shells) st.shells = msg.shells;
        st.room = 'finished';
        input.clear();
        break;

      default:
        console.debug('[bankshot] unhandled message', msg);
        return;
    }
    updateScreens();
  }

  // ---------------------------------------------------------------- render loop
  // Ordering inside one animation frame is the measurement hook:
  //   1. snapshot which cues have never been drawn
  //   2. draw the whole scene, including those cues
  //   3. after the canvas calls return, send one bounceDrawn per newly drawn cue
  // Draw calls returning is NOT the same as pixels on the display; see
  // docs/PROCESS_LOG.md, assumption A1. Keep other work out of this function.
  function frame() {
    const now = performance.now();
    const s = st.stats;
    if (s.lastFrameAt !== undefined) {
      const dt = now - s.lastFrameAt;
      s.frameMs = s.frameMs ? s.frameMs * 0.9 + dt * 0.1 : dt;
      if (dt > 25) s.longFrames++;
    }
    s.lastFrameAt = now;
    s.framesSeen++;

    if (layoutDirty) applyLayout();

    const newlyDrawn = [];
    const cueViews = [];
    for (const [key, c] of st.cues) {
      if (c.drawnAt === null) {
        newlyDrawn.push(c);
        cueViews.push({ bounceId: c.bounceId, x: c.x, y: c.y, alpha: 1, grow: 0 });
      } else {
        const age = now - c.drawnAt;
        if (age >= MARKER_FLASH_MS) {
          st.cues.delete(key);
          continue;
        }
        const f = age / MARKER_FLASH_MS;
        cueViews.push({ bounceId: c.bounceId, x: c.x, y: c.y, alpha: 1 - f * 0.8, grow: f });
      }
    }

    renderer.draw(buildScene(cueViews));

    if (newlyDrawn.length) {
      const drawnAt = performance.now();
      for (const c of newlyDrawn) {
        c.drawnAt = drawnAt;
        const ok = send({ type: 'bounceDrawn', runId: c.runId, roundId: c.roundId, bounceId: c.bounceId });
        s.confirms.unshift({
          bounceId: c.bounceId,
          roundId: c.roundId,
          recvToSendMs: drawnAt - c.recvAt,
          batch: newlyDrawn.length,
          sent: ok,
        });
      }
      s.confirms.length = Math.min(s.confirms.length, 12);
    }

    requestAnimationFrame(frame);
  }

  // The server sends every round's map (server/maps), surface included.
  function currentSurface() {
    return (st.map && st.map.surface) || IDLE_SURFACE;
  }

  function idleTanks() {
    if (st.screen === 'waiting' && st.playerId) return SPAWNS.filter((t) => t.id === st.playerId);
    return SPAWNS;
  }

  const BURST_SHOTS = 3; // docs/PROTOCOL.md: 3 shots, then a 2 s reload
  const RELOAD_S = 2;
  const FX_KEEP_MS = 4000; // the cage show (2.5 s) and the nuke (2 s + blast) are the longest

  // This player's bottom-left HUD: burst/reload ring and held power-up.
  function selfHud(now) {
    const me = st.tanks.find((t) => t.id === st.playerId);
    if (!me || me.alive === false) return null;
    const left = Math.max(0, (st.reloadEndsAt - now) / 1000);
    return {
      ammo: typeof me.ammo === 'number' ? me.ammo : BURST_SHOTS,
      burst: BURST_SHOTS,
      reloadFrac: left > 0 ? Math.min(1, 1 - left / RELOAD_S) : null,
      reloadLeft: left,
      power: me.power || '',
      hearts: typeof me.hearts === 'number' ? me.hearts : 0,
      color: R.PAINT[me.id] ? R.PAINT[me.id].body : '#333',
    };
  }

  function buildScene(cueViews) {
    const inRound = st.screen === 'playing' || st.screen === 'result';
    const you = st.playerId;
    const now = performance.now();
    st.fx = st.fx.filter((f) => now - f.recvAt < FX_KEEP_MS);
    return {
      now,
      arena: st.arena,
      surface: currentSurface(),
      obstacles: inRound && st.map && Array.isArray(st.map.obstacles) ? st.map.obstacles : [],
      you,
      tanks: inRound ? st.tanks : idleTanks(),
      shells: inRound ? st.shells : [],
      pickups: inRound ? st.pickups : [],
      walls: inRound ? st.walls : [],
      mines: inRound ? st.mines : [],
      fx: inRound ? st.fx.map((f) => Object.assign({ age: now - f.recvAt }, f)) : [],
      self: st.screen === 'playing' ? selfHud(now) : null,
      cues: cueViews,
      latestBounceId: st.latestBounceId,
      hud: {
        name: you ? R.NAMES[you] : 'Not joined',
        nameColor: you ? R.PAINT[you].body : null,
        status: statusText(),
        right1: (st.roundId === null ? 'Round —' : 'Round ' + st.roundId) + scoreText(),
        right2: typeof st.activeDelay === 'number'
          ? 'P2 delay ' + st.activeDelay + ' ms'
          : 'P2 delay — (next ' + st.nextDelay + ' ms)',
      },
      fixture: !!FIXTURE,
    };
  }

  // ' · 1–0 of 3' while a match is on (P1 first, like the seats).
  function scoreText() {
    const m = st.match;
    return m ? ' · ' + m.score.P1 + '–' + m.score.P2 + ' of ' + m.firstTo : '';
  }

  // True between matches: before the first one and once one is decided.
  function matchOver() {
    return !st.match || !!st.match.winner;
  }

  function statusText() {
    const role = st.isHost ? 'host' : 'guest';
    switch (st.screen) {
      case 'playing': return 'Playing · ' + role;
      case 'result': return 'Round over · ' + role;
      case 'waiting': return 'Waiting for Player 2 · ' + role;
      default: return st.conn === 'connecting' ? 'Joining…' : 'Press Play to join';
    }
  }

  // ---------------------------------------------------------------- input → server
  function syncInput() {
    const { drive, turn } = st.axes;
    if (drive === st.sentInput.drive && turn === st.sentInput.turn) return;
    if (st.room !== 'playing' || st.roundId === null || st.result) return;
    if (send({ type: 'input', roundId: st.roundId, drive, turn })) {
      st.sentInput = { drive, turn };
    }
  }

  // ---------------------------------------------------------------- layout
  let layoutDirty = true;
  window.addEventListener('resize', () => { layoutDirty = true; });

  // Fit the board (HUD labels + rimmed field) inside the window.
  function applyLayout() {
    layoutDirty = false;
    const cs = getComputedStyle(stage);
    const availW = stage.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight);
    const availH = stage.clientHeight - parseFloat(cs.paddingTop) - parseFloat(cs.paddingBottom);
    const g = renderer.layout(availW, availH, st.arena);
    board.style.width = g.cssW + 'px';
    board.style.height = g.cssH + 'px';
    board.style.setProperty('--field-top', (g.fieldTop * 100).toFixed(3) + '%');
    board.style.setProperty('--field-bottom', (g.fieldBottom * 100).toFixed(3) + '%');
  }

  // ---------------------------------------------------------------- screens
  function computeScreen() {
    if (st.conn !== 'open') return 'title';
    if (st.room === 'playing') return 'playing';
    if (st.room === 'finished' && st.result) return 'result';
    return 'waiting';
  }

  function resultText() {
    const t = roundResultText();
    const m = st.match;
    if (!m) return Object.assign(t, { score: '' });
    t.score = 'Score: Blue P1 ' + m.score.P1 + ' – ' + m.score.P2 + ' Orange P2 · first to ' + m.firstTo;
    if (m.winner) {
      // The round that decided the match: lead with the match.
      t.title = R.NAMES[m.winner] + ' wins the match';
      t.color = R.PAINT[m.winner].body;
      t.you = st.playerId ? (m.winner === st.playerId ? 'You win the match.' : 'You lost the match.') : '';
    }
    return t;
  }

  function roundResultText() {
    const r = st.result;
    if (!r.winner) {
      return { title: 'Draw', color: null, cause: 'Both tanks were hit at the same moment. Nobody scores.', you: '' };
    }
    let cause = '';
    const self = r.eliminated && r.eliminated === r.shooter;
    const v = r.eliminated;
    switch (r.cause) {
      case 'missile':
        cause = self ? v + ' was caught in their own missile blast.' : v + " was caught in " + r.shooter + "'s missile blast.";
        break;
      case 'gauntlet':
        cause = self ? r.shooter + "'s gauntlet snapped " + v + ' (themself).' : v + ' was snapped by ' + r.shooter + "'s gauntlet.";
        break;
      case 'turret':
        cause = v + ' was walled in and blown up by ' + r.shooter + "'s turrets.";
        break;
      case 'nuke':
        cause = v + ' was wiped out by ' + r.shooter + "'s nuke.";
        break;
      case 'laser':
        cause = self ? v + ' was hit by their own laser ricochet.' : v + ' was hit by ' + r.shooter + "'s laser.";
        break;
      case 'mine':
        cause = self ? v + ' stepped on their own mine.' : v + ' drove onto ' + r.shooter + "'s mine.";
        break;
      default:
        if (self) cause = v + ' was hit by their own ricochet.';
        else if (v && r.shooter) cause = v + ' was hit by ' + r.shooter + "'s shell.";
    }
    const you = st.playerId ? (r.winner === st.playerId ? 'You win the round.' : 'You were knocked out.') : '';
    return { title: R.NAMES[r.winner] + ' wins the round', color: R.PAINT[r.winner].body, cause, you };
  }

  function updateScreens() {
    const prev = st.screen;
    st.screen = computeScreen();
    const screen = st.screen;

    $('screen-title').hidden = screen !== 'title';
    $('screen-waiting').hidden = screen !== 'waiting';
    $('screen-result').hidden = screen !== 'result';

    // Title
    const play = $('play-btn');
    play.disabled = st.conn === 'connecting';
    play.textContent = st.conn === 'connecting' ? 'Joining…' : 'Play';
    $('title-msg').textContent = st.titleMsg;

    // Waiting
    if (screen === 'waiting') {
      const you = st.playerId;
      $('wait-you').textContent = you ? 'You are ' + R.NAMES[you] + (st.isHost ? ', the host.' : '.') : '';
      $('join-url').textContent = location.host;
      const local = /^(localhost|127\.|\[::1\])/.test(location.hostname);
      const hint = $('join-hint');
      hint.hidden = !local;
      hint.textContent = local
        ? 'This page is open as ' + location.hostname
          + '. The other laptop needs the LAN address the server printed when it started.'
        : '';
      $('wait-msg').textContent = st.notice;
    }

    // Result
    if (screen === 'result') {
      const t = resultText();
      const h = $('result-title');
      h.textContent = t.title;
      h.style.color = t.color || '';
      $('result-cause').textContent = t.cause;
      $('result-you').textContent = t.you;
      $('result-score').textContent = t.score;
      $('result-host').hidden = !st.isHost;
      $('result-guest').hidden = st.isHost;
      const rb = $('restart-btn');
      rb.disabled = st.restartSent;
      // Mid-match the delay is locked, so Next round needs no delay.
      rb.textContent = st.restartSent ? 'Starting…'
        : matchOver() ? 'New match at ' + st.nextDelay + ' ms' : 'Next round';
      $('result-msg').textContent = st.notice;
    }

    // The delay, map and match-length selectors live wherever the host needs
    // them. They are locked for a whole match, so on the scorecard they only
    // show once the match is decided.
    const slot = screen === 'result' ? $('result-delay-slot') : $('wait-delay-slot');
    const hostMenu = st.isHost && (screen === 'waiting' || (screen === 'result' && matchOver()));
    const field = $('delay-field');
    if (field.parentElement !== slot) slot.append(field);
    field.hidden = !hostMenu;
    const sel = $('delay-select');
    if (document.activeElement !== sel) sel.value = String(st.nextDelay);
    sel.disabled = st.room === 'playing';

    // Map selector: hidden when the server has no map pool (no nextMap).
    const mapField = $('map-field');
    if (mapField.parentElement !== slot) slot.append(mapField);
    mapField.hidden = !hostMenu || st.nextMap === null;
    const mapSel = $('map-select');
    if (st.nextMap !== null && document.activeElement !== mapSel) mapSel.value = st.nextMap;
    mapSel.disabled = st.room === 'playing';

    const ftField = $('firstto-field');
    if (ftField.parentElement !== slot) slot.append(ftField);
    ftField.hidden = !hostMenu;
    const ftSel = $('firstto-select');
    if (document.activeElement !== ftSel) ftSel.value = String(st.nextFirstTo);
    ftSel.disabled = st.room === 'playing';

    if (screen !== prev) moveFocus(screen);
  }

  // Focus follows the screen: an actionable button on menus, the arena in play.
  function moveFocus(screen) {
    const focus = (el) => el && el.focus({ preventScroll: true });
    if (screen === 'title') focus($('play-btn'));
    else if (screen === 'waiting') focus($('back-btn'));
    else if (screen === 'result' && st.isHost) focus($('restart-btn'));
    else focus(canvas); // playing, or the guest's result
  }

  $('play-btn').addEventListener('click', connect);
  $('back-btn').addEventListener('click', leaveToTitle);

  // The selector shows the server-echoed value; Restart always uses st.nextDelay.
  $('delay-select').addEventListener('change', (e) => {
    const v = Number(e.target.value);
    if (ALLOWED_DELAYS.includes(v)) send({ type: 'setDelay', delayMs: v });
    // No updateScreens() here: the select keeps the choice until the lobby echo.
  });

  // Same pattern for the map. Blur after sending so the lobby echo (or a
  // refusal's unchanged nextMap) is what the selector shows next.
  $('map-select').addEventListener('change', (e) => {
    send({ type: 'setMap', mapId: e.target.value });
    e.target.blur();
  });

  $('firstto-select').addEventListener('change', (e) => {
    send({ type: 'setFirstTo', firstTo: Number(e.target.value) });
    e.target.blur();
  });

  $('restart-btn').addEventListener('click', () => {
    if (!st.isHost || st.room !== 'finished' || st.restartSent) return;
    if (send({ type: 'restart', roundId: st.roundId, delayMs: st.nextDelay })) st.restartSent = true;
    updateScreens();
  });
  // Holden, Dec 2: Space must not press Restart (it is the fire key). A
  // button activates on Space unless both key events are cancelled; Enter
  // and clicks still work.
  for (const type of ['keydown', 'keyup']) {
    $('restart-btn').addEventListener(type, (e) => {
      if (e.code === 'Space') e.preventDefault();
    });
  }

  // ---------------------------------------------------------------- debug panel
  // Throttled so DOM work does not compete with the render loop.
  function updateDebug() {
    const s = st.stats;
    const lines = [
      FIXTURE ? 'FIXTURE: ' + FIXTURE + ' (offline, not a real run)' : 'live server',
      'frame ' + s.frameMs.toFixed(1) + ' ms (~' + (s.frameMs ? (1000 / s.frameMs).toFixed(0) : '?') + ' Hz)'
        + '  long frames >25ms: ' + s.longFrames,
      'screen ' + st.screen + '  map ' + (st.map ? st.map.id : 'none') + '  surface ' + currentSurface(),
      'last seq ' + st.lastSeq + '  tick ' + st.lastTick,
      'out-of-order ' + s.outOfOrder + '  stale dropped ' + s.staleDropped + '  dup bounces ' + s.dupBounces,
      'input sent drive ' + st.sentInput.drive + ' turn ' + st.sentInput.turn,
      '',
      'bounceDrawn (newest first)  recv→send is this browser only:',
    ];
    for (const c of s.confirms) {
      lines.push('  #' + c.bounceId + ' r' + c.roundId + '  ' + c.recvToSendMs.toFixed(1) + ' ms'
        + (c.batch > 1 ? '  (batch of ' + c.batch + ')' : '') + (c.sent ? '' : '  NOT SENT'));
    }
    $('debug').textContent = lines.join('\n');
  }

  // ---------------------------------------------------------------- boot
  window.BankshotInput.renderControls($('title-controls'));
  $('debug').hidden = !DEBUG;
  if (DEBUG) setInterval(updateDebug, 250);
  updateScreens();
  requestAnimationFrame(frame);

  // For poking at state from DevTools while testing.
  window.__bankshot = st;
})();

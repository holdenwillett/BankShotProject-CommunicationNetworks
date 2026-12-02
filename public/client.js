// client.js: browser side of Bankshot (Holden).
//
// Responsibilities: join screen, WebSocket, keyboard input, the render loop,
// the bounce cue, and sending bounceDrawn once the cue has been drawn.
// The server is authoritative: this file never moves tanks or shells itself;
// it only draws the latest positions the server sent.
//
// Message contract: docs/PROTOCOL.md (PROPOSAL, needs Henry's review).
//
// URL options:
//   ?fixture            run against the offline fixture (public/fixture.js), no server
//   ?fixture=burst      fixture scenario: 2 bounces in one tick, then a bounce + end together
//   &as=p2&delay=200    fixture: be P2 and receive server messages held by 200 ms
//   ?debug              show the timing/diagnostics panel (always on in fixture mode)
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

  // ---------------------------------------------------------------- state
  const st = {
    socket: null,
    conn: 'idle', // idle | connecting | open | closed
    playerId: null,
    isHost: false,
    runId: null,
    room: 'waiting', // waiting | playing | finished (server's room status)
    nextDelay: 0, // server-echoed delay for the next round
    notice: '',

    roundId: null,
    activeDelay: null, // delay latched for the current round (from start/state)
    arena: Object.assign({}, DEFAULT_ARENA),
    tanks: [],
    shells: [],
    lastSeq: -1,
    lastTick: -1,
    result: null, // { winner, shooter, eliminated }
    restartSent: false,

    // Bounce cues. key = runId|roundId|bounceId
    cues: new Map(), // key -> { runId, roundId, bounceId, x, y, recvAt, drawnAt }
    seenBounces: new Set(), // every key ever received in this run (dedup)
    latestBounceId: null,

    held: { KeyW: false, KeyS: false, KeyA: false, KeyD: false },
    sentInput: { drive: 0, turn: 0 },

    stats: {
      outOfOrder: 0,
      staleDropped: 0,
      dupBounces: 0,
      confirms: [], // last few { bounceId, roundId, recvToSendMs, batch }
      frameMs: 0,
      longFrames: 0,
      framesSeen: 0,
    },
  };

  const $ = (id) => document.getElementById(id);
  const canvas = $('arena');
  const renderer = R.createRenderer(canvas);

  // ---------------------------------------------------------------- connection
  function connect() {
    if (st.conn === 'connecting' || st.conn === 'open') return;
    st.conn = 'connecting';
    st.notice = '';
    let sock;
    if (FIXTURE) {
      sock = new window.BankshotFixture.FixtureSocket({
        scenario: FIXTURE,
        role: (params.get('as') || 'p1').toUpperCase(),
        delayMs: Number(params.get('delay') || 0),
      });
    } else {
      const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
      sock = new WebSocket(proto + '//' + location.host + WS_PATH);
    }
    st.socket = sock;
    sock.onopen = () => {
      st.conn = 'open';
      updateSidebar();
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
      st.conn = 'closed';
      st.socket = null;
      clearHeld();
      // A dropped connection ends this pairing for us: no stale cue, input or winner survives.
      resetRun(null);
      if (!st.notice) st.notice = 'Disconnected from the server.';
      showJoin(st.notice);
      updateSidebar();
    };
    sock.onerror = () => {
      st.notice = 'Could not reach the game server at ' + location.host + '.';
    };
    hideJoin();
    updateSidebar();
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
            st.tanks = [];
            st.shells = [];
            st.cues.clear();
            st.latestBounceId = null;
          }
          st.room = msg.room;
        }
        if (ALLOWED_DELAYS.includes(msg.nextDelay)) st.nextDelay = msg.nextDelay;
        st.restartSent = false;
        st.notice = msg.message || '';
        break;

      case 'full':
      case 'error':
        st.notice = msg.message || (msg.type === 'full' ? 'The room is full.' : 'Server error.');
        console.warn('[bankshot]', msg.type, st.notice);
        if (msg.type === 'full') showJoin(st.notice);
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
        if (msg.arena) st.arena = Object.assign({}, DEFAULT_ARENA, msg.arena);
        st.tanks = msg.tanks || [];
        st.shells = msg.shells || [];
        st.result = null;
        st.room = 'playing';
        st.restartSent = false;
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
        if (typeof msg.delayMs === 'number') st.activeDelay = msg.delayMs;
        break;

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
        break;
      }

      case 'end':
        if (!sameRun(msg)) return;
        if (msg.roundId !== st.roundId) {
          st.stats.staleDropped++;
          return;
        }
        checkSeq(msg);
        st.result = { winner: msg.winner, shooter: msg.shooter, eliminated: msg.eliminated };
        if (msg.tanks) st.tanks = msg.tanks;
        if (msg.shells) st.shells = msg.shells;
        st.room = 'finished';
        clearHeld();
        break;

      default:
        console.debug('[bankshot] unhandled message', msg);
        return;
    }
    updateSidebar();
  }

  // ---------------------------------------------------------------- render loop
  // Ordering inside one animation frame is the measurement hook:
  //   1. snapshot which cues have never been drawn
  //   2. draw the whole scene, including those cues
  //   3. after the canvas calls return, send one bounceDrawn per newly drawn cue
  // Draw calls returning is NOT the same as pixels on the display; see
  // docs/PROCESS_LOG.md, assumption A1.
  function frame() {
    const now = performance.now();
    const st_ = st.stats;
    if (st_.lastFrameAt !== undefined) {
      const dt = now - st_.lastFrameAt;
      st_.frameMs = st_.frameMs ? st_.frameMs * 0.9 + dt * 0.1 : dt;
      if (dt > 25) st_.longFrames++;
    }
    st_.lastFrameAt = now;
    st_.framesSeen++;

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
        st_.confirms.unshift({
          bounceId: c.bounceId,
          roundId: c.roundId,
          recvToSendMs: drawnAt - c.recvAt,
          batch: newlyDrawn.length,
          sent: ok,
        });
      }
      st_.confirms.length = Math.min(st_.confirms.length, 12);
    }

    requestAnimationFrame(frame);
  }

  function buildScene(cueViews) {
    const delay = st.activeDelay;
    const roundText = st.roundId === null ? 'Round —' : 'Round ' + st.roundId;
    const delayText = typeof delay === 'number'
      ? 'P2 delay ' + delay + ' ms'
      : 'P2 delay — (next ' + st.nextDelay + ' ms)';
    return {
      arena: st.arena,
      you: st.playerId,
      tanks: st.tanks,
      shells: st.shells,
      cues: cueViews,
      latestBounceId: st.latestBounceId,
      hud: { status: statusText(), roundText, delayText },
      overlay: overlay(),
      fixture: !!FIXTURE,
    };
  }

  function statusText() {
    if (st.conn !== 'open') return st.conn === 'connecting' ? 'Connecting…' : 'Not connected';
    if (st.room === 'playing') return 'Playing' + (st.isHost ? ' · host' : '');
    if (st.room === 'finished') return 'Round over' + (st.isHost ? ' · host' : '');
    return 'Waiting for opponent' + (st.isHost ? ' · host' : '');
  }

  function overlay() {
    if (st.conn !== 'open') return null;
    if (st.result) {
      const w = st.result.winner;
      const title = w ? R.NAMES[w] + ' wins' : 'Draw';
      let sub = '';
      if (!w) sub = 'Both tanks hit in the same tick.';
      else if (st.playerId) sub = w === st.playerId ? 'You win.' : 'You were knocked out.';
      if (w && st.result.eliminated && st.result.eliminated === st.result.shooter) sub += ' (own shot)';
      sub += st.isHost ? '  Host: press Restart.' : '  Waiting for host to restart.';
      return { title, subtitle: sub.trim(), color: w ? R.playerColor(w) : null };
    }
    if (st.room === 'waiting') {
      return { title: 'Waiting for opponent', subtitle: 'Second laptop opens http://' + location.host };
    }
    return null;
  }

  // ---------------------------------------------------------------- input
  function isTypingTarget(el) {
    return el && (el.tagName === 'INPUT' || el.tagName === 'SELECT' || el.tagName === 'TEXTAREA');
  }

  function syncInput() {
    const h = st.held;
    const drive = (h.KeyW ? 1 : 0) - (h.KeyS ? 1 : 0);
    const turn = (h.KeyD ? 1 : 0) - (h.KeyA ? 1 : 0);
    if (drive === st.sentInput.drive && turn === st.sentInput.turn) return;
    if (st.room !== 'playing' || st.roundId === null) return;
    if (send({ type: 'input', roundId: st.roundId, drive, turn })) {
      st.sentInput = { drive, turn };
    }
  }

  function clearHeld() {
    for (const k in st.held) st.held[k] = false;
    syncInput();
  }

  window.addEventListener('keydown', (e) => {
    if (isTypingTarget(e.target)) return;
    if (e.code in st.held) {
      e.preventDefault();
      if (!st.held[e.code]) {
        st.held[e.code] = true;
        syncInput();
      }
    } else if (e.code === 'Space') {
      // Always swallow Space so it never scrolls or "clicks" a focused button.
      e.preventDefault();
      if (!e.repeat && st.room === 'playing' && st.roundId !== null) {
        send({ type: 'fire', roundId: st.roundId });
      }
    }
  });

  window.addEventListener('keyup', (e) => {
    if (e.code in st.held) {
      e.preventDefault();
      st.held[e.code] = false;
      syncInput();
    } else if (e.code === 'Space') {
      e.preventDefault();
    }
  });

  window.addEventListener('blur', clearHeld);
  document.addEventListener('visibilitychange', () => {
    if (document.hidden) clearHeld();
  });

  // ---------------------------------------------------------------- DOM: join, sidebar, host controls
  function showJoin(message) {
    $('join').hidden = false;
    $('join-msg').textContent = message || '';
    $('join-btn').textContent = st.conn === 'closed' ? 'Rejoin' : 'Join game';
  }
  function hideJoin() {
    $('join').hidden = true;
  }

  $('join-btn').addEventListener('click', () => {
    connect();
    $('join-btn').blur();
  });

  // Host delay selector. Henry owns the selector behavior on the server; this is
  // only the control. The selector and Restart use st.nextDelay, which is
  // the value the server echoed back, never an unconfirmed local choice.
  $('delay-select').addEventListener('change', (e) => {
    const v = Number(e.target.value);
    if (ALLOWED_DELAYS.includes(v)) send({ type: 'setDelay', delayMs: v });
    e.target.blur();
    // No updateSidebar() here: the select keeps the user's choice until the
    // server's lobby echo arrives and handleMessage refreshes it.
  });

  $('restart-btn').addEventListener('click', (e) => {
    e.target.blur();
    if (!st.isHost || st.room !== 'finished' || st.restartSent) return;
    if (send({ type: 'restart', roundId: st.roundId, delayMs: st.nextDelay })) st.restartSent = true;
    updateSidebar();
  });

  function updateSidebar() {
    const you = st.playerId;
    const youEl = $('side-you');
    youEl.textContent = you ? R.NAMES[you] + (st.isHost ? ' (host)' : '') : '—';
    youEl.style.color = you ? R.playerColor(you) : '';
    $('side-status').textContent = statusText();
    $('side-run').textContent = st.runId || '—';
    $('side-round').textContent = st.roundId === null ? '—' : String(st.roundId);
    $('side-delay').textContent = st.activeDelay === null ? '—' : st.activeDelay + ' ms';
    $('side-next').textContent = st.nextDelay + ' ms';

    const hostPanel = $('host-panel');
    hostPanel.hidden = !(st.conn === 'open' && st.isHost);
    const sel = $('delay-select');
    if (document.activeElement !== sel) sel.value = String(st.nextDelay);
    sel.disabled = st.room === 'playing';
    const rb = $('restart-btn');
    rb.hidden = st.room !== 'finished';
    rb.disabled = st.restartSent;
    rb.textContent = st.restartSent ? 'Restarting…' : 'Restart at ' + st.nextDelay + ' ms';

    $('guest-wait').hidden = !(st.conn === 'open' && !st.isHost && st.room === 'finished');
    $('notice').textContent = st.notice;
  }

  // Throttled so DOM work does not compete with the render loop.
  function updateDebug() {
    if (!DEBUG) return;
    const s = st.stats;
    const lines = [
      FIXTURE ? 'FIXTURE: ' + FIXTURE + ' (offline, not a real run)' : 'live server',
      'frame ' + s.frameMs.toFixed(1) + ' ms (~' + (s.frameMs ? (1000 / s.frameMs).toFixed(0) : '?') + ' Hz)'
        + '  long frames >25ms: ' + s.longFrames,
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
  $('debug').hidden = !DEBUG;
  $('debug-card').hidden = !DEBUG;
  if (DEBUG) setInterval(updateDebug, 250);
  if (FIXTURE) {
    connect(); // no seat to protect offline; skip the join click
  } else {
    showJoin('');
  }
  updateSidebar();
  requestAnimationFrame(frame);

  // For poking at state from DevTools while testing.
  window.__bankshot = st;
})();

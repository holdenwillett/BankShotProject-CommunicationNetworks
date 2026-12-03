// input.js: keyboard bindings for Bankshot (Holden).
//
// One table, BINDINGS, drives both the keyboard handling and the controls
// strip on the title screen, so changing a key here updates both.
(function () {
  'use strict';

  const BINDINGS = [
    {
      action: 'drive',
      text: 'drive and reverse',
      keys: [{ code: 'KeyW', label: 'W', value: 1 }, { code: 'KeyS', label: 'S', value: -1 }],
    },
    {
      action: 'turn',
      text: 'turn to aim',
      keys: [{ code: 'KeyA', label: 'A', value: -1 }, { code: 'KeyD', label: 'D', value: 1 }],
    },
    {
      action: 'fire',
      text: 'fire (3 shots, then reload)',
      keys: [{ code: 'Space', label: 'Space' }],
    },
    {
      action: 'use',
      text: 'use power-up',
      keys: [{ code: 'KeyE', label: 'E' }],
    },
  ];

  const byCode = new Map();
  for (const b of BINDINGS) for (const k of b.keys) byCode.set(k.code, { action: b.action, value: k.value });

  // Builds "<kbd>W</kbd> / <kbd>S</kbd> drive and reverse" rows from BINDINGS.
  function renderControls(container) {
    container.textContent = '';
    for (const b of BINDINGS) {
      const row = document.createElement('div');
      row.className = 'control';
      const keys = document.createElement('span');
      keys.className = 'keys';
      b.keys.forEach((k, i) => {
        if (i > 0) keys.append(' / ');
        const kbd = document.createElement('kbd');
        kbd.textContent = k.label;
        keys.append(kbd);
      });
      const text = document.createElement('span');
      text.textContent = b.text;
      row.append(keys, text);
      container.append(row);
    }
  }

  // Focused controls handle their own keys (Space/Enter activate a button).
  function isInteractive(el) {
    if (!el || !el.tagName) return false;
    return ['BUTTON', 'SELECT', 'INPUT', 'TEXTAREA', 'A'].includes(el.tagName);
  }

  // opts: { onAxes(drive, turn), onFire(), onUse() }
  function createInput(opts) {
    const held = new Set();
    // A Space press that started on a button (e.g. activating Play) must
    // never turn into a shot, even if a round starts before Space is released.
    let spaceFromUI = false;

    function axes() {
      let drive = 0;
      let turn = 0;
      for (const code of held) {
        const b = byCode.get(code);
        if (b.action === 'drive') drive += b.value;
        if (b.action === 'turn') turn += b.value;
      }
      return { drive: Math.sign(drive), turn: Math.sign(turn) };
    }

    function emit() {
      const a = axes();
      opts.onAxes(a.drive, a.turn);
    }

    window.addEventListener('keydown', (e) => {
      const b = byCode.get(e.code);
      if (!b) return;
      if (isInteractive(e.target)) {
        if (b.action === 'fire') spaceFromUI = true;
        return;
      }
      e.preventDefault(); // no page scroll on Space
      if (b.action === 'fire') {
        if (!e.repeat && !spaceFromUI) opts.onFire();
        return;
      }
      if (b.action === 'use') {
        if (!e.repeat && opts.onUse) opts.onUse();
        return;
      }
      if (!held.has(e.code)) {
        held.add(e.code);
        emit();
      }
    });

    window.addEventListener('keyup', (e) => {
      const b = byCode.get(e.code);
      if (!b) return;
      if (b.action === 'fire') {
        spaceFromUI = false;
        return;
      }
      if (b.action === 'use') return;
      if (held.delete(e.code)) emit();
    });

    function clear() {
      held.clear();
      emit();
    }
    window.addEventListener('blur', clear);
    document.addEventListener('visibilitychange', () => {
      if (document.hidden) clear();
    });

    return { axes, clear };
  }

  window.BankshotInput = { BINDINGS, renderControls, createInput };
})();

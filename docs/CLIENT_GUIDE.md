# Client guide: cleaning up the browser side

**Status:** written Dec 1 as a proposal from Henry's side, with Claude. Since Dec 2 Henry and Holden
both work on the whole stack (`AGENTS.md`), so read this before restructuring `public/`, whoever you
are. If you disagree with something, say why in the Process Log or edit this file. Have the other
person review the PR, because the measurement depends on parts of the client.

## What the server expects from the client today

- `public/` is plain HTML, CSS and JavaScript with **no build step**. The Go server embeds the folder into
  its binary (`//go:embed public` in `main.go`) and serves it as-is. The TA runs one binary or
  `go run .` with no Node, npm or bundler.
- The homelab Mac mini (`http://192.168.50.218:8090`) serves the copy built into its binary. A client
  change shows up there only after `make homelab`.
- The browser–server messages are fixed by `docs/PROTOCOL.md`. On the server side, field names are
  pinned by `server/proto/proto_test.go`.

## Rules any client change must keep

1. **Render, then confirm, in one animation frame.** `frame()` in `client.js` draws the scene, including
   every not-yet-drawn bounce cue. Only *after* the canvas calls return does it send one `bounceDrawn` per
   newly drawn cue. That ordering *is* the measurement (Process Log A1). Don't move the send earlier,
   into a promise or timer, or behind other rendering work.
2. **Nothing else heavy on the main thread during play.** Extra work per animation frame or per WebSocket
   message adds frame jitter, which shows up directly in the ACK gap (A2, A10). Check `?debug` (frame ms
   and long frames) before and after a change.
3. **Same messages, same field names.** Change `docs/PROTOCOL.md` first, then both halves. A renamed field
   is silently dropped, not reported (A13).
4. **Camera-readable HUD.** The player label, round, P2 delay and the large "Bounce #N" label must be
   legible in one phone shot of both screens (A8, A9). This matters more for the grade than any visual
   polish elsewhere.
5. **No build step**, unless the built output is committed to `public/` and the TA never has to run Node.
   Talk to Henry first, since it changes `main.go`'s embed, the README and the ZIP.

## Should we use a framework? (Angular evaluated)

Recommendation: **no Angular. Keep plain JavaScript, split it into ES modules, and clean up the CSS.**

| | Angular | Plain JS + ES modules (recommended) | Preact + `htm` or Lit, vendored |
|---|---|---|---|
| What it would manage | Only the sidebar, about a dozen elements. The arena is a `<canvas>` drawn by `render.js`, which Angular doesn't help with. | Everything, as today | The sidebar, as components |
| Build step | Yes: Angular CLI, npm, TypeScript. Brings back the Node toolchain the server just moved away from, and complicates `make homelab`, the ZIP and the TA's run. | None. `<script type="module">` loads in the browser directly. | None, if the library is vendored as one file in `public/` |
| Effect on the measurement | By default, change detection runs after every animation frame, WebSocket message and timer, on the same thread that draws the cue and sends `bounceDrawn`. That can be avoided (run outside the zone, or zoneless mode), but it's one more thing to get right. | No new per-frame work | Small, but the sidebar must not re-render on every snapshot |
| Effort by Dec 6 | High: modules, components, services, RxJS | Low | Low–medium |

Suggested cleanup, in order of value:

1. **HUD legibility for the video:** larger, high-contrast "Bounce #N", player, round and delay (A9).
2. **Split `client.js` into ES modules,** e.g. `net.js` (socket, message handling), `input.js`, `sidebar.js`
   and the render loop. The Go server and build are unchanged.
3. **Move the inline `<style>` to `style.css`** and use CSS variables for the player colors. Add clear
   button and selector states (disabled, waiting, host-only).

## Working on the client

- **Run the server locally against your working copy:** `go run . -public ./public`. Then open the printed
  URL in two windows. Reload to see changes; no rebuild needed.
- **Offline:** `?fixture` (and `?fixture=burst`, `&as=p2&delay=200`) runs the client with no server.
- **Debug panel:** add `?debug` to the page URL for frame timing, out-of-order or stale counts, and
  per-bounce receive-to-send times.
- **Timing check:** `go run . -public ./public -debug` also writes `logs/delivery-*.csv`.
  `make summary LOGS=logs` prints the ACK-gap table.

## Before merging a client change

- [ ] Take a known-good baseline first: play a round against the current `main` (two tabs or two laptops)
      and keep the CSV.
- [ ] Run `go run . -public ./public` and open the printed URL with `?debug` in two windows. Both see the
      same "Bounce #N". `logs/<runId>.csv` gets `complete` rows. The debug panel shows 0 out-of-order,
      0 stale, 0 duplicate.
- [ ] Self-knockout, a win for each side, a draw if you can stage it, host restart at 0/100/200, and the
      guest cannot restart or change the delay.
- [ ] `?debug` frame time and long-frame count are no worse than the baseline.
- [ ] `docs/PROTOCOL.md` updated if any message changed. Then `make test` on the server side.
- [ ] After the PR is reviewed and merged, the homelab serves the new client on its own (automatic
      deploy; check the Actions tab). `make homelab` still works by hand.

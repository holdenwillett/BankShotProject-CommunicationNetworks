# Bankshot Process Log

Dated record of what we built, what we tested, and what we decided. It is appended to the final report.

**Rule:** anything Holden and Henry have not tested themselves stays marked **UNVERIFIED**. An AI
suggestion, a fixture run, or a reasonable expectation is not a test result.

## Entry format

Add newest entries at the bottom. Keep each one short.

```
### YYYY-MM-DD: <short title>
- Tested by: <Holden / Henry / both>, <which laptops, browser + version>
- Setup: <run_id, delay setting, scenario, anything non-default>
- What Claude suggested: <the suggestion or expectation being tested>
- What we observed: <numbers, what we saw on screen/video/capture; paste the actual values>
- What we changed or kept: <the code/plan change, or "kept as is" and why>
- Assumption status: <A# → VERIFIED / FAILED / STILL UNVERIFIED (why)>
- Evidence: <CSV file + row, video file + timestamp, pcap + packet numbers>
```

## Entries

_No team test results recorded yet._

### 2026-12-01: Browser side started (build only, not a test result)
- Built by: Holden with Claude
- What was built: `public/index.html`, `public/client.js`, `public/render.js`, offline
  `public/fixture.js`, and the proposed message contract `docs/PROTOCOL.md`.
- What Claude checked: the fixture page in a single desktop browser: bounce cue and "Bounce #N"
  label, two cues confirmed in one frame, a bounce and the end in the same tick, host Restart at
  a chosen delay, W/A/D input, clear-on-blur, and Space to fire.
- Not yet done: nothing has run against Henry's server, on two laptops, or on camera. Every
  assumption below is still UNVERIFIED.

### 2026-12-01: Simultaneous-hit rule decided (decision, not a test result)
- Decided by: Holden
- What Claude suggested: if both tanks are hit in the same server tick, call the round a draw.
- What we decided: draw. `end` carries `winner: null`, `shooter: null`, `eliminated: null`, and both
  tanks `alive: false`. Hits in different ticks still go to the earlier contact.
- What we changed: `docs/PROTOCOL.md` records the rule; `public/client.js` shows "Draw" with
  "Both tanks hit in the same tick." Henry still has to implement it in `server/game.js`.
- Status: UNVERIFIED. It still needs a same-tick double hit staged on two laptops.

### 2026-12-01: Go server, first milestone path built (build only, not a test result)
- Built by: Henry with Claude
- What was built: the server is now Go (Holden agreed to the switch from Node). `main.go` plus
  `server/game` (wall bounces, swept, corners), `server/room` (seats, round start, a demo test shell,
  bounces sent from the tick that detects them, 20 Hz state), `server/web` (HTTP + WebSocket on one
  port), `server/measure` (CSV rows). The name `server/game.js` in the entry above is now `server/game`.
- What Claude checked: `go test -race ./...` passes (wall, corner, flush-fire and expiry cases;
  JSON field names against `client.js`; a two-client WebSocket round trip). A smoke run of the real
  binary on one machine with two scripted clients wrote
  `…,1,1,0,3084.284,3084.627,0.343,complete`.
- Not yet done: no browser, no second laptop, no homelab run. Hits, driving, restart and the P2 delay
  are later chunks. Every assumption is still UNVERIFIED.

### 2026-12-01: Complete duel on the server (build only, not a test result)
- Built by: Henry with Claude
- What was built: driving (W/S, A/D held input), shell–tank hits found along each shell's swept path
  (earliest wall or tank contact first), the shooter ignored until the shell's first bounce,
  first hit loses, both tanks hit in one tick is a draw (`end` with `winner: null`), the scene freezes
  at `end`, and host-only `restart` for the finished round at 0/100/200 ms. The demo test shell is now
  off by default (`-test-shell` turns it on).
- What Claude checked: `go test -race ./...` passes, including self-knockout from both seats, a bounce
  and an `end` in the same tick (bounce first), invalid restarts ignored, and a double-clicked restart
  starting one round. A scripted two-client run of the real binary: P1 fired, both got the same `end`
  (P1 wins, tick 111), and the host's restart started round 2 with `delayMs: 100`.
- Not yet done: no browser or second laptop yet. The 100/200 ms values are only labels until the P2
  hold queue lands in Chunk 3.

### 2026-12-01: Point-blank wall shots and tank collision decided (decision + build, not a test result)
- Decided by: Henry
- Point-blank: a tank that fires with its barrel against a wall is knocked out by its own shell
  (it bounces at once, and the shooter is a valid target after the first bounce). Kept as built;
  `server/game` tests pin it.
- Collision: tanks cannot drive through each other. A tank whose move would overlap the other is
  pushed back out to touching distance along the line between centers, so a head-on drive stops at
  contact and an off-center one slides around. Tanks never push each other. Shell–tank hits are
  unchanged.
- What Claude checked: `go test -race ./...` passes, including head-on, both-driving, sliding,
  reversing, turning in place, and the arena-edge and coincident-center guards, with no overlap
  after any step.
- Status: UNVERIFIED on two laptops. Holden should try how sliding around the other tank feels.

### 2026-12-01: P2 hold queue, delay selector, row timeout (build only, not a test result)
- Built by: Henry with Claude
- What was built: `server/delivery`, one first-in, first-out queue per browser. Each message is due
  at enqueue time + its hold and is released by the queue's own timer, not the 60 Hz tick. P2's
  `start`/`state`/`bounce`/`end` get the round's delay; everything else (and all of P1's) gets 0.
  Lobby messages to P2 queue behind held gameplay, so they can't overtake an `end`. The survivor's
  queue is emptied when a pairing ends. `setDelay` is host-only, between rounds, 0/100/200;
  unconfirmed CSV rows are written after 5 s. `-debug` writes per-message enqueue/release/write times.
- What Claude checked: `go test -race ./...` passes, including order across a rematch at a shorter
  delay, a WebSocket test where P2's `start` arrives at least 90 ms after P1's at 100 ms, and the 5 s
  timeout. Smoke run of the real binary on **one machine over loopback** at 200 ms with scripted
  clients that confirm on receipt: `delta_ms` 200.064 and 200.305; across 119 held P2 messages the
  actual hold was min 200.007, median 200.429, max 201.050 ms.
- Not yet done: nothing over Wi-Fi, in a browser, or on two laptops. A4 and A5 stay UNVERIFIED: the
  loopback numbers only show the queue itself, not the network or rendering.

### 2026-12-01: Server deployed to the homelab Mac mini (deploy + scripted run, not a team test)
- Deployed by: Henry with Claude
- What was built: `make homelab` / `deploy/homelab.sh`. It installs a per-user launchd agent
  `com.bankshot.server` on the Mac mini, serving on :8090 with `-debug`. Everything is in `~/bankshot`
  except `~/Library/LaunchAgents/com.bankshot.server.plist`. It uses `ProcessType Interactive` so macOS
  doesn't coalesce the queue's timers. `make dist` builds release binaries for four platforms.
- What Claude checked: other services untouched (same listening ports plus 8090, all 13 containers
  at their old uptimes, only our plist changed in LaunchAgents). A redeploy stopped and restarted
  only our agent. A scripted round from one laptop (`henryxps`, Wi-Fi) with **both** scripted clients
  on that laptop at 100 ms: three bounces, `delta_ms` 99.291, 100.393, 99.050; P2's 141 held
  messages were held min 100.002, median 100.070, max 101.984 ms. Run `20261201-220600-525f`, CSVs in
  `logs/homelab/` locally and `~/bankshot/logs/` on the Mac.
- Note: two gaps are under 100 ms because each confirmation also crosses Wi-Fi back to the server,
  and P1's trip took slightly longer those times. That is the return-path jitter the plan's §7
  analysis needs to discuss.
- Not yet done: two physical laptops, real browsers, camera. Still UNVERIFIED for every assumption.

### 2026-12-01: Results summary and submission ZIP (build only, not a test result)
- Built by: Henry with Claude
- What was built: `cmd/summarize` / `make summary` prints the §7 log columns (complete/attempted,
  median and range of `delta_ms`, difference from the 0 ms median) and the queue's actual hold per
  requested hold. `make zip TEAM=<prefix>` packages committed source plus the four binaries.
- What Claude checked: `go test -race ./...` passes. `make summary` on the Dec 1 homelab smoke-run logs
  gives 100 ms: 3/3, median 99.3 (99.0 to 100.4). A test ZIP extracted on this laptop built from
  source and its Linux binary served the page.
- Not yet done: the team prefix for file names is unknown; real experiment data.

### 2026-12-01: Go review fixes (build only, not a test result)
- Reviewed by: Claude (`/ecc:go-review`); fixed with Henry's go-ahead. `go vet`, `staticcheck` and
  `govulncheck` were clean before and after.
- Fixed: `make zip` refuses a dirty tree, since the binaries would not match the zipped source.
  Each connection now gets a ping every 5 s and is dropped after 5 s without an answer, so a laptop
  that sleeps or loses Wi-Fi frees its seat in about 10 s instead of minutes. The HTTP server has a
  10 s `ReadHeaderTimeout`. A normal disconnect no longer logs a false "closing the connection" line.
- What Claude checked: new tests for each fix. The heartbeat test was confirmed to fail with the
  heartbeat disabled. The zip check was tested in a throwaway clone (dirty refused, `FORCE=1` and a
  clean tree allowed).
- Low findings also fixed: `room.New` rejects a bad config, the run ID survives a failed random
  source, a timed-out HTTP shutdown is logged, `make homelab` runs the tests first, and each `Hub`
  method has its own doc comment. The "per-tick allocation" finding was wrong: a test showed `Step`
  already makes zero allocations, so the code was left alone and the test kept as a guard.
- Open: the ping adds a few bytes every 5 s per connection. Check in the Wireshark capture that it
  sits apart from bounce traffic (A7).

## Assumptions to test

Status values: UNVERIFIED → VERIFIED or FAILED, with a link to the entry that settled it.
The first eight bear directly on bounce timing and the 0/100/200 ms delay.

| # | Assumption | Why it matters | How to test | Status |
|---|---|---|---|---|
| A1 | `bounceDrawn` sent after the canvas draw calls return happens at about the same time the cue is visible. | Draw calls return before the compositor puts pixels on the panel, usually 1–3 refresh intervals later (≈17–50 ms at 60 Hz), and that lag can differ by laptop. If it differs, the ACK gap and the video gap disagree by a constant. | At 0 ms, compare the median ACK gap with the median video gap over the same bounces. They should agree within about one camera frame. | UNVERIFIED |
| A2 | Both browsers draw at a steady ~60 Hz while the tab is in front. | A cue waits for the next animation frame. A throttled tab (battery saver, hidden, minimized, other window focused) can wait hundreds of ms or never confirm. In Claude's in-app preview pane, frames ran at about 6 Hz and receive→send was 400–800 ms. That was not a team test, but it shows how large this effect can get. | Open both laptops with `?debug`. Read "frame … ms" and "long frames" during the pilot. Note each display's refresh rate (60/120/144 Hz) and whether it's plugged in. | UNVERIFIED |
| A3 | The 0 ms baseline is **not** zero, and that's expected. | Laptop mode: P1's browser runs on the host (loopback), but P2's bounce and confirmation both cross Wi-Fi. Homelab mode: both players cross the network, so the baseline should be closer to zero but still not exactly zero (two different laptops and paths). The homelab is on Wi-Fi as of Dec 1 (Ethernet to check). Expect a small positive gap at 0 ms with occasional spikes. | Run the 0 ms set first. Report its median and range, and subtract it from the 100 and 200 ms medians. | UNVERIFIED |
| A4 | The hold applies once, only to server→P2 messages. Input and `bounceDrawn` are not held. | If the return path were also held, the gap would approach 2× the setting (≈400 ms at 200). | At 200 ms, (median gap) − (0 ms median) should be close to 200, not 400. In Wireshark, P2's `bounceDrawn` should follow P2's `bounce` within a frame or two. | UNVERIFIED |
| A5 | The P2 queue releases each message close to its due time. | If the queue is drained on the 60 Hz tick, delivery can be up to 16.7 ms late (100 → 100–117 ms). Timers can also fire late when the event loop is busy. | Run the server with `-debug` and report the distribution of `actual_hold_ms` for P2's held messages from `logs/delivery-*.csv`, not just the setting. The queue drains on its own timer, not the tick (Dec 1). | UNVERIFIED |
| A6 | `bounce` is sent the moment the simulation detects contact, not held for the next 20 Hz snapshot. | Batching with snapshots adds 0–50 ms to both players. It mostly cancels in the gap but blurs the video. | In the capture, bounce frames should appear between state frames. In the CSV, bounce ticks should not all be multiples of 3. | UNVERIFIED |
| A7 | Small WebSocket frames leave immediately (no Nagle coalescing). | Coalescing would add irregular delays to tiny frames like `bounceDrawn`. Go enables `TCP_NODELAY` on TCP connections by default, but we haven't confirmed that for our setup. | In Wireshark, each `bounce` and `bounceDrawn` should be its own TCP segment, with no regular ~40 ms or ~200 ms stalls. | UNVERIFIED |
| A8 | The phone video can resolve the delay. | At 30 fps each "first visible frame" is quantized to 33 ms, a third of the 100 ms effect. Phones often record variable frame rate. | Check the clip's real frame rate in the file metadata. Prefer 120/240 fps slow-motion if the label stays readable. Use frame timestamps when the rate is variable. | UNVERIFIED |
| A9 | The "Bounce #N" label is readable in one phone shot of both screens, and the first frame showing it is identifiable. | If the label can't be read, the event can't be matched across log, video and capture. | Record the plan's pilot clip and play it back frame by frame before collecting the full set. | UNVERIFIED |
| A10 | The host laptop keeps up while running the server, P1's browser and Wireshark. | Slow P1 frames would make P1 confirm late and push the gap negative. | Watch the `?debug` long-frame count on the host during a capture. | UNVERIFIED |
| A11 | Both laptops use the same browser, with Wi-Fi power saving off (plugged in). | Different compositors, or Wi-Fi power-save wakeups (tens to 100+ ms), change the baseline and the spread. | Record the browser and version, OS, refresh rate and power state for both machines in the first test entry. | UNVERIFIED |
| A12 | Drawing shells at raw 20 Hz snapshot positions (no interpolation) is acceptable. | The marker can appear while the drawn shell still looks short of the wall (up to ~50 ms). It's visual only; cue timing doesn't depend on it. | Watch the pilot clip and decide whether viewers find it confusing. | UNVERIFIED |
| A13 | The proposed message fields in `docs/PROTOCOL.md` match Henry's server. | Any mismatch silently drops messages. | First joint run: the `?debug` panel shows no stale, out-of-order or duplicate counts, and the CSV gets complete rows. | UNVERIFIED |

## Open decisions (Holden)

- ~~Simultaneous hits~~: decided Dec 1. Same tick → draw (see the entry above).
- **Gameplay constants** (speeds, cooldown, radii): proposed in `docs/PROTOCOL.md`; tune on both laptops.
- **Trial count per delay:** choose after the pilot (implementation plan §7).
- ~~Firing point-blank into a wall~~: decided Dec 1 (Henry). The shooter is knocked out (see the entry above).
- ~~Tanks overlapping each other~~: decided Dec 1 (Henry). Tanks block each other (see the entry above).

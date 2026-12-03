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

### 2026-12-02: Menus and toy-tank look from Holden's UI plan (build only, not a test result)
- Built by: Holden with Claude, following Holden's UI plan (title, waiting, playing, result screens;
  toy tanks; play surfaces).
- What was built:
  - **Screens:** a title screen (BANKSHOT, **Play**, "Two players · Same Wi-Fi", and a controls
    strip generated from the key bindings in `public/input.js`) that takes no seat until Play.
  - A waiting screen with the join address, the host's delay selector and **Back to title**. A full
    room keeps the visitor on the title with "Both seats are occupied", and an opponent leaving
    shows the server's reason on the waiting screen.
  - A result scorecard over the frozen field that leaves "Bounce #N" visible. It names a self-hit
    ("P1 was hit by their own ricochet"), shows Restart and the delay selector to the host, and
    "Waiting for host" to the guest.
  - **Focus:** focus moves to the arena in play and to Play, Back or Restart on menus. A Space press
    that activates a button never fires a shot.
  - **Art:** overhead toy tanks (tracks, hull, turret, barrel, contact shadow, label chip under the
    tracks) and outlined plastic shells, on a wooden table, tiled floor or woven rug inside a
    plastic rim. Round, player and P2 delay sit on paper labels above the field.
  - **Layout:** the whole board scales to fit the window. CSS moved to `public/style.css`.
- Map handling: `docs/PROTOCOL.md` now proposes an optional `map` field on `start` (surface plus
  obstacle boxes). Until the server sends it, the client chooses the surface from `roundId`
  (pool: wood, tile), so both screens agree and each rematch changes surface. `?surface=` pins one
  screen's surface. Props are drawn only when `map.obstacles` arrives.
- What Claude checked (fixture only, one browser): title → Play by keyboard → waiting → Back; the
  room-full message; Space on Play and on Restart did not fire; host and guest scorecards for a
  hit, self-hit and draw; round 2 switched wood → tile; the props scenario drew both blocks; the
  opponent-left message; and the whole board in view at 1366×768 and 1024×600.
- Not built: CPU practice (needs server-side inputs from Henry; the plan says to show it only once
  it works), server-side maps and obstacle physics (Henry).
- Not yet done: nothing on Henry's server, two laptops or camera. All assumptions stay UNVERIFIED.

### 2026-12-02: First two play surfaces decided (decision, not a test result)
- Decided by: Holden
- What Claude suggested: pick two of wood, tile and rug; the default pool was wood + tile.
- What we decided: wooden table and tiled floor. `SURFACE_POOL` in `public/client.js` stays
  `['wood', 'tile']`. The rug is still drawn but only appears with `?surface=rug`.
- Status: UNVERIFIED. Readability on camera (A16) and frame cost (A14) still need checking on both
  surfaces.

### 2026-12-02: Random map from a pool of five (decision + client build, not a test result)
- Decided by: Holden. "Random map" means a new random map is chosen every time a game (round)
  starts, from five maps total.
- What Claude suggested: prepared layouts rather than moving obstacles; avoid the same map twice in
  a row; axis-aligned boxes only, so Henry's collision code stays simple; let the host lock one map
  for the evidence runs.
- What was built:
  - **`public/maps.json`**, the five maps: Open table (wood, no props), Center block (tile),
    Twin bars (wood), Four pillars (tile) and Offset walls (wood, its own spawns). Because the
    server embeds `public/`, Henry can read the same file.
  - **`docs/PROTOCOL.md`:** the server picks one map at random per round with no immediate repeat,
    and sends it in `start.map`.
  - **Props** are painted dark green so they stand apart from both surfaces. On wood, the first
    wood-colored blocks blended into the grain.
  - **The fixture's `?fixture=maps`** imitates the selection, so all five maps can be seen offline.
    Its messages now go through one first-in, first-out queue: an injected test message had
    arrived ahead of an older snapshot because Chrome delays timers differently inside the 60 Hz
    loop.
- What Claude checked (fixture only, one browser): a geometry check (now the Go test
  `maps_test.go`, see the next entry) found every spawn at least
  148 units from any prop, every prop inside the arena, and every gap wide enough for a tank. All
  five maps drew with the props and spawns in place. In 500 picks there were no back-to-back
  repeats, with an even spread (93–111 per map). Each host Restart got a new map, and the client
  counted 0 out-of-order messages after the queue fix.
- What's still Henry's: choosing the map and sending `start.map`, shell bounces off props and
  tanks blocked by props, and a host map lock for the evidence runs.
- Status: UNVERIFIED. Nothing has run against the real server, on two laptops or on camera.

### 2026-12-02: Go only, map test in Go, first run against the real server (agent run, not a team test)
- Asked by: Holden: use the project's languages, Go and browser JavaScript, not Node.js.
- What changed:
  - The repo never used Node. Claude had used Node only for throwaway helpers outside the repo (a
    local web server, a syntax check, the map geometry check), and stopped.
  - Go 1.27.4 was installed on Holden's laptop: the official go.dev zip, SHA-256 checked, unpacked
    to `%LOCALAPPDATA%\Programs\go` and added to the user PATH. No admin rights were needed.
  - The map check is now `maps_test.go`, which runs with `go test ./...` and `make test`. It reads
    the embedded `public/maps.json` and the game's own sizes, and checks for exactly 5 maps with
    unique IDs and wood/tile surfaces, props inside the arena, every gap wide enough for a tank,
    and clear P1/P2 spawns.
- What Claude checked: `go vet ./...` and `go test ./...` pass, including Henry's nine packages
  with the new client, plus `TestMapPool` and `TestMapGeometry` on all five maps. The `-race` flag
  wasn't run on Windows.
- Real-server run (one laptop, two tabs of Claude's preview browser, `go run . -public ./public
  -test-shell`, 0 ms):
  - Both tabs joined (P1 host, P2 guest) and the round started.
  - Both drew the same cues, #1 and #2, and sent `bounceDrawn`, with 0 out-of-order, stale or
    duplicate messages. The server served the new page and the client's field names matched.
  - **But** the CSV rows were `missing_p2`: P2's tab was hidden, so it didn't draw until about 11 s
    later, after the server's 5 s timeout. P1's hidden tab had also confirmed about 1.5 s late.
    This shows the background-tab risk in A2 and that the timeout works. It is not timing evidence.
  - `map` was absent, as expected, because the server doesn't send maps yet.
- What we changed or kept: kept the client as is. For real runs, each player needs their own laptop
  with the game window in front (A2, A11).
- Status: A13 (field names match) looks consistent from this run but stays UNVERIFIED until the
  team runs two laptops. Everything else is unchanged.

### 2026-12-02: Map pool and prop physics on the server (build only, not a test result)
- Built by: Henry with Claude. Decided by Henry: a fixed map by default (`open-table`) with random
  as an opt-in, a host map lock (`setMap`) plus a `-map` flag, and a `map_id` column in the timing
  CSV. The last three land in the next chunk; nothing is sent to browsers yet.
- What was built: `server/maps` loads `public/maps.json` (the same file the client draws), checks
  every map's geometry with Holden's rules, and picks with no immediate repeat. `server/game` takes
  a map layout: spawns, and props that shells bounce off (flat faces like a wall, rounded corners
  reflecting about the corner's normal, one bounce ID per contact, a prop–wall crease counts once)
  and tanks cannot drive into (they slide along faces and around corners). A barrel inside a prop
  follows the wall rule: the shooter is knocked out. A shell sliding along a face or grazing a
  corner tangentially is not a bounce.
- What Claude checked: `go test -race ./...` passes. Face, corner, graze, crease and wall-then-prop
  cases each have an expected contact point. A shell fired at 52 angles never ends a step inside a
  prop. Tanks never overlap a prop after any step. The embedded five-map pool loads.
- Also fixed: a flaky data race in the web tests' logger (test code only).
- Not yet done: the server doesn't choose maps or send `start.map` yet. A17/A18 stay UNVERIFIED.

### 2026-12-02: Maps live on the server (build only, not a test result)
- Built by: Henry with Claude
- What was built: each round's map comes from `nextMap`: `open-table` by default (`-map` flag), or
  `random` (no immediate repeat). `start.map` carries `{id, name, surface, obstacles}`, and the tanks
  start at the map's spawns. Props are live in the simulation. The host can lock a map between rounds
  with `setMap`, echoed in `lobby.nextMap` like `setDelay`. The timing CSV gains a `map_id` column at
  the end; `make summary` reads old and new logs and takes `-map` to summarize one map.
- What Claude checked: `go test -race ./...` passes, including 30 random rounds with no repeat, a
  map lock held across rematches, and every `setMap` refusal. Real binary on one machine with
  `-map center-block` and scripted clients: both got `start.map` for the center block; P1's shell
  bounced off the prop's face at (415, 270), came back and knocked P1 out on both screens; the CSV
  row ended `...,complete,center-block`. A bad `-map` value stops the server at startup.
- For Holden: a host map selector (send `setMap`, show `nextMap`). Until then the server's `-map`
  flag sets the map for a whole session.
- Status: A15 (one map for all three delays) is now possible by default. A17 and A18 stay UNVERIFIED
  until checked in two browsers.

### 2026-12-02: Three maps, props at random positions every round (decision + build, not a test result)
- Decided by: Holden. Cut the pool to 3 maps, with props that move to new random positions every
  time a round starts. This replaces the five fixed layouts.
- What Claude suggested:
  - Keep **Open table** with no props, so the evidence runs (A15) have one identical layout, which
    Henry's `-map open-table` default already gives.
  - Let the server place the props, so both screens and the simulation share one layout.
  - Build it into Henry's `server/maps` instead of a second package. (An earlier local draft of a
    separate package was thrown away once Henry's map pool landed on `main`.)
- What was built:
  - **`public/maps.json`:** `open-table` (wood, none), `scattered-blocks` (tile, 4 random 60 × 60
    blocks) and `scattered-bars` (wood, 3 random 160 × 26 bars, each horizontal or vertical).
  - **`server/maps`:** a map's optional `random` section and `Map.Place`, which lays out a round
    under `Validate`'s rules (tank-sized gaps everywhere, clear spawns, whole units). `Validate`
    proves at load, over 200 seeded rounds, that a map's random props always fit.
  - **`server/room`:** `startRound` places the chosen map every round, including when the host has
    locked it, and sends that layout in `start.map` and to the simulation.
  - **Tests:** `maps_test.go` expects 3 maps, an empty `open-table`, and at least one random map.
  - **Fixture:** `?fixture=maps` mirrors the placement in JavaScript for offline viewing.
- What Claude checked:
  - `go vet ./...` and `go test ./...` pass, with 7 new tests.
  - Over 2000 seeded rounds per test map, every layout passed `Validate`, with at least 1900
    distinct layouts.
  - Bars come out in both orientations, and impossible random sections are rejected at load.
  - In the room, 20 locked rounds of `scattered-bars` gave at least 18 different layouts. Every
    round's simulation boxes matched the obstacles sent to the browsers, and every sent layout
    passed `Validate`.
  - `-race` wasn't run on Windows.
- Not yet done: nobody has played the random layouts in two browsers. The host map selector in the
  client is still open (Henry's note above).
- Status: UNVERIFIED (A17, A18).

### 2026-12-02: Cleanup of duplicated and dead code (refactor, not a test result)
- Asked by: Holden. Review the codebase for overlapping folders, files and functions.
- What Claude suggested: remove the client-side copies of server logic written before Henry's server
  sent maps, and the leftovers of options that are no longer used. Keep Henry's layered box types
  (`maps.Obstacle`, `proto.Obstacle`, `game.Box`) and his two-line `millis` helpers as they are.
- What we changed:
  - **`public/fixture.js`** (456 → 328 lines): removed its copies of map picking, random placement
    (`maps.Map.Place`) and prop physics (`server/game/props.go`). One of these copies had already
    drifted (spawn clearance 40 vs 30). The fixture now always plays the open table. Maps and props
    are tested on the real server (`go run . -public ./public -map random`, two browser tabs).
  - **`public/client.js`:** removed the surface fallback chosen from `roundId` and the `?surface=`
    option. The server sends every round's surface in `start.map`.
  - **`public/render.js`:** removed the unused rug surface, the CPU color and name (CPU practice was
    never built), and the `labels` scene field, which always equaled the player ID.
  - **`server/maps`:** `Surfaces` is now wood and tile only, matching what the client can draw.
  - **`server/room/maps_test.go`:** one `loadPool` helper instead of two copies of the pool-loading
    code.
- What Claude checked: `go vet ./...` and `go test ./...` pass. The browser check is in the PR.
- Kept: outside the repo, the old `Bankshot/repo` clone and the Node-era
  `Bankshot_Implementation_Plan.md` are duplicates, but deleting them is Holden's call.

### 2026-12-02: Matches, first to N round wins (decision + build, not a test result)
- Decided by: Henry.
  - A match is first to 1, 3 or 5 round wins; the host picks, and the default is 3. A draw scores
    for nobody.
  - Between rounds the host clicks **Next round**; after a match is decided, **New match** resets
    the score.
  - The P2 delay, map choice and match length are locked for the whole match, so one match is one
    delay setting.
- What was built:
  - **`server/room`:** match state, `setFirstTo`, and the lock on `setDelay`/`setMap`.
    Mid-match, `restart` keeps the match's delay.
  - **`server/proto`:** `match` on `start` and `end`, `nextFirstTo` on `welcome` and `lobby`.
  - **Client:** a "First to" selector, the score in the HUD, and "wins the round" or "wins the
    match" on the scorecard. The selectors only show between matches.
  - **Tests:** `server/room/match_test.go`, plus `TestFirstToSelectMatchesServer`, which keeps the
    selector's options equal to `room.AllowedFirstTo`.
- What Claude checked: `make test`, and a local server with two Chrome tabs. A first-to-3 match
  went 3–0 with Next round between rounds, the delay stayed locked, and then a New match was played
  at first to 1 and 100 ms. Not a team test.
- Assumption status: no assumption changed. The timing CSV and measurement path are unchanged.

### 2026-12-02: Hearts, burst reload, bounce limit, themed props and power-ups (decision + build, not a test result)
- Decided by: Holden.
  - **Space** no longer activates Restart.
  - **3 shots** in a row, then a **2 s reload** shown as a ring in the bottom-left of your own
    screen.
  - Shells get **3 bounces**, then disappear.
  - **Every map** gets **themed random props** and **2 random power-ups per round**, used with
    **E**: spray, missile with explosion, mega tank, gauntlet (half the lobby, possibly yourself),
    speed boost, and a wall trap that boxes an opponent in and fires turrets at them.
  - Holden revised it the same day: each tank has **3 hearts** and loses one per hit, and the
    health power-up (mega) sets hearts to **6**.
  - Holden also asked Claude not to playtest; Holden does the playtesting.
- What Claude suggested:
  - Run everything server-side in `server/game`, so both screens agree.
  - A server flag `-evidence` (no props, no power-ups) for the 0/100/200 ms runs, since every map
    is now random.
  - The gauntlet ignores hearts.
  - Turrets fire 8 shells, so a wall trap beats even 6 hearts.
  - A missile blast costs one heart.
  - Shell lifetime is raised to 10 s, so a shell really gets its 3 bounces.
- What was built:
  - **`server/game`:** `abilities.go` (pickups, `Use`, cages and turrets, explosions, `Status`)
    plus `game.go` changes (burst/reload, bounce limit, hearts, missiles, causes). Tests:
    `abilities_test.go`.
  - **Henry's existing tests** keep their one-hit meaning through a one-heart helper (`oneHit`
    in `server/game`, `oneHitGame` in `server/room`).
  - **`server/maps`:** prop `kind`, and `powerUps` with random, reachable, spread-out placement.
  - **`public/maps.json`:** Desk (pencils, erasers, books on wood), Kitchen floor (dice, dominoes,
    LEGO on tile) and Toy box (alphabet blocks, LEGO, crayons on wood).
  - **Protocol:** `use` (E); `fx` effects; tank `ammo/reload/power/hearts/boost`; `pickups`,
    `walls`, `end.cause`. `-map` now defaults to `random`.
  - **Client:**
    - E key and no Space on Restart
    - the reload ring and your hearts in the bottom-left
    - hearts under every tank
    - themed prop art and the power-up tokens
    - the toy missile, the brick cage with turrets
    - explosion, gauntlet and "−1" effects
    - causes in the scorecard
- What Claude checked: `go vet ./...` and `go test ./...` pass, including the new tests:
  - burst and reload, and refill after a pause
  - 3 bounces then gone
  - pickups and holding one at a time
  - each power-up: speed, spray, missile (self-blast too), gauntlet (50/50 over 200 seeds)
  - the wall cage, its turrets and the cage expiring
  - 3 hearts then out, mega sets 6
  - themed props and 2 pickups on every map
  - evidence mode
  - `use` → `fx` to both players
  - Before the "don't playtest" request, Claude had briefly checked in two tabs that the props,
    pickups, burst/reload, missile and Space-not-Restart worked. After it, only a page load and
    a render check. None of that counts as a team test.
- Status: UNVERIFIED. Gameplay feel is Holden's to test.

### 2026-12-02: Wall trap reworked, nuke, laser, freeze ray, mine (decision + build, not a test result)
- Decided by: Holden.
  - The wall trap shouldn't kill instantly: wall the opponent in, show 4 turrets popping up on all
    sides, let them unload bullets with animations, and blow the tank up after 2 s of spraying.
  - Add a nuke with an animation of the whole arena exploding.
  - Add some other cool power-ups, and cooler animations where possible.
- What Claude suggested:
  - **Turret bullets are visual only**, so they add no shells and no bounce rows to the timing log.
    The kill happens at the end of the show, whatever the hearts.
  - **The nuke** gives a 2 s warning, then wipes out every tank except the user. This is Claude's
    gameplay pick, easy to change.
  - **Three new power-ups:**
    - **laser:** an instant ricochet beam (3 bounces, one heart, no bounce rows)
    - **freeze ray:** opponents frozen for 2.5 s
    - **mine:** armed after 0.5 s; costs a heart to everyone within 60, the owner included
- What was built:
  - **Server:** `server/game/abilities.go` (cage timeline, nukes, laser raycast, freeze, mines);
    `game.go` stops frozen tanks moving and firing, and runs the mines and nuke timers each step.
  - **Protocol:** tank `frozen`, `mines`, fx `dur` and `points`, and new fx and cause kinds, all
    in `docs/PROTOCOL.md`.
  - **Client animations:**
    - cage: walls slam down, turrets pop up with an overshoot, then tracers, muzzle flashes and
      hull sparks; the tank boom has a fireball, shockwave, debris and screen shake
    - nuke: siren-red arena with a countdown, then a white-out, a full-arena fireball, a mushroom
      cloud and heavy shake
    - laser: a glowing ricochet beam
    - frozen tanks sit in an ice block, and the freeze ray bursts icy shards
    - mines blink, and missiles leave a smoke trail
    - spray shows a muzzle-flash fan, mega a hearts burst, the gauntlet a golden flash
    - new tokens for all four new power-ups
- What Claude checked:
  - `go vet ./...` and `go test -count=1 ./...` pass, including new tests:
    - the wall: alive and unhurt at 2.3 s, blown up after 2.5 s, no shells or bounces; it needs
      an opponent and comes down if its target dies first
    - the nuke: warning first, then the opponents are wiped out and the user is unhurt
    - the laser: ricochets, with no bounce rows; a direct hit costs one heart
    - freeze: no moving or firing for 2.5 s
    - mine: owner-safe while arming, then it blows up an opponent
  - A page-load and render check of every new effect, with no script errors. No gameplay was
    tested, at Holden's request.
- Status: UNVERIFIED. Holden playtests.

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
| A14 | The new art does not slow the frame. The surface is painted once into an offscreen canvas, but the toy tanks draw more shapes per frame than before. | Slower frames delay `bounceDrawn` (A2) and could differ between the two laptops. | On both laptops, compare `?debug` frame ms and long frames on the title screen and in play against the Dec 1 client. | UNVERIFIED |
| A15 | A random map every round does not spoil the 0/100/200 ms comparison. | The rematch is how the delay setting changes, so each setting would get a different map: different props, different bank shots, possibly different frame cost. The plan's §7 needs the same layout and opening shot at all three settings. Props now move every round even on a locked map, except on `open-table`, which has none. | Run all three settings on `open-table` (the server's `-map` default; Henry's map lock keeps it). | UNVERIFIED |
| A17 | Random prop layouts are playable and fair: spawns are clear, each tank can reach the other, and bank shots off props come back. | `Validate` and `Place` guarantee spacing only. A random layout can still block a direct line of fire or favor one side. | Play several rounds of each random map on two laptops. Note any layout that felt unfair or got a shot stuck; if one does, add a rule to `Validate`. | UNVERIFIED |
| A19 | Power-ups and hearts don't disturb the delay measurement. | Spray and turret shells make many more bounce rows, and multi-hit rounds last longer. Evidence runs use `-evidence` (no props or power-ups), but bursts, bounce limits and hearts still apply. | Run the evidence rounds with `-evidence -map desk` and check the CSV gets the expected bounce rows at 0/100/200 ms. | UNVERIFIED |
| A20 | The new per-frame art (pickups, hearts, cage, effects) keeps the frame rate. | Slower frames delay `bounceDrawn` (A2, A14). | Compare `?debug` frame ms in a busy round (spray, cage) with a plain one on both laptops. | UNVERIFIED |
| A18 | A shell bouncing off a prop shows its marker on the prop's visible edge, with one bounce ID per contact. | The client draws prop edges on the `maps.json` bounds; Henry's collision must use the same bounds and the same `bounce` message. | Once the server supports props, fire at a prop with `?debug` on both screens and check the marker and the log row. | UNVERIFIED |
| A16 | The bounce marker and "Bounce #N" stay readable on camera on both surfaces. | Wood grain and tile grout are busier than the old plain floor. | Pilot clip on wood and on tile; read the label and find the marker frame by frame. | UNVERIFIED |

## Open decisions (Holden)

- ~~Simultaneous hits~~: decided Dec 1. Same tick → draw (see the entry above).
- **Gameplay constants** (speeds, cooldown, radii): proposed in `docs/PROTOCOL.md`; tune on both laptops.
- **Trial count per delay:** choose after the pilot (implementation plan §7).
- ~~First two play surfaces~~: decided Dec 2 (Holden). Wooden table and tiled floor (see the entry above).
- ~~What "random map" means~~: decided Dec 2 (Holden), then revised the same day: three maps, with
  props at new random positions every round (see the entries above).
- ~~Firing point-blank into a wall~~: decided Dec 1 (Henry). The shooter is knocked out (see the entry above).
- ~~Tanks overlapping each other~~: decided Dec 1 (Henry). Tanks block each other (see the entry above).

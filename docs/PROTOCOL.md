# Bankshot browser/server message contract

**Status: PROPOSAL from Holden's side, Dec 1. Henry's Go server (Chunk 1, Dec 1) implements the field names below; `server/proto/proto_test.go` pins them. Still to review on two laptops.**
Field names below are what `public/client.js` currently sends and expects. If Henry's server uses
different names, change this file first, then both halves.

All messages are JSON text frames on one WebSocket per browser, opened at
`ws://<page host>:<page port>/` (same host and port that served the page).

## Conventions

- **Coordinates** are world units. The arena is `width × height` (proposed 960 × 540), origin at the
  top-left, +x right, +y down.
- **Heading** is in radians. 0 points right (+x); positive turns clockwise on screen (because +y is down).
- **`seq`** increases by one for every gameplay message the server creates (`start`, `state`, `bounce`,
  `end`). The client counts anything with `seq <= last seq` as out of order. It drops out-of-order
  `state` snapshots, but still processes `bounce` and `end`.
- **`bounceId`** is unique within a `runId`. The client deduplicates by `runId + roundId + bounceId`.
- Player IDs are the strings `"P1"` (blue, host) and `"P2"` (orange).

## Server → browser

| type | fields | client behavior |
|---|---|---|
| `welcome` | `playerId`, `host` (bool), `runId`, `room` (`waiting`/`playing`/`finished`), `nextDelay`, `nextMap`, `nextFirstTo` | Sets seat and host flag. A new `runId` clears all old round state, cues and confirmations. |
| `lobby` | `room`, `nextDelay`, `nextMap`, `nextFirstTo`, optional `playerId`, `host`, `runId`, `message` | Updates lobby state. Also used to echo an accepted `setDelay`, `setMap` or `setFirstTo` and to announce host promotion. |
| `full` | `message` | Shows the message; the client does not take a seat. The server then closes that connection normally. |
| `error` | `message` | Shows the message. |
| `start` | `runId`, `roundId`, `seq`, `tick`, `delayMs`, `arena` `{width,height,tankRadius,shellRadius}`, `map` `{id,name,surface,obstacles}`, `match` `{firstTo, score: {P1, P2}, winner: null}`, `tanks`, `shells`, `pickups`, `walls` | Begins a round. `match.score` is the score before this round. Clears the winner and held-input state. Re-sends any keys still held. |
| `state` | `runId`, `roundId`, `seq`, `tick`, `delayMs`, `tanks`, `shells`, `pickups`, `walls` | Replaces tank, shell, pickup and cage-wall positions. No interpolation or prediction. |
| `fx` | `runId`, `roundId`, `seq`, `tick`, `delayMs`, `kind`, `x`, `y`, `r`, `owner`, `target`, `power`, `hearts`, `dur`, `points` | A one-off effect to animate, sent from the tick it happens (like `bounce`, but never logged or confirmed). Kinds below. |
| `bounce` | `runId`, `roundId`, `seq`, `tick`, `delayMs`, `bounceId`, `shellId`, `x`, `y`, `vx`, `vy` | Queues a cue. `x,y` = **shell center at the moment of contact**. `vx,vy` = outgoing velocity. |
| `end` | `runId`, `roundId`, `seq`, `tick`, `delayMs`, `winner` (`"P1"`/`"P2"`/`null` for a draw), `shooter`, `eliminated` (both `null` for a draw), `match` `{firstTo, score: {P1, P2}, winner}` (score after this round; `winner` is `"P1"`/`"P2"` once a player reaches `firstTo`, else `null`), `tanks` (both `alive: false` for a draw), optional `shells` | Freezes the scene and shows the result, and the match winner if this round decided it. Undrawn cues are still drawn and confirmed. |

Tank: `{ id, x, y, heading, alive, ammo, reload, power, hearts, boost, frozen }`. Shell: `{ id, x, y, vx, vy, owner, missile }`.
Pickup: `{ id, kind, x, y }`. Wall (a cage piece): `{ x, y, length, width }`. `start`/`state` also carry `mines`: `[{ id, owner, x, y, armed }]` (omitted when none). `end` also has `cause`
(`null` for a plain shell hit, else `"missile"`, `"gauntlet"`, `"turret"`, `"nuke"`, `"laser"` or `"mine"`). `frozen` is freeze seconds left (omitted when 0).

**Shots and abilities (decided by Holden, Dec 2).**
- **Hearts:** every tank starts a round with 3 `hearts`. Each hit (a shell, one missile blast, one
  turret shell) costs one heart; the hit that takes the last one eliminates the tank and ends the
  round. Two tanks losing their last heart in the same tick is still a draw. The gauntlet ignores
  hearts. A tank that loses a heart and survives produces an `fx` `hurt`.
- **Burst and reload:** a tank fires up to 3 shells, at least 0.4 s apart. The third starts a 2 s
  reload with no firing; after it, or after 2 s without firing, the tank has 3 shots again. `ammo` is
  the shots left (0–3), and `reload` is the reload seconds left (0 when ready). The client draws it as
  a ring in the bottom-left of that player's own screen.
- **Bounces:** a shell bounces at most 3 times. Its 4th wall or prop contact removes it, with no
  `bounce` message. Shell lifetime is 10 s, so a shell gets its 3 bounces. Missiles never bounce.
- **Props:** every map places themed toy and household props (`obstacles[].kind`: `pencil`,
  `eraser`, `book`, `dice`, `domino`, `lego`, `block`, `crayon`) at new random positions every round.
  They are still axis-aligned boxes for physics.
- **Power-ups:** 2 pickups per round at random clear spots. A tank picks one up by driving over it
  while holding nothing (`power` is the held kind, `""` if none). **E** sends `use`:
  | kind | effect |
  |---|---|
  | `spray` | 5 shells in a fan (±20°) from the barrel; doesn't use ammo |
  | `missile` | one missile at 260 units/s; on its first contact with a wall, prop or tank (not its shooter at launch) it explodes. Every tank within 70 units is hit, the shooter included |
  | `mega` | health boost: sets the tank's `hearts` to 6 |
  | `gauntlet` | eliminates half of the live tanks, rounded down and chosen at random, possibly the user. Ignores hearts |
  | `speed` | double tank speed for 6 s (`boost` = seconds left) |
  | `wall` | cages a random opponent in 4 `walls`. Turrets pop up on all 4 sides (0.5 s) and spray it (2 s, visual only, no shells); then the tank blows up whatever its hearts. The walls come down 0.4 s later, or at once if the tank is knocked out another way |
  | `nuke` | a 2 s warning (`fx nuke`, `dur`), then the whole arena explodes (`fx nukeblast`): every tank except the user is wiped out |
  | `laser` | an instant beam from the barrel that ricochets off walls and props up to 3 times (`fx laser`, `points`); the first tank it reaches loses a heart (the user only after a ricochet). No shells, no bounce rows |
  | `freeze` | every opponent is frozen for 2.5 s: can't move, turn or fire (`frozen`, `fx freeze`) |
  | `mine` | drops a mine just behind the tank; armed after 0.5 s, it goes off when an opponent comes within 30. Every tank within 60 loses a heart, the owner included |
- **fx kinds:** `pickup` (`x,y`, `owner`, `power`), `use` (`owner`, `power`), `explosion` (`x,y,r`),
  `hurt` (`target` lost a heart; `hearts` left), `snap` (gauntlet, `target`), `cage` (`x,y`, `r` = cage
  half-size, `target`, `dur` = pop-up + spray seconds), `tankboom` (the caged `target` blew up), `nuke` (warning,
  `dur`), `nukeblast`, `laser` (`points`), `freeze` (`target`, `dur`), `mine` (dropped at `x,y`).
- **Evidence mode:** the server flag `-evidence` plays every map with no props and no pickups, so
  the 0/100/200 ms runs share one identical layout (Process Log A15). Burst and bounce rules stay on.

**Ordering for P2 (agreed Dec 1).** The P2 delay holds `start`, `state`, `bounce` and `end`. P2's
`lobby` messages go through the same first-in, first-out queue with no extra hold, so a `lobby` can
never overtake an earlier held `end`. `welcome` and `full` are sent at once. Nothing from the browser
is held.

**Maps (server side built Dec 2).**
- **Pool (revised by Holden, Dec 2):** three maps in `public/maps.json`. The server reads the same
  file the browser draws from and refuses to start if any map breaks the geometry rules (props inside
  the arena, tank-sized gaps, clear spawns).
  | id | surface | props |
  |---|---|---|
  | `desk` | wood | 5 of: pencils, erasers, books |
  | `kitchen-floor` | tile | 6 of: dice, dominoes, LEGO bricks |
  | `toy-box` | wood | 5 of: alphabet blocks, LEGO bricks, crayons |

  Every map places its props at new random positions every round (either orientation) and 2
  power-ups. Evidence runs use the server's `-evidence` flag instead of a special map.
- **Random props:** a map's optional `random: { count, shapes: [{ length, width }], turn }` adds
  `count` props that move every round, including each Restart and when the host locks that map. At
  round start, the server's `maps.Map.Place` picks whole-unit positions that obey the same rules as
  fixed props: every gap to a wall or another prop is at least 2 × tank radius + 10 (46), and every
  spawn is at least 30 from a prop. With `turn`, a shape may be placed with length and width swapped.
  `maps.Load` lays out 200 test rounds per map at startup, so a map whose props can't always fit
  stops the server. The browsers only ever see the placed result, in `start.map.obstacles`.
- **Choice (decided by Henry, Dec 2; default changed by Holden, Dec 2):** `nextMap` is a map ID or
  `"random"`. The server starts with `-map` (default `random`); evidence runs add `-evidence`. With
  `"random"`, every round, including each Restart, gets a uniformly random map, never the same one
  twice in a row. `nextMap` is omitted when the server has no map pool.
- **On the wire:** every `start` carries `map` = `{ id, name, surface, obstacles: [{ x, y, length,
  width, rotation }] }`, and the tanks start at that map's `spawns`. `obstacles` is always an array
  (`[]` with `-evidence`) and holds this round's positions: fixed props plus the random ones placed for
  this round. Both browsers draw it, and the simulation uses the same boxes. Each obstacle is a solid box centered at `x,y`, `length` along x and `width`
  along y; `rotation` is always 0.
- **Physics:** a shell bounces off a prop with the same `bounce` message as a wall, one bounce ID per
  contact. `x,y` is the shell center at contact: on a flat face that is 5 units (the shell radius) out
  from the face; at a corner the prop is treated as rounded, so the shell reflects about the corner's
  normal. A shell sliding along a face or grazing a corner tangentially does not bounce. Tanks cannot
  drive into props; they slide along faces and around corners. A barrel inside a prop knocks out its
  shooter, as with walls.
- **Lock:** `setMap { mapId }` (below). The timing CSV records each bounce's map in `map_id`.

**Seats and runs.** The first browser is P1 (host), the second P2. When either leaves, the round is
cancelled and the survivor becomes P1/host. It gets a `lobby` with a **new `runId`** before any
replacement joins. `roundId`, `seq` and `bounceId` restart for the new run, and the client's reset on a
new `runId` keeps old rounds from looking stale.

## Matches

Decided by Henry, Dec 2.

- A match is **first to `firstTo` round wins**: 1, 3 or 5, chosen by the host. The server's default is 3.
- A draw scores for nobody.
- Between rounds, the host clicks **Next round** and the score carries over. When a player reaches
  `firstTo`, `end.match.winner` names them and the host's button becomes **New match**.
- **The P2 delay, map choice and match length are locked for the whole match.** The host changes
  them only while waiting for an opponent or after a match is decided. One match therefore runs at
  one delay. A `"random"` map choice still gives every round a new random map.
- If a player leaves, the pairing (run) ends and its match with it. The next pairing starts a new
  match.
- The timing CSV is unchanged. Each row already has `round_id` and `delay_ms`.

## Browser → server

| type | fields | when |
|---|---|---|
| `input` | `roundId`, `drive` (−1/0/1), `turn` (−1/0/1) | When the held W/S/A/D state changes, on focus loss (zeros), and right after `start` if keys are held. |
| `fire` | `roundId` | Once per Space press (key repeat ignored). |
| `setDelay` | `delayMs` (0/100/200) | Host changes the selector between matches (see Matches). Accepted: both players get a `lobby` with the new `nextDelay`. Refused (guest, during a match, value not offered): only the sender gets a `lobby` with the unchanged `nextDelay` and a `message`. |
| `restart` | `roundId` (the finished round), `delayMs` | Host clicks **Next round** (mid-match: the score carries over and `delayMs` is ignored, the match keeps its delay) or **New match** (after a match is decided: score resets, and `delayMs`, `nextMap` and `nextFirstTo` apply). The button disables itself until the next `start`/`lobby`. |
| `setMap` | `mapId` (a map ID or `"random"`) | Host chooses the next match's map between matches. With `"random"`, every round of the match still gets a random map. Accepted: both players get a `lobby` with the new `nextMap`. Refused (guest, during a match, unknown map, no map pool): only the sender gets a `lobby` with the unchanged `nextMap` and a `message`. The host picks it from the "Next match's map" selector on the waiting screen and the match-over scorecard (three maps and Random); the selector shows the echoed `nextMap`. |
| `setFirstTo` | `firstTo` (1/3/5) | Host chooses the next match's length (first to N round wins) between matches. Accepted: both players get a `lobby` with the new `nextFirstTo`. Refused (guest, during a match, value not offered): only the sender gets a `lobby` with the unchanged `nextFirstTo` and a `message`. |
| `bounceDrawn` | `runId`, `roundId`, `bounceId` | Once per cue, right after the animation frame that first draws it returns from its canvas calls. |
| `use` | `roundId` | Once per **E** press (key repeat ignored): use the held power-up. Ignored with none held. |

Space no longer activates the host's Restart button (Holden, Dec 2); use a click or Enter.

The client sends no timestamps. The server supplies the player identity from the socket and the
arrival time (see the implementation plan, §5).

## Proposed gameplay constants (Holden defines; all UNVERIFIED, tune on both laptops)

| constant | proposal | notes |
|---|---|---|
| arena | 960 × 540 | |
| tank radius | 18 | |
| shell radius | 5 | |
| tank speed | 140 units/s | forward and reverse the same |
| turn rate | 2.6 rad/s (≈150°/s) | can turn while moving |
| shell speed | 320 units/s | crosses the arena in 3 s; keep slow enough to read on 30 fps video |
| shell lifetime | 4 s | |
| fire cooldown | 400 ms | |
| spawns | P1 (160, 270) heading 0; P2 (800, 270) heading π | |
| tank collision | **Decided by Henry, Dec 1:** tanks block each other. A move that would overlap is pushed back out to touching distance (2 × tank radius); head-on stops, off-center slides. Tanks never push each other. | server-side only; the client just draws positions |
| point-blank wall shot | **Decided by Henry, Dec 1:** firing with the barrel against a wall knocks out the shooter (the shell bounces at once and the shooter is a valid target after the first bounce). | `end` names the other player as winner, `shooter` = `eliminated` |
| simultaneous hits | **Decided by Holden, Dec 1:** if both tanks are hit in the same server tick, the round is a draw (`winner: null`, `shooter: null`, `eliminated: null`, both tanks `alive: false`). Hits in different ticks: the earlier one wins as usual. | client renders "Draw"; server side (`server/game`) is Henry's to implement |

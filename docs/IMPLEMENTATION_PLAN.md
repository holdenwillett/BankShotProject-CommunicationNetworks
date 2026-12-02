# Bankshot implementation plan

**Goal.** Two players join from browsers on the same Wi-Fi, play a one-hit tank duel, and see the same numbered ricochet. The team measures how the timing changes when the server holds Player 2’s updates for 0, 100, or 200 ms.

**First milestone.** Fire one shell at one wall from a browser. On two physical laptops, see the same bounce ID and find both confirmations in one CSV row. Build this before tuning the controls or polishing the arena. It exercises the most important dependency between Holden’s and Henry’s work.

## 1. Architecture and setup

Use one Go server process (`go run .`, or the prebuilt `bankshot` binary). It serves a plain HTML page, JavaScript, and an HTML Canvas arena over HTTP, and runs the WebSocket (Go package `github.com/coder/websocket`) on the same port. The browser client is built into the binary; `-public ./public` serves it from disk while editing. Use JSON messages so a captured update can be read during the demo. The team originally approved Node.js; on Dec 1 Henry proposed Go for the server and Holden agreed. Browser Canvas and WebSocket are unchanged. The server runs either on a laptop or on Henry's homelab Mac mini (see the README). Package names, file organization, controls, timing constants, and work dates below are working suggestions for team review. The current scope is one rectangular arena, two tanks, and one hit to win.

| Component | Owner | Files and responsibility |
|---|---|---|
| Browser game | Holden | `public/index.html`, `public/client.js`, `public/render.js`. Join screen, canvas, keyboard input, bounce indicator, result and host-only Restart button. |
| Authoritative game | Henry with Holden defining arena dimensions and control behavior | `server/game`. Tank movement, shell physics, hits. Round state and event IDs live in `server/room`. |
| Connections and delay | Henry | `main.go`, `server/room`, `server/web`, `server/proto`, and the P2 hold queue (Chunk 3), plus the host selector UI. Assign seats, route messages, queue Player 2 updates, and enforce host permissions. |
| Measurement | Together | Holden draws the cue and sends the confirmation. Henry implements `server/measure` and writes `logs/<runId>.csv`. Both verify against footage. |
| Reproduction | Together | `go.mod`, `go.sum`, prebuilt binaries, and README. Document the tested Go version, startup, controls, experiment, and sample output from an actual run. |

`go run .` starts the server on `0.0.0.0:8080` (`-addr` changes it; the homelab uses `:8090` because 8080 is taken there). From a fresh copy, run `go run .` with Go 1.23 or newer, or start the prebuilt binary for your OS. The server prints every LAN join URL at startup. The first browser to join gets the blue P1 seat and is host. Select the first delay while waiting (default 0). The second laptop opens `http://<host-LAN-IP>:8080` and gets the orange P2 seat. Build the WebSocket URL from the page’s host and port. Use a team-controlled network that allows device-to-device connections. If the page opens only on the host, check the bind address, private-network firewall permission, and Wi-Fi client isolation.

## 2. Build sequence and exit checks

| Target | Holden | Henry | Check together before moving on |
|---|---|---|---|
| Dec 1 · Connect and measure one bounce | Draw a fixture containing a shell, wall contact marker, and large bounce label. Wire in incoming updates. | Serve the page, assign seats, emit a test shell and real wall collision, and log both replies at 0 ms. | Both laptops show the same ID. One complete log row contains two arrival times. |
| Dec 2 · Play a complete duel | W/S to drive or reverse, A/D to turn, Space to fire. Draw heading, shells, winner, and restart. | Apply inputs, resolve hits, start and end rounds, reset state, handle full room and disconnect. | Each player can win. Play a second round without refreshing. |
| Dec 3 · Verify delay and edge cases | Make the label readable on camera. Check draw/confirmation order and stale frames. | Add the host selector, ordered delivery, timeout handling, and CSV persistence. | Run the acceptance checks below on two machines at all three settings. |
| Dec 4 · Collect evidence | Film both screens and identify first visible frames. | Capture live game traffic and preserve the corresponding CSV. | Match the same run, round, and bounce across footage, capture, and log. |
| Dec 5–6 · Package and submit | Prepare game demo, annotated frames, and gameplay explanation. | Prepare network trace, results table, and protocol explanation. | Swap laptops to test the README. Review report, slides, video, code ZIP, log and chat PDFs before the Dec 6, 11:59 pm Iowa City deadline. |

Dates are proposed work sessions. If basic gameplay is already working, use the exit checks to pick the first unfinished stage.

## 3. Gameplay rules and server loop

1. **Round lifecycle.** Use waiting → playing → finished. Start automatically when both seats fill. Reject a third game client with a room-full message. At round end, show the same winner to both players. The host selects the next delay and clicks Restart. P2 sees the winner and waits. On the first valid host restart for the finished round, increment the round ID, latch the chosen delay, reset tanks, shells and held inputs, and start. A disconnect cancels the round and returns the survivor to waiting. If P1 leaves, promote the survivor to host and show the new seat before admitting a replacement. Give the new pairing a fresh run ID and isolate its pending deliveries and measurements.
2. **Movement.** Use fixed world coordinates (suggested 960 × 540), scale the canvas to fit each screen, and place the tanks apart. The browser sends changes to held movement keys and a separate fire action per press. Clear movement on focus loss. The server integrates speed along the current heading and clamps tank centers inside the arena by their radius. Tanks block each other: an overlapping move is pushed back to touching distance, so a tank stops head-on and slides when off-center (decided Dec 1). Start with a 60 Hz simulation and 20 Hz state broadcasts. Tune speed only after trying both laptops.
3. **Shots.** Spawn each shell just beyond the barrel, with a server-assigned ID, velocity, owner, and finite lifetime (suggested four seconds). Use a short server-side firing cooldown. A shell can hit the opponent immediately. Ignore its owner on launch. After its first wall bounce, include its owner in collision checks for the remaining path, even if the return happens within the same tick. Spawn within the arena and handle an immediate wall contact when firing flush against a boundary; that shell bounces straight into its shooter, which is knocked out (decided Dec 1). During a step, find the earliest wall or eligible tank contact along the swept path. At a wall, move to contact, reverse the horizontal velocity for a side wall or vertical velocity for a top/bottom wall, then consume the remaining step time. Account for shell radius. At an exact corner reverse both components and emit one bounce. Ignore zero-time contacts when the shell is already moving away.
4. **Win.** The first tank hit loses. Award the win to the other tank, including when the eliminated player fired the shell. Freeze the final scene and publish one result with the shooter, eliminated player and winner. Resolve distinct hits by time of contact. The exact simultaneous-hit rule is open for Holden to decide.
5. **Drawing.** Render server positions for both tanks and all shells. On a bounce, flash a marker at the server’s contact point and draw a high-contrast label such as “Bounce #12” in the same canvas frame. Keep the latest label visible until the next bounce. Show player, round, and configured P2 delay beside the arena so they are readable in the recording.

## 4. Browser/server contract

Agree on these fields before building both halves. Identify each player from the server’s socket assignment. Use an increasing sequence number for every outgoing gameplay update and a unique bounce ID within each run.

| Direction | Message | Fields and behavior |
|---|---|---|
| Server → browser | welcome / lobby | Player ID, host flag, run ID, room status, next delay. Lobby controls update immediately. |
| Browser → server | input / fire | Round ID plus held drive and turn values for input. Ignore stale rounds. |
| Host → server | restart | Finished round ID and selected delay. Validate the host, both connections, round, and delay before resetting. Ignore duplicate or stale requests. |
| Host → server | setDelay | Next delay in ms. Accept exactly 0, 100, or 200 from the host while waiting or finished. Echo the accepted value. Lock the setting when play starts. |
| Server → browsers | start / state | Run ID, round ID, sequence, server tick, active delay, tank poses and live shells. Start includes arena dimensions and spawns. |
| Server → browsers | bounce | Same identifiers plus bounce ID, shell ID, contact x/y, and outgoing velocity. Emit when the simulation detects contact, even between periodic snapshots. |
| Server → browsers | end | Same identifiers, winner and final poses. Place this after any earlier bounce in the same stream. |
| Browser → server | bounceDrawn | Run ID, round ID and bounce ID, sent once after the draw routine renders the matching cue. The server supplies the player identity and arrival timestamp. |

**Delay implementation.** Serialize each gameplay message at creation so a queued snapshot cannot change when the next tick mutates the world. Deliver to P1 immediately. For P2, append the same payload to a first-in, first-out queue with a due time of creation time plus that round’s delay. Drain due entries in sequence order without pausing the simulation. At 0 ms use immediate ordered delivery. Apply the queue to starts, snapshots, bounces, and results. Both input and confirmation paths remain immediate. Preserve ordering across rematches, and clear obsolete deliveries when a pairing disconnects.

**Render-to-confirm handoff.** Receiving a bounce adds it to a pending list. In the next animation frame, draw the scene and its queued contact cue, then send the confirmation after the canvas draw calls return. If several events arrive together, show all their numbered markers in that frame and confirm each one drawn. A newer snapshot or end message must not erase a pending cue before it is drawn. Deduplicate by run, round and bounce. This timestamps a browser action; the phone supplies the independent observation of the first visible frame on each display.

## 5. Timing log

Create a pending row when the server generates each bounce. Latch the delay in that row. At entry to the socket message handler, sample one monotonic server clock (Go's `time.Since(start)`, which reads the monotonic clock). On a valid confirmation fill only that player’s first empty slot. Accept late confirmations for a just-finished round by its original identifiers. Ignore unknown IDs and duplicate replies. Serialize CSV appends through one writer.

| CSV column | Meaning |
|---|---|
| run_id, round_id, bounce_id | Join keys printed or traceable in the video, network messages and raw log. |
| delay_ms | P2 setting in force when the bounce occurred. |
| p1_ack_ms, p2_ack_ms | First arrival from each browser, measured in milliseconds since the same server process started. |
| delta_ms | Signed difference, p2_ack_ms − p1_ack_ms. Positive means P2’s reply arrived later. |
| status | complete, missing_p1, missing_p2, or missing_both. Leave unavailable times and differences blank. |

Write complete rows as soon as both replies arrive. Finalize incomplete rows after a documented timeout (suggested five seconds), on pairing teardown, or on orderly shutdown. Flush the writer before exiting. Preserve full precision internally and export milliseconds to three decimal places. A display gap and an acknowledgment gap can differ because the latter also includes browser scheduling and the return trip. A negative baseline is a valid observation.

## 6. Acceptance checks

| Test | Pass condition |
|---|---|
| Join, full room, replacement | First browser waits, second starts play, third gets a clear message. Disconnect mid-shot, rejoin, and verify the new round has no stale cue, input, or winner. |
| Drive and aim | Both players can turn while moving, reverse, stop on key release or focus loss, and fire along their headings. Distinct colors and player labels match on both screens. |
| Bounce and hit | Fire at each wall and an exact corner using a reproducible test state. Verify reflected direction, one ID per contact, matching markers and a single winner on hit. |
| Self-knockout | Fire straight at a wall and stay in the return path. The shell clears its shooter on launch, bounces once, then eliminates the shooter. Both screens name the other player as winner. Repeat with the seats reversed. |
| Rematch | Both players see the result. One host restart starts exactly one clean round at the selected delay. P2 cannot restart. A delayed end or old input cannot affect the new round. |
| Selector and queue | Try 0, 100 and 200. P2 cannot change the host setting. For a debug run record enqueue/send times and verify P2 delivery waits at least the selected period while P1 and server ticks continue normally. |
| Confirmations | At 200 ms, create two bounces between rendered frames and finish a round immediately after another bounce. Every displayed ID has one confirmation per player. Duplicate or unknown replies never overwrite times. |
| Missing evidence | Close one browser before it confirms. Its CSV field stays empty, the row shows the missing player, and the next round logs normally. |

## 7. TA experiment and analysis

1. Keep the same host, remote laptop, browser windows, arena, spawn positions, and opening shot for every setting. Keep both tabs foregrounded. Aim at a slight angle so the reflected shell passes clear of both tanks. Space test shots so IDs are easy to read. Holden will choose the trial count after the pilot. Use the same target at all three settings and report the actual counts.
2. Frame both displays in one phone shot. On each, make the player label, delay, round, and bounce number legible. Record a short pilot, play it back, and verify the two labels can be read before collecting the full set.
3. Use a private network the team owns or sets up, with only team devices participating, as required by §8.1. For the homelab server, that is Henry's home LAN: both laptops join `http://192.168.50.218:8090`, not the Tailscale address. Capture on the server with `sudo tcpdump -i en1 -w <runId>.pcap tcp port 8090` and open the file in Wireshark; that one capture holds both players' connections. In laptop mode, capture game traffic on the host's Wi-Fi interface carrying the remote laptop’s traffic. Start before joining and keep capturing through play. Filter to the game connection, for example with the Wireshark display filter `tcp.port == 8080 && ip.addr == <P2-IP>` after substituting the actual address. Select P2’s established TCP stream. Find a server-to-P2 WebSocket bounce and the P2-to-server bounceDrawn carrying the same ID. Expand the payload and annotate direction, ID, and packet numbers. Use `websocket` to narrow the display if frames are decoded. The host’s local P1 connection may require a separate loopback capture; the CSV already carries both replies.
4. Play a baseline round at 0 ms, then rematches at 100 and 200 ms. Verify the active delay on both displays each time. Save the raw CSV, phone clip, and capture with the run ID. Note incomplete or unreadable events and the reason. Use the full set of completed log rows for log statistics and state the count of events readable on video.
5. For each readable ID, identify the first frame showing its cue on each screen. Subtract P1’s frame time from P2’s. With constant-rate footage, video gap in ms = 1000 × (P2 frame − P1 frame) / frames per second. For variable-rate footage use the two frame timestamps. Keep the sign for both measurements.
6. Report sample count, median and range of acknowledgment gaps for each setting, plus the matched video results (`make summary` prints the log columns of the table below). Compare each delayed median with the 0 ms median to account for the baseline difference between laptops. Explain deviations using camera resolution, rendering cadence, Wi-Fi variability and return timing. The configured delay is an application hold on outbound updates. Agreement across log, video and trace is the claim to evaluate.

| P2 delay | Complete / attempted | Median ACK gap (range), ms | Matched video count | Median video gap (range), ms |
|---|---|---|---|---|
| 0 ms | | | | |
| 100 ms | | | | |
| 200 ms | | | | |

## 8. Turn the build into the course deliverables

- **Network evidence.** Place one annotated live-play trace beside the matching CSV row and video frames. Use Kurose & Ross §2.6 for sockets, §3.5 for TCP, and §1.4 for delay. Explain why the server alone decides collisions and what ordered delivery contributes.
- **Development evidence.** Keep the dated Process Log as you build. When a real problem appears, save the reproduction steps, original evidence, fix, and result of repeating the same test. Record both students’ actual contributions and retain relevant AI chats for the required PDFs.
- **Final package.** Use the ICON report template. Aim for 4–8 pages before appendices. Cover course concepts, design and implementation, network evidence and limitations, a real bug and fix, how you worked, reflection, and individual contributions. Append the dated Process Log and relevant unedited AI chat PDFs. Include slides, a recorded presentation with both members visible and speaking (maximum six minutes and 200 MB), runnable code and README in a ZIP, and separate relevant AI chat PDFs. Use the assigned team-number prefix on final files.
- **Final rehearsal.** Start from a fresh extraction, join from two laptops, make a bank shot, show the winner, restart, and point to one ID in all three evidence sources. Each teammate should be able to explain what the CSV difference measures and where the added delay enters the system.

**Presentation timing (§6.2).** Plan about 8–12 slides. Budget one minute for concepts, 90 seconds for the live demo, one minute for evidence, 30 seconds for the design decision, one minute for the real bug and fix, and one minute for how you worked. Export a 720p or 1080p MP4 and upload it directly to ICON.

Planning references: the team’s current eight-feature brief and approved measurement update; ECE3540_Project.pdf, §§3–9; and the earlier Bankshot requirements for course references and submission details. The current brief supplies the gameplay rules and delay settings used throughout this plan.

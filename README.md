# Bankshot

A two-player tank duel for the browser. The server is authoritative, and every ricochet gets a numbered
"Bounce #N" cue. The project measures how the timing changes when the server holds Player 2's updates
for 0, 100 or 200 ms. See `docs/IMPLEMENTATION_PLAN.md`, the message contract in `docs/PROTOCOL.md`,
and the dated `docs/PROCESS_LOG.md`.

**Status (Dec 2):** the full game is built and deployed to the homelab:
- **Combat:** hearts, burst fire, bounce limits.
- **Maps:** three themed maps with random props.
- **Power-ups.**
- **Matches:** first to N round wins.
- **Measurement:** the 0/100/200 ms P2 hold, and the timing CSV.

It has not been tested on two laptops yet; every assumption in the Process Log is still UNVERIFIED.

## How to play

| Key | Action |
|---|---|
| W / S | drive forward / back |
| A / D | turn |
| Space | fire |
| E | use your power-up |

- **Rounds:**
  - Each tank has **3 hearts**, and a hit costs one. The last heart lost ends the round.
  - You fire **3 shots**, then reload for 2 s. Pausing for 2 s also refills.
  - A shell bounces **3 times**, then disappears.
- **Power-ups:** two appear each round. Drive over one to pick it up, then press **E**.
  - **Spray:** a 5-shell fan.
  - **Missile:** explodes on contact and hurts everyone nearby, the shooter included.
  - **Mega tank:** 6 hearts.
  - **Gauntlet:** knocks out half the tanks at random.
  - **Speed boost:** double speed for 6 s.
  - **Wall:** cages the opponent and fires turret shells inward.

  Full rules are in `docs/PROTOCOL.md`.
- **Matches:** first to 1, 3 or 5 round wins (default 3). A draw scores for nobody.
  - After each round the host clicks **Next round**, and the score carries over.
  - Once someone wins the match, the button becomes **New match**.
- **Host settings:** blue P1 is the host and chooses the P2 delay, the map (Desk, Kitchen floor, Toy box or
  Random) and the match length.
  - The host can change these while waiting for an opponent or after a match ends; they're locked during a match.
  - With Random, every round gets a new map.

## Run it on a laptop

Needs Go 1.23 or newer (`go version`).

```sh
go run .
```

The server prints the address to open, for example:

```
[bankshot] join at http://192.168.1.23:8080
```

1. Open that address on the first laptop and press **Play**: you are blue P1, the host.
2. Open the same address on the second laptop and press **Play**: orange P2. The first round starts.
3. Press Ctrl-C to stop. Pending timing rows are written before the server exits.

If the second laptop can't load the page, check the firewall (allow incoming connections for
`bankshot`/`go`) and whether the Wi-Fi isolates clients from each other.

## Run it on the homelab

The server runs on Henry's Mac mini as a per-user launchd agent (`com.bankshot.server`) on port 8090
(8080 is taken there). Both laptops open **`http://192.168.50.218:8090`** on Henry's home network.

- **Address:** use the LAN address above. The Tailscale address also works for casual play, but don't use it
  for measurements: it adds a tunnel to every message.
- **Updates:** every merge to `main` deploys automatically (below). From a laptop with the `homelab` ssh alias
  you can also run:

```sh
make homelab            # build for the Mac, copy it, (re)start the agent; prints the join URL
make homelab-status     # agent state, who holds the port, last log lines
make homelab-logs       # tail the server log
make homelab-fetch      # copy the run CSVs to logs/homelab/ (nothing on the Mac is deleted)
make homelab-uninstall  # stop the agent and remove its plist; keeps ~/bankshot and its logs
```

- **Self-contained.** Everything is in `~/bankshot` on the Mac (`bin/`, `logs/`, the filled-in plist).
  The only file outside it is `~/Library/LaunchAgents/com.bankshot.server.plist`, which launchd needs
  to start the agent at login. The script only loads or unloads that one label, and refuses to
  install if any other process holds the port.
- **Runs while Henry's user is logged in** on the Mac mini. It restarts after a crash and starts again
  at login.
- **Logs.** Server output goes to `~/bankshot/logs/server.log`. The timing CSVs and (with the homelab
  default `HOMELAB_DEBUG=1`) the delivery CSV go to the same folder. Nothing prunes them;
  `-debug` delivery logs grow about 15 MB per hour of play.
- **The client is built into the binary**, so a change to `public/` reaches the homelab with the next
  deploy.
- **Server flags are not configurable yet.** The homelab runs with the defaults (`-map random`, no
  `-evidence`). See "Running the experiment".
- **Capturing for the report.** On the Mac mini, run
  `sudo tcpdump -i en1 -w ~/bankshot/logs/<runId>.pcap tcp port 8090`. That one file holds both
  laptops' connections. In Wireshark, filter with `tcp.port == 8090 && ip.addr == <P2-laptop-IP>`.
  `en1` is the Mac's Wi-Fi; if it gets Ethernet, use that interface instead.

### Automatic deploys

`.github/workflows/deploy-homelab.yml` runs `make homelab` on every push to `main` (merged PRs included).
- **Tests run first,** so a broken build never reaches the Mac.
- **Docs-only pushes are skipped:** a push that changes only `docs/` or Markdown doesn't deploy.
- **Manual runs:** start one from the Actions tab ("Deploy to homelab" → Run workflow).
- **How it connects:** the GitHub runner joins the tailnet as a short-lived `tag:ci` node and uses its own ssh key.

**A deploy restarts the server and ends any game in progress.** Don't merge to `main` during an
evidence run.

One-time setup (done Dec 2; kept here to recreate it):

1. **Tailscale (Henry, admin console).**
   - In the access policy, add `"tagOwners": {"tag:ci": ["autogroup:admin"]}`.
   - If the policy is not allow-all, also let `tag:ci` reach the Mac mini on `tcp:22`.
   - Under Settings → OAuth clients, create a client with the **Auth Keys (write)** scope and the tag
     `tag:ci`.
2. **Deploy key (Henry, on a laptop with the `homelab` alias).** The key only accepts tailnet
   addresses and gets no terminal or forwarding:
   ```sh
   ssh-keygen -t ed25519 -N '' -C bankshot-ci -f bankshot_ci
   echo "from=\"100.64.0.0/10\",restrict $(cat bankshot_ci.pub)" | ssh homelab 'cat >> ~/.ssh/authorized_keys'
   grep '^macmini ssh-ed25519' ~/.ssh/known_hosts | sed 's/^macmini/homelab/'   # HOMELAB_KNOWN_HOSTS
   ```
3. **GitHub (Holden; secrets need repo admin).**
   - Settings → Environments → New environment `homelab`.
   - Set Deployment branches to "Selected branches" → `main`.
   - Add these environment secrets:

   | Secret | Value |
   |---|---|
   | `CLIENT_ID`, `CLIENT_SECRET` | the Tailscale OAuth client from step 1 |
   | `HOMELAB_SSH_KEY` | the whole `bankshot_ci` private key file |
   | `HOMELAB_KNOWN_HOSTS` | the line printed by the `grep` in step 2 |
   | `HOMELAB_HOSTNAME` | the Mac mini's MagicDNS name (`Host homelab` → `HostName` in Henry's ssh config) |

   Then delete `bankshot_ci` from the laptop.

To turn it off, disable the workflow in the Actions tab. To revoke access, delete the
`bankshot-ci` line from `~/.ssh/authorized_keys` on the Mac and the OAuth client in Tailscale.

## Running the experiment

The evidence runs need the same layout at every delay, so start the server with **`-evidence`**: no
props and no power-ups on any map (Process Log A15, A19). Hearts, burst fire and the bounce limit
still apply.

```sh
go run . -evidence -map desk -debug
```

1. Both laptops open the printed address with `?debug`. Plug them in and keep the game tab in front.
2. The host sets the P2 delay to **0 ms**, picks the match length, and plays one match.
   - Every setting is locked for a match, so one match is one delay setting.
3. On the match-over screen, the host switches to **100 ms** and clicks **New match**; then repeats for **200 ms**.
4. Stop the server, then build the tables with `make summary LOGS=logs` (or `-run <runId>` for one run).

The homelab deploy doesn't pass `-evidence` yet. Until it does, run the evidence server on a laptop,
or restart the homelab agent by hand with the flag.

## Results tables

```sh
make homelab-fetch      # copy the homelab's CSVs to logs/homelab/
make summary            # or: go run ./cmd/summarize [-run RUN_ID] [-map MAP_ID] FILE.csv|DIR ...
```

This prints Markdown tables to paste into the report:
- **Per P2 delay** (plan §7): complete/attempted bounces, the median ACK gap with its range, and each median minus the 0 ms median.
- **Queue hold:** with `-debug` delivery logs, how long the queue really held messages for each requested hold.

A bounce row that appears in two files counts once. `-run` limits the tables to one experiment run, and `-map` to one map.

## Options

| flag | default | meaning |
|---|---|---|
| `-addr` | `:8080` | listen address |
| `-logdir` | `logs` | where `<runId>.csv` timing logs go |
| `-public` | (built in) | serve the browser client from a folder, e.g. `-public ./public` while editing it |
| `-map` | `random` | the map until the host changes it: a map ID from `public/maps.json` (`desk`, `kitchen-floor`, `toy-box`), or `random` for a new random map each round |
| `-evidence` | `false` | evidence runs: every map plays with no props and no power-ups, so the 0/100/200 ms rounds share one identical layout |
| `-debug` | `false` | also write `logs/delivery-<start>.csv`: enqueue, release and write time of every message sent, to check the P2 hold |
| `-test-shell` | `false` | place one demo shell (owned by P1) at round start so a bounce happens without firing; it can hit a tank |

Add `?debug` to the page URL for the timing panel. `?fixture` runs the client offline with no server
(a single open-table round; maps, power-ups and matches need the real server).

## Timing log

One file per run, `logs/<runId>.csv`, one row per bounce:

```
run_id,round_id,bounce_id,delay_ms,p1_ack_ms,p2_ack_ms,delta_ms,status,map_id
20261202-134334-e4df,1,1,0,1551.789,1551.805,0.017,complete,center-block
```

- **`map_id`:** the map the round was played on. Logs from before Dec 2 have no such column.
- **`p1_ack_ms`, `p2_ack_ms`:** when each browser's `bounceDrawn` reached the server, in ms since the server started.
- **`delta_ms`:** `p2 − p1`. Positive means P2 confirmed later.
- **`status`:** `missing_p1`, `missing_p2` or `missing_both` (with the time left blank) when a player never confirmed within 5 s, left, or the server stopped.
- **What gets a row:** a shell that has used up its bounces disappears without one. Power-up effects aren't logged.

With `-debug`, `delivery-<start>.csv` has one row per message sent:
- **`hold_ms`:** the hold the room asked for (the round's delay for P2's gameplay messages, otherwise 0).
- **`actual_hold_ms`:** how long the queue really held it.

(The sample row comes from a scripted smoke test on one machine, from before the current maps, not from two laptops.)

## Develop

Features are built end to end: `docs/PROTOCOL.md` first, then the server, the client and the docs, in
one PR that the other person reviews. Changing the browser client? Read `docs/CLIENT_GUIDE.md` first:
it lists the rules the timing measurement depends on. Coding agents start at `AGENTS.md`.

```sh
make test                  # go vet + go test -race (unit + WebSocket integration tests)
go run . -public ./public  # serve the client from disk while editing it
go build -o bankshot .     # single binary with the client built in
```

| path | what |
|---|---|
| `main.go` | flags, startup URLs, shutdown |
| `server/game` | simulation: tanks, hearts, burst fire, swept bounces off walls and props, power-ups (no I/O) |
| `server/maps` | loads and validates `public/maps.json`; places each round's random props and pickups |
| `server/room` | seats, matches, rounds, host settings, run IDs, message sequencing; `Hub` runs it on one goroutine at 60 Hz |
| `server/web` | static files + WebSocket on one port; stamps confirmation arrival times |
| `server/proto` | JSON message types (pinned to `public/client.js` by tests) |
| `server/measure` | pending timing rows and the CSV writer |
| `server/delivery` | per-browser hold queue (the P2 delay) and the `-debug` delivery log |
| `server/analysis`, `cmd/summarize` | results tables from the CSVs |
| `deploy/`, `Makefile` | homelab launchd agent, release builds, ZIP |
| `.github/workflows/` | automatic homelab deploy on merge to `main` |
| `public/` | browser client; `maps.json` is shared with the server |

### Release binaries and the submission ZIP

`make dist` builds `dist/bankshot-{linux-amd64,darwin-arm64,darwin-amd64,windows-amd64.exe}`. Each one
is the whole server with the client built in. Run it, then open the printed URL.

`make zip TEAM=<assigned prefix>` writes `dist/<prefix>bankshot-code.zip`: the **committed** source
(`git archive HEAD`) plus the four binaries under `bankshot/dist/`. It refuses to run with uncommitted
or untracked changes, because the binaries would include them and the source wouldn't. `FORCE=1`
overrides that for a throwaway test build. Unzip it on the other laptop and run `go run .` or a binary to
rehearse the hand-in.

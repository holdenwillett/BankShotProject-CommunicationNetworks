# Bankshot

A two-player tank duel for the browser. The server is authoritative, and every wall ricochet gets a
numbered "Bounce #N" cue. The project measures how the timing changes when the server holds Player 2's
updates for 0, 100 or 200 ms. See `docs/IMPLEMENTATION_PLAN.md`, the message contract in
`docs/PROTOCOL.md`, and the dated `docs/PROCESS_LOG.md`.

**Status (Dec 1):** the server side of the experiment is built: a complete duel (drive, fire, wall
bounces, hits, draws, tank collision, host restart), the host's 0/100/200 ms P2 delay applied by a
hold queue, and the timing CSV with a 5 s timeout for missing confirmations. Not yet tested on two
laptops.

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
2. Open the same address on the second laptop and press **Play**: orange P2. The round starts.
3. Press Ctrl-C to stop. Pending timing rows are written before the server exits.

If the second laptop can't load the page, check the firewall (allow incoming connections for
`bankshot`/`go`) and whether the Wi-Fi isolates clients from each other.

## Run it on the homelab

The server runs on Henry's Mac mini as a per-user launchd agent (`com.bankshot.server`) on port 8090
(8080 is taken there). Deploy or update it from a laptop that has the `homelab` ssh alias:

```sh
make homelab            # build for the Mac, copy it, (re)start the agent; prints the join URL
make homelab-status     # agent state, who holds the port, last log lines
make homelab-logs       # tail the server log
make homelab-fetch      # copy the run CSVs to logs/homelab/ (nothing on the Mac is deleted)
make homelab-uninstall  # stop the agent and remove its plist; keeps ~/bankshot and its logs
```

Both laptops then open `http://192.168.50.218:8090` on Henry's home network. The Tailscale address also
works for casual play, but don't use it for measurements: it adds a tunnel to every message.

- **Self-contained.** Everything is in `~/bankshot` on the Mac (`bin/`, `logs/`, the filled-in plist).
  The only file outside it is `~/Library/LaunchAgents/com.bankshot.server.plist`, which launchd needs
  to start the agent at login. The script only loads or unloads that one label, and refuses to
  install if any other process holds the port.
- **Runs while Henry's user is logged in** on the Mac mini. It restarts after a crash and starts again
  at login.
- **Logs.** Server output goes to `~/bankshot/logs/server.log`. The timing CSVs and (with the homelab
  default `HOMELAB_DEBUG=1`) the delivery CSV go to the same folder.
- **The client is built into the binary.** A change to `public/` reaches the homelab when it is merged to
  `main` (automatic deploy), or with `make homelab`.
- **Capturing for the report.** On the Mac mini, run
  `sudo tcpdump -i en1 -w ~/bankshot/logs/<runId>.pcap tcp port 8090`. That one file holds both
  laptops' connections. In Wireshark, filter with `tcp.port == 8090 && ip.addr == <P2-laptop-IP>`.
  `en1` is the Mac's Wi-Fi; if it gets Ethernet, use that interface instead.

### Automatic deploys

`.github/workflows/deploy-homelab.yml` runs `make homelab` on every push to `main` (merged PRs included),
so nobody has to deploy by hand. Pushes that change only `docs/` or Markdown are skipped. You can also
start a deploy from the Actions tab ("Deploy to homelab" → Run workflow). The GitHub runner joins the
tailnet as a short-lived `tag:ci` node and uses its own ssh key, so it does the same thing
`make homelab` does from a laptop.

**A deploy restarts the server and ends any game in progress.** Don't merge to `main` during an
evidence run.

One-time setup:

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

## Release binaries and the submission ZIP

`make dist` builds `dist/bankshot-{linux-amd64,darwin-arm64,darwin-amd64,windows-amd64.exe}`. Each one
is the whole server with the client built in. Run it, then open the printed URL.

`make zip TEAM=<assigned prefix>` writes `dist/<prefix>bankshot-code.zip`: the **committed** source
(`git archive HEAD`) plus the four binaries under `bankshot/dist/`. It refuses to run with uncommitted
or untracked changes, because the binaries would include them and the source wouldn't. `FORCE=1`
overrides that for a throwaway test build. Unzip it on the other laptop and run `go run .` or a binary to
rehearse the hand-in.

## Results tables

```sh
make homelab-fetch      # copy the homelab's CSVs to logs/homelab/
make summary            # or: go run ./cmd/summarize [-run RUN_ID] [-map MAP_ID] FILE.csv|DIR ...
```

This prints Markdown tables to paste into the report: per P2 delay, complete/attempted bounces,
median ACK gap with its range, and each median minus the 0 ms median (plan §7). With `-debug`
delivery logs, it also prints how long the queue really held messages for each requested hold. A
bounce row that appears in two files counts once. `-run` limits the tables to one experiment run.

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

Add `?debug` to the page URL for the timing panel. `?fixture` runs the client offline with no server.

## Timing log

One file per run, `logs/<runId>.csv`, one row per bounce:

```
run_id,round_id,bounce_id,delay_ms,p1_ack_ms,p2_ack_ms,delta_ms,status,map_id
20261202-134334-e4df,1,1,0,1551.789,1551.805,0.017,complete,center-block
```

`map_id` is the map the round was played on (logs from before Dec 2 have no such column).
`p1_ack_ms` and `p2_ack_ms` are when each browser's `bounceDrawn` reached the server, in ms since the
server started. `delta_ms` is `p2 − p1`; positive means P2 confirmed later. A row whose player never
confirmed within 5 s (or who left, or when the server stopped) shows `missing_p1`, `missing_p2` or
`missing_both` with the time left blank.

With `-debug`, `delivery-<start>.csv` has one row per message sent: `hold_ms` is the hold the room
asked for (the round's delay for P2's gameplay messages, otherwise 0) and `actual_hold_ms` is how long
the queue really held it.

(That sample row comes from a scripted smoke test on one machine, not from two laptops: a shell
bouncing off the center block's face.)

## Develop

Changing the browser client? Read `docs/CLIENT_GUIDE.md` first: the rules the timing measurement
depends on, the framework evaluation, and the client workflow. Coding agents start at `AGENTS.md`.

```sh
go test -race ./...        # unit + WebSocket integration tests
go build -o bankshot .     # single binary with the client built in
```

| path | what |
|---|---|
| `main.go` | flags, startup URLs, shutdown |
| `server/game` | simulation: tanks, shells, swept wall bounces (no I/O) |
| `server/room` | seats, rounds, run IDs, message sequencing; `Hub` runs it on one goroutine at 60 Hz |
| `server/web` | static files + WebSocket on one port; stamps confirmation arrival times |
| `server/proto` | JSON message types (pinned to `public/client.js` by tests) |
| `server/measure` | pending timing rows and the CSV writer |
| `server/delivery` | per-browser hold queue (the P2 delay) and the `-debug` delivery log |
| `server/analysis`, `cmd/summarize` | results tables from the CSVs |
| `deploy/`, `Makefile` | homelab launchd agent, release builds, ZIP |
| `public/` | browser client |

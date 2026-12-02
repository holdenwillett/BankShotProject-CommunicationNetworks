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

1. Open that address on the first laptop and press **Join game**: you are blue P1, the host.
2. Open the same address on the second laptop: orange P2. The round starts.
3. Press Ctrl-C to stop. Pending timing rows are written before the server exits.

If the second laptop can't load the page, check the firewall (allow incoming connections for
`bankshot`/`go`) and whether the Wi-Fi isolates clients from each other.

## Run it on the homelab

The homelab Mac mini already uses port 8080 for something else, so use 8090:

```sh
./bankshot -addr :8090
```

Both laptops then open `http://192.168.50.218:8090` on Henry's home network. The Tailscale address also
works for casual play, but don't use it for measurements: it adds a tunnel to every message.

## Options

| flag | default | meaning |
|---|---|---|
| `-addr` | `:8080` | listen address |
| `-logdir` | `logs` | where `<runId>.csv` timing logs go |
| `-public` | (built in) | serve the browser client from a folder, e.g. `-public ./public` while editing it |
| `-debug` | `false` | also write `logs/delivery-<start>.csv`: enqueue, release and write time of every message sent, to check the P2 hold |
| `-test-shell` | `false` | place one demo shell (owned by P1) at round start so a bounce happens without firing; it can hit a tank |

Add `?debug` to the page URL for the timing panel. `?fixture` runs the client offline with no server.

## Timing log

One file per run, `logs/<runId>.csv`, one row per bounce:

```
run_id,round_id,bounce_id,delay_ms,p1_ack_ms,p2_ack_ms,delta_ms,status
20261201-213646-627d,1,1,0,3084.284,3084.627,0.343,complete
```

`p1_ack_ms` and `p2_ack_ms` are when each browser's `bounceDrawn` reached the server, in ms since the
server started. `delta_ms` is `p2 − p1`; positive means P2 confirmed later. A row whose player never
confirmed within 5 s (or who left, or when the server stopped) shows `missing_p1`, `missing_p2` or
`missing_both` with the time left blank.

With `-debug`, `delivery-<start>.csv` has one row per message sent: `hold_ms` is the hold the room
asked for (the round's delay for P2's gameplay messages, otherwise 0) and `actual_hold_ms` is how long
the queue really held it.

(That sample row comes from a scripted smoke test on one machine, not from two laptops.)

## Develop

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
| `public/` | browser client (Holden) |

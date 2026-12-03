# Notes for coding agents

Bankshot is a two-player browser tank duel for a Communication Networks course. A Go server is
authoritative. The project measures how bounce timing changes when the server holds Player 2's updates
for 0, 100 or 200 ms. Deadline: Dec 6, 11:59 pm.

## Who works on what

Since Dec 2 this is a full-stack project. Build a feature end to end: `docs/PROTOCOL.md`, the Go
server, the browser client and the docs, in one change.

- **Henry and Holden both work on the whole stack.** Each PR gets reviewed by the other before it
  merges to `main`. A merge to `main` deploys to the homelab (README, "Automatic deploys").
- **Browser client (`public/`).** Before restructuring it or adding a framework, read
  `docs/CLIENT_GUIDE.md`. It lists the rules the measurement depends on.
- **Server (Go: `main.go`, `server/`, `cmd/`, `deploy/`, `Makefile`).** Tests first, as below.
- **Homelab and its deploy (`deploy/`, `.github/workflows/`, Tailscale, the Mac mini): Henry.**
  Change these only with Henry.

## Read first

| File | What |
|---|---|
| `docs/IMPLEMENTATION_PLAN.md` | goals, gameplay rules, experiment and deliverables |
| `docs/PROTOCOL.md` | every browser↔server message. Change it first, then both halves. |
| `docs/CLIENT_GUIDE.md` | client invariants, framework evaluation, client dev workflow |
| `docs/PROCESS_LOG.md` | dated log and assumptions A1–A18 |
| `README.md` | running, homelab deploy, logs, `make` targets |

## Rules

- **Process Log:** anything Holden and Henry have not tested themselves stays **UNVERIFIED**. An agent's
  run, a scripted test or a fixture run is not a team test result.
- **Client measurement path:** draw the bounce cue, then send `bounceDrawn` after the canvas calls return,
  in the same animation frame (`frame()` in `public/client.js`). Don't reorder it.
- **No Node build step** for `public/`: the Go binary embeds it as-is.
- **Server changes:** tests first, `make test` (`go vet` + `go test -race`) must pass.
- **Commits** use Conventional Commits, as in the existing history (`feat(server): …`, `docs: …`).

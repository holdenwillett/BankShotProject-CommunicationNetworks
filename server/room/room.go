// Package room owns seats, rounds and the simulation for one Bankshot room.
//
// Room is plain synchronous logic: every method must be called from a single
// goroutine (Hub provides it). That makes the room deterministic to test and
// means game state needs no locks.
package room

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"time"

	"bankshot/server/game"
	"bankshot/server/maps"
	"bankshot/server/measure"
	"bankshot/server/proto"
)

// Client is one browser connection. Send queues msg to be written no earlier
// than hold from now and after everything sent before it; it must not block.
// DropPending discards messages not yet written. Close closes the connection
// after already-queued messages are written.
type Client interface {
	Send(msg []byte, hold time.Duration)
	DropPending()
	Close()
}

// TestShell is a shell placed at round start so a bounce happens without
// anyone firing (first milestone).
type TestShell struct {
	X, Y, VX, VY float64
}

// Config configures a Room.
type Config struct {
	Game          game.Config
	TickRate      int        // simulation steps per second
	SnapshotEvery int        // ticks between state broadcasts
	TestShell     *TestShell // nil: none
	NewRunID      func() string
	Logf          func(format string, args ...any)
	Clock         func() time.Duration // server clock; nil: time since New
	RowTimeout    time.Duration        // finalize unconfirmed rows this old; 0: never

	// Maps is the map pool; nil plays the open arena and sends no map.
	Maps *maps.Pool
	// DefaultMap is the first nextMap: a map ID, or proto.MapRandom for a
	// random map each round. Required with Maps.
	DefaultMap string
	// Rand picks random maps; nil seeds one from the clock.
	Rand *rand.Rand
}

// Seat IDs. Index 0 of Room.seats is always P1, the host.
var seatIDs = [2]string{"P1", "P2"}

const roomFullMessage = "The room is full: two players are already playing."

// AllowedDelays are the P2 hold settings the host may choose, in ms.
var AllowedDelays = []int{0, 100, 200}

// Room is the room state. Use New.
type Room struct {
	cfg Config
	log *measure.Log
	dt  float64

	seats [2]Client // [0] = P1 (host), [1] = P2

	// Per run (one pairing). Everything below resets when the pairing changes.
	runID    string
	roundID  int
	seq      int64
	bounceID int

	// Per round.
	phase       string // proto.RoomWaiting / RoomPlaying / RoomFinished
	nextDelay   int    // host's selection for the next round
	activeDelay int    // latched at round start
	nextMap     string // host's selection: a map ID or proto.MapRandom ("" without a pool)
	activeMap   string // the round's map ID ("" without a pool)
	lastMapID   string // previous round's map, never repeated by a random pick
	tick        int64
	world       *game.World
}

// New returns an empty room in the waiting state, or an error if cfg or log
// cannot run a room.
func New(cfg Config, log *measure.Log) (*Room, error) {
	switch {
	case cfg.TickRate <= 0:
		return nil, fmt.Errorf("room: TickRate must be positive, got %d", cfg.TickRate)
	case cfg.SnapshotEvery <= 0:
		return nil, fmt.Errorf("room: SnapshotEvery must be positive, got %d", cfg.SnapshotEvery)
	case cfg.NewRunID == nil:
		return nil, errors.New("room: NewRunID is required")
	case cfg.RowTimeout < 0:
		return nil, fmt.Errorf("room: RowTimeout must not be negative, got %v", cfg.RowTimeout)
	case log == nil:
		return nil, errors.New("room: a timing log is required")
	case cfg.Maps == nil && cfg.DefaultMap != "":
		return nil, fmt.Errorf("room: DefaultMap %q needs a map pool", cfg.DefaultMap)
	case cfg.Maps != nil && cfg.DefaultMap == "":
		return nil, fmt.Errorf("room: DefaultMap is required with a map pool (a map ID or %q)", proto.MapRandom)
	case cfg.Maps != nil && !validMapChoice(cfg.Maps, cfg.DefaultMap):
		return nil, fmt.Errorf("room: DefaultMap %q is not in the map pool", cfg.DefaultMap)
	}
	if cfg.Rand == nil {
		now := uint64(time.Now().UnixNano())
		cfg.Rand = rand.New(rand.NewPCG(now, now>>32|1))
	}
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}
	if cfg.Clock == nil {
		start := time.Now()
		cfg.Clock = func() time.Duration { return time.Since(start) }
	}
	r := &Room{cfg: cfg, log: log, dt: 1 / float64(cfg.TickRate), nextMap: cfg.DefaultMap}
	r.newRun()
	return r, nil
}

// RunID is the current pairing's run ID.
func (r *Room) RunID() string { return r.runID }

// newRun starts a fresh pairing: new run ID and every per-run counter reset,
// so nothing from the previous pairing can match the new one.
func (r *Room) newRun() {
	r.runID = r.cfg.NewRunID()
	r.roundID = 0
	r.seq = 0
	r.bounceID = 0
	r.phase = proto.RoomWaiting
	r.world = nil
	r.tick = 0
	r.cfg.Logf("run %s: waiting for players", r.runID)
}

// seatOf returns c's seat index, or -1 if c is not seated.
func (r *Room) seatOf(c Client) int {
	for i, s := range r.seats {
		if s != nil && s == c {
			return i
		}
	}
	return -1
}

// freeSeat returns the lowest empty seat index, or -1 when the room is full.
func (r *Room) freeSeat() int {
	for i, s := range r.seats {
		if s == nil {
			return i
		}
	}
	return -1
}

// Join seats c (P1 if free, else P2) or rejects it when the room is full.
func (r *Room) Join(c Client) {
	i := r.freeSeat()
	if i < 0 {
		c.Send(mustJSON(proto.Notice{Type: proto.TypeFull, Message: roomFullMessage}), 0)
		c.Close()
		r.cfg.Logf("rejected a third client: room full")
		return
	}
	r.seats[i] = c
	id := seatIDs[i]
	c.Send(mustJSON(proto.Welcome{Type: proto.TypeWelcome, PlayerID: id, Host: i == 0,
		RunID: r.runID, Room: r.phase, NextDelay: r.nextDelay, NextMap: r.nextMap}), 0)
	r.cfg.Logf("run %s: %s joined", r.runID, id)
	if r.seats[0] != nil && r.seats[1] != nil {
		r.startRound()
	}
}

// Leave removes c. If it was seated, the round is cancelled, pending log rows
// are finalized, the survivor becomes P1/host and a new run starts.
func (r *Room) Leave(c Client) {
	i := r.seatOf(c)
	if i < 0 {
		return // e.g. a client rejected as "full"
	}
	r.cfg.Logf("run %s: %s left; pairing ended", r.runID, seatIDs[i])
	r.seats[i] = nil
	r.log.FinalizeRun(r.runID)

	// The survivor (if any) always becomes P1, the host.
	if r.seats[0] == nil {
		r.seats[0], r.seats[1] = r.seats[1], nil
	}
	r.newRun()
	if s := r.seats[0]; s != nil {
		// Held messages from the cancelled pairing must not reach the survivor
		// after it has moved on to the new run.
		s.DropPending()
		r.sendLobby(0, "Your opponent left. You are now Blue P1 (host). Waiting for a new opponent.")
	}
}

// sendLobby tells the player in seat i the lobby state. It is never held, but
// P2's queue still keeps it behind any gameplay message held before it.
func (r *Room) sendLobby(i int, message string) {
	r.seats[i].Send(mustJSON(proto.Lobby{Type: proto.TypeLobby, Room: r.phase, NextDelay: r.nextDelay,
		PlayerID: seatIDs[i], Host: i == 0, RunID: r.runID, NextMap: r.nextMap, Message: message}), 0)
}

// validMapChoice reports whether id is a map in pool or proto.MapRandom.
func validMapChoice(pool *maps.Pool, id string) bool {
	if id == proto.MapRandom {
		return true
	}
	_, ok := pool.ByID(id)
	return ok
}

// setMap changes the next round's map, like setDelay: only the host, only
// between rounds, only a map in the pool or "random". An accepted choice is
// echoed to both players; a refused one is answered to the sender.
func (r *Room) setMap(seat int, mapID string) {
	var why string
	switch {
	case r.cfg.Maps == nil:
		why = "No maps are loaded on this server."
	case seat != 0:
		why = "Only the host can change the map."
	case r.phase == proto.RoomPlaying:
		why = "The map can only change between rounds."
	case !validMapChoice(r.cfg.Maps, mapID):
		why = fmt.Sprintf("%q is not a map on this server.", mapID)
	default:
		r.nextMap = mapID
		r.cfg.Logf("run %s: next map set to %s", r.runID, mapID)
		for i, s := range r.seats {
			if s != nil {
				r.sendLobby(i, "")
			}
		}
		return
	}
	r.cfg.Logf("run %s: setMap %q from %s refused: %s", r.runID, mapID, seatIDs[seat], why)
	r.sendLobby(seat, why)
}

// setDelay changes the next round's P2 delay. Only the host may, only between
// rounds, and only to an offered value. An accepted value is echoed to both
// players; a refused one is answered to the sender with the unchanged value,
// so its selector snaps back.
func (r *Room) setDelay(seat int, delayMs int) {
	var why string
	switch {
	case seat != 0:
		why = "Only the host can change the delay."
	case r.phase == proto.RoomPlaying:
		why = "The delay can only change between rounds."
	case !slices.Contains(AllowedDelays, delayMs):
		why = fmt.Sprintf("%d ms is not one of the offered delays.", delayMs)
	default:
		r.nextDelay = delayMs
		r.cfg.Logf("run %s: next P2 delay set to %d ms", r.runID, delayMs)
		for i, s := range r.seats {
			if s != nil {
				r.sendLobby(i, "")
			}
		}
		return
	}
	r.cfg.Logf("run %s: setDelay %d from %s refused: %s", r.runID, delayMs, seatIDs[seat], why)
	r.sendLobby(seat, why)
}

// Handle processes one browser message that arrived at time at (server clock).
func (r *Room) Handle(c Client, data []byte, at time.Duration) {
	i := r.seatOf(c)
	if i < 0 {
		return
	}
	id := seatIDs[i]
	var in proto.Inbound
	if err := json.Unmarshal(data, &in); err != nil {
		r.cfg.Logf("%s sent invalid JSON: %v", id, err)
		return
	}
	switch in.Type {
	case proto.TypeBounceDrawn:
		k := measure.Key{RunID: in.RunID, RoundID: in.RoundID, BounceID: in.BounceID}
		if !r.log.Ack(k, id, at) {
			r.cfg.Logf("%s bounceDrawn %+v ignored (unknown or duplicate)", id, k)
		}
	case proto.TypeFire:
		if r.inCurrentRound(in) {
			r.world.Fire(id)
		}
	case proto.TypeInput:
		if r.inCurrentRound(in) {
			r.world.SetInput(id, in.Drive, in.Turn)
		}
	case proto.TypeRestart:
		r.restart(i, in)
	case proto.TypeSetDelay:
		r.setDelay(i, in.DelayMs)
	case proto.TypeSetMap:
		r.setMap(i, in.MapID)
	default:
		r.cfg.Logf("%s sent unknown message type %q", id, in.Type)
	}
}

// inCurrentRound reports whether a gameplay input belongs to the live round.
// Inputs for an older round, or after the round ended, are ignored.
func (r *Room) inCurrentRound(in proto.Inbound) bool {
	return r.phase == proto.RoomPlaying && in.RoundID == r.roundID
}

// restart starts the next round when the host asks for it after the current
// round finished. Anything else (guest, wrong round, a second click, a delay
// that is not offered, a missing opponent) is ignored.
func (r *Room) restart(seat int, in proto.Inbound) {
	var why string
	switch {
	case seat != 0:
		why = "only the host can restart"
	case r.phase != proto.RoomFinished:
		why = "round is not finished"
	case in.RoundID != r.roundID:
		why = "not the round that just finished"
	case !slices.Contains(AllowedDelays, in.DelayMs):
		why = "delay not offered"
	case r.seats[1] == nil:
		why = "no opponent"
	default:
		r.nextDelay = in.DelayMs
		r.startRound()
		return
	}
	r.cfg.Logf("run %s: restart %+v from %s ignored: %s", r.runID, in, seatIDs[seat], why)
}

// Tick advances the simulation one step and sends the resulting messages.
// Bounces are sent from the tick that detects them, never held for a
// snapshot, and an end follows the bounces of its own tick.
func (r *Room) Tick() {
	if r.cfg.RowTimeout > 0 {
		// Runs in every phase: rows of a finished round still time out.
		r.log.Expire(r.cfg.Clock(), r.cfg.RowTimeout)
	}
	if r.phase != proto.RoomPlaying {
		return
	}
	r.tick++
	ev := r.world.Step(r.dt)
	for _, b := range ev.Bounces {
		r.bounceID++
		r.log.Open(measure.Key{RunID: r.runID, RoundID: r.roundID, BounceID: r.bounceID}, r.activeDelay, r.activeMap,
			r.cfg.Clock())
		r.broadcast(proto.Bounce{Type: proto.TypeBounce, Common: r.common(), BounceID: r.bounceID,
			ShellID: b.ShellID, X: proto.R2(b.X), Y: proto.R2(b.Y), VX: proto.R2(b.VX), VY: proto.R2(b.VY)})
	}
	if ev.Result != nil {
		r.endRound(*ev.Result)
		return
	}
	if r.tick%int64(r.cfg.SnapshotEvery) == 0 {
		r.broadcast(proto.State{Type: proto.TypeState, Common: r.common(), Tanks: r.tanks(), Shells: r.shells()})
	}
}

// endRound freezes the scene and tells both players the result.
func (r *Room) endRound(res game.Result) {
	r.phase = proto.RoomFinished
	r.broadcast(proto.End{Type: proto.TypeEnd, Common: r.common(),
		Winner: proto.Opt(res.Winner), Shooter: proto.Opt(res.Shooter), Eliminated: proto.Opt(res.Eliminated),
		Tanks: r.tanks(), Shells: r.shells()})
	if res.Winner == "" {
		r.cfg.Logf("run %s: round %d ended in a draw", r.runID, r.roundID)
		return
	}
	r.cfg.Logf("run %s: round %d won by %s (%s hit by %s)", r.runID, r.roundID, res.Winner, res.Eliminated, res.Shooter)
}

// Shutdown finalizes every pending log row.
func (r *Room) Shutdown() { r.log.FinalizeAll() }

func (r *Room) startRound() {
	r.roundID++
	r.activeDelay = r.nextDelay
	r.phase = proto.RoomPlaying
	r.tick = 0
	var layout game.Layout
	var info *proto.MapInfo
	r.activeMap = ""
	if def, ok := r.chooseMap(); ok {
		// A map's random props get new positions every round, locked or not.
		// Layout and mapInfo both use the placed map, so the simulation and
		// both browsers share one layout. The pool proved at load that the
		// props always fit; if that ever fails, play the fixed props only.
		m, err := def.Place(r.cfg.Rand, r.cfg.Game)
		if err != nil {
			r.cfg.Logf("run %s: map %q: %v; playing its fixed props only", r.runID, def.ID, err)
			m = def
			m.Random = nil
		}
		layout, info = m.Layout(), mapInfo(m)
		r.activeMap, r.lastMapID = m.ID, m.ID
	}
	r.world = game.NewWorld(r.cfg.Game, layout)
	if ts := r.cfg.TestShell; ts != nil {
		r.world.AddShell(seatIDs[0], ts.X, ts.Y, ts.VX, ts.VY)
	}
	g := r.cfg.Game
	r.broadcast(proto.Start{Type: proto.TypeStart, Common: r.common(),
		Arena:  proto.Arena{Width: g.Width, Height: g.Height, TankRadius: g.TankRadius, ShellRadius: g.ShellRadius},
		Map:    info,
		Tanks:  r.tanks(),
		Shells: r.shells()})
	r.cfg.Logf("run %s: round %d started, P2 delay %d ms, map %q", r.runID, r.roundID, r.activeDelay, r.activeMap)
}

// chooseMap resolves nextMap for the round about to start. ok is false
// without a map pool.
func (r *Room) chooseMap() (maps.Map, bool) {
	if r.cfg.Maps == nil {
		return maps.Map{}, false
	}
	if r.nextMap == proto.MapRandom {
		return r.cfg.Maps.Pick(r.cfg.Rand, r.lastMapID), true
	}
	return r.cfg.Maps.ByID(r.nextMap) // validated when set
}

// mapInfo is m as sent in start. Obstacles is never nil, so it is sent as [].
func mapInfo(m maps.Map) *proto.MapInfo {
	obs := make([]proto.Obstacle, 0, len(m.Obstacles))
	for _, o := range m.Obstacles {
		obs = append(obs, proto.Obstacle{X: o.X, Y: o.Y, Length: o.Length, Width: o.Width, Rotation: o.Rotation})
	}
	return &proto.MapInfo{ID: m.ID, Name: m.Name, Surface: m.Surface, Obstacles: obs}
}

// common stamps the next sequence number. Call it once per gameplay message.
func (r *Room) common() proto.Common {
	r.seq++
	return proto.Common{RunID: r.runID, RoundID: r.roundID, Seq: r.seq, Tick: r.tick, DelayMs: r.activeDelay}
}

// broadcast serializes msg once, at creation, and sends the same bytes to both
// players, so a held copy can never change when the world moves on. P1 gets
// it at once; P2's copy is held for the round's delay (plan §4).
func (r *Room) broadcast(msg any) {
	b := mustJSON(msg)
	holds := [2]time.Duration{0, time.Duration(r.activeDelay) * time.Millisecond}
	for i, s := range r.seats {
		if s != nil {
			s.Send(b, holds[i])
		}
	}
}

func (r *Room) tanks() []proto.Tank {
	out := make([]proto.Tank, 0, len(r.world.Tanks))
	for _, t := range r.world.Tanks {
		out = append(out, proto.Tank{ID: t.ID, X: proto.R2(t.X), Y: proto.R2(t.Y),
			Heading: proto.R3(t.Heading), Alive: t.Alive})
	}
	return out
}

func (r *Room) shells() []proto.Shell {
	out := make([]proto.Shell, 0, len(r.world.Shells))
	for _, s := range r.world.Shells {
		out = append(out, proto.Shell{ID: s.ID, X: proto.R2(s.X), Y: proto.R2(s.Y),
			VX: proto.R2(s.VX), VY: proto.R2(s.VY), Owner: s.Owner})
	}
	return out
}

// mustJSON marshals server-built messages, which cannot fail to encode.
func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

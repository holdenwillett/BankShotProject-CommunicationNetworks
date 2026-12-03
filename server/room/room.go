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
	// FirstTo is the first nextFirstTo, one of AllowedFirstTo; 0 means
	// DefaultFirstTo.
	FirstTo int
	// Evidence plays every map with no props and no power-ups, so the
	// 0/100/200 ms evidence rounds share one identical layout (Process Log A15).
	Evidence bool
}

// Seat IDs. Index 0 of Room.seats is always P1, the host.
var seatIDs = [2]string{"P1", "P2"}

const roomFullMessage = "The room is full: two players are already playing."

// AllowedDelays are the P2 hold settings the host may choose, in ms.
var AllowedDelays = []int{0, 100, 200}

// AllowedFirstTo are the match lengths the host can pick: first to this many
// round wins. DefaultFirstTo is used until the host picks.
var AllowedFirstTo = []int{1, 3, 5}

const DefaultFirstTo = 3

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

	// Per match: first to match.FirstTo round wins. The delay, map choice and
	// match length are locked while inMatch; the host changes them while
	// waiting for an opponent or after a match is decided.
	nextFirstTo int         // host's selection for the next match
	inMatch     bool        // from a match's first round until it is decided
	match       proto.Match // the current (or just decided) match

	// Per round.
	phase       string // proto.RoomWaiting / RoomPlaying / RoomFinished
	nextDelay   int    // host's selection for the next match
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
	case cfg.FirstTo != 0 && !slices.Contains(AllowedFirstTo, cfg.FirstTo):
		return nil, fmt.Errorf("room: FirstTo %d is not one of %v", cfg.FirstTo, AllowedFirstTo)
	}
	if cfg.FirstTo == 0 {
		cfg.FirstTo = DefaultFirstTo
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
	r := &Room{cfg: cfg, log: log, dt: 1 / float64(cfg.TickRate), nextMap: cfg.DefaultMap, nextFirstTo: cfg.FirstTo}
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
	r.inMatch = false
	r.match = proto.Match{}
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
		RunID: r.runID, Room: r.phase, NextDelay: r.nextDelay, NextMap: r.nextMap, NextFirstTo: r.nextFirstTo}), 0)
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
		PlayerID: seatIDs[i], Host: i == 0, RunID: r.runID, NextMap: r.nextMap, NextFirstTo: r.nextFirstTo,
		Message: message}), 0)
}

// validMapChoice reports whether id is a map in pool or proto.MapRandom.
func validMapChoice(pool *maps.Pool, id string) bool {
	if id == proto.MapRandom {
		return true
	}
	_, ok := pool.ByID(id)
	return ok
}

// setMap changes the next match's map choice, like setDelay: only the host,
// only between matches, only a map in the pool or "random". A "random" choice
// still picks a new map every round of the match.
func (r *Room) setMap(seat int, mapID string) {
	var why string
	switch {
	case r.cfg.Maps == nil:
		why = "No maps are loaded on this server."
	case seat != 0:
		why = "Only the host can change the map."
	case r.inMatch:
		why = "The map can only change between matches."
	case !validMapChoice(r.cfg.Maps, mapID):
		why = fmt.Sprintf("%q is not a map on this server.", mapID)
	default:
		r.nextMap = mapID
		r.cfg.Logf("run %s: next map set to %s", r.runID, mapID)
	}
	if why != "" {
		r.cfg.Logf("run %s: setMap %q from %s refused: %s", r.runID, mapID, seatIDs[seat], why)
	}
	r.answerSetting(seat, why)
}

// setDelay changes the next match's P2 delay. Only the host may, only between
// matches, and only to an offered value.
func (r *Room) setDelay(seat int, delayMs int) {
	var why string
	switch {
	case seat != 0:
		why = "Only the host can change the delay."
	case r.inMatch:
		why = "The delay can only change between matches."
	case !slices.Contains(AllowedDelays, delayMs):
		why = fmt.Sprintf("%d ms is not one of the offered delays.", delayMs)
	default:
		r.nextDelay = delayMs
		r.cfg.Logf("run %s: next P2 delay set to %d ms", r.runID, delayMs)
	}
	if why != "" {
		r.cfg.Logf("run %s: setDelay %d from %s refused: %s", r.runID, delayMs, seatIDs[seat], why)
	}
	r.answerSetting(seat, why)
}

// setFirstTo changes the next match's length (first to n round wins). Only
// the host may, only between matches, and only to an offered value.
func (r *Room) setFirstTo(seat int, n int) {
	var why string
	switch {
	case seat != 0:
		why = "Only the host can change the match length."
	case r.inMatch:
		why = "The match length can only change between matches."
	case !slices.Contains(AllowedFirstTo, n):
		why = fmt.Sprintf("First to %d is not one of the offered match lengths.", n)
	default:
		r.nextFirstTo = n
		r.cfg.Logf("run %s: next match first to %d", r.runID, n)
	}
	if why != "" {
		r.cfg.Logf("run %s: setFirstTo %d from %s refused: %s", r.runID, n, seatIDs[seat], why)
	}
	r.answerSetting(seat, why)
}

// answerSetting replies to a host setting change. An accepted change (why is
// "") is echoed to both players; a refused one is answered to the sender only,
// with the unchanged values and why, so its selector snaps back.
func (r *Room) answerSetting(seat int, why string) {
	if why != "" {
		r.sendLobby(seat, why)
		return
	}
	for i, s := range r.seats {
		if s != nil {
			r.sendLobby(i, "")
		}
	}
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
	case proto.TypeUse:
		if r.inCurrentRound(in) {
			r.world.Use(id)
		}
	case proto.TypeRestart:
		r.restart(i, in)
	case proto.TypeSetDelay:
		r.setDelay(i, in.DelayMs)
	case proto.TypeSetMap:
		r.setMap(i, in.MapID)
	case proto.TypeSetFirstTo:
		r.setFirstTo(i, in.FirstTo)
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
// round finished: the match's next round, or the first round of a new match
// once the last one is decided. Only a new match takes the restart's delay;
// mid-match the match's delay stays. Anything else (guest, wrong round, a
// second click, a delay that is not offered, a missing opponent) is ignored.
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
		if !r.inMatch {
			r.nextDelay = in.DelayMs
		}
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
	// Effects (pickups, explosions, cages...) go out from the tick they happen,
	// like bounces, but they are not logged or confirmed.
	for _, e := range ev.Effects {
		r.broadcast(proto.FX{Type: proto.TypeFX, Common: r.common(), Kind: e.Kind,
			X: proto.R2(e.X), Y: proto.R2(e.Y), R: proto.R2(e.R), Owner: e.Owner, Target: e.Target, Power: e.Power, Hearts: e.Hearts, Dur: e.Dur, Points: roundPoints(e.Points)})
	}
	if ev.Result != nil {
		r.endRound(*ev.Result)
		return
	}
	if r.tick%int64(r.cfg.SnapshotEvery) == 0 {
		r.broadcast(proto.State{Type: proto.TypeState, Common: r.common(), Tanks: r.tanks(), Shells: r.shells(),
			Pickups: r.pickups(), Walls: r.walls(), Mines: r.mines()})
	}
}

// endRound freezes the scene and tells both players the result.
func (r *Room) endRound(res game.Result) {
	r.phase = proto.RoomFinished
	r.scoreRound(res.Winner)
	r.broadcast(proto.End{Type: proto.TypeEnd, Common: r.common(),
		Winner: proto.Opt(res.Winner), Shooter: proto.Opt(res.Shooter), Eliminated: proto.Opt(res.Eliminated),
		Cause: proto.Opt(res.Cause), Match: r.match, Tanks: r.tanks(), Shells: r.shells()})
	if res.Winner == "" {
		r.cfg.Logf("run %s: round %d ended in a draw", r.runID, r.roundID)
		return
	}
	r.cfg.Logf("run %s: round %d won by %s (%s hit by %s)", r.runID, r.roundID, res.Winner, res.Eliminated, res.Shooter)
}

// scoreRound gives the round's winner a point ("" is a draw: nobody scores)
// and decides the match once a player reaches its FirstTo.
func (r *Room) scoreRound(winner string) {
	var wins int
	switch winner {
	case seatIDs[0]:
		r.match.Score.P1++
		wins = r.match.Score.P1
	case seatIDs[1]:
		r.match.Score.P2++
		wins = r.match.Score.P2
	default:
		return
	}
	if wins >= r.match.FirstTo {
		r.match.Winner = proto.Opt(winner)
		r.inMatch = false
		r.cfg.Logf("run %s: match won by %s %d–%d (first to %d)", r.runID, winner,
			r.match.Score.P1, r.match.Score.P2, r.match.FirstTo)
	}
}

// Shutdown finalizes every pending log row.
func (r *Room) Shutdown() { r.log.FinalizeAll() }

func (r *Room) startRound() {
	r.roundID++
	if !r.inMatch {
		r.inMatch = true
		r.match = proto.Match{FirstTo: r.nextFirstTo}
	}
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
		if r.cfg.Evidence {
			// Evidence runs: the map's surface and spawns only.
			def.Obstacles, def.Random, def.PowerUps = nil, nil, 0
		}
		m, err := def.Place(r.cfg.Rand, r.cfg.Game)
		if err != nil {
			r.cfg.Logf("run %s: map %q: %v; playing its fixed props only", r.runID, def.ID, err)
			m = def
			m.Random, m.PowerUps = nil, 0
		}
		layout, info = m.Layout(), mapInfo(m)
		r.activeMap, r.lastMapID = m.ID, m.ID
	}
	r.world = game.NewWorld(r.cfg.Game, layout)
	r.world.Rand = r.cfg.Rand
	if ts := r.cfg.TestShell; ts != nil {
		r.world.AddShell(seatIDs[0], ts.X, ts.Y, ts.VX, ts.VY)
	}
	g := r.cfg.Game
	r.broadcast(proto.Start{Type: proto.TypeStart, Common: r.common(),
		Arena:   proto.Arena{Width: g.Width, Height: g.Height, TankRadius: g.TankRadius, ShellRadius: g.ShellRadius},
		Map:     info,
		Match:   r.match,
		Tanks:   r.tanks(),
		Shells:  r.shells(),
		Pickups: r.pickups(),
		Walls:   r.walls(),
		Mines:   r.mines()})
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
		obs = append(obs, proto.Obstacle{X: o.X, Y: o.Y, Length: o.Length, Width: o.Width, Rotation: o.Rotation,
			Kind: o.Kind})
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
		ammo, reload, boost := r.world.Status(t)
		out = append(out, proto.Tank{ID: t.ID, X: proto.R2(t.X), Y: proto.R2(t.Y),
			Heading: proto.R3(t.Heading), Alive: t.Alive,
			Ammo: ammo, Reload: proto.R2(reload), Power: t.Power, Hearts: t.Hearts, Boost: proto.R2(boost), Frozen: proto.R2(r.world.FrozenLeft(t))})
	}
	return out
}

func (r *Room) shells() []proto.Shell {
	out := make([]proto.Shell, 0, len(r.world.Shells))
	for _, s := range r.world.Shells {
		out = append(out, proto.Shell{ID: s.ID, X: proto.R2(s.X), Y: proto.R2(s.Y),
			VX: proto.R2(s.VX), VY: proto.R2(s.VY), Owner: s.Owner, Missile: s.Missile})
	}
	return out
}

// pickups and walls are never nil, so they are sent as [] when empty.
func (r *Room) pickups() []proto.Pickup {
	out := make([]proto.Pickup, 0, len(r.world.Pickups))
	for _, p := range r.world.Pickups {
		out = append(out, proto.Pickup{ID: p.ID, Kind: p.Kind, X: proto.R2(p.X), Y: proto.R2(p.Y)})
	}
	return out
}

func (r *Room) walls() []proto.Wall {
	ws := r.world.Walls()
	out := make([]proto.Wall, 0, len(ws))
	for _, b := range ws {
		out = append(out, proto.Wall{X: proto.R2(b.X), Y: proto.R2(b.Y), Length: b.Length, Width: b.Width})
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

func (r *Room) mines() []proto.Mine {
	var out []proto.Mine
	for _, m := range r.world.Mines {
		out = append(out, proto.Mine{ID: m.ID, Owner: m.Owner, X: proto.R2(m.X), Y: proto.R2(m.Y),
			Armed: r.world.Time >= m.ArmAt})
	}
	return out
}

func roundPoints(pts [][2]float64) [][2]float64 {
	if len(pts) == 0 {
		return nil
	}
	out := make([][2]float64, len(pts))
	for i, p := range pts {
		out[i] = [2]float64{proto.R2(p[0]), proto.R2(p[1])}
	}
	return out
}

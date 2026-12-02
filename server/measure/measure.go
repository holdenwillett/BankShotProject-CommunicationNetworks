// Package measure records when each browser confirms drawing a bounce cue and
// writes one CSV row per bounce (docs/IMPLEMENTATION_PLAN.md §5).
package measure

import (
	"cmp"
	"slices"
	"strconv"
	"time"
)

// Key identifies one bounce across the video, the network capture and the log.
type Key struct {
	RunID    string
	RoundID  int
	BounceID int
}

// Row is one bounce's timing record. Ack times are measured on the server's
// monotonic clock from process start.
type Row struct {
	Key
	DelayMs      int
	MapID        string // map the round was played on; "" when no map pool is loaded
	P1, P2       time.Duration
	HasP1, HasP2 bool
}

// HeaderV1 is the column order before maps (Dec 1). Old logs still use it.
var HeaderV1 = []string{"run_id", "round_id", "bounce_id", "delay_ms", "p1_ack_ms", "p2_ack_ms", "delta_ms", "status"}

// Header is the CSV column order: HeaderV1 plus the round's map, added at the
// end so the earlier columns keep their positions.
var Header = append(slices.Clone(HeaderV1), "map_id")

// Status is complete, missing_p1, missing_p2 or missing_both.
func (r Row) Status() string {
	switch {
	case r.HasP1 && r.HasP2:
		return "complete"
	case r.HasP2:
		return "missing_p1"
	case r.HasP1:
		return "missing_p2"
	default:
		return "missing_both"
	}
}

// Record formats the row for CSV, leaving unavailable times blank.
func (r Row) Record() []string {
	p1, p2, delta := "", "", ""
	if r.HasP1 {
		p1 = millis(r.P1)
	}
	if r.HasP2 {
		p2 = millis(r.P2)
	}
	if r.HasP1 && r.HasP2 {
		delta = millis(r.P2 - r.P1) // positive: P2's reply arrived later
	}
	return []string{r.RunID, strconv.Itoa(r.RoundID), strconv.Itoa(r.BounceID), strconv.Itoa(r.DelayMs),
		p1, p2, delta, r.Status(), r.MapID}
}

// millis formats d in milliseconds with three decimal places. The full
// nanosecond value is kept until this point.
func millis(d time.Duration) string {
	return strconv.FormatFloat(float64(d)/float64(time.Millisecond), 'f', 3, 64)
}

// Sink receives finished rows.
type Sink interface{ Write(Row) }

// Log tracks pending rows. It is not safe for concurrent use: only the room
// goroutine calls it.
type Log struct {
	pending map[Key]*pendingRow
	sink    Sink
}

type pendingRow struct {
	Row
	openedAt time.Duration
}

// NewLog returns a Log that hands finished rows to sink.
func NewLog(sink Sink) *Log {
	return &Log{pending: make(map[Key]*pendingRow), sink: sink}
}

// Open creates the pending row for a bounce the simulation generated at time
// at, latching the P2 delay and the map in force.
func (l *Log) Open(k Key, delayMs int, mapID string, at time.Duration) {
	if _, ok := l.pending[k]; ok {
		return
	}
	l.pending[k] = &pendingRow{Row: Row{Key: k, DelayMs: delayMs, MapID: mapID}, openedAt: at}
}

// Expire writes every pending row opened at least maxAge before now, as it
// stands (the plan's confirmation timeout).
func (l *Log) Expire(now, maxAge time.Duration) {
	l.finalize(func(r *pendingRow) bool { return now-r.openedAt >= maxAge })
}

// Ack fills player's slot if it is empty. It reports whether the
// confirmation was recorded; unknown keys, unknown players and duplicates are
// ignored. A row is written as soon as both slots are filled.
func (l *Log) Ack(k Key, player string, at time.Duration) bool {
	r, ok := l.pending[k]
	if !ok {
		return false
	}
	switch {
	case player == "P1" && !r.HasP1:
		r.P1, r.HasP1 = at, true
	case player == "P2" && !r.HasP2:
		r.P2, r.HasP2 = at, true
	default:
		return false
	}
	if r.HasP1 && r.HasP2 {
		delete(l.pending, k)
		l.sink.Write(r.Row)
	}
	return true
}

// FinalizeRun writes every pending row of runID as it stands (pairing teardown).
func (l *Log) FinalizeRun(runID string) {
	l.finalize(func(r *pendingRow) bool { return r.RunID == runID })
}

// FinalizeAll writes every pending row (orderly shutdown).
func (l *Log) FinalizeAll() {
	l.finalize(func(*pendingRow) bool { return true })
}

// finalize writes the matching pending rows in run, round, bounce order so the
// CSV reads in event order.
func (l *Log) finalize(match func(*pendingRow) bool) {
	var rows []*pendingRow
	for k, r := range l.pending {
		if match(r) {
			rows = append(rows, r)
			delete(l.pending, k)
		}
	}
	slices.SortFunc(rows, func(a, b *pendingRow) int {
		return cmp.Or(cmp.Compare(a.RunID, b.RunID), cmp.Compare(a.RoundID, b.RoundID),
			cmp.Compare(a.BounceID, b.BounceID))
	})
	for _, r := range rows {
		l.sink.Write(r.Row)
	}
}

// Pending is the number of rows still waiting for a confirmation.
func (l *Log) Pending() int { return len(l.pending) }

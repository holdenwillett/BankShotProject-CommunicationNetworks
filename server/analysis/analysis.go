// Package analysis summarizes the server's CSV logs for the report's results
// table (docs/IMPLEMENTATION_PLAN.md §7): per P2 delay, how many bounces were
// confirmed by both players and the median and range of the ACK gap; and, from
// -debug delivery logs, how long the hold queue really held each message.
package analysis

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"bankshot/server/delivery"
	"bankshot/server/measure"
)

// Stats describes a set of millisecond values. N is 0 for an empty set.
type Stats struct {
	N                int
	Min, Median, Max float64
}

// Describe computes Stats; the median of an even count is the mean of the two
// middle values. vals is not modified.
func Describe(vals []float64) Stats {
	if len(vals) == 0 {
		return Stats{}
	}
	s := slices.Clone(vals)
	slices.Sort(s)
	n := len(s)
	med := s[n/2]
	if n%2 == 0 {
		med = (s[n/2-1] + s[n/2]) / 2
	}
	return Stats{N: n, Min: s[0], Median: med, Max: s[n-1]}
}

// DelayRow is one row of the §7 table.
type DelayRow struct {
	DelayMs   int
	Attempted int   // timing rows at this delay, any status
	Complete  int   // rows confirmed by both players
	Gap       Stats // delta_ms over the complete rows
}

// HoldRow is the queue's actual hold for messages that asked for HoldMs.
type HoldRow struct {
	HoldMs float64
	Actual Stats
}

type bounce struct {
	delayMs  int
	complete bool
	deltaMs  float64
}

// Filter limits a report. Empty fields keep everything.
type Filter struct {
	RunID string // only this experiment run
	MapID string // only timing rows from this map; logs from before maps have none
}

// Report accumulates CSV files. Use NewReport.
type Report struct {
	filter  Filter
	bounces map[measure.Key]bounce
	holds   map[float64][]float64 // requested hold → actual holds
}

// NewReport returns an empty report keeping only rows that match f.
func NewReport(f Filter) *Report {
	return &Report{filter: f, bounces: map[measure.Key]bounce{}, holds: map[float64][]float64{}}
}

// Add reads one CSV, recognizing a timing or delivery log by its header.
// Timing rows already seen (same run, round and bounce) are skipped.
func (r *Report) Add(name string, rd io.Reader) error {
	cr := csv.NewReader(rd)
	header, err := cr.Read()
	switch {
	case errors.Is(err, io.EOF):
		return fmt.Errorf("%s: empty file", name)
	case err != nil:
		return fmt.Errorf("%s: %w", name, err)
	case slices.Equal(header, measure.Header):
		err = r.each(cr, r.addTiming)
	case slices.Equal(header, measure.HeaderV1): // before maps: no map_id column
		err = r.each(cr, r.addTiming)
	case slices.Equal(header, delivery.DebugHeader):
		err = r.each(cr, r.addDelivery)
	default:
		return fmt.Errorf("%s: not a bankshot timing or delivery log (header %q)", name, strings.Join(header, ","))
	}
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// each calls add for every record, prefixing errors with the line number.
func (r *Report) each(cr *csv.Reader, add func([]string) error) error {
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err // csv.ParseError already names the line
		}
		if err := add(rec); err != nil {
			line, _ := cr.FieldPos(0)
			return fmt.Errorf("line %d: %w", line, err)
		}
	}
}

// addTiming takes one row in measure.Header or measure.HeaderV1 order.
func (r *Report) addTiming(rec []string) error {
	mapID := ""
	if len(rec) > 8 {
		mapID = rec[8]
	}
	if (r.filter.RunID != "" && rec[0] != r.filter.RunID) || (r.filter.MapID != "" && mapID != r.filter.MapID) {
		return nil
	}
	var p parser
	k := measure.Key{RunID: rec[0], RoundID: p.int("round_id", rec[1]), BounceID: p.int("bounce_id", rec[2])}
	b := bounce{delayMs: p.int("delay_ms", rec[3]), complete: rec[7] == "complete"}
	if b.complete {
		b.deltaMs = p.float("delta_ms", rec[6])
	}
	if p.err != nil {
		return p.err
	}
	if _, seen := r.bounces[k]; !seen {
		r.bounces[k] = b
	}
	return nil
}

// addDelivery takes one row in delivery.DebugHeader order.
func (r *Report) addDelivery(rec []string) error {
	if r.filter.RunID != "" && rec[2] != r.filter.RunID {
		return nil
	}
	var p parser
	hold, actual := p.float("hold_ms", rec[5]), p.float("actual_hold_ms", rec[9])
	if p.err != nil {
		return p.err
	}
	r.holds[hold] = append(r.holds[hold], actual)
	return nil
}

// parser keeps the first conversion error so a row can be parsed in one go.
type parser struct{ err error }

func (p *parser) int(col, s string) int {
	v, err := strconv.Atoi(s)
	if err != nil && p.err == nil {
		p.err = fmt.Errorf("%s: %q is not a whole number", col, s)
	}
	return v
}

func (p *parser) float(col, s string) float64 {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil && p.err == nil {
		p.err = fmt.Errorf("%s: %q is not a number", col, s)
	}
	return v
}

// Timing returns one row per delay, in increasing delay order.
func (r *Report) Timing() []DelayRow {
	rows := map[int]*DelayRow{}
	gaps := map[int][]float64{}
	for _, b := range r.bounces {
		row := rows[b.delayMs]
		if row == nil {
			row = &DelayRow{DelayMs: b.delayMs}
			rows[b.delayMs] = row
		}
		row.Attempted++
		if b.complete {
			row.Complete++
			gaps[b.delayMs] = append(gaps[b.delayMs], b.deltaMs)
		}
	}
	var out []DelayRow
	for _, d := range slices.Sorted(maps.Keys(rows)) {
		row := *rows[d]
		row.Gap = Describe(gaps[d])
		out = append(out, row)
	}
	return out
}

// Holds returns one row per requested hold, in increasing order.
func (r *Report) Holds() []HoldRow {
	var out []HoldRow
	for _, h := range slices.Sorted(maps.Keys(r.holds)) {
		out = append(out, HoldRow{HoldMs: h, Actual: Describe(r.holds[h])})
	}
	return out
}

// WriteMarkdown prints the tables for the report.
func (r *Report) WriteMarkdown(w io.Writer) error {
	var b strings.Builder
	b.WriteString("## ACK gap by P2 delay\n\n")
	timing := r.Timing()
	if len(timing) == 0 {
		b.WriteString("No timing rows.\n")
	} else {
		b.WriteString("| P2 delay | Complete / attempted | Median ACK gap (range), ms | Median − 0 ms median, ms |\n")
		b.WriteString("|---|---|---|---|\n")
		baseline, hasBaseline := 0.0, false
		if timing[0].DelayMs == 0 && timing[0].Gap.N > 0 {
			baseline, hasBaseline = timing[0].Gap.Median, true
		}
		for _, row := range timing {
			gap, diff := "—", "—"
			if row.Gap.N > 0 {
				gap = fmt.Sprintf("%.1f (%.1f to %.1f)", row.Gap.Median, row.Gap.Min, row.Gap.Max)
				if hasBaseline {
					diff = fmt.Sprintf("%.1f", row.Gap.Median-baseline)
				}
			}
			fmt.Fprintf(&b, "| %d ms | %d / %d | %s | %s |\n", row.DelayMs, row.Complete, row.Attempted, gap, diff)
		}
	}
	if holds := r.Holds(); len(holds) > 0 {
		b.WriteString("\n## Queue hold (from -debug delivery logs)\n\n")
		b.WriteString("| Requested hold, ms | Messages | Actual hold median (range), ms |\n")
		b.WriteString("|---|---|---|\n")
		for _, h := range holds {
			fmt.Fprintf(&b, "| %g | %d | %.3f (%.3f to %.3f) |\n",
				h.HoldMs, h.Actual.N, h.Actual.Median, h.Actual.Min, h.Actual.Max)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

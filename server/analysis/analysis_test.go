package analysis

import (
	"reflect"
	"strings"
	"testing"
)

const timingHeader = "run_id,round_id,bounce_id,delay_ms,p1_ack_ms,p2_ack_ms,delta_ms,status\n"

// run-a: 0 ms (gaps 2, -1, 3 and one missing) and 100 ms (gaps 101, 99, 103, 100).
const timingA = timingHeader +
	"run-a,1,1,0,10.000,12.000,2.000,complete\n" +
	"run-a,1,2,0,20.000,19.000,-1.000,complete\n" +
	"run-a,1,3,0,30.000,,,missing_p2\n" +
	"run-a,1,4,0,40.000,43.000,3.000,complete\n" +
	"run-a,2,5,100,50.000,151.000,101.000,complete\n" +
	"run-a,2,6,100,60.000,159.000,99.000,complete\n" +
	"run-a,2,7,100,70.000,173.000,103.000,complete\n" +
	"run-a,2,8,100,80.000,180.000,100.000,complete\n"

// run-b: 200 ms (one gap of 205.5 and one missing both).
const timingB = timingHeader +
	"run-b,1,1,200,10.000,215.500,205.500,complete\n" +
	"run-b,1,2,200,,,,missing_both\n"

const deliveryHeader = "remote_addr,type,run_id,round_id,seq,hold_ms,enqueued_ms,released_ms,written_ms,actual_hold_ms\n"

const deliveryA = deliveryHeader +
	"192.168.50.107:1,welcome,run-a,,,0.000,1.000,1.010,1.100,0.010\n" +
	"192.168.50.107:1,start,run-a,1,1,0.000,2.000,2.020,2.100,0.020\n" +
	"192.168.50.107:2,start,run-a,1,1,100.000,2.000,102.002,102.100,100.002\n" +
	"192.168.50.107:2,state,run-a,1,2,100.000,3.000,103.070,103.100,100.070\n" +
	"192.168.50.107:2,bounce,run-b,1,3,100.000,4.000,105.984,106.000,101.984\n"

func report(t *testing.T, runID string, files ...string) *Report {
	t.Helper()
	r := NewReport(Filter{RunID: runID})
	for i, f := range files {
		if err := r.Add(string(rune('a'+i))+".csv", strings.NewReader(f)); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func TestDescribe(t *testing.T) {
	tests := []struct {
		name string
		in   []float64
		want Stats
	}{
		{"empty", nil, Stats{}},
		{"one", []float64{5}, Stats{N: 1, Min: 5, Median: 5, Max: 5}},
		{"odd, unsorted, negative", []float64{3, -1, 2}, Stats{N: 3, Min: -1, Median: 2, Max: 3}},
		{"even uses the middle mean", []float64{101, 99, 103, 100}, Stats{N: 4, Min: 99, Median: 100.5, Max: 103}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := append([]float64(nil), tt.in...)
			if got := Describe(in); got != tt.want {
				t.Errorf("Describe(%v) = %+v, want %+v", tt.in, got, tt.want)
			}
			if !reflect.DeepEqual(in, append([]float64(nil), tt.in...)) {
				t.Error("Describe reordered its input")
			}
		})
	}
}

func TestTimingRowsPerDelay(t *testing.T) {
	tests := []struct {
		name  string
		runID string
		files []string
		want  []DelayRow
	}{
		{
			name:  "all runs",
			files: []string{timingA, timingB},
			want: []DelayRow{
				{DelayMs: 0, Attempted: 4, Complete: 3, Gap: Stats{N: 3, Min: -1, Median: 2, Max: 3}},
				{DelayMs: 100, Attempted: 4, Complete: 4, Gap: Stats{N: 4, Min: 99, Median: 100.5, Max: 103}},
				{DelayMs: 200, Attempted: 2, Complete: 1, Gap: Stats{N: 1, Min: 205.5, Median: 205.5, Max: 205.5}},
			},
		},
		{
			name:  "the same file twice counts once",
			files: []string{timingB, timingB},
			want: []DelayRow{
				{DelayMs: 200, Attempted: 2, Complete: 1, Gap: Stats{N: 1, Min: 205.5, Median: 205.5, Max: 205.5}},
			},
		},
		{
			name:  "one run only",
			runID: "run-b",
			files: []string{timingA, timingB},
			want: []DelayRow{
				{DelayMs: 200, Attempted: 2, Complete: 1, Gap: Stats{N: 1, Min: 205.5, Median: 205.5, Max: 205.5}},
			},
		},
		{
			name:  "delivery logs do not add timing rows",
			files: []string{deliveryA},
			want:  nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := report(t, tt.runID, tt.files...).Timing(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Timing() =\n%+v\nwant\n%+v", got, tt.want)
			}
		})
	}
}

func TestHoldRows(t *testing.T) {
	got := report(t, "", deliveryA, timingA).Holds()
	want := []HoldRow{
		{HoldMs: 0, Actual: Stats{N: 2, Min: 0.01, Median: 0.015, Max: 0.02}},
		{HoldMs: 100, Actual: Stats{N: 3, Min: 100.002, Median: 100.07, Max: 101.984}},
	}
	if len(got) != len(want) {
		t.Fatalf("Holds() = %+v", got)
	}
	for i := range got {
		g, w := got[i], want[i]
		if g.HoldMs != w.HoldMs || g.Actual.N != w.Actual.N || !near(g.Actual.Min, w.Actual.Min) ||
			!near(g.Actual.Median, w.Actual.Median) || !near(g.Actual.Max, w.Actual.Max) {
			t.Errorf("row %d = %+v, want %+v", i, g, w)
		}
	}
	if got := report(t, "run-b", deliveryA).Holds(); len(got) != 1 || got[0].Actual.N != 1 {
		t.Errorf("run-b holds = %+v, want only the run-b message", got)
	}
}

func near(a, b float64) bool { return a-b < 1e-9 && b-a < 1e-9 }

func TestAddRejectsBadInput(t *testing.T) {
	tests := []struct {
		name, in, wantErr string
	}{
		{"empty file", "", "empty"},
		{"unknown header", "a,b,c\n1,2,3\n", "not a bankshot timing or delivery log"},
		{"bad number", timingHeader + "run-a,1,1,zero,1,2,1,complete\n", "line 2"},
		{"short row", timingHeader + "run-a,1,1\n", "line 2"},
		{"bad hold", deliveryHeader + "x,start,run-a,1,1,abc,1,1,1,0\n", "line 2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := NewReport(Filter{}).Add("bad.csv", strings.NewReader(tt.in))
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) || !strings.Contains(err.Error(), "bad.csv") {
				t.Errorf("Add() error = %v, want one naming bad.csv and containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestWriteMarkdown(t *testing.T) {
	var b strings.Builder
	if err := report(t, "", timingA, timingB, deliveryA).WriteMarkdown(&b); err != nil {
		t.Fatal(err)
	}
	want := `## ACK gap by P2 delay

| P2 delay | Complete / attempted | Median ACK gap (range), ms | Median − 0 ms median, ms |
|---|---|---|---|
| 0 ms | 3 / 4 | 2.0 (-1.0 to 3.0) | 0.0 |
| 100 ms | 4 / 4 | 100.5 (99.0 to 103.0) | 98.5 |
| 200 ms | 1 / 2 | 205.5 (205.5 to 205.5) | 203.5 |

## Queue hold (from -debug delivery logs)

| Requested hold, ms | Messages | Actual hold median (range), ms |
|---|---|---|
| 0 | 2 | 0.015 (0.010 to 0.020) |
| 100 | 3 | 100.070 (100.002 to 101.984) |
`
	if b.String() != want {
		t.Errorf("got\n%s\nwant\n%s", b.String(), want)
	}
}

func TestWriteMarkdownWithoutBaselineOrData(t *testing.T) {
	var b strings.Builder
	noBaseline := timingHeader + "run-c,1,1,100,1,,,missing_p2\n"
	if err := report(t, "", noBaseline).WriteMarkdown(&b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "| 100 ms | 0 / 1 | — | — |") {
		t.Errorf("got\n%s", b.String())
	}
	if strings.Contains(b.String(), "Queue hold") {
		t.Error("printed a queue table without delivery logs")
	}

	b.Reset()
	if err := NewReport(Filter{}).WriteMarkdown(&b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "No timing rows") {
		t.Errorf("empty report printed\n%s", b.String())
	}
}

// Logs written since maps (Dec 2) have a map_id column at the end.
const timingV2Header = "run_id,round_id,bounce_id,delay_ms,p1_ack_ms,p2_ack_ms,delta_ms,status,map_id\n"

const timingV2 = timingV2Header +
	"run-m,1,1,0,10.000,11.000,1.000,complete,open-table\n" +
	"run-m,1,2,0,20.000,23.000,3.000,complete,open-table\n" +
	"run-m,2,3,100,30.000,131.000,101.000,complete,center-block\n" +
	"run-m,2,4,100,40.000,,,missing_p2,center-block\n"

func TestTimingFilesWithAndWithoutMaps(t *testing.T) {
	tests := []struct {
		name   string
		filter Filter
		files  []string
		want   []DelayRow
	}{
		{
			name:  "new-format file alone",
			files: []string{timingV2},
			want: []DelayRow{
				{DelayMs: 0, Attempted: 2, Complete: 2, Gap: Stats{N: 2, Min: 1, Median: 2, Max: 3}},
				{DelayMs: 100, Attempted: 2, Complete: 1, Gap: Stats{N: 1, Min: 101, Median: 101, Max: 101}},
			},
		},
		{
			name:  "old and new formats together",
			files: []string{timingB, timingV2},
			want: []DelayRow{
				{DelayMs: 0, Attempted: 2, Complete: 2, Gap: Stats{N: 2, Min: 1, Median: 2, Max: 3}},
				{DelayMs: 100, Attempted: 2, Complete: 1, Gap: Stats{N: 1, Min: 101, Median: 101, Max: 101}},
				{DelayMs: 200, Attempted: 2, Complete: 1, Gap: Stats{N: 1, Min: 205.5, Median: 205.5, Max: 205.5}},
			},
		},
		{
			name:   "one map only; old files have no map and drop out",
			filter: Filter{MapID: "open-table"},
			files:  []string{timingA, timingV2},
			want: []DelayRow{
				{DelayMs: 0, Attempted: 2, Complete: 2, Gap: Stats{N: 2, Min: 1, Median: 2, Max: 3}},
			},
		},
		{
			name:   "run and map together",
			filter: Filter{RunID: "run-m", MapID: "center-block"},
			files:  []string{timingV2},
			want: []DelayRow{
				{DelayMs: 100, Attempted: 2, Complete: 1, Gap: Stats{N: 1, Min: 101, Median: 101, Max: 101}},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := NewReport(tt.filter)
			for i, f := range tt.files {
				if err := r.Add(string(rune('a'+i))+".csv", strings.NewReader(f)); err != nil {
					t.Fatal(err)
				}
			}
			if got := r.Timing(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Timing() =\n%+v\nwant\n%+v", got, tt.want)
			}
		})
	}
}

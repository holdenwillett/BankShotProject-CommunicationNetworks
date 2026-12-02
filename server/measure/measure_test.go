package measure

import (
	"reflect"
	"testing"
	"time"
)

type fakeSink struct{ rows []Row }

func (f *fakeSink) Write(r Row) { f.rows = append(f.rows, r) }

func ms(v float64) time.Duration { return time.Duration(v * float64(time.Millisecond)) }

func TestRowRecord(t *testing.T) {
	k := Key{RunID: "run-a", RoundID: 2, BounceID: 7}
	tests := []struct {
		name string
		row  Row
		want []string
	}{
		{"complete, P2 later", Row{Key: k, DelayMs: 100, P1: ms(1000.5), P2: ms(1103.25), HasP1: true, HasP2: true},
			[]string{"run-a", "2", "7", "100", "1000.500", "1103.250", "102.750", "complete", ""}},
		{"complete, negative baseline", Row{Key: k, DelayMs: 0, P1: ms(50.0004), P2: ms(48), HasP1: true, HasP2: true},
			[]string{"run-a", "2", "7", "0", "50.000", "48.000", "-2.000", "complete", ""}},
		{"sub-microsecond precision kept to 3 places", Row{Key: k, P1: 1234567, P2: 2234567, HasP1: true, HasP2: true},
			[]string{"run-a", "2", "7", "0", "1.235", "2.235", "1.000", "complete", ""}},
		{"missing P1", Row{Key: k, DelayMs: 200, P2: ms(10), HasP2: true},
			[]string{"run-a", "2", "7", "200", "", "10.000", "", "missing_p1", ""}},
		{"missing P2", Row{Key: k, DelayMs: 200, P1: ms(10), HasP1: true},
			[]string{"run-a", "2", "7", "200", "10.000", "", "", "missing_p2", ""}},
		{"missing both", Row{Key: k, DelayMs: 0},
			[]string{"run-a", "2", "7", "0", "", "", "", "missing_both", ""}},
		{"map recorded", Row{Key: k, DelayMs: 100, MapID: "center-block", P1: ms(1), P2: ms(101), HasP1: true, HasP2: true},
			[]string{"run-a", "2", "7", "100", "1.000", "101.000", "100.000", "complete", "center-block"}},
		{"ack at time zero still counts", Row{Key: k, HasP1: true, HasP2: true},
			[]string{"run-a", "2", "7", "0", "0.000", "0.000", "0.000", "complete", ""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.row.Record(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Record() = %q, want %q", got, tt.want)
			}
			if got := tt.row.Status(); got != tt.want[7] {
				t.Errorf("Status() = %q, want %q", got, tt.want[7])
			}
		})
	}
	if len(Header) != 9 || Header[8] != "map_id" {
		t.Fatalf("Header = %v, want map_id as the 9th column", Header)
	}
	if !reflect.DeepEqual(HeaderV1, Header[:8]) {
		t.Fatalf("HeaderV1 = %v, want the first 8 columns of Header", HeaderV1)
	}
}

func TestLogCompleteRowWrittenOnSecondAck(t *testing.T) {
	sink := &fakeSink{}
	l := NewLog(sink)
	k := Key{"run-a", 1, 1}
	l.Open(k, 100, "twin-bars", 0)
	if !l.Ack(k, "P2", ms(20)) {
		t.Fatal("first P2 ack not recorded")
	}
	if len(sink.rows) != 0 {
		t.Fatal("row written before both acks")
	}
	if !l.Ack(k, "P1", ms(5)) {
		t.Fatal("P1 ack not recorded")
	}
	want := Row{Key: k, DelayMs: 100, MapID: "twin-bars", P1: ms(5), P2: ms(20), HasP1: true, HasP2: true}
	if len(sink.rows) != 1 || sink.rows[0] != want {
		t.Fatalf("rows = %+v, want [%+v]", sink.rows, want)
	}
	if l.Pending() != 0 {
		t.Fatalf("Pending() = %d after complete row", l.Pending())
	}
}

func TestLogIgnoresBadAcks(t *testing.T) {
	k := Key{"run-a", 1, 1}
	tests := []struct {
		name   string
		key    Key
		player string
	}{
		{"unknown bounce", Key{"run-a", 1, 99}, "P1"},
		{"unknown round", Key{"run-a", 9, 1}, "P1"},
		{"unknown run", Key{"run-b", 1, 1}, "P1"},
		{"unknown player", k, "P3"},
		{"empty player", k, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sink := &fakeSink{}
			l := NewLog(sink)
			l.Open(k, 0, "", 0)
			if l.Ack(tt.key, tt.player, ms(1)) {
				t.Error("bad ack recorded")
			}
			l.FinalizeAll()
			if len(sink.rows) != 1 || sink.rows[0].HasP1 || sink.rows[0].HasP2 {
				t.Errorf("rows = %+v, want one missing_both row", sink.rows)
			}
		})
	}
}

func TestLogDuplicateAckNeverOverwrites(t *testing.T) {
	sink := &fakeSink{}
	l := NewLog(sink)
	k := Key{"run-a", 1, 1}
	l.Open(k, 0, "", 0)
	l.Ack(k, "P1", ms(5))
	if l.Ack(k, "P1", ms(9)) {
		t.Error("duplicate P1 ack recorded")
	}
	l.Ack(k, "P2", ms(7))
	if l.Ack(k, "P2", ms(8)) {
		t.Error("ack after the row completed was recorded")
	}
	if len(sink.rows) != 1 || sink.rows[0].P1 != ms(5) || sink.rows[0].P2 != ms(7) {
		t.Fatalf("rows = %+v", sink.rows)
	}
}

func TestLogFinalizeRunOnlyThatRunInOrder(t *testing.T) {
	sink := &fakeSink{}
	l := NewLog(sink)
	l.Open(Key{"run-a", 2, 3}, 0, "", 0)
	l.Open(Key{"run-a", 1, 2}, 0, "", 0)
	l.Open(Key{"run-a", 1, 1}, 0, "", 0)
	l.Open(Key{"run-b", 1, 1}, 0, "", 0)
	l.Ack(Key{"run-a", 1, 2}, "P1", ms(3))

	l.FinalizeRun("run-a")
	var got []Key
	for _, r := range sink.rows {
		got = append(got, r.Key)
	}
	want := []Key{{"run-a", 1, 1}, {"run-a", 1, 2}, {"run-a", 2, 3}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("finalized %v, want %v", got, want)
	}
	if sink.rows[1].Status() != "missing_p2" {
		t.Errorf("row 1 status = %s", sink.rows[1].Status())
	}
	if l.Pending() != 1 {
		t.Fatalf("Pending() = %d, want run-b's row left", l.Pending())
	}
	if l.Ack(Key{"run-a", 1, 1}, "P1", ms(1)) {
		t.Error("ack accepted after its row was finalized")
	}
	l.FinalizeAll()
	if len(sink.rows) != 4 || l.Pending() != 0 {
		t.Fatalf("after FinalizeAll rows=%d pending=%d", len(sink.rows), l.Pending())
	}
}

func TestLogOpenTwiceKeepsFirstRow(t *testing.T) {
	sink := &fakeSink{}
	l := NewLog(sink)
	k := Key{"run-a", 1, 1}
	l.Open(k, 0, "", 0)
	l.Ack(k, "P1", ms(1))
	l.Open(k, 200, "", 0)
	l.Ack(k, "P2", ms(2))
	if len(sink.rows) != 1 || sink.rows[0].DelayMs != 0 || !sink.rows[0].HasP1 {
		t.Fatalf("rows = %+v", sink.rows)
	}
}

func TestLogExpireFinalizesOnlyOldRows(t *testing.T) {
	sink := &fakeSink{}
	l := NewLog(sink)
	old, mid, fresh := Key{"run-a", 1, 1}, Key{"run-a", 1, 2}, Key{"run-a", 1, 3}
	l.Open(old, 0, "", 1*time.Second)
	l.Open(mid, 0, "", 2*time.Second)
	l.Open(fresh, 0, "", 4*time.Second)
	l.Ack(old, "P1", 1100*time.Millisecond)

	l.Expire(6*time.Second-time.Nanosecond, 5*time.Second) // old is 1 ns short of 5 s
	if len(sink.rows) != 0 {
		t.Fatalf("expired too early: %+v", sink.rows)
	}
	l.Expire(7*time.Second, 5*time.Second) // old and mid are >= 5 s old
	if len(sink.rows) != 2 || sink.rows[0].Key != old || sink.rows[1].Key != mid {
		t.Fatalf("rows = %+v, want old then mid", sink.rows)
	}
	if sink.rows[0].Status() != "missing_p2" || sink.rows[1].Status() != "missing_both" {
		t.Errorf("statuses = %s, %s", sink.rows[0].Status(), sink.rows[1].Status())
	}
	if l.Ack(old, "P2", 7*time.Second) {
		t.Error("ack accepted after the row timed out")
	}
	if l.Pending() != 1 {
		t.Errorf("Pending() = %d, want the fresh row", l.Pending())
	}
}

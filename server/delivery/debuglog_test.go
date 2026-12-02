package delivery

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDebugLogRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "delivery.csv")
	d, err := NewDebugLog(path)
	if err != nil {
		t.Fatal(err)
	}
	ms := func(v float64) time.Duration { return time.Duration(v * float64(time.Millisecond)) }
	d.Record("192.168.50.107:51234", Sent{
		Data: []byte(`{"type":"bounce","runId":"run-a","roundId":1,"seq":50,"tick":145,"bounceId":1}`),
		Hold: ms(100), Enqueued: ms(3084.1), Released: ms(3184.17), Written: ms(3184.402),
	})
	d.Record("127.0.0.1:40000", Sent{
		Data:     []byte(`{"type":"welcome","playerId":"P1"}`),
		Enqueued: ms(1), Released: ms(1.25), Written: ms(1.5),
	})
	d.Record("127.0.0.1:40000", Sent{Data: []byte(`not json`)})
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join(DebugHeader, ",") + "\n" +
		"192.168.50.107:51234,bounce,run-a,1,50,100.000,3084.100,3184.170,3184.402,100.070\n" +
		"127.0.0.1:40000,welcome,,,,0.000,1.000,1.250,1.500,0.250\n" +
		"127.0.0.1:40000,,,,,0.000,0.000,0.000,0.000,0.000\n"
	if string(b) != want {
		t.Errorf("file =\n%s\nwant\n%s", b, want)
	}
	d.Record("x", Sent{}) // after Close: dropped, no panic
}

func TestDebugLogConcurrentWriters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "delivery.csv")
	d, err := NewDebugLog(path)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				d.Record("a", Sent{Data: []byte(`{"type":"state","seq":1}`)})
			}
		}()
	}
	wg.Wait()
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if n := strings.Count(string(b), "\n"); n != 201 {
		t.Errorf("got %d lines, want header + 200", n)
	}
}

func TestNewDebugLogBadPath(t *testing.T) {
	if _, err := NewDebugLog(filepath.Join(t.TempDir(), "missing", "dir", "x.csv")); err == nil {
		t.Error("NewDebugLog in a missing directory succeeded")
	}
}

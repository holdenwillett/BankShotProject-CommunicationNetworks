package delivery

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync"
	"time"
)

// DebugHeader is the -debug delivery log's column order. actual_hold_ms is
// released − enqueued: how long the queue really held the message, to compare
// with hold_ms (Process Log A5).
var DebugHeader = []string{"remote_addr", "type", "run_id", "round_id", "seq",
	"hold_ms", "enqueued_ms", "released_ms", "written_ms", "actual_hold_ms"}

// DebugLog appends one row per delivered message. It is safe for concurrent
// use by every connection's queue.
type DebugLog struct {
	mu     sync.Mutex
	f      *os.File
	w      *csv.Writer
	closed bool
	err    error
}

// NewDebugLog creates (or truncates) path and writes the header.
func NewDebugLog(path string) (*DebugLog, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, fmt.Errorf("create debug log: %w", err)
	}
	d := &DebugLog{f: f, w: csv.NewWriter(f)}
	if err := d.w.Write(DebugHeader); err != nil {
		f.Close()
		return nil, fmt.Errorf("write debug log header: %w", err)
	}
	return d, nil
}

// Record logs one delivered message to the browser at addr.
func (d *DebugLog) Record(addr string, s Sent) {
	var m struct {
		Type    string `json:"type"`
		RunID   string `json:"runId"`
		RoundID *int   `json:"roundId"`
		Seq     *int64 `json:"seq"`
	}
	_ = json.Unmarshal(s.Data, &m) // best effort: unparsable payloads log blank fields
	row := []string{addr, m.Type, m.RunID, optInt(m.RoundID), optInt(m.Seq),
		millis(s.Hold), millis(s.Enqueued), millis(s.Released), millis(s.Written), millis(s.Released - s.Enqueued)}

	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return
	}
	// Flushed per row so a crash keeps the evidence; ~40 rows/s at most.
	if err := d.w.Write(row); err != nil {
		d.err = errors.Join(d.err, err)
	}
	d.w.Flush()
	if err := d.w.Error(); err != nil {
		d.err = errors.Join(d.err, err)
	}
}

// Close flushes and closes the file and returns any write error seen.
func (d *DebugLog) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return d.err
	}
	d.closed = true
	d.w.Flush()
	return errors.Join(d.err, d.w.Error(), d.f.Close())
}

func optInt[T int | int64](v *T) string {
	if v == nil {
		return ""
	}
	return strconv.FormatInt(int64(*v), 10)
}

func millis(d time.Duration) string {
	return strconv.FormatFloat(float64(d)/float64(time.Millisecond), 'f', 3, 64)
}

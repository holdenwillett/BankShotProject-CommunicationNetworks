package measure

import (
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// CSVWriter appends rows to <dir>/<runId>.csv from a single goroutine, so
// appends are serialized no matter who calls Write.
type CSVWriter struct {
	dir  string
	rows chan Row
	done chan struct{}

	mu     sync.Mutex
	closed bool
	err    error // first write error, reported by Close
}

type runFile struct {
	f *os.File
	w *csv.Writer
}

// Path is the log file for runID.
func Path(dir, runID string) string { return filepath.Join(dir, runID+".csv") }

// NewCSVWriter creates dir if needed and starts the writer goroutine.
func NewCSVWriter(dir string) (*CSVWriter, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create log dir: %w", err)
	}
	w := &CSVWriter{dir: dir, rows: make(chan Row, 1024), done: make(chan struct{})}
	go w.loop()
	return w, nil
}

// Write queues r for appending. Calls after Close are dropped.
func (w *CSVWriter) Write(r Row) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	w.rows <- r
}

// Close writes every queued row, flushes and closes the files, and returns
// the first error seen.
func (w *CSVWriter) Close() error {
	w.mu.Lock()
	if !w.closed {
		w.closed = true
		close(w.rows)
	}
	w.mu.Unlock()
	<-w.done
	return w.err
}

func (w *CSVWriter) loop() {
	defer close(w.done)
	files := map[string]*runFile{}
	var errs []error
	for r := range w.rows {
		rf, ok := files[r.RunID]
		if !ok {
			var err error
			if rf, err = openRunFile(Path(w.dir, r.RunID)); err != nil {
				errs = append(errs, err)
				continue
			}
			files[r.RunID] = rf
		}
		// Flush per row: rows are rare (one per bounce) and a crash should
		// lose as little evidence as possible.
		if err := rf.w.Write(r.Record()); err != nil {
			errs = append(errs, err)
		}
		rf.w.Flush()
		if err := rf.w.Error(); err != nil {
			errs = append(errs, err)
		}
	}
	for _, rf := range files {
		if err := rf.f.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	w.err = errors.Join(errs...)
}

// openRunFile opens path for appending and writes the header if it is new.
func openRunFile(path string) (*runFile, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	rf := &runFile{f: f, w: csv.NewWriter(f)}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("stat %s: %w", path, err)
	}
	if info.Size() == 0 {
		if err := rf.w.Write(Header); err != nil {
			f.Close()
			return nil, err
		}
	}
	return rf, nil
}

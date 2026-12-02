package delivery

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

// harness runs a Queue on the real clock and collects what it writes.
type harness struct {
	q    *Queue
	mu   sync.Mutex
	sent []Sent
	done chan error
}

func newHarness(t *testing.T, write func([]byte) error) *harness {
	t.Helper()
	start := time.Now()
	h := &harness{done: make(chan error, 1)}
	if write == nil {
		write = func([]byte) error { return nil }
	}
	h.q = NewQueue(func() time.Duration { return time.Since(start) }, write, func(s Sent) {
		h.mu.Lock()
		h.sent = append(h.sent, s)
		h.mu.Unlock()
	})
	go func() { h.done <- h.q.Run() }()
	t.Cleanup(h.q.Close)
	return h
}

// finish closes the queue and waits for Run to drain it.
func (h *harness) finish(t *testing.T) []Sent {
	t.Helper()
	h.q.Close()
	select {
	case err := <-h.done:
		if !errors.Is(err, ErrClosed) {
			t.Fatalf("Run() = %v, want ErrClosed", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after Close")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.sent
}

func names(sent []Sent) []string {
	out := make([]string, len(sent))
	for i, s := range sent {
		out[i] = string(s.Data)
	}
	return out
}

func TestQueueOrderAndHolds(t *testing.T) {
	ms := time.Millisecond
	type push struct {
		msg  string
		hold time.Duration
	}
	tests := []struct {
		name   string
		pushes []push
	}{
		{"zero hold is immediate and ordered", []push{{"a", 0}, {"b", 0}, {"c", 0}}},
		{"held gameplay then a lobby with no hold waits behind it",
			[]push{{"end", 60 * ms}, {"lobby", 0}}},
		{"rematch at a shorter delay cannot overtake the old round's end",
			[]push{{"bounce", 80 * ms}, {"end", 80 * ms}, {"start", 0}, {"state", 0}}},
		{"steady stream at one delay", []push{{"s1", 40 * ms}, {"s2", 40 * ms}, {"s3", 40 * ms}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, nil)
			for _, p := range tt.pushes {
				if err := h.q.Push([]byte(p.msg), p.hold); err != nil {
					t.Fatalf("Push(%s) = %v", p.msg, err)
				}
			}
			sent := h.finish(t)
			var want []string
			for _, p := range tt.pushes {
				want = append(want, p.msg)
			}
			if fmt.Sprint(names(sent)) != fmt.Sprint(want) {
				t.Fatalf("order = %v, want %v", names(sent), want)
			}
			var prev time.Duration
			for i, s := range sent {
				if s.Hold != tt.pushes[i].hold {
					t.Errorf("%s: Hold = %v, want %v", s.Data, s.Hold, tt.pushes[i].hold)
				}
				if got := s.Released - s.Enqueued; got < s.Hold {
					t.Errorf("%s released after %v, before its %v hold", s.Data, got, s.Hold)
				}
				if s.Released < prev {
					t.Errorf("%s released at %v, before the previous message (%v)", s.Data, s.Released, prev)
				}
				if s.Written < s.Released {
					t.Errorf("%s written at %v before release at %v", s.Data, s.Written, s.Released)
				}
				prev = s.Released
			}
		})
	}
}

func TestQueueDropPending(t *testing.T) {
	h := newHarness(t, nil)
	for i := 0; i < 3; i++ {
		h.q.Push([]byte("old"), time.Hour)
	}
	if n := h.q.DropPending(); n != 3 {
		t.Errorf("DropPending() = %d, want 3", n)
	}
	h.q.Push([]byte("new"), 0)
	if got := names(h.finish(t)); fmt.Sprint(got) != "[new]" {
		t.Fatalf("written %v, want [new]", got)
	}
}

func TestQueueWriteErrorStopsRun(t *testing.T) {
	boom := errors.New("connection reset")
	h := newHarness(t, func([]byte) error { return boom })
	h.q.Push([]byte("a"), 0)
	select {
	case err := <-h.done:
		if !errors.Is(err, boom) {
			t.Fatalf("Run() = %v, want %v", err, boom)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop on a write error")
	}
	if err := h.q.Push([]byte("b"), 0); !errors.Is(err, ErrBroken) {
		t.Errorf("Push after a write error = %v, want ErrBroken", err)
	}
}

func TestQueueRefusesAfterCloseAndWhenFull(t *testing.T) {
	h := newHarness(t, nil)
	for i := 0; i < MaxPending; i++ {
		if err := h.q.Push([]byte("x"), time.Hour); err != nil {
			t.Fatalf("Push %d = %v before the queue was full", i, err)
		}
	}
	if err := h.q.Push([]byte("one too many"), time.Hour); !errors.Is(err, ErrFull) {
		t.Errorf("Push past MaxPending = %v, want ErrFull", err)
	}
	h.q.DropPending()
	h.finish(t)
	if err := h.q.Push([]byte("late"), 0); !errors.Is(err, ErrClosed) {
		t.Errorf("Push after Close = %v, want ErrClosed", err)
	}
}

func TestQueueIdleRunWaitsForWork(t *testing.T) {
	h := newHarness(t, nil)
	select {
	case err := <-h.done:
		t.Fatalf("Run returned %v with nothing queued", err)
	case <-time.After(20 * time.Millisecond):
	}
	h.q.Push([]byte("later"), 0)
	if got := names(h.finish(t)); fmt.Sprint(got) != "[later]" {
		t.Fatalf("written %v", got)
	}
}

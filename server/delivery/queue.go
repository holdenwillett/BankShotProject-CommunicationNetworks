// Package delivery sends each browser its messages in order, holding a message
// until its due time. The room gives every P2 gameplay message the round's
// delay as its hold and everything else a hold of 0, so one first-in,
// first-out queue implements the plan's P2 delay (§4) and keeps ordering across
// rematches: a message can never overtake one queued before it.
package delivery

import (
	"errors"
	"sync"
	"time"
)

// MaxPending is how many messages may wait in one queue. A browser that stops
// reading reaches it and is disconnected rather than skipped.
const MaxPending = 1024

// ErrClosed is returned by Run when Close was called and the queue drained.
var ErrClosed = errors.New("delivery queue closed")

// Sent describes one delivered message. Times are on the server clock.
type Sent struct {
	Data     []byte
	Hold     time.Duration
	Enqueued time.Duration
	Released time.Duration // the queue handed it to the writer
	Written  time.Duration // the write returned
}

// Queue is one browser's outbound queue. Push, DropPending and Close may be
// called from any goroutine; Run must run on exactly one.
type Queue struct {
	clock  func() time.Duration
	write  func([]byte) error
	onSent func(Sent)
	wake   chan struct{} // capacity 1: "the queue changed"

	mu     sync.Mutex
	items  []item
	closed bool // no more Push; Run returns once drained
	broken bool // a write failed; nothing more will be written
}

type item struct {
	data     []byte
	hold     time.Duration
	enqueued time.Duration
	due      time.Duration
}

// NewQueue returns a queue that writes with write, timestamps with clock, and
// reports each delivered message to onSent (nil: none).
func NewQueue(clock func() time.Duration, write func([]byte) error, onSent func(Sent)) *Queue {
	if onSent == nil {
		onSent = func(Sent) {}
	}
	return &Queue{clock: clock, write: write, onSent: onSent, wake: make(chan struct{}, 1)}
}

// Push queues msg to be written no earlier than hold from now, and after every
// message pushed before it. It reports false when the queue is closed, broken
// or full.
func (q *Queue) Push(msg []byte, hold time.Duration) bool {
	q.mu.Lock()
	if q.closed || q.broken || len(q.items) >= MaxPending {
		q.mu.Unlock()
		return false
	}
	now := q.clock()
	q.items = append(q.items, item{data: msg, hold: hold, enqueued: now, due: now + hold})
	q.mu.Unlock()
	q.signal()
	return true
}

// DropPending discards every message not yet released and returns how many.
func (q *Queue) DropPending() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	n := len(q.items)
	q.items = nil
	return n
}

// Close stops accepting messages. Run returns ErrClosed once everything
// already queued has been written.
func (q *Queue) Close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.signal()
}

func (q *Queue) signal() {
	select {
	case q.wake <- struct{}{}:
	default: // a wake-up is already pending
	}
}

// Run writes messages as they come due, each on its own timer rather than a
// game tick. It returns the first write error, or ErrClosed.
func (q *Queue) Run() error {
	for {
		it, wait, err := q.next()
		switch {
		case err != nil:
			return err
		case wait > 0:
			t := time.NewTimer(wait)
			select {
			case <-t.C:
			case <-q.wake: // something changed; look again
				t.Stop()
			}
			continue
		case it == nil:
			<-q.wake
			continue
		}
		released := q.clock()
		if err := q.write(it.data); err != nil {
			q.mu.Lock()
			q.broken = true
			q.items = nil
			q.mu.Unlock()
			return err
		}
		q.onSent(Sent{Data: it.data, Hold: it.hold, Enqueued: it.enqueued, Released: released, Written: q.clock()})
	}
}

// next pops the head if it is due. Otherwise it returns how long until it is
// due, or nil when the queue is empty, or ErrClosed when it is empty and closed.
func (q *Queue) next() (*item, time.Duration, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items) == 0 {
		if q.closed {
			return nil, 0, ErrClosed
		}
		return nil, 0, nil
	}
	head := q.items[0]
	if wait := head.due - q.clock(); wait > 0 {
		return nil, wait, nil
	}
	q.items[0] = item{} // let the payload be collected
	q.items = q.items[1:]
	return &head, 0, nil
}

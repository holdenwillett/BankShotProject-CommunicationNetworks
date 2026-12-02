package room

import (
	"context"
	"time"
)

// Hub runs a Room on one goroutine: connection events and simulation ticks
// are applied in the order they arrive, so the room needs no locks.
type Hub struct {
	room      *Room
	tickEvery time.Duration
	events    chan func()
	done      chan struct{}
}

// NewHub wraps r. Call Run to start it.
func NewHub(r *Room, tickEvery time.Duration) *Hub {
	return &Hub{room: r, tickEvery: tickEvery, events: make(chan func(), 256), done: make(chan struct{})}
}

// Run applies events and ticks until ctx ends, then finalizes the log.
func (h *Hub) Run(ctx context.Context) {
	defer close(h.done)
	t := time.NewTicker(h.tickEvery)
	defer t.Stop()
	for {
		select {
		case f := <-h.events:
			f()
		case <-t.C:
			h.room.Tick()
		case <-ctx.Done():
			h.drain()
			h.room.Shutdown()
			return
		}
	}
}

// drain applies events that were already queued when shutdown began, so a
// confirmation that arrived just before Ctrl-C still reaches the log.
func (h *Hub) drain() {
	for {
		select {
		case f := <-h.events:
			f()
		default:
			return
		}
	}
}

// Join, Leave and Handle forward to the Room on the hub goroutine. After Run
// has returned they are dropped.
func (h *Hub) Join(c Client)  { h.do(func() { h.room.Join(c) }) }
func (h *Hub) Leave(c Client) { h.do(func() { h.room.Leave(c) }) }
func (h *Hub) Handle(c Client, data []byte, at time.Duration) {
	h.do(func() { h.room.Handle(c, data, at) })
}

func (h *Hub) do(f func()) {
	select {
	case h.events <- f:
	case <-h.done:
	}
}

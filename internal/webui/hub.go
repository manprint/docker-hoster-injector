package webui

import (
	"sync"
)

// hub fans a snapshot out to every connected client.
//
// A monitoring page must never be able to block the agent, so publishing to a
// slow or dead client drops updates rather than waiting. Losing one update is
// harmless because every message is a complete snapshot: the next one is
// self-correcting, and a client that misses several still converges.
type hub struct {
	mu          sync.Mutex
	subscribers map[int]chan Snapshot
	next        int
}

func newHub() *hub {
	return &hub{subscribers: make(map[int]chan Snapshot)}
}

// subscribe returns a channel of snapshots and a function to unsubscribe.
func (h *hub) subscribe() (<-chan Snapshot, func()) {
	// A small buffer absorbs a burst of updates while the client is being
	// served, without letting a slow client grow an unbounded backlog.
	ch := make(chan Snapshot, 4)

	h.mu.Lock()
	id := h.next
	h.next++
	h.subscribers[id] = ch
	h.mu.Unlock()

	var once sync.Once
	return ch, func() {
		once.Do(func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			if c, ok := h.subscribers[id]; ok {
				delete(h.subscribers, id)
				close(c)
			}
		})
	}
}

// publish delivers a snapshot to every subscriber without ever waiting for one.
// A subscriber that is not keeping up loses the oldest update it has queued, so
// that what it reads last is always the current state.
func (h *hub) publish(snap Snapshot) {
	h.mu.Lock()
	defer h.mu.Unlock()

	for _, ch := range h.subscribers {
		select {
		case ch <- snap:
			continue
		default:
		}
		// Full. The lock makes this the only sender, so once an element is taken
		// out (here or by the client) there is room.
		select {
		case <-ch:
		default:
		}
		ch <- snap
	}
}

// count returns the number of connected clients, for the metrics endpoint.
func (h *hub) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subscribers)
}

// closeAll ends every subscription, which is what makes the event stream
// handlers return during a shutdown.
func (h *hub) closeAll() {
	h.mu.Lock()
	defer h.mu.Unlock()

	for id, ch := range h.subscribers {
		delete(h.subscribers, id)
		close(ch)
	}
}

// Package live tells open browser pages that something changed. Messages name a topic only;
// pages then fetch the data through the normal API, where permissions are checked.
package live

import "sync"

type Hub struct {
	mu   sync.Mutex
	subs map[chan string]struct{}
}

func New() *Hub { return &Hub{subs: map[chan string]struct{}{}} }

func (h *Hub) Publish(topic string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subs {
		select {
		case c <- topic:
		default: // a slow page misses a hint, never blocks the app
		}
	}
}

func (h *Hub) Subscribe() (<-chan string, func()) {
	c := make(chan string, 16)
	h.mu.Lock()
	h.subs[c] = struct{}{}
	h.mu.Unlock()
	return c, func() { h.mu.Lock(); delete(h.subs, c); h.mu.Unlock() }
}

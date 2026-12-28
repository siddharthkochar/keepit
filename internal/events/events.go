// Package events passes live changes to each user's open screens.
package events

import (
	"encoding/json"
	"sync"
)

type Event struct {
	Name string
	Data []byte
}

type Hub struct {
	mu   sync.Mutex
	subs map[string]map[chan Event]bool
}

func NewHub() *Hub { return &Hub{subs: map[string]map[chan Event]bool{}} }

// Subscribe returns a channel of one user's events. It is closed if the reader
// falls behind (the client then reconnects and reloads) and on Close.
func (h *Hub) Subscribe(user string) (<-chan Event, func()) {
	ch := make(chan Event, 64)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs[user] == nil {
		h.subs[user] = map[chan Event]bool{}
	}
	h.subs[user][ch] = true
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.drop(user, ch)
	}
}

func (h *Hub) drop(user string, ch chan Event) {
	if h.subs[user][ch] {
		delete(h.subs[user], ch)
		close(ch)
	}
}

func (h *Hub) Publish(user, name string, data any) {
	encoded, err := json.Marshal(data)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs[user] {
		select {
		case ch <- Event{name, encoded}:
		default:
			h.drop(user, ch)
		}
	}
}

// Drop ends one user's subscriptions, after sign out or when the account is turned off.
func (h *Hub) Drop(user string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs[user] {
		h.drop(user, ch)
	}
}

// Close ends every subscription, so that the server can stop.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for user, chans := range h.subs {
		for ch := range chans {
			h.drop(user, ch)
		}
	}
}

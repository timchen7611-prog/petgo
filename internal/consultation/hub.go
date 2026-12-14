package consultation

import (
	"encoding/json"
	"sync"

	"wangmiao/pet-backend/internal/view"
)

type Hub struct {
	mu   sync.Mutex
	subs map[int64]map[*subscriber]struct{}
}

type subscriber struct {
	ch   chan []byte
	once sync.Once
}

func NewHub() *Hub {
	return &Hub{subs: map[int64]map[*subscriber]struct{}{}}
}

func (h *Hub) Subscribe(orderID int64) (*subscriber, func()) {
	sub := &subscriber{ch: make(chan []byte, 8)}
	h.mu.Lock()
	if h.subs[orderID] == nil {
		h.subs[orderID] = map[*subscriber]struct{}{}
	}
	h.subs[orderID][sub] = struct{}{}
	h.mu.Unlock()
	cancel := func() {
		h.mu.Lock()
		if set, ok := h.subs[orderID]; ok {
			delete(set, sub)
			if len(set) == 0 {
				delete(h.subs, orderID)
			}
		}
		h.mu.Unlock()
		sub.close()
	}
	return sub, cancel
}

func (h *Hub) Publish(orderID int64, event string, payload any) {
	body := FormatSSE(event, payload)
	h.mu.Lock()
	defer h.mu.Unlock()
	for sub := range h.subs[orderID] {
		select {
		case sub.ch <- body:
		default:
			delete(h.subs[orderID], sub)
			sub.close()
		}
	}
}

func (h *Hub) PublishMessage(orderID int64, message view.MessageView) {
	h.Publish(orderID, "message", message)
}

func (s *subscriber) close() {
	s.once.Do(func() { close(s.ch) })
}

func (s *subscriber) Events() <-chan []byte { return s.ch }

func FormatSSE(event string, payload any) []byte {
	raw, err := json.Marshal(payload)
	if err != nil {
		raw = []byte(`{}`)
	}
	out := make([]byte, 0, len(event)+len(raw)+16)
	out = append(out, "event:"...)
	out = append(out, event...)
	out = append(out, "\ndata:"...)
	out = append(out, raw...)
	out = append(out, "\n\n"...)
	return out
}

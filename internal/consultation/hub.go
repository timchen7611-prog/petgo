package consultation

import (
	"encoding/json"
	"sync"
	"time"

	"wangmiao/pet-backend/internal/view"
)

// RealtimeEvent 是 WebSocket 下行推送的统一 JSON 信封。
type RealtimeEvent struct {
	Event     string `json:"event"`
	OrderID   int64  `json:"orderId,omitempty"`
	Data      any    `json:"data,omitempty"`
	Timestamp int64  `json:"timestamp"`
}

// Hub 统一管理问诊 SSE 流与 WebSocket 长连接，支持按订单房间和按用户双维度实时广播。
type Hub struct {
	mu           sync.Mutex
	subs         map[int64]map[*subscriber]struct{}
	orderClients map[int64]map[*JSONClient]struct{}
	userClients  map[int64]map[*JSONClient]struct{}
}

type subscriber struct {
	ch   chan []byte
	once sync.Once
}

// JSONClient 表示一条订阅 JSON 实时事件的客户端连接（用于 WebSocket）。
type JSONClient struct {
	ch   chan []byte
	once sync.Once
}

func NewHub() *Hub {
	return &Hub{
		subs:         map[int64]map[*subscriber]struct{}{},
		orderClients: map[int64]map[*JSONClient]struct{}{},
		userClients:  map[int64]map[*JSONClient]struct{}{},
	}
}

// Subscribe 订阅指定问诊订单的 SSE 字节流（保持向后兼容）。
func (h *Hub) Subscribe(orderID int64) (*subscriber, func()) {
	sub := &subscriber{ch: make(chan []byte, 16)}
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

// SubscribeOrderJSON 订阅单个问诊订单的 WebSocket JSON 事件。
func (h *Hub) SubscribeOrderJSON(orderID int64) (*JSONClient, func()) {
	client := &JSONClient{ch: make(chan []byte, 32)}
	h.mu.Lock()
	if h.orderClients[orderID] == nil {
		h.orderClients[orderID] = map[*JSONClient]struct{}{}
	}
	h.orderClients[orderID][client] = struct{}{}
	h.mu.Unlock()
	cancel := func() {
		h.mu.Lock()
		if set, ok := h.orderClients[orderID]; ok {
			delete(set, client)
			if len(set) == 0 {
				delete(h.orderClients, orderID)
			}
		}
		h.mu.Unlock()
		client.close()
	}
	return client, cancel
}

// SubscribeUser 订阅当前登录用户的全局 WebSocket JSON 事件（跨订单接收消息、已读与状态更新）。
func (h *Hub) SubscribeUser(userID int64) (*JSONClient, func()) {
	client := &JSONClient{ch: make(chan []byte, 64)}
	h.mu.Lock()
	if h.userClients[userID] == nil {
		h.userClients[userID] = map[*JSONClient]struct{}{}
	}
	h.userClients[userID][client] = struct{}{}
	h.mu.Unlock()
	cancel := func() {
		h.mu.Lock()
		if set, ok := h.userClients[userID]; ok {
			delete(set, client)
			if len(set) == 0 {
				delete(h.userClients, userID)
			}
		}
		h.mu.Unlock()
		client.close()
	}
	return client, cancel
}

// Publish 仅按订单维度广播事件（同时推给 SSE 和订单级 WebSocket）。
func (h *Hub) Publish(orderID int64, event string, payload any) {
	h.PublishEvent(orderID, nil, event, payload)
}

// PublishEvent 同时向订单房间（SSE + WS）及指定用户连接（WS）广播，同一连接自动去重。
func (h *Hub) PublishEvent(orderID int64, userIDs []int64, event string, payload any) {
	sseBody := FormatSSE(event, payload)
	wsBody := EncodeRealtimeEvent(event, orderID, payload)

	h.mu.Lock()
	defer h.mu.Unlock()

	if orderID > 0 {
		for sub := range h.subs[orderID] {
			select {
			case sub.ch <- sseBody:
			default:
				delete(h.subs[orderID], sub)
				sub.close()
			}
		}
	}

	sent := make(map[*JSONClient]struct{})
	if orderID > 0 {
		for client := range h.orderClients[orderID] {
			sent[client] = struct{}{}
			if !trySendClient(client, wsBody) {
				delete(h.orderClients[orderID], client)
				client.close()
			}
		}
	}
	for _, uid := range userIDs {
		if uid <= 0 {
			continue
		}
		for client := range h.userClients[uid] {
			if _, ok := sent[client]; ok {
				continue
			}
			sent[client] = struct{}{}
			if !trySendClient(client, wsBody) {
				delete(h.userClients[uid], client)
				client.close()
			}
		}
	}
}

func (h *Hub) PublishMessage(orderID int64, message view.MessageView) {
	h.PublishEvent(orderID, nil, "message", message)
}

func (h *Hub) PublishOrderMessage(orderID int64, userIDs []int64, message view.MessageView) {
	h.PublishEvent(orderID, userIDs, "message", message)
}

func (h *Hub) PublishRead(orderID int64, userIDs []int64, receipt view.ReadReceiptView) {
	h.PublishEvent(orderID, userIDs, "read", receipt)
}

func (h *Hub) PublishOrderUpdate(orderID int64, userIDs []int64, update view.OrderStatusEventView) {
	h.PublishEvent(orderID, userIDs, "order_update", update)
}

func (h *Hub) PublishUnreadUpdate(userID int64, summary view.UnreadSummaryView) {
	if userID <= 0 {
		return
	}
	h.PublishEvent(0, []int64{userID}, "unread_update", summary)
}

func (h *Hub) OnlineUsers() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.userClients)
}

func trySendClient(client *JSONClient, body []byte) bool {
	select {
	case client.ch <- body:
		return true
	default:
		return false
	}
}

func (s *subscriber) close() {
	s.once.Do(func() { close(s.ch) })
}

func (s *subscriber) Events() <-chan []byte { return s.ch }

func (c *JSONClient) close() {
	c.once.Do(func() { close(c.ch) })
}

func (c *JSONClient) Events() <-chan []byte { return c.ch }

func EncodeRealtimeEvent(event string, orderID int64, payload any) []byte {
	raw, err := json.Marshal(RealtimeEvent{
		Event:     event,
		OrderID:   orderID,
		Data:      payload,
		Timestamp: time.Now().UnixMilli(),
	})
	if err != nil {
		return []byte(`{"event":"error"}`)
	}
	return raw
}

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

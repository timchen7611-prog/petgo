package httpx

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"wangmiao/pet-backend/internal/auth"
	"wangmiao/pet-backend/internal/biz"
	"wangmiao/pet-backend/internal/consultation"
	"wangmiao/pet-backend/internal/domain"
	"wangmiao/pet-backend/internal/view"
	"wangmiao/pet-backend/internal/ws"
)

const (
	wsReadTimeout   = 75 * time.Second
	wsPingInterval  = 25 * time.Second
)

type wsClientCommand struct {
	Action        string  `json:"action"`
	OrderID       int64   `json:"orderId"`
	Type          string  `json:"type"`
	Content       *string `json:"content"`
	MediaURL      *string `json:"mediaUrl"`
	ClientMsgID   *string `json:"clientMsgId"`
	LastMessageID *int64  `json:"lastMessageId"`
}

// authenticateRequest 同时支持 Authorization: Bearer <token> 与查询参数 ?token=<token>（适配小程序和浏览器 WebSocket）。
func authenticateRequest(c *gin.Context, deps Deps) (auth.Principal, bool) {
	token, ok := Bearer(c.GetHeader("Authorization"))
	if !ok {
		qToken := strings.TrimSpace(c.Query("token"))
		if strings.HasPrefix(strings.ToLower(qToken), "bearer ") {
			qToken = strings.TrimSpace(qToken[7:])
		}
		if qToken != "" {
			token = qToken
			ok = true
		}
	}
	if !ok {
		return auth.Principal{}, false
	}
	claims, err := deps.Tokens.Verify(token, auth.TokenAccess)
	if err != nil {
		return auth.Principal{}, false
	}
	var u domain.User
	if err := deps.DB.Preload("Roles").First(&u, claims.UserID).Error; err != nil || !u.Enabled || !u.HasRole(claims.Role) {
		return auth.Principal{}, false
	}
	return auth.Principal{UserID: u.ID, Username: u.Username, Role: claims.Role}, true
}

func handleGlobalWS(deps Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		principal, ok := authenticateRequest(c, deps)
		if !ok {
			Fail(c, 401, "请先登录")
			return
		}
		conn, err := ws.Upgrade(c.Writer, c.Request)
		if err != nil {
			return
		}
		client, cancel := deps.Consult.Hub.SubscribeUser(principal.UserID)
		serveWSConn(conn, client, cancel, principal, 0, deps)
	}
}

func handleOrderWS(deps Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		principal, ok := authenticateRequest(c, deps)
		if !ok {
			Fail(c, 401, "请先登录")
			return
		}
		orderID, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		if err := deps.Consult.CanSubscribe(principal, orderID); err != nil {
			WriteErr(c, err)
			return
		}
		conn, err := ws.Upgrade(c.Writer, c.Request)
		if err != nil {
			return
		}
		client, cancel := deps.Consult.Hub.SubscribeOrderJSON(orderID)
		serveWSConn(conn, client, cancel, principal, orderID, deps)
	}
}

func serveWSConn(
	conn *ws.Conn,
	client *consultation.JSONClient,
	cancel func(),
	principal auth.Principal,
	boundOrderID int64,
	deps Deps,
) {
	defer cancel()
	defer conn.Close()

	_ = conn.SetReadDeadline(time.Now().Add(wsReadTimeout))
	conn.SetPongHandler(func([]byte) {
		_ = conn.SetReadDeadline(time.Now().Add(wsReadTimeout))
	})

	connectedPayload := gin.H{
		"userId": principal.UserID,
		"role":   principal.Role,
	}
	if boundOrderID > 0 {
		connectedPayload["orderId"] = boundOrderID
	}
	if summary, err := deps.Consult.UnreadSummary(principal); err == nil {
		connectedPayload["totalUnread"] = summary.TotalUnread
		connectedPayload["byOrder"] = summary.ByOrder
	}
	if err := conn.WriteText(consultation.EncodeRealtimeEvent("connected", boundOrderID, connectedPayload)); err != nil {
		return
	}

	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(wsPingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case payload, ok := <-client.Events():
				if !ok {
					return
				}
				if err := conn.WriteText(payload); err != nil {
					_ = conn.Close()
					return
				}
			case <-ticker.C:
				if err := conn.WritePing([]byte("ping")); err != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()

	for {
		op, payload, err := conn.ReadMessage()
		if err != nil {
			close(done)
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(wsReadTimeout))
		if op != ws.OpText || len(payload) == 0 {
			continue
		}
		var cmd wsClientCommand
		if err := json.Unmarshal(payload, &cmd); err != nil {
			_ = conn.WriteText(consultation.EncodeRealtimeEvent("error", boundOrderID, gin.H{"msg": "无效的指令格式"}))
			continue
		}
		targetOrderID := cmd.OrderID
		if targetOrderID <= 0 {
			targetOrderID = boundOrderID
		}
		switch strings.ToLower(strings.TrimSpace(cmd.Action)) {
		case "ping":
			_ = conn.WriteText(consultation.EncodeRealtimeEvent("pong", targetOrderID, gin.H{"ts": time.Now().UnixMilli()}))
		case "send":
			if targetOrderID <= 0 {
				_ = conn.WriteText(consultation.EncodeRealtimeEvent("error", 0, gin.H{"msg": "缺少 orderId"}))
				continue
			}
			_, err := deps.Consult.SendMessage(principal, targetOrderID, view.MessageRequest{
				Type:        cmd.Type,
				Content:     cmd.Content,
				MediaURL:    cmd.MediaURL,
				ClientMsgID: cmd.ClientMsgID,
			})
			if err != nil {
				msg := err.Error()
				if b, ok := biz.As(err); ok {
					msg = b.Msg
				}
				_ = conn.WriteText(consultation.EncodeRealtimeEvent("error", targetOrderID, gin.H{
					"action":      "send",
					"clientMsgId": cmd.ClientMsgID,
					"msg":         msg,
				}))
			}
		case "read":
			if targetOrderID <= 0 {
				continue
			}
			if _, err := deps.Consult.MarkRead(principal, targetOrderID, cmd.LastMessageID); err != nil {
				msg := err.Error()
				if b, ok := biz.As(err); ok {
					msg = b.Msg
				}
				_ = conn.WriteText(consultation.EncodeRealtimeEvent("error", targetOrderID, gin.H{
					"action": "read",
					"msg":    msg,
				}))
			}
		}
	}
}

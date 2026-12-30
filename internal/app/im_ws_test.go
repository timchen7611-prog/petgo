package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"wangmiao/pet-backend/internal/ws"
)

type wsEnvelope struct {
	Event   string          `json:"event"`
	OrderID int64           `json:"orderId"`
	Data    json.RawMessage `json:"data"`
}

func readWSEvent(t *testing.T, conn *ws.Conn, wantEvent string) wsEnvelope {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		_ = conn.SetReadDeadline(deadline)
		_, raw, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("等待 WS 事件 %s 失败: %v", wantEvent, err)
		}
		var ev wsEnvelope
		if err := json.Unmarshal(raw, &ev); err != nil {
			t.Fatalf("解析 WS JSON 失败: %v raw=%s", err, string(raw))
		}
		if ev.Event == wantEvent {
			return ev
		}
	}
}

func TestRealtimeIMWebSocketConversationsAndReadReceipts(t *testing.T) {
	application := newTestApp(t)
	server := httptest.NewServer(application.Engine)
	defer server.Close()

	owner := login(t, application, "owner", "owner123")
	vet := login(t, application, "vet", "vet123")
	petID := get(t, application, "/admin-api/pet/pets", owner).arr(t)[0].(map[string]any)["id"]

	orderID := idOf(createOrder(t, application, owner, petID))
	post(t, application, "/admin-api/consultations/"+orderID+"/pay", owner, nil)
	post(t, application, "/admin-api/veterinarian/orders/"+orderID+"/accept", vet, nil)

	wsBase := "ws" + strings.TrimPrefix(server.URL, "http")

	// 宠物主使用 ?token= 建立全局 IM WebSocket 连接
	ownerWS, _, err := ws.Dial(wsBase+"/admin-api/im/ws?token="+owner, nil)
	if err != nil {
		t.Fatalf("owner WS 连接失败: %v", err)
	}
	defer ownerWS.Close()
	readWSEvent(t, ownerWS, "connected")

	// 兽医使用 Authorization Header 建立全局 IM WebSocket 连接
	vetHeader := http.Header{}
	vetHeader.Set("Authorization", "Bearer "+vet)
	vetWS, _, err := ws.Dial(wsBase+"/admin-api/im/ws", vetHeader)
	if err != nil {
		t.Fatalf("vet WS 连接失败: %v", err)
	}
	defer vetWS.Close()
	readWSEvent(t, vetWS, "connected")

	// 测试应用层 ping -> pong
	if err := ownerWS.WriteJSON(map[string]any{"action": "ping"}); err != nil {
		t.Fatal(err)
	}
	readWSEvent(t, ownerWS, "pong")

	// 宠物主发送语音消息（HTTP）
	audioMsg := post(t, application, "/admin-api/consultations/"+orderID+"/messages", owner, map[string]any{
		"type":     "AUDIO",
		"content":  "8s",
		"mediaUrl": "http://localhost:8080/admin-api/files/voice.mp3",
	}).obj(t)
	if audioMsg["type"] != "AUDIO" {
		t.Fatalf("audio type = %v", audioMsg["type"])
	}

	// 宠物主与兽医均应实时收到 AUDIO 消息推送（含发送端多端同步回显）
	ownerAudioEv := readWSEvent(t, ownerWS, "message")
	var ownerAudioMsg map[string]any
	if err := json.Unmarshal(ownerAudioEv.Data, &ownerAudioMsg); err != nil {
		t.Fatal(err)
	}
	if ownerAudioMsg["type"] != "AUDIO" {
		t.Fatalf("owner WS 收到消息类型异常: %v", ownerAudioMsg)
	}
	vetMsgEv := readWSEvent(t, vetWS, "message")
	var receivedMsg map[string]any
	if err := json.Unmarshal(vetMsgEv.Data, &receivedMsg); err != nil {
		t.Fatal(err)
	}
	if receivedMsg["type"] != "AUDIO" {
		t.Fatalf("WS 收到消息类型异常: %v", receivedMsg)
	}

	// 校验兽医会话列表与未读计数
	vetConvs := get(t, application, "/admin-api/im/conversations", vet).arr(t)
	if len(vetConvs) == 0 {
		t.Fatal("兽医会话列表不应为空")
	}
	firstConv := vetConvs[0].(map[string]any)
	if firstConv["lastMessagePreview"] != "[语音] 8s" {
		t.Fatalf("lastMessagePreview = %v", firstConv["lastMessagePreview"])
	}
	if dec(firstConv["unreadCount"]).IntPart() < 1 {
		t.Fatalf("unreadCount 应 >= 1, 实际 = %v", firstConv["unreadCount"])
	}

	// 兽医通过 WebSocket 发送文字处方消息（不强制 mediaUrl）
	orderIDNum := dec(orderID).IntPart()
	if err := vetWS.WriteJSON(map[string]any{
		"action":      "send",
		"orderId":     orderIDNum,
		"type":        "PRESCRIPTION",
		"content":     "建议禁食6小时，口服宠用益生菌每次半袋。",
		"clientMsgId": "cli-rx-1",
	}); err != nil {
		t.Fatal(err)
	}
	ownerRxEv := readWSEvent(t, ownerWS, "message")
	var rxMsg map[string]any
	if err := json.Unmarshal(ownerRxEv.Data, &rxMsg); err != nil {
		t.Fatal(err)
	}
	if rxMsg["type"] != "PRESCRIPTION" || rxMsg["clientMsgId"] != "cli-rx-1" {
		t.Fatalf("处方消息异常: %v", rxMsg)
	}

	// 宠物主标记已读，兽医实时收到 read 回执，且宠物主未读归零
	post(t, application, "/admin-api/consultations/"+orderID+"/read", owner, map[string]any{})
	readWSEvent(t, vetWS, "read")

	ownerUnread := get(t, application, "/admin-api/im/unread-count", owner).obj(t)
	if dec(ownerUnread["totalUnread"]).IntPart() != 0 {
		t.Fatalf("标记已读后 totalUnread 应为 0, 实际 = %v", ownerUnread["totalUnread"])
	}

	// 校验对方已读水位接口
	vetReadState := get(t, application, "/admin-api/consultations/"+orderID+"/read-state", vet).obj(t)
	if dec(vetReadState["peerLastReadMsgId"]).IntPart() <= 0 {
		t.Fatalf("peerLastReadMsgId 应 > 0, 实际 = %v", vetReadState["peerLastReadMsgId"])
	}

	// 校验增量拉取 ?afterId=
	afterMsgs := get(t, application, "/admin-api/consultations/"+orderID+"/messages?afterId="+idOf(audioMsg["id"]), owner).arr(t)
	if len(afterMsgs) != 1 {
		t.Fatalf("afterId 增量消息应为 1 条, 实际 = %d", len(afterMsgs))
	}
}

package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"wangmiao/pet-backend/internal/domain"
)

func TestAIEmergencyGuardrailAndUrgentHandoffFlow(t *testing.T) {
	application := newTestApp(t)
	owner := login(t, application, "owner", "owner123")
	pets := get(t, application, "/admin-api/pet/pets", owner)
	petID := pets.arr(t)[0].(map[string]any)["id"]

	// 创建会话并附带高危误食首句，验证毫秒级前置拦截短路
	created := post(t, application, "/admin-api/ai/sessions", owner, map[string]any{
		"petId":          petID,
		"mode":           "AUTO",
		"initialMessage": "急！我家猫刚偷吃了桌上的黑巧克力还舔了百合花！",
	}).obj(t)

	session := created["session"].(map[string]any)
	firstReply := created["firstReply"].(map[string]any)
	if firstReply["guardrailHit"] != true {
		t.Fatalf("高危误食必须触发前置安全拦截: %+v", firstReply)
	}
	if session["riskLevel"] != domain.AIRiskCritical || session["stage"] != domain.AIStageEmergencyStop {
		t.Fatalf("会话应标记为高危急症状态: risk=%v stage=%v", session["riskLevel"], session["stage"])
	}
	if firstReply["recommendedOrderType"] != domain.ConsultUrgent {
		t.Fatalf("急症应推荐 URGENT 紧急问诊: %v", firstReply["recommendedOrderType"])
	}

	// 验证审计日志已写入急症拦截记录
	var auditCount int64
	if err := application.DB.Model(&domain.AuditLog{}).Where("action = ?", "AI_EMERGENCY_INTERCEPT").Count(&auditCount).Error; err != nil {
		t.Fatal(err)
	}
	if auditCount < 1 {
		t.Fatalf("应记录 AI_EMERGENCY_INTERCEPT 审计日志，实际=%d", auditCount)
	}

	// 一键转人工问诊并直接创建紧急问诊订单（35元）
	sessionID := idOf(session["id"])
	handoff := post(t, application, "/admin-api/ai/sessions/"+sessionID+"/handoff", owner, map[string]any{
		"createOrder": true,
		"extraNote":   "正在前往急诊医院路上",
	}).obj(t)
	order := handoff["order"].(map[string]any)
	if order["type"] != domain.ConsultUrgent || order["status"] != domain.OrderWaitingPayment {
		t.Fatalf("转人工问诊订单异常: %+v", order)
	}
}

func TestAIMedicalStateMachineAndNutritionSSEFlow(t *testing.T) {
	application := newTestApp(t)
	owner := login(t, application, "owner", "owner123")
	pets := get(t, application, "/admin-api/pet/pets", owner)
	petID := pets.arr(t)[0].(map[string]any)["id"]

	// 1. 绑定现有宠物档案创建营养咨询会话，验证基础档案自动预填
	created := post(t, application, "/admin-api/ai/sessions", owner, map[string]any{
		"petId": petID,
		"mode":  "NUTRITION",
	}).obj(t)
	session := created["session"].(map[string]any)
	sessionID := idOf(session["id"])
	if session["stage"] != domain.AIStageCollectingSlots {
		t.Fatalf("演示宠物档案完整时应直接进入 COLLECTING_SLOTS，实际=%v", session["stage"])
	}

	// 2. 通过结构化 PUT /state 接口补全营养槽位
	putRes := postRaw(t, application, http.MethodPut, "/admin-api/ai/sessions/"+sessionID+"/state", owner, map[string]any{
		"nutritionGoal":       "WEIGHT_LOSS",
		"currentDiet":         "每天两顿干粮共90克加冻干零食",
		"activityLevel":       "LOW",
		"bodyCondition":       "OVERWEIGHT",
		"dietaryRestrictions": "无过敏无忌口",
	})
	putBody := decode(t, putRes.Body)
	if putRes.Code != http.StatusOK || putBody.code != 0 {
		t.Fatalf("PUT state 失败: %d %s", putBody.code, putBody.msg)
	}
	updatedSession := putBody.obj(t)
	if updatedSession["stage"] != domain.AIStageReadyForAdvice {
		t.Fatalf("槽位齐全后应进入 READY_FOR_ADVICE，实际=%v", updatedSession["stage"])
	}

	// 3. 验证 SSE 流式接口输出 meta / delta / done 事件与确定性营养计算结果
	streamPayload, _ := json.Marshal(map[string]any{"content": "请给我制定详细的减肥喂食方案"})
	req := httptest.NewRequest(http.MethodPost, "/admin-api/ai/sessions/"+sessionID+"/messages/stream", bytes.NewReader(streamPayload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+owner)
	rec := httptest.NewRecorder()
	application.Engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("SSE HTTP 状态码 = %d", rec.Code)
	}
	sseBody := rec.Body.String()
	if !strings.Contains(sseBody, "event:meta") || !strings.Contains(sseBody, "event:delta") || !strings.Contains(sseBody, "event:done") {
		t.Fatalf("SSE 事件流不完整: %s", sseBody)
	}
	if !strings.Contains(sseBody, "RER") || !strings.Contains(sseBody, "DER") {
		t.Fatalf("营养方案回复应包含确定性 RER/DER 计算结果: %s", sseBody)
	}

	// 4. 验证详情查询与关闭会话
	detail := get(t, application, "/admin-api/ai/sessions/"+sessionID, owner).obj(t)
	msgs := detail["messages"].([]any)
	if len(msgs) < 2 {
		t.Fatalf("消息历史数量异常: %d", len(msgs))
	}

	delRes := postRaw(t, application, http.MethodDelete, "/admin-api/ai/sessions/"+sessionID, owner, nil)
	if delBody := decode(t, delRes.Body); delBody.code != 0 {
		t.Fatalf("关闭 AI 会话失败: %d %s", delBody.code, delBody.msg)
	}
}

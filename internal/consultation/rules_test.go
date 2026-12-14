package consultation

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestSpecialtyMatch(t *testing.T) {
	if got := SpecialtyMatch("消化,呼吸,急诊,全科", "呕吐"); !got.Equal(decimal.RequireFromString("0.85")) {
		t.Fatalf("全科匹配度 = %s", got)
	}
	if got := SpecialtyMatch("消化", "呕吐"); !got.Equal(decimal.NewFromInt(1)) {
		t.Fatalf("消化匹配度 = %s", got)
	}
	if got := SpecialtyMatch("皮肤", "呕吐"); !got.Equal(decimal.RequireFromString("0.50")) {
		t.Fatalf("不匹配 = %s", got)
	}
	if got := SpecialtyMatch("呼吸", "咳嗽"); !got.Equal(decimal.NewFromInt(1)) {
		t.Fatalf("呼吸匹配度 = %s", got)
	}
}

func TestSelectCandidatesFiltersAndLimits(t *testing.T) {
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	high := decimal.RequireFromString("0.95")
	low := decimal.RequireFromString("0.50")
	profiles := []Candidate{
		{UserID: 1, Specializations: "消化", Availability: "FREE", Qualification: "APPROVED", AcceptanceRate: high, ResponseScore: high, Rating: decimal.NewFromInt(5)},
		{UserID: 2, Specializations: "皮肤", Availability: "FREE", Qualification: "APPROVED", AcceptanceRate: high, ResponseScore: high, Rating: decimal.NewFromInt(5)},
		{UserID: 3, Specializations: "全科", Availability: "OFFLINE", Qualification: "APPROVED", AcceptanceRate: high, ResponseScore: high, Rating: decimal.NewFromInt(5)},
		{UserID: 4, Specializations: "全科", Availability: "FREE", Qualification: "APPROVED", AcceptanceRate: low, ResponseScore: high, Rating: decimal.NewFromInt(5)},
		{UserID: 5, Specializations: "全科", Availability: "FREE", Qualification: "APPROVED", AcceptanceRate: high, ResponseScore: high, Rating: decimal.NewFromInt(5), AcceptedToday: 50},
	}
	ids := SelectCandidates(profiles, "呕吐", nil, now)
	if len(ids) != 1 || ids[0] != 1 {
		t.Fatalf("候选 = %v", ids)
	}
}

func TestCancelSettlement(t *testing.T) {
	paid := decimal.RequireFromString("25.00")
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	refund, fee, status, err := CancelSettlement("WAITING_PAYMENT", paid, nil, now)
	if err != nil || !refund.IsZero() || !fee.IsZero() || status != "CANCELLED" {
		t.Fatalf("未支付取消: %s %s %s %v", refund.StringFixed2(), fee.StringFixed2(), status, err)
	}
	refund, fee, status, err = CancelSettlement("WAITING_ACCEPTANCE", paid, nil, now)
	if err != nil || refund.StringFixed2() != "25.00" || !fee.IsZero() || status != "CANCELLED" {
		t.Fatalf("待接单取消: %s %s %s %v", refund.StringFixed2(), fee.StringFixed2(), status, err)
	}
	accepted := now.Add(-time.Minute)
	refund, fee, status, err = CancelSettlement("CONSULTING", paid, &accepted, now)
	if err != nil || refund.StringFixed2() != "20.00" || fee.StringFixed2() != "5.00" || status != "CANCELLED" {
		t.Fatalf("两分钟内取消: %s %s %s %v", refund.StringFixed2(), fee.StringFixed2(), status, err)
	}
	late := now.Add(-3 * time.Minute)
	_, _, _, err = CancelSettlement("CONSULTING", paid, &late, now)
	if err == nil {
		t.Fatal("超过两分钟应拒绝取消")
	}
}

func TestHubPublish(t *testing.T) {
	hub := NewHub()
	sub, cancel := hub.Subscribe(7)
	defer cancel()
	hub.Publish(7, "message", map[string]string{"content": "hi"})
	select {
	case payload := <-sub.Events():
		text := string(payload)
		if !containsAll(text, "event:message", "hi") {
			t.Fatalf("sse = %s", text)
		}
	case <-time.After(time.Second):
		t.Fatal("没有收到消息")
	}
}

func containsAll(text string, parts ...string) bool {
	for _, part := range parts {
		if !containsText(text, part) {
			return false
		}
	}
	return true
}

func containsText(text, part string) bool {
	return len(part) == 0 || (len(text) >= len(part) && indexText(text, part) >= 0)
}

func indexText(text, part string) int {
	for i := 0; i+len(part) <= len(text); i++ {
		if text[i:i+len(part)] == part {
			return i
		}
	}
	return -1
}

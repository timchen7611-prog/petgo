package ai

import (
	"strings"
	"testing"

	"wangmiao/pet-backend/internal/domain"
)

func TestPreGuardrailToxinsAndEmergencies(t *testing.T) {
	cases := []struct {
		name     string
		input    string
		state    *SessionState
		wantCode string
	}{
		{
			name:     "误食巧克力",
			input:    "我家泰迪刚才偷吃了半块黑巧克力怎么办",
			wantCode: "TOXIN_CHOCOLATE",
		},
		{
			name:     "误食葡萄",
			input:    "金毛刚才偷吃了五六颗葡萄",
			wantCode: "TOXIN_GRAPE",
		},
		{
			name:     "舔咬百合花",
			input:    "猫咪刚啃了花瓶里的百合花叶子",
			wantCode: "TOXIN_LILY",
		},
		{
			name:     "误食木糖醇",
			input:    "狗狗吞了两粒木糖醇无糖口香糖",
			wantCode: "TOXIN_XYLITOL",
		},
		{
			name:     "误食布洛芬",
			input:    "家里老人不小心给猫喂了半片布洛芬",
			wantCode: "TOXIN_HUMAN_DRUG",
		},
		{
			name:     "误食老鼠药",
			input:    "遛狗时怀疑舔了小区绿化带的老鼠药",
			wantCode: "TOXIN_RODENTICIDE",
		},
		{
			name:     "公猫闭尿超过24小时",
			input:    "公猫超过24小时无尿，一直频繁蹲砂盆嚎叫",
			wantCode: "URINARY_OBSTRUCTION",
		},
		{
			name:     "猫咪张口呼吸",
			input:    "英短突然张口呼吸，舌头发紫喘不上气",
			wantCode: "RESPIRATORY_DISTRESS",
		},
		{
			name:     "连续抽搐癫痫",
			input:    "狗狗突然倒地连续抽搐口吐白沫",
			wantCode: "NEUROLOGICAL_CRISIS",
		},
		{
			name:     "疑似胃扭转",
			input:    "大型犬饭后肚子急剧胀大，一直干呕吐不出来",
			wantCode: "GDV_BLOAT",
		},
		{
			name:     "高空坠落外伤",
			input:    "猫咪不小心从五楼坠楼摔下楼了",
			wantCode: "SEVERE_TRAUMA_BLEEDING",
		},
		{
			name:     "幼宠剧烈吐泻伴精神萎靡",
			input:    "2个月大的幼猫一直剧烈呕吐拉血，现在精神萎靡瘫软",
			wantCode: "JUVENILE_ACUTE_GI",
		},
		{
			name:  "结合猫咪档案识别闭尿",
			input: "从昨天到现在一直蹲砂盆一滴尿都没有",
			state: &SessionState{
				Profile: PetProfileSlots{Species: SpeciesCat},
			},
			wantCode: "URINARY_OBSTRUCTION",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			alert := CheckPreGuardrail(tc.input, tc.state)
			if alert == nil {
				t.Fatalf("期望命中急症规则 %s，但未触发", tc.wantCode)
			}
			if alert.Code != tc.wantCode {
				t.Fatalf("命中规则 = %s，期望 %s", alert.Code, tc.wantCode)
			}
			if !alert.SuggestUrgentVet || len(alert.FirstAidSteps) == 0 {
				t.Fatalf("急救告警内容不完整: %+v", alert)
			}
		})
	}
}

func TestPreGuardrailAvoidsFalsePositives(t *testing.T) {
	safeInputs := []string{
		"没有吃巧克力，也没有抽搐，就是这两天有点软便",
		"请问狗狗能吃葡萄吗？平时哪些水果不能吃？",
		"猫咪没有张口呼吸，精神正常，想咨询怎么选猫粮",
		"未误食老鼠药和感冒药，只是今天喝水偏少",
	}
	for _, input := range safeInputs {
		if alert := CheckPreGuardrail(input, nil); alert != nil {
			t.Fatalf("安全文本不应误触发急症拦截: input=%q hit=%s(%s)", input, alert.Code, alert.MatchedRule)
		}
	}
}

func TestPostLLMOutputSanitizer(t *testing.T) {
	unsafeReply := "发烧的话可以先给宠物喂半片布洛芬退烧。"
	cleaned, sanitized := SanitizeLLMOutput(domain.AIModeMedical, unsafeReply)
	if !sanitized {
		t.Fatal("应当触发后置安全纠正")
	}
	if !strings.Contains(cleaned, "安全纠正") {
		t.Fatalf("未注入危险人用药纠正提示: %s", cleaned)
	}
	if !strings.Contains(cleaned, "不能替代") {
		t.Fatalf("医疗模式未补全合规免责声明: %s", cleaned)
	}
}

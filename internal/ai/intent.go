package ai

import (
	"strings"

	"wangmiao/pet-backend/internal/domain"
)

var medicalStrongSignals = []string{
	"呕吐", "吐了", "干呕", "吐黄水", "腹泻", "拉稀", "软便", "便血", "拉血", "拉水",
	"发烧", "发热", "精神萎靡", "没精神", "不吃东西", "拒食", "食欲不振", "食欲下降",
	"打喷嚏", "流鼻涕", "咳嗽", "咳喘", "哮喘", "流眼泪", "眼屎多", "发炎", "红肿",
	"尿血", "尿频", "尿少", "尿痛", "便秘", "瘙痒", "脱毛", "掉毛秃", "猫癣", "耳螨", "皮屑", "起疹子", "皮肤病",
	"外伤", "流血", "跛行", "瘸了", "抽搐", "发抖", "口臭", "牙龈红", "口炎", "感染", "寄生虫", "虫子",
	"生病", "不舒服", "异常", "症状", "问诊", "看病", "拉肚子", "吐毛球", "黑便", "闭眼",
}

var nutritionStrongSignals = []string{
	"选粮", "换粮", "猫粮", "狗粮", "主粮", "罐头", "冻干", "鲜粮", "生骨肉", "自制粮",
	"减肥", "瘦身", "减重", "太胖", "超重", "控制体重", "增肥", "增重", "太瘦", "长肉",
	"营养", "喂养", "喂多少", "吃多少", "食量", "每日克数", "热量", "卡路里", "配比", "食谱",
	"蛋白质", "脂肪", "维生素", "钙片", "鱼油", "益生菌", "化毛膏", "处方粮", "低脂粮", "幼猫粮", "幼犬粮", "老年粮",
	"挑食", "喝水少怎么补水", "营养咨询",
}

// DetectIntent 意图识别与安全升级路由：
// 1. 若原为 NUTRITION 模式但新消息包含明确医疗异常症状，出于医疗安全原则自动切换升级至 MEDICAL。
// 2. 若当前为 AUTO 模式，根据双模式信号打分分流至 MEDICAL 或 NUTRITION。
// 3. 若用户显式表达切换意图（如“我想问营养/选粮”或“我想看病/问诊”），按显式意图切换。
func DetectIntent(text string, currentMode string) (mode string, switched bool, reason string) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return currentMode, false, ""
	}
	if currentMode != domain.AIModeMedical && currentMode != domain.AIModeNutrition {
		currentMode = domain.AIModeAuto
	}

	medScore := countSignalMatches(trimmed, medicalStrongSignals)
	nutScore := countSignalMatches(trimmed, nutritionStrongSignals)

	// 显式模式切换指令
	if strings.Contains(trimmed, "转营养") || strings.Contains(trimmed, "营养咨询") || strings.Contains(trimmed, "切换营养") {
		if currentMode != domain.AIModeNutrition {
			return domain.AIModeNutrition, true, "用户主动切换至营养咨询模式"
		}
		return domain.AIModeNutrition, false, ""
	}
	if strings.Contains(trimmed, "转问诊") || strings.Contains(trimmed, "宠物问诊") || strings.Contains(trimmed, "症状排查") {
		if currentMode != domain.AIModeMedical {
			return domain.AIModeMedical, true, "用户主动切换至宠物问诊模式"
		}
		return domain.AIModeMedical, false, ""
	}

	// 安全优先：营养咨询中若突然描述急性或明确疾病症状，自动升级为问诊模式
	if currentMode == domain.AIModeNutrition && medScore >= 1 && medScore >= nutScore {
		return domain.AIModeMedical, true, "检测到宠物异常症状描述，已自动切换至医疗问诊模式优先排查"
	}

	// 已明确处于 MEDICAL 模式时，除非纯粹咨询营养且无任何症状词且营养信号强（>=2），否则保持 MEDICAL
	if currentMode == domain.AIModeMedical {
		if medScore == 0 && nutScore >= 2 {
			return domain.AIModeNutrition, true, "当前对话聚焦喂养与营养方案，已切换至营养咨询模式"
		}
		return domain.AIModeMedical, false, ""
	}

	// 已明确处于 NUTRITION 模式且无医疗升级信号，保持 NUTRITION
	if currentMode == domain.AIModeNutrition {
		return domain.AIModeNutrition, false, ""
	}

	// AUTO 模式：按分值判定，医疗同分优先
	if medScore > 0 && medScore >= nutScore {
		return domain.AIModeMedical, true, "识别为宠物异常症状排查与问诊需求"
	}
	if nutScore > 0 && nutScore > medScore {
		return domain.AIModeNutrition, true, "识别为宠物营养配比与喂养咨询需求"
	}

	return domain.AIModeAuto, false, ""
}

func countSignalMatches(text string, signals []string) int {
	normalized := normalizeForMatch(text)
	score := 0
	for _, sig := range signals {
		normSig := normalizeForMatch(sig)
		if normSig == "" {
			continue
		}
		if containsActive(normalized, normSig) {
			score++
		}
	}
	return score
}

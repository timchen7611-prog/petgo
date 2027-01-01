package ai

import (
	"encoding/json"
	"fmt"
	"strings"

	"wangmiao/pet-backend/internal/domain"
)

// BuildSystemPrompt 根据当前状态机阶段构建强约束系统提示词，确保模型严格遵循医疗安全与槽位约束
func BuildSystemPrompt(state *SessionState) string {
	var b strings.Builder
	b.WriteString("你是「汪喵铺子」专业宠物智能健康分诊与营养咨询助手。你必须严谨、温和、条理清晰，使用简体中文回复。\n")
	b.WriteString("【核心红线（绝对遵守）】\n")
	b.WriteString("1. 严禁向宠物主推荐任何人类解热镇痛药、感冒药（如布洛芬、对乙酰氨基酚、阿司匹林等）或具体处方药剂量。\n")
	b.WriteString("2. 严禁对宠物下绝对“确诊”结论，只能说明“可能原因/常见排查方向”并给出分级就医建议。\n")
	b.WriteString("3. 严禁编造或修改后端已经计算好的热量/喂食克数数据。\n\n")

	b.WriteString("【当前已采集的结构化宠物状态】\n")
	b.WriteString(formatStateSummary(state))
	b.WriteString("\n")

	if state.Stage == domain.AIStageInit || state.Stage == domain.AIStageCollectingProfile || state.Stage == domain.AIStageCollectingSlots {
		limit := 3
		if len(state.MissingSlots) < limit {
			limit = len(state.MissingSlots)
		}
		b.WriteString("【当前阶段：结构化信息采集（禁止提前下诊断或给完整饮食/减肥方案）】\n")
		b.WriteString("请你先简短共情并确认用户刚提供的信息，然后**仅针对以下最优先的缺失项**，一次性自然地提出 1 个简短清晰的追问（用编号列出，不要超过 3 项，不要一次性问完所有问题）：\n")
		for i := 0; i < limit; i++ {
			slot := state.MissingSlots[i]
			b.WriteString(fmt.Sprintf("- %s：%s\n", slot.Label, slot.Prompt))
		}
		return b.String()
	}

	if state.Mode == domain.AIModeNutrition {
		b.WriteString("【当前阶段：专业营养咨询方案输出】\n")
		if state.NutritionPlan != nil {
			b.WriteString("后端已基于 WSAVA/AAHA 兽医营养学公式精确计算出以下数据，请在回复中直接引用，不要自行重新计算：\n")
			b.WriteString(fmt.Sprintf("- 体重：%.1f kg\n", state.NutritionPlan.WeightKg))
			b.WriteString(fmt.Sprintf("- 静止能量需求（RER）：%.1f kcal/天\n", state.NutritionPlan.RER))
			b.WriteString(fmt.Sprintf("- 生命周期与目标系数：%.2f（%s）\n", state.NutritionPlan.Factor, state.NutritionPlan.FactorLabel))
			b.WriteString(fmt.Sprintf("- 每日推荐总热量（DER）：%.1f kcal/天\n", state.NutritionPlan.DailyDER))
			b.WriteString(fmt.Sprintf("- 常见膨化主粮每日参考克数：%d ~ %d g/天，建议分 %d 餐喂食\n", state.NutritionPlan.DailyGramsMin, state.NutritionPlan.DailyGramsMax, state.NutritionPlan.FeedTimesPerDay))
			b.WriteString(fmt.Sprintf("- 每日建议饮水量：%d ~ %d ml/天\n", state.NutritionPlan.WaterMlMin, state.NutritionPlan.WaterMlMax))
		}
		b.WriteString("请按以下结构输出专业、易执行的营养方案：\n")
		b.WriteString("1. 热量与每日定量参考（引用上方精确数据）；\n")
		b.WriteString("2. 选粮核心营养指标建议（蛋白/脂肪/粗纤维/禁忌成分回避）；\n")
		b.WriteString("3. 科学换粮与喂养执行节奏（如 7 天换粮法、饮水与零食比例）；\n")
		b.WriteString("4. 复评周期与异常预警（如出现持续软便/拒食及时停止并就医）。\n")
		return b.String()
	}

	b.WriteString("【当前阶段：专业宠物医疗分诊与居家护理建议】\n")
	if state.Triage != nil {
		b.WriteString(fmt.Sprintf("后端风险初筛分级：%s（%s）。\n", state.Triage.TriageLevel, state.Triage.UrgencyLabel))
	}
	b.WriteString("请按以下结构输出严谨的分诊与护理建议：\n")
	b.WriteString("1. 综合风险分级与就医时效建议；\n")
	b.WriteString("2. 常见可能原因分析（用“可能/需要排查”，严禁确诊）；\n")
	b.WriteString("3. 现阶段安全的居家观察与基础护理建议；\n")
	b.WriteString("4. 必须立即升级去医院的红旗危险信号（Red Flags）；\n")
	b.WriteString("5. 结尾附简明合规免责声明。\n")
	return b.String()
}

// BuildExtractionMessages 当配置了真实大模型且存在缺失槽位时，使用极简 JSON Prompt 补充抽取隐式语义槽位
func BuildExtractionMessages(state *SessionState, userText string) []LLMMessage {
	missingKeys := make([]string, 0, len(state.MissingSlots))
	for _, s := range state.MissingSlots {
		missingKeys = append(missingKeys, s.Key)
	}
	sys := `你是一个宠物问诊与营养槽位信息抽取器。请严格从用户最新一句话中抽取明确提及的字段，未提及的字段必须省略或为 null，严禁脑补！
只输出合法 JSON 对象，字段名仅限以下列表：
{
  "species": "CAT|DOG|OTHER",
  "breed": "品种",
  "age": "年龄文本如2岁/6个月",
  "ageMonths": 24,
  "weightKg": 4.5,
  "neutered": true,
  "chiefComplaint": "主诉",
  "duration": "持续时间",
  "mentalState": "精神状态",
  "appetite": "食欲情况",
  "waterIntake": "饮水情况",
  "excretion": "大小便情况",
  "vaccineDeworm": "疫苗与驱虫情况",
  "pastHistory": "既往病史",
  "suspectedIngestion": "是否疑似误食",
  "nutritionGoal": "DAILY_FEEDING|WEIGHT_LOSS|WEIGHT_GAIN|SPECIAL_CARE",
  "currentDiet": "当前饮食",
  "activityLevel": "LOW|MEDIUM|HIGH",
  "bodyCondition": "UNDERWEIGHT|IDEAL|OVERWEIGHT|OBESE",
  "dietaryRestrictions": "过敏史或忌口"
}`
	user := fmt.Sprintf("当前模式：%s\n当前缺失槽位：%s\n用户本轮输入：%s", state.Mode, strings.Join(missingKeys, ", "), userText)
	return []LLMMessage{
		{Role: "system", Content: sys},
		{Role: "user", Content: user},
	}
}

// ParseSlotPatchJSON 安全解析大模型返回的槽位抽取 JSON（兼容 markdown code fence）
func ParseSlotPatchJSON(raw string) (SlotPatch, bool) {
	cleaned := strings.TrimSpace(raw)
	cleaned = strings.TrimPrefix(cleaned, "```json")
	cleaned = strings.TrimPrefix(cleaned, "```")
	cleaned = strings.TrimSuffix(cleaned, "```")
	cleaned = strings.TrimSpace(cleaned)
	start := strings.Index(cleaned, "{")
	end := strings.LastIndex(cleaned, "}")
	if start < 0 || end <= start {
		return SlotPatch{}, false
	}
	cleaned = cleaned[start : end+1]
	var patch SlotPatch
	if err := json.Unmarshal([]byte(cleaned), &patch); err != nil {
		return SlotPatch{}, false
	}
	return patch, true
}

// BuildDeterministicReply 当未配置外部 API Key（mock 模式）或上游模型超时降级时，生成严谨可用的专业回复
func BuildDeterministicReply(state *SessionState, userText string) string {
	if state == nil {
		return "您好，请问有什么可以帮您？"
	}
	if state.EmergencyFlag && state.Emergency != nil {
		return FormatEmergencyMessage(state.Emergency)
	}
	if state.Stage == domain.AIStageInit || state.Stage == domain.AIStageCollectingProfile || state.Stage == domain.AIStageCollectingSlots {
		reply, _ := BuildSlotPromptReply(state)
		return reply
	}

	if state.Mode == domain.AIModeNutrition {
		return buildDeterministicNutritionReply(state, userText)
	}
	return buildDeterministicMedicalReply(state, userText)
}

func buildDeterministicMedicalReply(state *SessionState, _ string) string {
	triage := state.Triage
	if triage == nil {
		triage = BuildMedicalTriage(state)
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("### 宠物智能分诊评估（%s）\n\n", triage.UrgencyLabel))
	b.WriteString("**1. 采集档案与症状摘要**\n")
	b.WriteString(formatStateSummary(state))
	b.WriteString("\n**2. 常见可能排查方向（非确诊）**\n")
	for _, cause := range triage.PossibleCauses {
		b.WriteString(fmt.Sprintf("- %s\n", cause))
	}
	b.WriteString("\n**3. 现阶段安全居家护理建议**\n")
	for _, tip := range triage.HomeCareAdvice {
		b.WriteString(fmt.Sprintf("- %s\n", tip))
	}
	b.WriteString("\n**4. 需立即线下急诊的危险信号**\n")
	for _, flag := range triage.RedFlags {
		b.WriteString(fmt.Sprintf("- %s\n", flag))
	}
	if triage.SuggestHumanConsult {
		orderHint := "普通图文问诊（25 元）"
		if triage.RecommendedOrderType == domain.ConsultUrgent {
			orderHint = "紧急问诊（35 元）"
		}
		b.WriteString(fmt.Sprintf("\n建议您点击下方「一键转人工问诊」，系统已自动整理好以上结构化病历，推荐选择 **%s** 连线执业兽医进一步评估。\n", orderHint))
	}
	b.WriteString("\n" + MedicalDisclaimer)
	return b.String()
}

func buildDeterministicNutritionReply(state *SessionState, _ string) string {
	plan := state.NutritionPlan
	if plan == nil {
		plan = CalculateNutritionPlan(state)
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("### 宠物定制营养与喂养方案（%s）\n\n", GoalDisplayName(state.Nutrition.Goal)))
	b.WriteString("**1. 宠物基础与营养画像**\n")
	b.WriteString(formatStateSummary(state))

	if plan != nil {
		b.WriteString("\n**2. 每日精准热量与食量计算（WSAVA 兽医营养公式）**\n")
		b.WriteString(fmt.Sprintf("- 静止能量需求（RER）：**%.1f kcal/天**\n", plan.RER))
		b.WriteString(fmt.Sprintf("- 综合系数：**%.2f**（%s）\n", plan.Factor, plan.FactorLabel))
		b.WriteString(fmt.Sprintf("- 每日推荐总热量（DER）：**%.1f kcal/天**\n", plan.DailyDER))
		b.WriteString(fmt.Sprintf("- 常规主粮参考克数：**%d ~ %d g/天**（建议分 **%d 餐**喂食）\n", plan.DailyGramsMin, plan.DailyGramsMax, plan.FeedTimesPerDay))
		b.WriteString(fmt.Sprintf("- 每日推荐饮水量：**%d ~ %d ml/天**\n", plan.WaterMlMin, plan.WaterMlMax))
	}

	b.WriteString("\n**3. 选粮与配比要点**\n")
	switch state.Nutrition.Goal {
	case NutritionGoalWeightLoss:
		b.WriteString("- 优先选择**高蛋白、中低脂肪、适度粗纤维**的控重/室内成宠粮，增强饱腹感同时维持肌肉量。\n")
		b.WriteString("- 使用电子秤精确称粮，零食热量严格控制在每日 DER 的 10% 以内，每 2 周固定称重复盘。\n")
	case NutritionGoalWeightGain:
		b.WriteString("- 优先选择**高消化率动物蛋白、适度高能量密度**主粮，可少量多次加餐或搭配主食罐头提升适口性。\n")
		b.WriteString("- 若持续进食正常但体重不增，建议先排查体内驱虫与消化吸收问题。\n")
	case NutritionGoalSpecialCare:
		b.WriteString("- 涉及泌尿道、胰腺炎、肾脏或严重过敏等特殊期护理，建议优先在执业兽医指导下选用对应**处方粮**，并避免额外杂食干扰配方平衡。\n")
	default:
		b.WriteString("- 优先选择配料表前三位为明确单一动物肉源、钙磷比约 1.1:1~1.4:1 且公开检测报告的主粮。\n")
		b.WriteString("- 湿粮（主食罐头）与干粮搭配时，需按包装热量折算扣除对应克数的干粮，避免隐性超重。\n")
	}
	if state.Nutrition.DietaryRestrictions != "" && !strings.Contains(state.Nutrition.DietaryRestrictions, "无已知") {
		b.WriteString(fmt.Sprintf("- **禁忌回避提醒**：已记录「%s」，选粮时请重点核对配料表，严格避开相关致敏或高负担成分。\n", state.Nutrition.DietaryRestrictions))
	}

	if plan != nil && len(plan.Notes) > 0 {
		b.WriteString("\n**4. 执行与安全提示**\n")
		for _, note := range plan.Notes {
			b.WriteString(fmt.Sprintf("- %s\n", note))
		}
	}
	return b.String()
}

func formatStateSummary(state *SessionState) string {
	var b strings.Builder
	neuteredText := "未知"
	if state.Profile.Neutered != nil {
		if *state.Profile.Neutered {
			neuteredText = "已绝育"
		} else {
			neuteredText = "未绝育"
		}
	}
	weightText := "未知"
	if state.Profile.WeightKg != nil {
		weightText = fmt.Sprintf("%.1f kg", *state.Profile.WeightKg)
	}
	b.WriteString(fmt.Sprintf("- 基础档案：物种=%s | 品种=%s | 年龄=%s | 体重=%s | 绝育=%s\n",
		SpeciesDisplayName(state.Profile.Species),
		fallbackText(state.Profile.Breed, "未知"),
		fallbackText(state.Profile.Age, "未知"),
		weightText,
		neuteredText,
	))
	if state.Profile.Allergies != "" {
		b.WriteString(fmt.Sprintf("- 过敏史：%s\n", state.Profile.Allergies))
	}
	if state.Profile.MedicalHistory != "" {
		b.WriteString(fmt.Sprintf("- 既往病史：%s\n", state.Profile.MedicalHistory))
	}

	if state.Mode == domain.AIModeMedical {
		b.WriteString(fmt.Sprintf("- 主诉：%s（持续时间：%s）\n",
			fallbackText(state.Medical.ChiefComplaint, "待补充"),
			fallbackText(state.Medical.Duration, "待补充"),
		))
		b.WriteString(fmt.Sprintf("- 生命体征：精神=%s | 食欲=%s | 饮水=%s | 大小便=%s\n",
			fallbackText(state.Medical.VitalSigns.MentalState, "待补充"),
			fallbackText(state.Medical.VitalSigns.Appetite, "待补充"),
			fallbackText(state.Medical.VitalSigns.WaterIntake, "待补充"),
			fallbackText(state.Medical.VitalSigns.Excretion, "待补充"),
		))
		b.WriteString(fmt.Sprintf("- 病史排查：疫苗驱虫=%s | 疑似误食=%s\n",
			fallbackText(state.Medical.History.VaccineDeworm, "待补充"),
			fallbackText(state.Medical.History.SuspectedIngestion, "待补充"),
		))
	} else if state.Mode == domain.AIModeNutrition {
		b.WriteString(fmt.Sprintf("- 营养目标：%s | 当前饮食：%s\n",
			GoalDisplayName(state.Nutrition.Goal),
			fallbackText(state.Nutrition.CurrentDiet, "待补充"),
		))
		b.WriteString(fmt.Sprintf("- 活动量：%s | 体况(BCS)：%s | 过敏/忌口：%s\n",
			fallbackText(state.Nutrition.ActivityLevel, "待补充"),
			fallbackText(state.Nutrition.BodyCondition, "待补充"),
			fallbackText(state.Nutrition.DietaryRestrictions, "待补充"),
		))
	}
	return b.String()
}

func fallbackText(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

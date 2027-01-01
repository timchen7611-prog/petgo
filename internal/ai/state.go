package ai

import (
	"fmt"
	"math"
	"strings"

	"wangmiao/pet-backend/internal/clock"
	"wangmiao/pet-backend/internal/domain"
)

// PrefillFromPet 自动读取现有 wm_pet 宠物档案与疫苗记录，预填通用基础档案槽位，避免宠物主重复回答
func PrefillFromPet(state *SessionState, pet domain.Pet) {
	if state == nil || pet.ID == 0 {
		return
	}
	id := pet.ID
	state.Profile.PetID = &id
	state.Profile.PetName = pet.Name

	if pet.Category != nil {
		if sp := normalizeSpecies(*pet.Category); sp != "" {
			state.Profile.Species = sp
		}
	}
	if pet.Breed != nil && strings.TrimSpace(*pet.Breed) != "" {
		state.Profile.Breed = strings.TrimSpace(*pet.Breed)
	}
	if pet.Gender != nil && strings.TrimSpace(*pet.Gender) != "" {
		state.Profile.Gender = strings.TrimSpace(*pet.Gender)
	}
	if pet.Birthday != nil && !pet.Birthday.IsZero() {
		today := clock.Today()
		state.Profile.Age = clock.Age(*pet.Birthday, today)
		months := (today.T.Year()-pet.Birthday.T.Year())*12 + int(today.T.Month()-pet.Birthday.T.Month())
		if today.T.Day() < pet.Birthday.T.Day() {
			months--
		}
		if months < 1 {
			months = 1
		}
		state.Profile.AgeMonths = &months
	}
	if pet.WeightKg != nil {
		f, _ := pet.WeightKg.Decimal().Float64()
		if f > 0 {
			w := roundOneDecimal(f)
			state.Profile.WeightKg = &w
		}
	}
	if pet.Sterilized != nil {
		v := *pet.Sterilized
		state.Profile.Neutered = &v
	}
	if pet.Allergies != nil && strings.TrimSpace(*pet.Allergies) != "" {
		state.Profile.Allergies = strings.TrimSpace(*pet.Allergies)
		if state.Nutrition.DietaryRestrictions == "" {
			state.Nutrition.DietaryRestrictions = state.Profile.Allergies
		}
	}
	if pet.MedicalHistory != nil && strings.TrimSpace(*pet.MedicalHistory) != "" {
		state.Profile.MedicalHistory = strings.TrimSpace(*pet.MedicalHistory)
		if state.Medical.History.PastHistory == "" {
			state.Medical.History.PastHistory = state.Profile.MedicalHistory
		}
	}
	if len(pet.Vaccines) > 0 {
		names := make([]string, 0, len(pet.Vaccines))
		for _, v := range pet.Vaccines {
			name := strings.TrimSpace(v.VaccineName)
			if name == "" {
				continue
			}
			if !v.VaccinatedAt.IsZero() {
				name = fmt.Sprintf("%s(%s)", name, v.VaccinatedAt.T.Format("2006-01-02"))
			}
			names = append(names, name)
		}
		state.Profile.Vaccines = names
		if state.Medical.History.VaccineDeworm == "" && len(names) > 0 {
			state.Medical.History.VaccineDeworm = "档案已有疫苗记录：" + strings.Join(names, "、")
		}
	}
	state.Normalize()
}

// EvaluateState 重新计算状态机的缺失槽位、完成度、营养计划与所处阶段
func EvaluateState(state *SessionState) {
	if state == nil {
		return
	}
	state.Normalize()

	if state.EmergencyFlag {
		state.RiskLevel = domain.AIRiskCritical
		state.Stage = domain.AIStageEmergencyStop
		state.MissingSlots = []MissingSlot{}
		state.CompletionRate = 100
		return
	}

	missing := make([]MissingSlot, 0, 12)
	totalRequired := 0
	filledRequired := 0

	check := func(filled bool, slot MissingSlot) {
		totalRequired++
		if filled {
			filledRequired++
		} else {
			missing = append(missing, slot)
		}
	}

	// 若尚未确定咨询模式，先引导明确模式
	if state.Mode == domain.AIModeAuto {
		missing = append(missing, MissingSlot{
			Key:          "mode",
			Label:        "咨询类型",
			Category:     "INTENT",
			Prompt:       "请问您本次是想排查宠物身体异常症状（宠物问诊），还是咨询选粮/减肥/日常喂养（营养咨询）？",
			QuickOptions: []string{"宠物问诊（排查症状）", "营养咨询（选粮/喂养/减重）"},
		})
		state.MissingSlots = missing
		state.CompletionRate = 0
		state.Stage = domain.AIStageInit
		return
	}

	// 一、通用基础档案（两种模式均必填）
	check(state.Profile.Species != "", MissingSlot{
		Key:          "profile.species",
		Label:        "宠物物种",
		Category:     "PROFILE",
		Prompt:       "请问是猫咪、狗狗还是其他异宠？",
		QuickOptions: []string{"猫咪", "狗狗", "异宠"},
	})
	check(state.Profile.Breed != "", MissingSlot{
		Key:          "profile.breed",
		Label:        "品种",
		Category:     "PROFILE",
		Prompt:       "请问宠物的品种是什么？",
		QuickOptions: []string{"英短", "美短", "布偶", "田园猫", "柯基", "泰迪", "金毛"},
	})
	check(state.Profile.Age != "" && state.Profile.Age != "未知", MissingSlot{
		Key:          "profile.age",
		Label:        "年龄",
		Category:     "PROFILE",
		Prompt:       "请问宠物目前多大年龄（例如 6个月 / 2岁）？",
		QuickOptions: []string{"3个月", "6个月", "1岁", "3岁", "7岁以上"},
	})
	check(state.Profile.WeightKg != nil && *state.Profile.WeightKg > 0, MissingSlot{
		Key:          "profile.weightKg",
		Label:        "体重",
		Category:     "PROFILE",
		Prompt:       "请问宠物大概多少公斤（或多少斤）？",
		QuickOptions: []string{"3kg", "4.5kg", "8kg", "15kg"},
	})
	check(state.Profile.Neutered != nil, MissingSlot{
		Key:          "profile.neutered",
		Label:        "是否绝育",
		Category:     "PROFILE",
		Prompt:       "请问宠物是否已经绝育？",
		QuickOptions: []string{"已绝育", "未绝育"},
	})

	profileMissingCount := len(missing)

	// 二、模式专属必填槽位
	switch state.Mode {
	case domain.AIModeMedical:
		check(state.Medical.ChiefComplaint != "", MissingSlot{
			Key:          "medical.chiefComplaint",
			Label:        "主要症状",
			Category:     "MEDICAL",
			Prompt:       "请描述一下宠物最主要的异常表现是什么？",
			QuickOptions: []string{"呕吐/软便", "食欲下降", "打喷嚏流鼻涕", "皮肤瘙痒脱毛"},
		})
		check(state.Medical.Duration != "", MissingSlot{
			Key:          "medical.duration",
			Label:        "持续时间",
			Category:     "MEDICAL",
			Prompt:       "这些症状大概持续多久了？",
			QuickOptions: []string{"刚发生几小时", "1天左右", "2-3天", "超过一周"},
		})
		check(state.Medical.VitalSigns.MentalState != "", MissingSlot{
			Key:          "medical.vitalSigns.mentalState",
			Label:        "精神状态",
			Category:     "MEDICAL",
			Prompt:       "宠物现在的精神状态怎么样？",
			QuickOptions: []string{"精神正常", "精神偏弱/嗜睡", "焦躁不安"},
		})
		check(state.Medical.VitalSigns.Appetite != "", MissingSlot{
			Key:          "medical.vitalSigns.appetite",
			Label:        "食欲情况",
			Category:     "MEDICAL",
			Prompt:       "今天的食欲和进食情况如何？",
			QuickOptions: []string{"食欲正常", "食欲下降", "完全拒食"},
		})
		check(state.Medical.VitalSigns.WaterIntake != "", MissingSlot{
			Key:          "medical.vitalSigns.waterIntake",
			Label:        "饮水情况",
			Category:     "MEDICAL",
			Prompt:       "喝水量和往常相比有变化吗？",
			QuickOptions: []string{"喝水正常", "喝水减少", "大量喝水", "不喝水"},
		})
		check(state.Medical.VitalSigns.Excretion != "", MissingSlot{
			Key:          "medical.vitalSigns.excretion",
			Label:        "大小便情况",
			Category:     "MEDICAL",
			Prompt:       "最近一次大小便是否正常（有无软便、拉稀、便秘或排尿异常）？",
			QuickOptions: []string{"大小便正常", "软便/拉稀", "便秘", "排尿异常"},
		})
		check(state.Medical.History.VaccineDeworm != "", MissingSlot{
			Key:          "medical.history.vaccineDeworm",
			Label:        "疫苗与驱虫",
			Category:     "MEDICAL",
			Prompt:       "疫苗接种和近期内外驱虫是否都已完成？",
			QuickOptions: []string{"疫苗齐且已驱虫", "疫苗未打齐", "很久没驱虫"},
		})
		check(state.Medical.History.SuspectedIngestion != "", MissingSlot{
			Key:          "medical.history.suspectedIngestion",
			Label:        "疑似误食排查",
			Category:     "MEDICAL",
			Prompt:       "发病前有没有翻垃圾桶、误食异物或接触过异常食物/植物？",
			QuickOptions: []string{"确认没有乱吃", "可能偷吃/翻过垃圾桶"},
		})

		// 动态评估医疗风险等级（非急症拦截场景下的 MEDIUM / HIGH 风险预警）
		state.RiskLevel = evaluateMedicalRisk(state)

	case domain.AIModeNutrition:
		check(state.Nutrition.Goal != "", MissingSlot{
			Key:          "nutrition.goal",
			Label:        "营养咨询目标",
			Category:     "NUTRITION",
			Prompt:       "您这次营养咨询的主要目标是什么？",
			QuickOptions: []string{"日常选粮与喂食量", "科学减肥", "健康增重", "特殊期/处方护理"},
		})
		check(state.Nutrition.CurrentDiet != "", MissingSlot{
			Key:          "nutrition.currentDiet",
			Label:        "当前饮食习惯",
			Category:     "NUTRITION",
			Prompt:       "目前主要吃什么主粮或罐头，大概每天喂几顿/多少克？",
			QuickOptions: []string{"纯吃干粮每天2顿", "干粮+罐头/冻干搭配", "正在准备换新粮"},
		})
		check(state.Nutrition.ActivityLevel != "", MissingSlot{
			Key:          "nutrition.activityLevel",
			Label:        "日常活动量",
			Category:     "NUTRITION",
			Prompt:       "宠物平时的活动量大概属于哪一档？",
			QuickOptions: []string{"偏低（室内爱睡觉）", "中等（正常玩耍/遛弯）", "偏高（精力旺盛/运动量大）"},
		})
		check(state.Nutrition.BodyCondition != "", MissingSlot{
			Key:          "nutrition.bodyCondition",
			Label:        "体况评分（BCS）",
			Category:     "NUTRITION",
			Prompt:       "摸一下肋骨和腰线，您觉得宠物目前体型属于哪一种？",
			QuickOptions: []string{"偏瘦", "体型标准", "偏胖/超重", "明显肥胖"},
		})
		check(state.Nutrition.DietaryRestrictions != "", MissingSlot{
			Key:          "nutrition.dietaryRestrictions",
			Label:        "过敏史与忌口",
			Category:     "NUTRITION",
			Prompt:       "有没有食物过敏史（如鸡肉/谷物过敏）、玻璃胃或特殊病史（如泌尿道/胰腺炎）？",
			QuickOptions: []string{"无过敏无忌口", "肠胃敏感易软便", "泌尿道敏感", "有肉源过敏"},
		})

		// 只要体重有效，实时更新确定性营养计算结果
		state.NutritionPlan = CalculateNutritionPlan(state)
		state.RiskLevel = domain.AIRiskLow
	}

	state.MissingSlots = missing
	if totalRequired > 0 {
		state.CompletionRate = int(math.Round(float64(filledRequired) * 100 / float64(totalRequired)))
	} else {
		state.CompletionRate = 0
	}

	// 决定当前阶段
	switch {
	case profileMissingCount > 0:
		state.Stage = domain.AIStageCollectingProfile
	case len(missing) > 0:
		state.Stage = domain.AIStageCollectingSlots
	case state.AdviceGiven:
		state.Stage = domain.AIStageFollowUp
	default:
		state.Stage = domain.AIStageReadyForAdvice
	}
	state.Normalize()
}

func evaluateMedicalRisk(state *SessionState) string {
	highSignals := 0
	if strings.Contains(state.Medical.VitalSigns.MentalState, "萎靡") {
		highSignals++
	}
	if strings.Contains(state.Medical.VitalSigns.Appetite, "拒食") {
		highSignals++
	}
	if strings.Contains(state.Medical.VitalSigns.WaterIntake, "拒绝") {
		highSignals++
	}
	if strings.Contains(state.Medical.VitalSigns.Excretion, "血便") || strings.Contains(state.Medical.VitalSigns.Excretion, "水样") || strings.Contains(state.Medical.VitalSigns.Excretion, "排尿异常") {
		highSignals += 2
	}
	if strings.Contains(state.Medical.History.SuspectedIngestion, "存在") {
		highSignals++
	}
	if state.Profile.AgeMonths != nil && *state.Profile.AgeMonths <= 6 && len(state.Medical.SymptomTags) > 0 {
		highSignals++
	}

	if highSignals >= 3 {
		return domain.AIRiskHigh
	}
	if highSignals >= 1 || len(state.Medical.SymptomTags) >= 2 {
		return domain.AIRiskMedium
	}
	return domain.AIRiskLow
}

// BuildMedicalTriage 根据完备的问诊槽位生成结构化分诊建议对象
func BuildMedicalTriage(state *SessionState) *MedicalTriage {
	if state == nil || state.Mode != domain.AIModeMedical {
		return nil
	}
	triage := &MedicalTriage{
		PossibleCauses:       []string{},
		HomeCareAdvice:       []string{},
		RedFlags:             []string{},
		SuggestHumanConsult:  true,
		RecommendedOrderType: domain.ConsultNormal,
		Disclaimer:           MedicalDisclaimer,
	}

	switch state.RiskLevel {
	case domain.AIRiskCritical:
		triage.TriageLevel = TriageEmergency
		triage.UrgencyLabel = "紧急：立即前往 24 小时宠物急诊"
		triage.RecommendedOrderType = domain.ConsultUrgent
	case domain.AIRiskHigh:
		triage.TriageLevel = TriageUrgentVet
		triage.UrgencyLabel = "中高风险：建议 24 小时内线下就医并可先连线紧急兽医"
		triage.RecommendedOrderType = domain.ConsultUrgent
	case domain.AIRiskMedium:
		triage.TriageLevel = TriageOnlineVet
		triage.UrgencyLabel = "中度风险：建议连线在线执业兽医进一步图文问诊"
		triage.RecommendedOrderType = domain.ConsultNormal
	default:
		triage.TriageLevel = TriageHomeObserve
		triage.UrgencyLabel = "低风险：可先规范居家观察 24-48 小时"
		triage.SuggestHumanConsult = false
		triage.RecommendedOrderType = domain.ConsultNormal
	}

	tags := strings.Join(state.Medical.SymptomTags, ",") + " " + state.Medical.ChiefComplaint
	switch {
	case containsAnyWord(tags, []string{"呕吐", "腹泻", "拉稀", "软便", "便血"}):
		triage.PossibleCauses = []string{"饮食变化/换粮应激或消化不良", "急性胃肠炎或寄生虫感染", "异物刺激或潜在病毒感染（需结合化验排查）"}
		triage.HomeCareAdvice = []string{
			"短期减少油腻零食，遵循少量多次清淡易消化喂食原则，保证清洁饮水。",
			"记录呕吐/排便次数、颜色与性状并拍照留存，便于兽医判断。",
			"切勿自行喂食人用止泻药、止痛药或抗生素。",
		}
	case containsAnyWord(tags, []string{"打喷嚏", "流鼻涕", "咳嗽"}):
		triage.PossibleCauses = []string{"上呼吸道感染（如猫鼻支/杯状病毒或犬窝咳）", "环境粉尘、香薰或温差刺激引发过敏性鼻炎", "潜在支气管或肺部炎症（需听诊/拍片鉴别）"}
		triage.HomeCareAdvice = []string{
			"保持室内温暖通风、避免直吹冷风，减少粉尘、烟雾与香薰刺激。",
			"用温热生理盐水纱布轻柔擦拭眼鼻分泌物，关注呼吸频率是否平稳。",
		}
	case containsAnyWord(tags, []string{"皮肤", "瘙痒", "脱毛", "猫癣", "耳螨", "皮屑"}):
		triage.PossibleCauses = []string{"真菌（如猫癣）或细菌性皮肤感染", "体外寄生虫（跳蚤/螨虫）或环境/食物过敏", "过度舔舐引起的继发皮炎"}
		triage.HomeCareAdvice = []string{
			"建议佩戴伊丽莎白圈防止持续抓挠舔舐加重破溃，保持患处干燥清洁。",
			"定期按体重规范完成体外驱虫，避免自行滥用含激素人用药膏。",
		}
	default:
		triage.PossibleCauses = []string{"轻度应激或环境作息变化", "早期局部炎症或代谢不适", "潜在慢性问题表现（需执业兽医进一步面诊评估）"}
		triage.HomeCareAdvice = []string{
			"为宠物提供安静温暖的休息环境，持续记录精神、采食、饮水与二便变化。",
			"不要自行给宠物使用任何人类药物，如 24-48 小时未见缓解建议连线兽医。",
		}
	}

	triage.RedFlags = []string{
		"出现连续呕吐/水样血便、超过 24 小时完全拒食拒水",
		"出现张口呼吸、呼吸急促困难、牙龈或舌头发紫/苍白",
		"出现持续精神极度萎靡、抽搐、昏迷或排尿困难/无尿",
	}
	return triage
}

// BuildSlotPromptReply 当槽位未齐备时，生成有温度且克制的追问文案（每轮最多追问 3 个最关键缺失项）
func BuildSlotPromptReply(state *SessionState) (string, []string) {
	if state == nil || len(state.MissingSlots) == 0 {
		return "", []string{}
	}
	if state.Mode == domain.AIModeAuto {
		msg := "您好！我是汪喵铺子宠物健康与营养助手。为了给您更安全、准确的建议，请先告诉我您本次需要哪类帮助：\n1. **宠物问诊**：排查呕吐、软便、打喷嚏、皮肤异常等身体不适症状；\n2. **营养咨询**：科学选粮、每日喂食量/热量计算、减肥或增重方案。"
		return msg, []string{"宠物问诊（排查症状）", "营养咨询（选粮/喂养/减重）"}
	}

	limit := 3
	if len(state.MissingSlots) < limit {
		limit = len(state.MissingSlots)
	}
	batch := state.MissingSlots[:limit]

	var b strings.Builder
	modeLabel := "宠物问诊"
	if state.Mode == domain.AIModeNutrition {
		modeLabel = "营养咨询"
	}
	b.WriteString(fmt.Sprintf("已为您进入【%s】模式（当前信息完整度 %d%%）。为了避免盲目给出不安全或不精准的建议，麻烦先补充以下 %d 项关键信息：\n", modeLabel, state.CompletionRate, len(batch)))
	for i, slot := range batch {
		b.WriteString(fmt.Sprintf("%d. **%s**：%s\n", i+1, slot.Label, slot.Prompt))
	}
	b.WriteString("\n您可以直接一句话回复我（例如：“英短猫，2岁，4.5公斤已绝育”），也可以直接点击下方快捷选项补充。")

	quick := QuickRepliesForState(state)
	return b.String(), quick
}

// QuickRepliesForState 抽取当前首个待填槽位对应的前端快捷气泡选项
func QuickRepliesForState(state *SessionState) []string {
	if state == nil {
		return []string{}
	}
	if state.EmergencyFlag {
		return []string{"一键转人工紧急问诊", "查看急救注意事项"}
	}
	if len(state.MissingSlots) > 0 {
		opts := append([]string(nil), state.MissingSlots[0].QuickOptions...)
		if opts == nil {
			return []string{}
		}
		return opts
	}
	if state.Mode == domain.AIModeMedical {
		return []string{"一键转人工兽医问诊", "还有哪些居家观察要点？", "什么时候必须去线下医院？"}
	}
	return []string{"帮我细化7天换粮计划", "零食和罐头怎么搭配热量？", "转人工兽医做定制营养评估"}
}

// SpeciesDisplayName 返回物种中文名称
func SpeciesDisplayName(species string) string {
	switch species {
	case SpeciesCat:
		return "猫"
	case SpeciesDog:
		return "狗"
	case SpeciesOther:
		return "异宠"
	default:
		return "未知"
	}
}

// GoalDisplayName 返回营养目标中文名称
func GoalDisplayName(goal string) string {
	switch goal {
	case NutritionGoalWeightLoss:
		return "科学减肥/控重"
	case NutritionGoalWeightGain:
		return "健康增重"
	case NutritionGoalSpecialCare:
		return "特殊期/处方营养护理"
	case NutritionGoalDaily:
		return "日常选粮与喂食规划"
	default:
		return "待确认"
	}
}

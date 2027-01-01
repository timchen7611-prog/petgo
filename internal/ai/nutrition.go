package ai

import (
	"math"
)

// CalculateNutritionPlan 基于 WSAVA / AAHA 兽医营养学标准公式确定性计算 RER/DER 与喂食量，杜绝大模型算术幻觉
func CalculateNutritionPlan(state *SessionState) *NutritionPlan {
	if state == nil || state.Profile.WeightKg == nil || *state.Profile.WeightKg <= 0 {
		return nil
	}
	weight := *state.Profile.WeightKg
	// 静止能量需求 RER = 70 × (体重 kg)^0.75
	rer := math.Round(70.0*math.Pow(weight, 0.75)*10) / 10

	isJuvenile := state.Profile.AgeMonths != nil && *state.Profile.AgeMonths > 0 && *state.Profile.AgeMonths < 12
	neutered := state.Profile.Neutered != nil && *state.Profile.Neutered

	factor := 1.4
	label := "成年犬猫基础维持系数"
	feedTimes := 2
	notes := make([]string, 0, 5)

	switch state.Profile.Species {
	case SpeciesCat:
		switch {
		case isJuvenile:
			factor = 2.2
			label = "幼猫生长期系数"
			feedTimes = 3
		case state.Nutrition.Goal == NutritionGoalWeightLoss || state.Nutrition.BodyCondition == BCSObese || state.Nutrition.BodyCondition == BCSOverweight:
			factor = 0.85
			label = "猫咪温和减重系数（防脂肪肝）"
			feedTimes = 3
			notes = append(notes, "猫咪减重严禁断食或骤减食量，每周减重速度应控制在当前体重的 1% 以内，避免诱发急性脂肪肝。")
		case state.Nutrition.Goal == NutritionGoalWeightGain || state.Nutrition.BodyCondition == BCSUnderweight:
			factor = 1.5
			label = "猫咪增重/偏瘦营养补充系数"
			feedTimes = 3
		case neutered:
			factor = 1.2
			label = "已绝育室内成猫维持系数"
		default:
			factor = 1.4
			label = "未绝育成猫维持系数"
		}
		if state.Nutrition.ActivityLevel == ActivityHigh && !isJuvenile && state.Nutrition.Goal != NutritionGoalWeightLoss {
			factor += 0.15
			label += "+高活动修正"
		} else if state.Nutrition.ActivityLevel == ActivityLow && !isJuvenile && factor > 1.0 {
			factor -= 0.1
			label += "+低活动修正"
		}
		notes = append(notes, "猫咪天性饮水意愿较低，建议搭配主食罐头或流动饮水机提升每日总水分摄入，预防泌尿道结晶与闭尿。")

	case SpeciesDog:
		switch {
		case isJuvenile:
			factor = 2.2
			label = "幼犬生长期系数"
			feedTimes = 3
		case state.Nutrition.Goal == NutritionGoalWeightLoss || state.Nutrition.BodyCondition == BCSObese || state.Nutrition.BodyCondition == BCSOverweight:
			factor = 1.0
			label = "狗狗科学减重系数"
			feedTimes = 2
			notes = append(notes, "减重期零食热量应严格控制在每日总热量的 10% 以内，配合循序渐进的每日散步锻炼。")
		case state.Nutrition.Goal == NutritionGoalWeightGain || state.Nutrition.BodyCondition == BCSUnderweight:
			factor = 1.9
			label = "狗狗偏瘦/增重营养系数"
			feedTimes = 3
		case neutered:
			factor = 1.6
			label = "已绝育成犬维持系数"
		default:
			factor = 1.8
			label = "未绝育成犬维持系数"
		}
		if state.Nutrition.ActivityLevel == ActivityHigh && !isJuvenile && state.Nutrition.Goal != NutritionGoalWeightLoss {
			factor += 0.3
			label += "+高活动修正"
		} else if state.Nutrition.ActivityLevel == ActivityLow && !isJuvenile && factor > 1.1 {
			factor -= 0.2
			label += "+低活动修正"
		}

	default:
		factor = 1.3
		label = "小宠/异宠估算基础系数"
		notes = append(notes, "不同异宠物种的代谢与粗纤维需求差异极大，热量值仅作粗略参考，需以对应物种专业食谱为准。")
	}

	factor = math.Round(factor*100) / 100
	der := math.Round(rer*factor*10) / 10

	// 常见膨化主粮代谢能区间约 3.6 ~ 4.0 kcal/g，折算每日干粮参考克数
	gramsMin := int(math.Round(der / 4.0))
	gramsMax := int(math.Round(der / 3.6))
	if gramsMin < 5 {
		gramsMin = 5
	}
	if gramsMax < gramsMin+2 {
		gramsMax = gramsMin + 2
	}

	// 每日建议饮水量：40 ~ 60 ml / kg
	waterMin := int(math.Round(weight * 40))
	waterMax := int(math.Round(weight * 60))

	notes = append(notes,
		"更换新粮请严格执行「7 天换粮法」（第1-2天新粮25%、第3-4天50%、第5-6天75%、第7天100%），减少软便应激。",
		"实际每日喂食克数请以主粮包装袋标注的代谢能（ME kcal/kg）与每 2 周体况称重微调 ±10%。",
	)

	return &NutritionPlan{
		WeightKg:        weight,
		RER:             rer,
		Factor:          factor,
		FactorLabel:     label,
		DailyDER:        der,
		DailyGramsMin:   gramsMin,
		DailyGramsMax:   gramsMax,
		FeedTimesPerDay: feedTimes,
		WaterMlMin:      waterMin,
		WaterMlMax:      waterMax,
		Notes:           notes,
	}
}

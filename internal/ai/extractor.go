package ai

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"wangmiao/pet-backend/internal/domain"
)

var (
	reWeightKg    = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*(?:kg|公斤|千克)`)
	reWeightJin   = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*斤`)
	reAgeYearMon  = regexp.MustCompile(`(\d+)\s*岁\s*(\d+)\s*个?月`)
	reAgeYear     = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*岁`)
	reAgeMonth    = regexp.MustCompile(`(\d+)\s*(?:个月|月龄)(?:大)?`)
	reAgeWeek     = regexp.MustCompile(`(\d+)\s*周(?:龄|大)?`)
	reDuration    = regexp.MustCompile(`(半小时|刚发生|刚才|今天早上|今天|昨天|前天|昨晚|持续了?\s*[\d一两二三四五六七八九十半]+\s*(?:分钟|小时|天|日|周|星期|个月)|[\d一两二三四五六七八九十半]+\s*(?:分钟|小时|天|周|星期)(?:了|左右|多|以上)?|好几天|一周左右|两天|三天)`)
	reCurrentDiet = regexp.MustCompile(`(目前|现在|平时|每天|一天)[^，。；;\n]{0,24}(猫粮|狗粮|主粮|罐头|冻干|鲜粮|自制|克|g|顿)[^，。；;\n]{0,24}`)
)

var catBreeds = []string{
	"英短", "美短", "布偶", "橘猫", "蓝猫", "蓝白", "银渐层", "金渐层", "暹罗", "无毛猫",
	"斯芬克斯", "加菲猫", "加菲", "缅因", "德文", "折耳", "田园猫", "狸花猫", "三花", "奶牛猫", "孟买", "阿比西尼亚",
}

var dogBreeds = []string{
	"金毛", "柯基", "泰迪", "贵宾", "比熊", "柴犬", "哈士奇", "二哈", "萨摩耶", "拉布拉多",
	"边牧", "边境牧羊犬", "博美", "法斗", "英斗", "雪纳瑞", "约克夏", "吉娃娃", "巴哥", "阿拉斯加",
	"德牧", "马犬", "腊肠", "西高地", "马尔济斯", "中华田园犬", "土狗", "串串", "比格", "雪橇犬", "杜宾", "罗威纳",
}

var otherSpeciesTerms = []string{
	"仓鼠", "兔子", "垂耳兔", "龙猫", "鹦鹉", "玄凤", "虎皮", "乌龟", "守宫", "蜥蜴", "豚鼠", "荷兰猪", "刺猬", "蜜袋鼯", "异宠",
}

var symptomDictionary = []string{
	"呕吐", "干呕", "吐黄水", "腹泻", "拉稀", "软便", "便血", "拉血", "食欲下降", "拒食",
	"精神萎靡", "打喷嚏", "流鼻涕", "咳嗽", "呼吸急促", "皮肤瘙痒", "脱毛", "猫癣", "耳螨",
	"泪痕", "眼屎多", "尿频", "尿血", "便秘", "口臭", "口炎", "发烧", "跛行", "发抖",
}

// ExtractSlotsFromText 确定性规则槽位抽取器：从用户自然语言中提取基础档案、问诊与营养槽位
func ExtractSlotsFromText(text string, state *SessionState) []string {
	if state == nil {
		return []string{}
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return []string{}
	}
	updated := make([]string, 0, 8)
	mark := func(key string) {
		for _, exist := range updated {
			if exist == key {
				return
			}
		}
		updated = append(updated, key)
	}

	// 1. 物种与品种
	for _, breed := range catBreeds {
		if strings.Contains(trimmed, breed) {
			if state.Profile.Species == "" {
				state.Profile.Species = SpeciesCat
				mark("profile.species")
			}
			if state.Profile.Breed == "" {
				state.Profile.Breed = breed
				mark("profile.breed")
			}
			break
		}
	}
	for _, breed := range dogBreeds {
		if strings.Contains(trimmed, breed) {
			if state.Profile.Species == "" {
				state.Profile.Species = SpeciesDog
				mark("profile.species")
			}
			if state.Profile.Breed == "" {
				state.Profile.Breed = breed
				mark("profile.breed")
			}
			break
		}
	}
	for _, exotic := range otherSpeciesTerms {
		if strings.Contains(trimmed, exotic) {
			if state.Profile.Species == "" {
				state.Profile.Species = SpeciesOther
				mark("profile.species")
			}
			if state.Profile.Breed == "" && exotic != "异宠" {
				state.Profile.Breed = exotic
				mark("profile.breed")
			}
			break
		}
	}
	if state.Profile.Species == "" {
		if containsAnyWord(trimmed, []string{"猫咪", "公猫", "母猫", "小猫", "幼猫", "大猫", "猫", "喵"}) {
			state.Profile.Species = SpeciesCat
			mark("profile.species")
		} else if containsAnyWord(trimmed, []string{"狗狗", "公狗", "母狗", "小狗", "幼犬", "成犬", "狗", "汪"}) {
			state.Profile.Species = SpeciesDog
			mark("profile.species")
		}
	}

	// 性别
	if state.Profile.Gender == "" {
		if containsAnyWord(trimmed, []string{"公猫", "公狗", "男孩", "小伙子", "公的"}) {
			state.Profile.Gender = "MALE"
			mark("profile.gender")
		} else if containsAnyWord(trimmed, []string{"母猫", "母狗", "女孩", "姑娘", "母的"}) {
			state.Profile.Gender = "FEMALE"
			mark("profile.gender")
		}
	}

	// 2. 年龄
	if ageText, months, ok := parseAge(trimmed); ok {
		if state.Profile.Age == "" || state.Profile.Age == "未知" {
			state.Profile.Age = ageText
			if months > 0 {
				m := months
				state.Profile.AgeMonths = &m
			}
			mark("profile.age")
		}
	}

	// 3. 体重（支持 kg/公斤/千克 与 斤 自动换算）
	if w, ok := parseWeightKg(trimmed); ok {
		val := roundOneDecimal(w)
		state.Profile.WeightKg = &val
		mark("profile.weightKg")
	}

	// 4. 是否绝育
	if containsAnyWord(trimmed, []string{"未绝育", "没绝育", "没有绝育", "还没绝育", "不绝育"}) {
		v := false
		state.Profile.Neutered = &v
		mark("profile.neutered")
	} else if containsAnyWord(trimmed, []string{"已绝育", "绝育了", "做过绝育", "去势", "绝育过"}) {
		v := true
		state.Profile.Neutered = &v
		mark("profile.neutered")
	}

	// 5. 问诊专属槽位抽取
	matchedTags := make([]string, 0)
	normalized := normalizeForMatch(trimmed)
	for _, tag := range symptomDictionary {
		if containsActive(normalized, normalizeForMatch(tag)) {
			matchedTags = append(matchedTags, tag)
		}
	}
	if len(matchedTags) > 0 {
		state.Medical.SymptomTags = appendUniqueStrings(state.Medical.SymptomTags, matchedTags...)
		if state.Medical.ChiefComplaint == "" {
			state.Medical.ChiefComplaint = truncateRunes(trimmed, 180)
			mark("medical.chiefComplaint")
		} else {
			mark("medical.symptomTags")
		}
	} else if state.Mode == domain.AIModeMedical && state.Medical.ChiefComplaint == "" && len([]rune(trimmed)) >= 4 && !isOnlyBasicInfo(trimmed) {
		state.Medical.ChiefComplaint = truncateRunes(trimmed, 180)
		mark("medical.chiefComplaint")
	}

	// 持续时间（先剔除年龄表达片段，防止“3个月大”误匹配为持续时间）
	if state.Medical.Duration == "" {
		cleanedForDuration := reAgeYearMon.ReplaceAllString(trimmed, " ")
		cleanedForDuration = reAgeYear.ReplaceAllString(cleanedForDuration, " ")
		cleanedForDuration = reAgeMonth.ReplaceAllString(cleanedForDuration, " ")
		cleanedForDuration = reAgeWeek.ReplaceAllString(cleanedForDuration, " ")
		if m := reDuration.FindString(cleanedForDuration); m != "" {
			state.Medical.Duration = strings.TrimSpace(m)
			mark("medical.duration")
		}
	}

	// 生命体征四核心（支持整体正常快捷句，如“精神食欲喝水大小便都正常”“吃喝拉撒正常”）
	if containsAnyWord(trimmed, []string{"吃喝拉撒正常", "吃喝拉撒都正常", "精神食欲大小便都正常", "其他都正常", "体征都正常"}) {
		if state.Medical.VitalSigns.MentalState == "" {
			state.Medical.VitalSigns.MentalState = "精神正常"
			mark("medical.vitalSigns.mentalState")
		}
		if state.Medical.VitalSigns.Appetite == "" {
			state.Medical.VitalSigns.Appetite = "食欲正常"
			mark("medical.vitalSigns.appetite")
		}
		if state.Medical.VitalSigns.WaterIntake == "" {
			state.Medical.VitalSigns.WaterIntake = "饮水正常"
			mark("medical.vitalSigns.waterIntake")
		}
		if state.Medical.VitalSigns.Excretion == "" {
			state.Medical.VitalSigns.Excretion = "大小便正常"
			mark("medical.vitalSigns.excretion")
		}
	}

	if v := extractMentalState(trimmed); v != "" {
		state.Medical.VitalSigns.MentalState = v
		mark("medical.vitalSigns.mentalState")
	}
	if v := extractAppetite(trimmed); v != "" {
		state.Medical.VitalSigns.Appetite = v
		mark("medical.vitalSigns.appetite")
	}
	if v := extractWaterIntake(trimmed); v != "" {
		state.Medical.VitalSigns.WaterIntake = v
		mark("medical.vitalSigns.waterIntake")
	}
	if v := extractExcretion(trimmed); v != "" {
		state.Medical.VitalSigns.Excretion = v
		mark("medical.vitalSigns.excretion")
	}

	// 疫苗驱虫 / 既往病史 / 疑似误食
	if v := extractVaccineDeworm(trimmed); v != "" {
		state.Medical.History.VaccineDeworm = v
		mark("medical.history.vaccineDeworm")
	}
	if v := extractPastHistory(trimmed); v != "" {
		state.Medical.History.PastHistory = v
		if state.Profile.MedicalHistory == "" {
			state.Profile.MedicalHistory = v
		}
		mark("medical.history.pastHistory")
	}
	if v := extractSuspectedIngestion(trimmed); v != "" {
		state.Medical.History.SuspectedIngestion = v
		mark("medical.history.suspectedIngestion")
	}

	// 6. 营养专属槽位抽取
	if g := extractNutritionGoal(trimmed); g != "" {
		state.Nutrition.Goal = g
		mark("nutrition.goal")
	}
	if m := reCurrentDiet.FindString(trimmed); m != "" {
		state.Nutrition.CurrentDiet = strings.TrimSpace(m)
		mark("nutrition.currentDiet")
	} else if state.Mode == domain.AIModeNutrition && state.Nutrition.CurrentDiet == "" && containsAnyWord(trimmed, []string{"猫粮", "狗粮", "皇家", "渴望", "爱肯拿", "百利", "网易严选", "诚实一口", "蓝氏", "冻干", "主食罐", "自制"}) {
		state.Nutrition.CurrentDiet = truncateRunes(trimmed, 120)
		mark("nutrition.currentDiet")
	}
	if act := extractActivityLevel(trimmed); act != "" {
		state.Nutrition.ActivityLevel = act
		mark("nutrition.activityLevel")
	}
	if bcs := extractBodyCondition(trimmed); bcs != "" {
		state.Nutrition.BodyCondition = bcs
		mark("nutrition.bodyCondition")
	}
	if restr := extractDietaryRestrictions(trimmed); restr != "" {
		state.Nutrition.DietaryRestrictions = restr
		mark("nutrition.dietaryRestrictions")
	}

	return updated
}

// ApplySlotPatch 将前端表单或结构化补丁增量合并进状态机
func ApplySlotPatch(state *SessionState, patch SlotPatch) []string {
	if state == nil {
		return []string{}
	}
	updated := make([]string, 0, 8)
	mark := func(key string) { updated = append(updated, key) }

	if patch.Mode != nil {
		m := strings.ToUpper(strings.TrimSpace(*patch.Mode))
		if m == domain.AIModeMedical || m == domain.AIModeNutrition || m == domain.AIModeAuto {
			state.Mode = m
			mark("mode")
		}
	}
	if patch.Species != nil {
		if sp := normalizeSpecies(*patch.Species); sp != "" {
			state.Profile.Species = sp
			mark("profile.species")
		}
	}
	if patch.Breed != nil && strings.TrimSpace(*patch.Breed) != "" {
		state.Profile.Breed = strings.TrimSpace(*patch.Breed)
		mark("profile.breed")
	}
	if patch.Age != nil && strings.TrimSpace(*patch.Age) != "" {
		state.Profile.Age = strings.TrimSpace(*patch.Age)
		if _, months, ok := parseAge(state.Profile.Age); ok && months > 0 {
			m := months
			state.Profile.AgeMonths = &m
		}
		mark("profile.age")
	}
	if patch.AgeMonths != nil && *patch.AgeMonths > 0 {
		m := *patch.AgeMonths
		state.Profile.AgeMonths = &m
		if state.Profile.Age == "" {
			if m >= 12 {
				state.Profile.Age = fmt.Sprintf("%d岁", m/12)
			} else {
				state.Profile.Age = fmt.Sprintf("%d个月", m)
			}
		}
		mark("profile.age")
	}
	if patch.WeightKg != nil && *patch.WeightKg > 0 && *patch.WeightKg <= 150 {
		w := roundOneDecimal(*patch.WeightKg)
		state.Profile.WeightKg = &w
		mark("profile.weightKg")
	}
	if patch.Neutered != nil {
		v := *patch.Neutered
		state.Profile.Neutered = &v
		mark("profile.neutered")
	}
	if patch.Gender != nil && strings.TrimSpace(*patch.Gender) != "" {
		state.Profile.Gender = strings.TrimSpace(*patch.Gender)
		mark("profile.gender")
	}
	if patch.Allergies != nil && strings.TrimSpace(*patch.Allergies) != "" {
		state.Profile.Allergies = strings.TrimSpace(*patch.Allergies)
		if state.Nutrition.DietaryRestrictions == "" {
			state.Nutrition.DietaryRestrictions = state.Profile.Allergies
		}
		mark("profile.allergies")
	}
	if patch.MedicalHistory != nil && strings.TrimSpace(*patch.MedicalHistory) != "" {
		state.Profile.MedicalHistory = strings.TrimSpace(*patch.MedicalHistory)
		if state.Medical.History.PastHistory == "" {
			state.Medical.History.PastHistory = state.Profile.MedicalHistory
		}
		mark("profile.medicalHistory")
	}
	if patch.ChiefComplaint != nil && strings.TrimSpace(*patch.ChiefComplaint) != "" {
		state.Medical.ChiefComplaint = strings.TrimSpace(*patch.ChiefComplaint)
		mark("medical.chiefComplaint")
	}
	if len(patch.SymptomTags) > 0 {
		state.Medical.SymptomTags = appendUniqueStrings(state.Medical.SymptomTags, patch.SymptomTags...)
		mark("medical.symptomTags")
	}
	if patch.Duration != nil && strings.TrimSpace(*patch.Duration) != "" {
		state.Medical.Duration = strings.TrimSpace(*patch.Duration)
		mark("medical.duration")
	}
	if patch.MentalState != nil && strings.TrimSpace(*patch.MentalState) != "" {
		state.Medical.VitalSigns.MentalState = strings.TrimSpace(*patch.MentalState)
		mark("medical.vitalSigns.mentalState")
	}
	if patch.Appetite != nil && strings.TrimSpace(*patch.Appetite) != "" {
		state.Medical.VitalSigns.Appetite = strings.TrimSpace(*patch.Appetite)
		mark("medical.vitalSigns.appetite")
	}
	if patch.WaterIntake != nil && strings.TrimSpace(*patch.WaterIntake) != "" {
		state.Medical.VitalSigns.WaterIntake = strings.TrimSpace(*patch.WaterIntake)
		mark("medical.vitalSigns.waterIntake")
	}
	if patch.Excretion != nil && strings.TrimSpace(*patch.Excretion) != "" {
		state.Medical.VitalSigns.Excretion = strings.TrimSpace(*patch.Excretion)
		mark("medical.vitalSigns.excretion")
	}
	if patch.VaccineDeworm != nil && strings.TrimSpace(*patch.VaccineDeworm) != "" {
		state.Medical.History.VaccineDeworm = strings.TrimSpace(*patch.VaccineDeworm)
		mark("medical.history.vaccineDeworm")
	}
	if patch.PastHistory != nil && strings.TrimSpace(*patch.PastHistory) != "" {
		state.Medical.History.PastHistory = strings.TrimSpace(*patch.PastHistory)
		mark("medical.history.pastHistory")
	}
	if patch.SuspectedIngestion != nil && strings.TrimSpace(*patch.SuspectedIngestion) != "" {
		state.Medical.History.SuspectedIngestion = strings.TrimSpace(*patch.SuspectedIngestion)
		mark("medical.history.suspectedIngestion")
	}
	if patch.NutritionGoal != nil && strings.TrimSpace(*patch.NutritionGoal) != "" {
		if g := normalizeNutritionGoal(*patch.NutritionGoal); g != "" {
			state.Nutrition.Goal = g
			mark("nutrition.goal")
		}
	}
	if patch.CurrentDiet != nil && strings.TrimSpace(*patch.CurrentDiet) != "" {
		state.Nutrition.CurrentDiet = strings.TrimSpace(*patch.CurrentDiet)
		mark("nutrition.currentDiet")
	}
	if patch.ActivityLevel != nil && strings.TrimSpace(*patch.ActivityLevel) != "" {
		if a := normalizeActivity(*patch.ActivityLevel); a != "" {
			state.Nutrition.ActivityLevel = a
			mark("nutrition.activityLevel")
		}
	}
	if patch.BodyCondition != nil && strings.TrimSpace(*patch.BodyCondition) != "" {
		if b := normalizeBCS(*patch.BodyCondition); b != "" {
			state.Nutrition.BodyCondition = b
			mark("nutrition.bodyCondition")
		}
	}
	if patch.DietaryRestrictions != nil && strings.TrimSpace(*patch.DietaryRestrictions) != "" {
		state.Nutrition.DietaryRestrictions = strings.TrimSpace(*patch.DietaryRestrictions)
		mark("nutrition.dietaryRestrictions")
	}
	return updated
}

func parseAge(text string) (string, int, bool) {
	if m := reAgeYearMon.FindStringSubmatch(text); len(m) == 3 {
		y, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		if y >= 0 && y <= 35 && mo >= 0 && mo < 12 {
			return fmt.Sprintf("%d岁%d个月", y, mo), y*12 + mo, true
		}
	}
	if m := reAgeYear.FindStringSubmatch(text); len(m) == 2 {
		f, err := strconv.ParseFloat(m[1], 64)
		if err == nil && f > 0 && f <= 35 {
			months := int(math.Round(f * 12))
			if f == math.Trunc(f) {
				return fmt.Sprintf("%d岁", int(f)), months, true
			}
			return fmt.Sprintf("%.1f岁", f), months, true
		}
	}
	if m := reAgeMonth.FindStringSubmatch(text); len(m) == 2 {
		mo, _ := strconv.Atoi(m[1])
		if mo > 0 && mo <= 240 {
			return fmt.Sprintf("%d个月", mo), mo, true
		}
	}
	if m := reAgeWeek.FindStringSubmatch(text); len(m) == 2 {
		w, _ := strconv.Atoi(m[1])
		if w > 0 && w <= 52 {
			months := int(math.Max(1, math.Round(float64(w)/4.0)))
			return fmt.Sprintf("%d周", w), months, true
		}
	}
	// 中文数字常见年龄表达
	cnAges := []struct {
		phrase string
		label  string
		months int
	}{
		{"半岁", "6个月", 6},
		{"一岁半", "1.5岁", 18},
		{"两岁半", "2.5岁", 30},
		{"一岁", "1岁", 12},
		{"两岁", "2岁", 24},
		{"三岁", "3岁", 36},
		{"四岁", "4岁", 48},
		{"五岁", "5岁", 60},
		{"六岁", "6岁", 72},
		{"七岁", "7岁", 84},
		{"八岁", "8岁", 96},
		{"九岁", "9岁", 108},
		{"十岁", "10岁", 120},
		{"两个月", "2个月", 2},
		{"三个月", "3个月", 3},
		{"四个月", "4个月", 4},
		{"五个月", "5个月", 5},
		{"六个月", "6个月", 6},
		{"七个月", "7个月", 7},
		{"八个月", "8个月", 8},
		{"九个月", "9个月", 9},
		{"十个月", "10个月", 10},
	}
	for _, item := range cnAges {
		if strings.Contains(text, item.phrase) {
			return item.label, item.months, true
		}
	}
	return "", 0, false
}

func parseWeightKg(text string) (float64, bool) {
	if m := reWeightKg.FindStringSubmatch(text); len(m) == 2 {
		w, err := strconv.ParseFloat(m[1], 64)
		if err == nil && w > 0.05 && w <= 150 {
			return w, true
		}
	}
	if m := reWeightJin.FindStringSubmatch(text); len(m) == 2 {
		jin, err := strconv.ParseFloat(m[1], 64)
		if err == nil && jin > 0.1 && jin <= 300 {
			return jin / 2.0, true
		}
	}
	return 0, false
}

func extractMentalState(text string) string {
	switch {
	case containsAnyWord(text, []string{"精神萎靡", "没精神", "精神很差", "精神差", "嗜睡", "懒洋洋", "躲起来", "蔫了", "不爱动弹"}):
		return "精神萎靡/偏弱"
	case containsAnyWord(text, []string{"精神焦躁", "坐立不安", "烦躁", "一直叫"}):
		return "焦躁不安"
	case containsAnyWord(text, []string{"精神很好", "精神不错", "精神正常", "精神还可以", "精神还行", "活蹦乱跳", "精神挺好"}):
		return "精神正常"
	}
	return ""
}

func extractAppetite(text string) string {
	switch {
	case containsAnyWord(text, []string{"完全不吃", "拒食", "不吃东西", "一点不吃", "滴水不进", "一口不吃"}):
		return "完全拒食"
	case containsAnyWord(text, []string{"食欲下降", "食欲不好", "胃口差", "吃得少", "不太爱吃", "挑食不吃", "食欲减退"}):
		return "食欲下降"
	case containsAnyWord(text, []string{"食欲正常", "食欲很好", "胃口好", "正常进食", "能吃", "吃得挺香", "食欲还行"}):
		return "食欲正常"
	}
	return ""
}

func extractWaterIntake(text string) string {
	switch {
	case containsAnyWord(text, []string{"不喝水", "拒绝喝水", "没喝水", "滴水不进"}):
		return "拒绝饮水"
	case containsAnyWord(text, []string{"喝水少", "饮水减少", "不太爱喝水", "喝水很少"}):
		return "饮水减少"
	case containsAnyWord(text, []string{"大量喝水", "一直喝水", "多饮", "喝很多水", "喝水特别多"}):
		return "饮水明显增多"
	case containsAnyWord(text, []string{"喝水正常", "饮水正常", "正常喝水", "喝水还行"}):
		return "饮水正常"
	}
	return ""
}

func extractExcretion(text string) string {
	switch {
	case containsAnyWord(text, []string{"拉血", "便血", "黑便"}):
		return "血便/黑便"
	case containsAnyWord(text, []string{"拉水", "剧烈腹泻", "水样便"}):
		return "水样腹泻"
	case containsAnyWord(text, []string{"拉稀", "腹泻", "拉肚子", "软便", "不成形"}):
		return "软便/腹泻"
	case containsAnyWord(text, []string{"便秘", "拉不出屎", "几天没大便", "没拉屎"}):
		return "便秘/排便困难"
	case containsAnyWord(text, []string{"尿血", "尿频", "尿少", "尿团很小"}):
		return "排尿异常（尿频/尿少/尿血）"
	case containsAnyWord(text, []string{"大小便正常", "排便正常", "便便正常", "拉屎正常", "排尿正常", "二便正常"}):
		return "大小便正常"
	}
	return ""
}

func extractVaccineDeworm(text string) string {
	hasVac := containsAnyWord(text, []string{"疫苗", "妙三多", "狂犬", "四联", "六联", "八联"})
	hasDeworm := containsAnyWord(text, []string{"驱虫", "大宠爱", "海乐妙", "爱沃克", "拜宠清", "福来恩"})
	if !hasVac && !hasDeworm {
		return ""
	}
	parts := make([]string, 0, 2)
	if hasVac {
		if containsAnyWord(text, []string{"没打疫苗", "未打疫苗", "疫苗不全", "还没打疫苗", "未免疫"}) {
			parts = append(parts, "疫苗未完成")
		} else {
			parts = append(parts, "已按期接种疫苗")
		}
	}
	if hasDeworm {
		if containsAnyWord(text, []string{"没驱虫", "未驱虫", "很久没驱虫", "忘记驱虫"}) {
			parts = append(parts, "近期未驱虫")
		} else {
			parts = append(parts, "已定期驱虫")
		}
	}
	return strings.Join(parts, "，")
}

func extractPastHistory(text string) string {
	if containsAnyWord(text, []string{"无既往病史", "没有病史", "无病史", "以前很健康", "平时健康", "没有慢性病"}) {
		return "无明确既往病史"
	}
	diseases := []string{"肾病", "肾衰", "胰腺炎", "糖尿病", "心脏病", "肥厚性心肌病", "尿结石", "膀胱炎", "猫传腹", "猫瘟", "细小", "口炎", "哮喘", "甲亢", "癫痫", "皮肤病"}
	found := make([]string, 0)
	for _, d := range diseases {
		if strings.Contains(text, d) {
			found = append(found, d)
		}
	}
	if len(found) > 0 {
		return "既往相关病史：" + strings.Join(found, "、")
	}
	return ""
}

func extractSuspectedIngestion(text string) string {
	if containsAnyWord(text, []string{"没有误食", "没乱吃", "没误食", "不可能误食", "没偷吃", "排除误食", "没有乱吃"}) {
		return "否认疑似误食"
	}
	if containsAnyWord(text, []string{"翻垃圾桶", "可能吃了", "疑似误食", "偷吃了", "吃了地上的", "吃了变质", "吃错东西", "啃了塑料", "啃了线"}) {
		return "存在疑似误食/乱食史"
	}
	return ""
}

func extractNutritionGoal(text string) string {
	switch {
	case containsAnyWord(text, []string{"减肥", "减重", "瘦身", "控制体重", "太胖", "超重"}):
		return NutritionGoalWeightLoss
	case containsAnyWord(text, []string{"增肥", "增重", "太瘦", "长肉", "偏瘦"}):
		return NutritionGoalWeightGain
	case containsAnyWord(text, []string{"处方粮", "泌尿", "肾脏", "低脂", "低敏", "胰腺炎", "怀孕", "哺乳", "术后", "老年护理"}):
		return NutritionGoalSpecialCare
	case containsAnyWord(text, []string{"选粮", "换粮", "喂多少", "吃多少", "食量", "日常喂养", "营养搭配", "配比", "食谱"}):
		return NutritionGoalDaily
	}
	return ""
}

func extractActivityLevel(text string) string {
	switch {
	case containsAnyWord(text, []string{"不爱动", "很少运动", "整天睡", "宅在室内", "活动量低", "低活动"}):
		return ActivityLow
	case containsAnyWord(text, []string{"精力旺盛", "运动量大", "每天跑", "跑酷", "活动量高", "高活动", "户外运动多"}):
		return ActivityHigh
	case containsAnyWord(text, []string{"活动量中等", "活动正常", "每天遛", "适中", "正常活动"}):
		return ActivityMedium
	}
	return ""
}

func extractBodyCondition(text string) string {
	switch {
	case containsAnyWord(text, []string{"严重肥胖", "很胖", "大胖", "肥胖", "太肥"}):
		return BCSObese
	case containsAnyWord(text, []string{"偏胖", "微胖", "有点胖", "超重", "圆润"}):
		return BCSOverweight
	case containsAnyWord(text, []string{"偏瘦", "太瘦", "很瘦", "摸得到肋骨", "瘦弱"}):
		return BCSUnderweight
	case containsAnyWord(text, []string{"体型标准", "体型适中", "体重标准", "身材标准", "标准体型"}):
		return BCSIdeal
	}
	return ""
}

func extractDietaryRestrictions(text string) string {
	if containsAnyWord(text, []string{"无过敏", "不过敏", "没有过敏", "没忌口", "不挑食", "无忌口", "没有忌口"}) {
		return "无已知食物过敏或禁忌"
	}
	allergens := []string{"鸡肉过敏", "牛肉过敏", "鱼肉过敏", "海鲜过敏", "谷物过敏", "乳糖不耐", "玻璃胃", "肠胃敏感", "软便体质", "易泪痕", "泌尿敏感", "低脂需求", "肾脏负担"}
	found := make([]string, 0)
	for _, a := range allergens {
		if strings.Contains(text, a) {
			found = append(found, a)
		}
	}
	if len(found) > 0 {
		return strings.Join(found, "、")
	}
	return ""
}

func normalizeSpecies(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case SpeciesCat, "猫", "猫咪":
		return SpeciesCat
	case SpeciesDog, "狗", "狗狗", "犬":
		return SpeciesDog
	case SpeciesOther, "小宠", "异宠", "其他":
		return SpeciesOther
	default:
		return ""
	}
}

func normalizeNutritionGoal(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case NutritionGoalDaily, "日常喂养", "选粮":
		return NutritionGoalDaily
	case NutritionGoalWeightLoss, "减肥", "减重":
		return NutritionGoalWeightLoss
	case NutritionGoalWeightGain, "增肥", "增重":
		return NutritionGoalWeightGain
	case NutritionGoalSpecialCare, "特殊护理", "处方护理":
		return NutritionGoalSpecialCare
	default:
		return ""
	}
}

func normalizeActivity(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case ActivityLow, "低":
		return ActivityLow
	case ActivityMedium, "中", "中等":
		return ActivityMedium
	case ActivityHigh, "高":
		return ActivityHigh
	default:
		return ""
	}
}

func normalizeBCS(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case BCSUnderweight, "偏瘦":
		return BCSUnderweight
	case BCSIdeal, "标准":
		return BCSIdeal
	case BCSOverweight, "偏胖":
		return BCSOverweight
	case BCSObese, "肥胖":
		return BCSObese
	default:
		return ""
	}
}

func containsAnyWord(text string, words []string) bool {
	for _, w := range words {
		if strings.Contains(text, w) {
			return true
		}
	}
	return false
}

func appendUniqueStrings(dst []string, items ...string) []string {
	if dst == nil {
		dst = []string{}
	}
	seen := make(map[string]struct{}, len(dst))
	for _, s := range dst {
		seen[s] = struct{}{}
	}
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		dst = append(dst, item)
	}
	return dst
}

func isOnlyBasicInfo(text string) bool {
	return containsAnyWord(text, []string{"公斤", "kg", "斤", "绝育", "岁", "个月"}) &&
		!containsAnyWord(text, []string{"吐", "拉", "咳", "痛", "痒", "肿", "血", "吃", "喝", "尿", "睡", "抖"})
}

func truncateRunes(s string, max int) string {
	runes := []rune(strings.TrimSpace(s))
	if len(runes) <= max {
		return string(runes)
	}
	return string(runes[:max]) + "..."
}

func roundOneDecimal(v float64) float64 {
	return math.Round(v*10) / 10
}

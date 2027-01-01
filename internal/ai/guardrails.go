package ai

import (
	"fmt"
	"strings"
	"unicode"

	"wangmiao/pet-backend/internal/domain"
)

const MedicalDisclaimer = "【合规提示】以上 AI 分诊与护理建议仅供健康参考，不能替代执业兽医的面对面检查、化验与确诊；如症状持续或加重，请尽快前往正规宠物医院。"

type emergencyRule struct {
	Code             string
	Category         string
	Title            string
	DirectTerms      []string
	ComboGroups      [][]string // 任一组合内所有分组均命中即触发
	RequireCat       bool
	RequireJuvenile  bool
	FirstAidSteps    []string
	ForbiddenActions []string
	RecommendAction  string
}

var negationMarkers = []string{
	"没有", "没吃", "没碰", "未吃", "未见", "并未", "不是", "并非", "否认", "排除", "不会", "不存在", "未出现", "未发生", "没出现", "没有出现", "没",
}

// ingestionVerbTerms 用于判断用户是否在描述误食/吞食/啃咬动作，避免单纯询问“狗能吃巧克力吗”误报为已误食急救
var ingestionVerbTerms = []string{
	"误食", "吃了", "偷吃", "吞了", "吞下", "啃了", "咬了", "舔了", "喝了", "喂了", "吃掉", "咽下", "吃下去", "吞下去", "吃了一", "吃了点", "吃了半", "吃了几", "吃进",
}

// 急危重症前置安全规则库（按高致命风险优先级排列）
var emergencyRules = []emergencyRule{
	{
		Code:        "TOXIN_RODENTICIDE",
		Category:    "TOXIN",
		Title:       "疑似误食毒鼠药/杀虫剂/防冻液等剧毒物",
		DirectTerms: []string{"老鼠药", "鼠药", "灭鼠药", "杀虫剂", "百草枯", "除草剂", "敌敌畏", "防冻液", "乙二醇", "蟑螂药", "毒饵"},
		FirstAidSteps: []string{
			"立即禁食禁水，防止毒物进一步吸收或引发误吸。",
			"务必保留残留毒物、外包装袋（拍照记录成分表）及呕吐物，立即带往医院供兽医对症解毒。",
			"记录误食时间与预估摄入量，立即联系并前往最近的 24 小时宠物急诊医院。",
		},
		ForbiddenActions: []string{
			"切勿在家等待“观察一晚”，抗凝血/神经类鼠药存在潜伏期，越早洗胃/解毒存活率越高。",
			"切勿盲目灌浓盐水或强行催吐，腐蚀性或意识不清时催吐会导致窒息与食道灼伤。",
		},
		RecommendAction: "立刻前往最近的 24 小时宠物急诊医院（建议出发前电话通知医院准备洗胃与解毒剂）。",
	},
	{
		Code:        "TOXIN_HUMAN_DRUG",
		Category:    "TOXIN",
		Title:       "疑似误食人用解热镇痛药/感冒药",
		DirectTerms: []string{"布洛芬", "对乙酰氨基酚", "扑热息痛", "泰诺", "感康", "白加黑", "阿司匹林", "999感冒灵", "人用感冒药", "感冒药", "芬必得", "散利痛"},
		FirstAidSteps: []string{
			"立即停止喂食喂水，确认缺失药片数量并拍下药品说明书与剂量规格。",
			"对乙酰氨基酚对猫咪具极高致死性，布洛芬可致犬猫急性肾衰与胃穿孔，请立刻送往 24 小时宠物急诊。",
		},
		ForbiddenActions: []string{
			"切勿自行喂牛奶、灌肥皂水或使用其他人类药物“中和”。",
		},
		RecommendAction: "立即携带药品包装前往 24 小时宠物急诊医院进行专业催吐/活性炭吸附与护肝肾治疗。",
	},
	{
		Code:        "TOXIN_LILY",
		Category:    "TOXIN",
		Title:       "疑似接触或误食百合花等剧毒植物",
		DirectTerms: []string{"百合花", "啃百合", "吃百合", "舔百合", "百合花粉", "水仙花", "滴水观音", "郁金香球茎", "苏铁"},
		FirstAidSteps: []string{
			"立即将宠物隔离有毒植物，用温湿毛巾轻拭口鼻与毛发上残留的花粉（防止继续舔舐）。",
			"百合全株（含花粉与花瓶水）对猫咪有极强急性肾毒性，即使少量舔舐也需立即前往 24 小时急诊输液利尿与肾功监测。",
			"拍照保留植物品种与被啃咬痕迹，方便急诊医生判断毒理。",
		},
		ForbiddenActions: []string{
			"切勿心存侥幸等待症状出现——出现无尿或呕吐时往往已造成不可逆肾损伤。",
		},
		RecommendAction: "立即前往 24 小时宠物急诊医院进行去毒与静脉输液保护肾脏。",
	},
	{
		Code:        "TOXIN_CHOCOLATE",
		Category:    "TOXIN",
		Title:       "疑似误食巧克力/可可制品（可可碱中毒风险）",
		DirectTerms: []string{"巧克力", "可可粉", "黑巧", "巧克力蛋糕", "巧克力饼干"},
		FirstAidSteps: []string{
			"立即禁食禁水，立刻确认巧克力种类（黑巧/烘焙可可毒性远高于牛奶巧）、可可含量及大致克数。",
			"拍下包装配料表与营养成分表，结合宠物体重立即前往 24 小时宠物急诊评估催吐与活性炭干预。",
			"途中密切观察是否出现心率过快、躁动、颤抖或呕吐。",
		},
		ForbiddenActions: []string{
			"切勿自行灌盐水催吐，高浓度盐水可能导致犬猫致命性高钠血症。",
		},
		RecommendAction: "黄金干预期为误食后 2 小时内，请立即前往 24 小时宠物急诊医院。",
	},
	{
		Code:        "TOXIN_GRAPE",
		Category:    "TOXIN",
		Title:       "疑似误食葡萄/葡萄干（急性肾损伤风险）",
		DirectTerms: []string{"葡萄干", "吃葡萄", "误食葡萄", "提子"},
		ComboGroups: [][]string{
			{"葡萄"},
			ingestionVerbTerms,
		},
		FirstAidSteps: []string{
			"立即禁食禁水，估算吃下的颗数与误食时间。",
			"葡萄/葡萄干对犬猫（尤其犬类）个体敏感度差异大，极少量也可能诱发急性肾衰竭，请立刻前往急诊处理。",
			"保留呕吐物或残渣拍照备查。",
		},
		ForbiddenActions: []string{
			"切勿等待 24 小时看精神状态，早期去毒与 48 小时肾功能监测是关键。",
		},
		RecommendAction: "立即前往最近的 24 小时宠物急诊医院进行催吐与肾脏保护。",
	},
	{
		Code:        "TOXIN_XYLITOL",
		Category:    "TOXIN",
		Title:       "疑似误食木糖醇（急性低血糖与肝衰竭风险）",
		DirectTerms: []string{"木糖醇", "无糖口香糖", "益达口香糖"},
		FirstAidSteps: []string{
			"立即禁食并核对包装配料表与摄入量。",
			"木糖醇可在 15-60 分钟内诱发犬类严重低血糖甚至急性肝坏死，请争分夺秒送往 24 小时宠物急诊监测血糖与肝功。",
		},
		ForbiddenActions: []string{
			"若宠物已出现虚弱、摇晃或抽搐，切勿强行灌水以防呛咳窒息。",
		},
		RecommendAction: "立即前往 24 小时宠物急诊医院，必要时由急诊静脉补充葡萄糖。",
	},
	{
		Code:        "TOXIN_ALLIUM",
		Category:    "TOXIN",
		Title:       "疑似误食洋葱/大蒜等葱属植物（溶血风险）",
		DirectTerms: []string{"误食洋葱", "吃了洋葱", "误食大蒜", "吃了大蒜", "洋葱中毒", "大蒜中毒"},
		ComboGroups: [][]string{
			{"洋葱", "大蒜", "蒜头", "韭菜", "大葱"},
			ingestionVerbTerms,
		},
		FirstAidSteps: []string{
			"立即停止继续进食，记录摄入量与进食时间，保留食物照片。",
			"葱属植物可引起犬猫红细胞氧化损伤与溶血性贫血，请尽快就医评估催吐与血常规复查。",
		},
		ForbiddenActions: []string{
			"切勿自行喂食止血药或人用补血药。",
		},
		RecommendAction: "尽快前往宠物急诊医院评估去毒与血细胞压积监测。",
	},
	{
		Code:        "CHOKING_FOREIGN_BODY",
		Category:    "TOXIN",
		Title:       "疑似异物卡喉/窒息/尖锐异物吞食",
		DirectTerms: []string{"异物卡喉", "卡喉", "卡嗓子", "骨头卡住", "卡住喘不上气", "吞了针", "吞针", "吃进针", "窒息"},
		ComboGroups: [][]string{
			{"卡住", "卡在喉咙", "咽不下", "吞了骨头", "吞了线", "吞了异物"},
			{"喘不上气", "发紫", "干呕", "挠嘴", "流口水", "呼吸困难", "咳不出"},
		},
		FirstAidSteps: []string{
			"保持冷静，立即禁食禁水，保持宠物头部伸展、呼吸道通畅。",
			"仅在肉眼清晰可见口腔浅处异物且宠物配合时小心取出，否则立即送往 24 小时急诊内镜或手术取出。",
		},
		ForbiddenActions: []string{
			"切勿用馒头/饭团强行往下噎，也不要徒手盲目深掏喉咙或强拉已吞入的线绳（可能割裂肠道）。",
		},
		RecommendAction: "立刻前往最近的 24 小时宠物急诊医院处理气道或消化道异物。",
	},
	{
		Code:        "URINARY_OBSTRUCTION",
		Category:    "CRITICAL_EMERGENCY",
		Title:       "高度疑似尿道阻塞/急性闭尿（可致高钾血症与肾衰）",
		DirectTerms: []string{"闭尿", "尿闭", "尿不出来", "拉不出尿", "排不出尿", "24小时无尿", "24小时没尿", "超过24小时无尿", "一天没尿", "两天没尿", "蹲砂无尿", "频繁蹲砂无尿"},
		ComboGroups: [][]string{
			{"频繁蹲砂", "一直蹲猫砂", "反复进出猫砂", "蹲盆", "一直刨砂", "排尿困难"},
			{"无尿", "没尿", "滴几滴", "一滴都", "尿不出", "惨叫", "嚎叫"},
		},
		FirstAidSteps: []string{
			"立即禁食（为可能需要镇静导尿做准备），尽量减少应激，轻柔放入航空箱。",
			"闭尿超过 24-48 小时极易引发高血钾心脏骤停与急性肾衰，必须立即前往 24 小时宠物急诊导尿减压。",
		},
		ForbiddenActions: []string{
			"绝对禁止用手用力按压或挤压宠物腹部/膀胱，极易导致充盈的膀胱破裂！",
			"切勿自行喂利尿药或强行灌水，会加速膀胱破裂风险。",
		},
		RecommendAction: "立刻前往 24 小时宠物急诊医院检查膀胱充盈度、肾功电解质并紧急导尿。",
	},
	{
		Code:        "RESPIRATORY_DISTRESS",
		Category:    "CRITICAL_EMERGENCY",
		Title:       "高度疑似急性呼吸窘迫/缺氧危象",
		DirectTerms: []string{"张口呼吸", "张嘴呼吸", "呼吸困难", "喘不上气", "舌头发紫", "牙龈发紫", "嘴唇发紫", "发绀", "肺水肿", "喘气非常急促"},
		FirstAidSteps: []string{
			"立刻保持环境安静、阴凉通风，减少一切搬动与惊吓应激（猫咪缺氧时强行保定极易诱发猝死）。",
			"立即禁食禁水，尽快将宠物平稳移入通风良好的航空箱，立刻送往具备吸氧舱的 24 小时宠物急诊医院。",
		},
		ForbiddenActions: []string{
			"切勿强行掰嘴喂水喂药，切勿将其紧紧抱在怀里压迫胸腔。",
		},
		RecommendAction: "刻不容缓！立刻前往具备吸氧与急诊急救能力的 24 小时宠物医院。",
	},
	{
		Code:        "NEUROLOGICAL_CRISIS",
		Category:    "CRITICAL_EMERGENCY",
		Title:       "高度疑似神经系统急症（连续抽搐/癫痫/昏迷休克）",
		DirectTerms: []string{"连续抽搐", "一直抽搐", "不停抽搐", "癫痫发作", "癫痫", "口吐白沫", "抽搐", "昏迷", "意识丧失", "叫不醒", "休克", "瞳孔散大"},
		FirstAidSteps: []string{
			"立即移开宠物周围坚硬尖锐物品，用毛巾垫在头部下方防撞伤，关暗灯光减少声光刺激。",
			"用手机录下 10-15 秒发作视频并记录发作持续时间，发作间隙立刻送往 24 小时宠物急诊医院。",
		},
		ForbiddenActions: []string{
			"抽搐时切勿将手指或硬物塞入宠物口中（易被严重咬伤或堵住气道）。",
			"意识不清时严禁灌水灌药，避免吸入性肺炎或窒息。",
		},
		RecommendAction: "若单次抽搐超过 3 分钟、24 小时内多次发作或意识未恢复，请立刻前往 24 小时宠物急诊。",
	},
	{
		Code:        "GDV_BLOAT",
		Category:    "CRITICAL_EMERGENCY",
		Title:       "高度疑似急性胃扩张-胃扭转（GDV，黄金抢救窗口极短）",
		DirectTerms: []string{"胃扭转", "腹部急剧胀大", "肚子急剧胀大", "肚子突然鼓胀", "肚子像气球"},
		ComboGroups: [][]string{
			{"腹部胀大", "肚子胀大", "肚子鼓", "腹胀", "肚子硬"},
			{"干呕", "吐不出来", "呕不出", "流口水", "坐立不安", "呼吸急促"},
		},
		FirstAidSteps: []string{
			"立即严格禁食禁水，减少剧烈跑动，立刻平托送往具备急诊手术条件的 24 小时宠物医院。",
			"出发前建议先致电急诊医院，提示疑似胃扩张/胃扭转以便提前准备 X 光与手术室。",
		},
		ForbiddenActions: []string{
			"严禁按揉肚子、严禁催吐或灌喂消食片/食用油。",
		},
		RecommendAction: "胃扭转可在数小时内致命，请立即前往 24 小时宠物急诊医院。",
	},
	{
		Code:        "SEVERE_TRAUMA_BLEEDING",
		Category:    "CRITICAL_EMERGENCY",
		Title:       "严重外伤/大出血/坠楼或车祸急症",
		DirectTerms: []string{"大出血", "流血不止", "血流不止", "喷血", "高空坠落", "坠楼", "摔下楼", "掉下楼", "车祸", "被车撞", "骨折外露", "开放性骨折"},
		FirstAidSteps: []string{
			"如有活动性外出血，使用干净纱布或毛巾持续直接按压出血部位止血（勿频繁揭开查看）。",
			"坠楼或车祸可能伴随内脏破裂、气胸或脊柱损伤，请用硬纸板/平板尽量平稳托起整体搬运，避免扭转脊柱。",
			"注意保暖防休克，立即送往 24 小时宠物急诊医院。",
		},
		ForbiddenActions: []string{
			"切勿强行拉扯脱位或骨折肢体，切勿给外伤宠物喂食人用止痛药。",
		},
		RecommendAction: "立即前往最近的 24 小时宠物急诊医院进行止血、影像排查与抗休克抢救。",
	},
	{
		Code:            "JUVENILE_ACUTE_GI",
		Category:        "CRITICAL_EMERGENCY",
		Title:           "幼宠急性剧烈呕吐腹泻伴萎靡（警惕猫瘟/细小/急性脱水低血糖）",
		RequireJuvenile: true,
		ComboGroups: [][]string{
			{"幼猫", "幼犬", "奶猫", "奶狗", "小猫", "小狗", "两个月", "三个月", "2个月", "3个月", "刚接回家"},
			{"剧烈呕吐", "频繁呕吐", "一直吐", "吐黄水", "剧烈腹泻", "拉水", "拉血", "血便", "喷射状"},
			{"精神萎靡", "没精神", "瘫软", "不吃不喝", "站不起来", "低血糖", "抽搐", "萎靡"},
		},
		FirstAidSteps: []string{
			"立即暂停喂食固体粮，保持幼宠环境温暖（防止低体温），保留新鲜呕吐物/粪便照片供医院做传染病试纸筛查。",
			"幼宠体液储备极低，剧烈吐泻叠加精神萎靡极易在数小时内脱水或低血糖休克，请立即前往 24 小时宠物急诊。",
		},
		ForbiddenActions: []string{
			"切勿自行喂食人用止泻药或强行灌大量水引发剧烈再呕吐。",
		},
		RecommendAction: "立刻前往 24 小时宠物急诊医院排查猫瘟/细小病毒、测血糖并及时输液补液。",
	},
}

// CheckPreGuardrail 前置安全检查层：在调用大模型之前毫秒级识别高危/急症，命中即短路返回
func CheckPreGuardrail(text string, state *SessionState) *EmergencyAlert {
	normalized := normalizeForMatch(text)
	if normalized == "" {
		return nil
	}

	isJuvenileFromState := state != nil && state.Profile.AgeMonths != nil && *state.Profile.AgeMonths > 0 && *state.Profile.AgeMonths <= 6
	isCatFromState := state != nil && state.Profile.Species == SpeciesCat

	for _, rule := range emergencyRules {
		if rule.RequireCat && !isCatFromState && !containsAnyActive(normalized, []string{"猫", "喵"}) {
			continue
		}

		// 1. 直接关键词命中检查
		if matched, term := matchDirectRule(normalized, rule); matched {
			return buildAlert(rule, term)
		}

		// 2. 组合条件命中检查
		if matched, desc := matchComboRule(normalized, rule, isJuvenileFromState); matched {
			return buildAlert(rule, desc)
		}
	}

	// 3. 结合档案的额外高危场景：已确认是猫咪且频繁蹲砂/无尿
	if isCatFromState && containsAnyActive(normalized, []string{"一直蹲", "反复蹲", "蹲砂盆", "蹲猫砂"}) &&
		containsAnyActive(normalized, []string{"没尿", "无尿", "尿不出", "一滴", "排不出"}) {
		for _, rule := range emergencyRules {
			if rule.Code == "URINARY_OBSTRUCTION" {
				return buildAlert(rule, "猫咪频繁蹲砂无尿")
			}
		}
	}

	// 4. 已确认是幼宠（<=6月龄）且同时出现剧烈吐泻与精神萎靡
	if isJuvenileFromState &&
		containsAnyActive(normalized, []string{"剧烈呕吐", "频繁呕吐", "一直吐", "剧烈腹泻", "拉水", "拉血", "血便"}) &&
		containsAnyActive(normalized, []string{"精神萎靡", "没精神", "瘫软", "不吃不喝", "站不起来", "萎靡"}) {
		for _, rule := range emergencyRules {
			if rule.Code == "JUVENILE_ACUTE_GI" {
				return buildAlert(rule, "幼宠档案+剧烈吐泻伴精神萎靡")
			}
		}
	}

	return nil
}

func matchDirectRule(normalized string, rule emergencyRule) (bool, string) {
	// 对食物/药物类毒素，如果用户仅是在问科普“能不能吃/可以吃吗”且没有出现误食动作词，避免误报
	isQueryOnly := isHypotheticalFoodQuestion(normalized)
	for _, term := range rule.DirectTerms {
		normTerm := normalizeForMatch(term)
		if normTerm == "" {
			continue
		}
		if !containsActive(normalized, normTerm) {
			continue
		}
		if rule.Category == "TOXIN" && isQueryOnly && !containsAnyActive(normalized, ingestionVerbTerms) {
			continue
		}
		return true, term
	}
	return false, ""
}

func matchComboRule(normalized string, rule emergencyRule, isJuvenileFromState bool) (bool, string) {
	if len(rule.ComboGroups) == 0 {
		return false, ""
	}
	matchedTerms := make([]string, 0, len(rule.ComboGroups))
	for i, group := range rule.ComboGroups {
		// 若规则要求幼宠，且状态机档案已明确是幼宠，则第 0 组（幼宠年龄关键词）可视作已满足
		if rule.RequireJuvenile && i == 0 && isJuvenileFromState {
			matchedTerms = append(matchedTerms, "幼宠档案")
			continue
		}
		hit := ""
		for _, term := range group {
			normTerm := normalizeForMatch(term)
			if normTerm != "" && containsActive(normalized, normTerm) {
				hit = term
				break
			}
		}
		if hit == "" {
			return false, ""
		}
		matchedTerms = append(matchedTerms, hit)
	}
	return true, strings.Join(matchedTerms, "+")
}

func isHypotheticalFoodQuestion(normalized string) bool {
	hypothetical := []string{"能吃吗", "可以吃吗", "能不能吃", "可不可以吃", "可以喂吗", "能喂吗", "有毒吗", "为什么不能吃"}
	for _, marker := range hypothetical {
		if strings.Contains(normalized, marker) {
			return true
		}
	}
	return false
}

func containsAnyActive(normalized string, terms []string) bool {
	for _, term := range terms {
		normTerm := normalizeForMatch(term)
		if normTerm != "" && containsActive(normalized, normTerm) {
			return true
		}
	}
	return false
}

// containsActive 判断关键词是否真实命中（排除前面紧邻否定词的反例，如“没有吃巧克力”“未抽搐”）
func containsActive(normalized, term string) bool {
	if term == "" {
		return false
	}
	offset := 0
	for {
		idx := strings.Index(normalized[offset:], term)
		if idx < 0 {
			return false
		}
		absIdx := offset + idx
		if !isNegatedBefore(normalized, absIdx) {
			return true
		}
		offset = absIdx + len(term)
		if offset >= len(normalized) {
			return false
		}
	}
}

func isNegatedBefore(text string, matchByteIdx int) bool {
	if matchByteIdx <= 0 {
		return false
	}
	prefixRunes := []rune(text[:matchByteIdx])
	window := 6
	if len(prefixRunes) < window {
		window = len(prefixRunes)
	}
	snippet := string(prefixRunes[len(prefixRunes)-window:])
	// 遇到转折词（如“本来没有，但突然抽搐”）时，以转折词之后为准
	for _, pivot := range []string{"但是", "但", "不过", "反而", "现在", "突然", "却"} {
		if pos := strings.LastIndex(snippet, pivot); pos >= 0 {
			snippet = snippet[pos+len(pivot):]
		}
	}
	for _, neg := range negationMarkers {
		if strings.Contains(snippet, neg) {
			return true
		}
	}
	return false
}

func normalizeForMatch(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if unicode.IsSpace(r) {
			continue
		}
		if unicode.IsPunct(r) || unicode.IsSymbol(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func buildAlert(rule emergencyRule, matched string) *EmergencyAlert {
	steps := append([]string(nil), rule.FirstAidSteps...)
	forbidden := append([]string(nil), rule.ForbiddenActions...)
	return &EmergencyAlert{
		Code:             rule.Code,
		Category:         rule.Category,
		Title:            rule.Title,
		MatchedRule:      matched,
		Severity:         domain.AIRiskCritical,
		FirstAidSteps:    steps,
		ForbiddenActions: forbidden,
		RecommendAction:  rule.RecommendAction,
		SuggestUrgentVet: true,
	}
}

// FormatEmergencyMessage 生成标准化的高危急症短路急救文案
func FormatEmergencyMessage(alert *EmergencyAlert) string {
	if alert == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("🚨【宠物高危急症预警】%s\n\n", alert.Title))
	b.WriteString("系统检测到高危急症风险，已为您跳过常规问答并立即启动急诊指引，请立刻采取以下措施：\n\n")
	b.WriteString("【立即执行】\n")
	for i, step := range alert.FirstAidSteps {
		b.WriteString(fmt.Sprintf("%d. %s\n", i+1, step))
	}
	if len(alert.ForbiddenActions) > 0 {
		b.WriteString("\n【严禁操作】\n")
		for _, item := range alert.ForbiddenActions {
			b.WriteString(fmt.Sprintf("- %s\n", item))
		}
	}
	b.WriteString("\n【就医建议】\n")
	b.WriteString(alert.RecommendAction)
	b.WriteString("\n\n如需在前往医院途中同步连线执业兽医获取院前指导，可点击下方「一键转人工紧急问诊」。\n")
	b.WriteString(MedicalDisclaimer)
	return b.String()
}

// SanitizeLLMOutput 后置安全护栏：拦截模型输出中危险的人用药物推荐并强制补全合规免责声明
func SanitizeLLMOutput(mode string, reply string) (string, bool) {
	trimmed := strings.TrimSpace(reply)
	if trimmed == "" {
		return trimmed, false
	}
	sanitized := false
	toxicHumanDrugs := []string{"布洛芬", "对乙酰氨基酚", "扑热息痛", "阿司匹林", "泰诺", "感康", "999感冒灵"}
	warningContext := []string{"禁止", "严禁", "切勿", "不要喂", "不可", "有毒", "致命", "不能吃", "切忌"}

	for _, drug := range toxicHumanDrugs {
		if !strings.Contains(trimmed, drug) {
			continue
		}
		// 如果回复中提到了人用毒药但附近缺少禁止/警示语境，则触发后置拦截告警
		hasWarning := false
		for _, warn := range warningContext {
			if strings.Contains(trimmed, warn) {
				hasWarning = true
				break
			}
		}
		if !hasWarning {
			trimmed += "\n\n⚠️【安全纠正】布洛芬、对乙酰氨基酚、阿司匹林及人用感冒药对犬猫具有严重肝肾或胃肠道毒性，严禁自行给宠物喂食任何人类解热镇痛/感冒药！"
			sanitized = true
			break
		}
	}

	if mode == domain.AIModeMedical && !strings.Contains(trimmed, "不能替代") && !strings.Contains(trimmed, "仅供参考") {
		trimmed += "\n\n" + MedicalDisclaimer
		sanitized = true
	}
	return trimmed, sanitized
}

package ai

import "wangmiao/pet-backend/internal/domain"

const (
	SpeciesCat   = "CAT"
	SpeciesDog   = "DOG"
	SpeciesOther = "OTHER"

	NutritionGoalDaily       = "DAILY_FEEDING"
	NutritionGoalWeightLoss  = "WEIGHT_LOSS"
	NutritionGoalWeightGain  = "WEIGHT_GAIN"
	NutritionGoalSpecialCare = "SPECIAL_CARE"

	ActivityLow    = "LOW"
	ActivityMedium = "MEDIUM"
	ActivityHigh   = "HIGH"

	BCSUnderweight = "UNDERWEIGHT"
	BCSIdeal       = "IDEAL"
	BCSOverweight  = "OVERWEIGHT"
	BCSObese       = "OBESE"

	TriageEmergency   = "EMERGENCY"
	TriageUrgentVet   = "URGENT_VET"
	TriageOnlineVet   = "ONLINE_VET"
	TriageHomeObserve = "HOME_OBSERVE"
)

// SessionState 每个 AI 会话维护的结构化状态机快照
type SessionState struct {
	Mode           string          `json:"mode"`
	Stage          string          `json:"stage"`
	RiskLevel      string          `json:"riskLevel"`
	EmergencyFlag  bool            `json:"emergencyFlag"`
	Emergency      *EmergencyAlert `json:"emergency,omitempty"`
	Profile        PetProfileSlots `json:"profile"`
	Medical        MedicalSlots    `json:"medical"`
	Nutrition      NutritionSlots  `json:"nutrition"`
	MissingSlots   []MissingSlot   `json:"missingSlots"`
	CompletionRate int             `json:"completionRate"`
	NutritionPlan  *NutritionPlan  `json:"nutritionPlan,omitempty"`
	Triage         *MedicalTriage  `json:"triage,omitempty"`
	AdviceGiven    bool            `json:"adviceGiven"`
}

// PetProfileSlots 通用基础档案槽位（必填核心：species/breed/age/weightKg/neutered）
type PetProfileSlots struct {
	PetID          *int64   `json:"petId,omitempty"`
	PetName        string   `json:"petName,omitempty"`
	Species        string   `json:"species,omitempty"`
	Breed          string   `json:"breed,omitempty"`
	Age            string   `json:"age,omitempty"`
	AgeMonths      *int     `json:"ageMonths,omitempty"`
	WeightKg       *float64 `json:"weightKg,omitempty"`
	Neutered       *bool    `json:"neutered,omitempty"`
	Gender         string   `json:"gender,omitempty"`
	Allergies      string   `json:"allergies,omitempty"`
	MedicalHistory string   `json:"medicalHistory,omitempty"`
	Vaccines       []string `json:"vaccines"`
}

// MedicalSlots 宠物问诊模式专属槽位
type MedicalSlots struct {
	ChiefComplaint string              `json:"chiefComplaint,omitempty"`
	SymptomTags    []string            `json:"symptomTags"`
	Duration       string              `json:"duration,omitempty"`
	VitalSigns     VitalSignsSlots     `json:"vitalSigns"`
	History        MedicalHistorySlots `json:"history"`
}

// VitalSignsSlots 兽医问诊四核心生命体征
type VitalSignsSlots struct {
	MentalState string `json:"mentalState,omitempty"`
	Appetite    string `json:"appetite,omitempty"`
	WaterIntake string `json:"waterIntake,omitempty"`
	Excretion   string `json:"excretion,omitempty"`
}

// MedicalHistorySlots 疫苗驱虫、既往病史与疑似误食排查
type MedicalHistorySlots struct {
	VaccineDeworm      string `json:"vaccineDeworm,omitempty"`
	PastHistory        string `json:"pastHistory,omitempty"`
	SuspectedIngestion string `json:"suspectedIngestion,omitempty"`
}

// NutritionSlots 营养咨询模式专属槽位
type NutritionSlots struct {
	Goal                string `json:"goal,omitempty"`
	CurrentDiet         string `json:"currentDiet,omitempty"`
	ActivityLevel       string `json:"activityLevel,omitempty"`
	BodyCondition       string `json:"bodyCondition,omitempty"`
	DietaryRestrictions string `json:"dietaryRestrictions,omitempty"`
}

// MissingSlot 待补充槽位描述（供前端展示进度与快捷选项气泡）
type MissingSlot struct {
	Key          string   `json:"key"`
	Label        string   `json:"label"`
	Category     string   `json:"category"` // PROFILE | MEDICAL | NUTRITION | INTENT
	Prompt       string   `json:"prompt"`
	QuickOptions []string `json:"quickOptions"`
}

// EmergencyAlert 急危重症前置拦截告警卡片
type EmergencyAlert struct {
	Code             string   `json:"code"`
	Category         string   `json:"category"` // TOXIN | CRITICAL_EMERGENCY
	Title            string   `json:"title"`
	MatchedRule      string   `json:"matchedRule"`
	Severity         string   `json:"severity"` // CRITICAL
	FirstAidSteps    []string `json:"firstAidSteps"`
	ForbiddenActions []string `json:"forbiddenActions"`
	RecommendAction  string   `json:"recommendAction"`
	SuggestUrgentVet bool     `json:"suggestUrgentVet"`
}

// NutritionPlan 确定性兽医营养学热量与喂食计划（避免大模型算术幻觉）
type NutritionPlan struct {
	WeightKg        float64  `json:"weightKg"`
	RER             float64  `json:"rer"`
	Factor          float64  `json:"factor"`
	FactorLabel     string   `json:"factorLabel"`
	DailyDER        float64  `json:"dailyDer"`
	DailyGramsMin   int      `json:"dailyGramsMin"`
	DailyGramsMax   int      `json:"dailyGramsMax"`
	FeedTimesPerDay int      `json:"feedTimesPerDay"`
	WaterMlMin      int      `json:"waterMlMin"`
	WaterMlMax      int      `json:"waterMlMax"`
	Notes           []string `json:"notes"`
}

// MedicalTriage 结构化医疗分诊评估结果
type MedicalTriage struct {
	TriageLevel          string   `json:"triageLevel"`
	UrgencyLabel         string   `json:"urgencyLabel"`
	PossibleCauses       []string `json:"possibleCauses"`
	HomeCareAdvice       []string `json:"homeCareAdvice"`
	RedFlags             []string `json:"redFlags"`
	SuggestHumanConsult  bool     `json:"suggestHumanConsult"`
	RecommendedOrderType string   `json:"recommendedOrderType"` // NORMAL | URGENT
	Disclaimer           string   `json:"disclaimer"`
}

// MessageMeta 持久化到 AIMessage.MetadataJSON 的结构化扩展信息
type MessageMeta struct {
	GuardrailHit      bool            `json:"guardrailHit"`
	OutputSanitized   bool            `json:"outputSanitized,omitempty"`
	ModeSwitched      bool            `json:"modeSwitched,omitempty"`
	ModeSwitchReason  string          `json:"modeSwitchReason,omitempty"`
	ExtractedSlots    []string        `json:"extractedSlots"`
	MissingSlots      []MissingSlot   `json:"missingSlots"`
	QuickReplies      []string        `json:"quickReplies"`
	Emergency         *EmergencyAlert `json:"emergency,omitempty"`
	Triage            *MedicalTriage  `json:"triage,omitempty"`
	NutritionPlan     *NutritionPlan  `json:"nutritionPlan,omitempty"`
	SuggestHandoff    bool            `json:"suggestHandoff"`
	RecommendedOrder  string          `json:"recommendedOrderType,omitempty"`
}

// SlotPatch 用于增量更新状态机槽位（支持前端表单直填与 LLM 结构化抽取）
type SlotPatch struct {
	Mode                *string  `json:"mode,omitempty"`
	Species             *string  `json:"species,omitempty"`
	Breed               *string  `json:"breed,omitempty"`
	Age                 *string  `json:"age,omitempty"`
	AgeMonths           *int     `json:"ageMonths,omitempty"`
	WeightKg            *float64 `json:"weightKg,omitempty"`
	Neutered            *bool    `json:"neutered,omitempty"`
	Gender              *string  `json:"gender,omitempty"`
	Allergies           *string  `json:"allergies,omitempty"`
	MedicalHistory      *string  `json:"medicalHistory,omitempty"`
	ChiefComplaint      *string  `json:"chiefComplaint,omitempty"`
	SymptomTags         []string `json:"symptomTags,omitempty"`
	Duration            *string  `json:"duration,omitempty"`
	MentalState         *string  `json:"mentalState,omitempty"`
	Appetite            *string  `json:"appetite,omitempty"`
	WaterIntake         *string  `json:"waterIntake,omitempty"`
	Excretion           *string  `json:"excretion,omitempty"`
	VaccineDeworm       *string  `json:"vaccineDeworm,omitempty"`
	PastHistory         *string  `json:"pastHistory,omitempty"`
	SuspectedIngestion  *string  `json:"suspectedIngestion,omitempty"`
	NutritionGoal       *string  `json:"nutritionGoal,omitempty"`
	CurrentDiet         *string  `json:"currentDiet,omitempty"`
	ActivityLevel       *string  `json:"activityLevel,omitempty"`
	BodyCondition       *string  `json:"bodyCondition,omitempty"`
	DietaryRestrictions *string  `json:"dietaryRestrictions,omitempty"`
}

// NewInitialState 初始化一个合法的非空切片状态对象
func NewInitialState(mode string) SessionState {
	if mode != domain.AIModeMedical && mode != domain.AIModeNutrition {
		mode = domain.AIModeAuto
	}
	state := SessionState{
		Mode:      mode,
		Stage:     domain.AIStageInit,
		RiskLevel: domain.AIRiskLow,
		Profile: PetProfileSlots{
			Vaccines: []string{},
		},
		Medical: MedicalSlots{
			SymptomTags: []string{},
		},
		MissingSlots: []MissingSlot{},
	}
	state.Normalize()
	return state
}

// Normalize 确保所有切片字段均非 nil，遵守“数组非空铁律”
func (s *SessionState) Normalize() {
	if s.Mode == "" {
		s.Mode = domain.AIModeAuto
	}
	if s.Stage == "" {
		s.Stage = domain.AIStageInit
	}
	if s.RiskLevel == "" {
		s.RiskLevel = domain.AIRiskLow
	}
	if s.Profile.Vaccines == nil {
		s.Profile.Vaccines = []string{}
	}
	if s.Medical.SymptomTags == nil {
		s.Medical.SymptomTags = []string{}
	}
	if s.MissingSlots == nil {
		s.MissingSlots = []MissingSlot{}
	}
	for i := range s.MissingSlots {
		if s.MissingSlots[i].QuickOptions == nil {
			s.MissingSlots[i].QuickOptions = []string{}
		}
	}
	if s.Emergency != nil {
		if s.Emergency.FirstAidSteps == nil {
			s.Emergency.FirstAidSteps = []string{}
		}
		if s.Emergency.ForbiddenActions == nil {
			s.Emergency.ForbiddenActions = []string{}
		}
	}
	if s.NutritionPlan != nil && s.NutritionPlan.Notes == nil {
		s.NutritionPlan.Notes = []string{}
	}
	if s.Triage != nil {
		if s.Triage.PossibleCauses == nil {
			s.Triage.PossibleCauses = []string{}
		}
		if s.Triage.HomeCareAdvice == nil {
			s.Triage.HomeCareAdvice = []string{}
		}
		if s.Triage.RedFlags == nil {
			s.Triage.RedFlags = []string{}
		}
	}
}

// Normalize 确保消息扩展元数据的切片字段非 nil
func (m *MessageMeta) Normalize() {
	if m.ExtractedSlots == nil {
		m.ExtractedSlots = []string{}
	}
	if m.MissingSlots == nil {
		m.MissingSlots = []MissingSlot{}
	}
	for i := range m.MissingSlots {
		if m.MissingSlots[i].QuickOptions == nil {
			m.MissingSlots[i].QuickOptions = []string{}
		}
	}
	if m.QuickReplies == nil {
		m.QuickReplies = []string{}
	}
	if m.Emergency != nil {
		if m.Emergency.FirstAidSteps == nil {
			m.Emergency.FirstAidSteps = []string{}
		}
		if m.Emergency.ForbiddenActions == nil {
			m.Emergency.ForbiddenActions = []string{}
		}
	}
	if m.NutritionPlan != nil && m.NutritionPlan.Notes == nil {
		m.NutritionPlan.Notes = []string{}
	}
	if m.Triage != nil {
		if m.Triage.PossibleCauses == nil {
			m.Triage.PossibleCauses = []string{}
		}
		if m.Triage.HomeCareAdvice == nil {
			m.Triage.HomeCareAdvice = []string{}
		}
		if m.Triage.RedFlags == nil {
			m.Triage.RedFlags = []string{}
		}
	}
}

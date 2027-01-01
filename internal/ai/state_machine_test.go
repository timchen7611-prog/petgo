package ai

import (
	"testing"

	"wangmiao/pet-backend/internal/clock"
	"wangmiao/pet-backend/internal/domain"
	"wangmiao/pet-backend/internal/money"
)

func TestIntentDetectionAndSafetyUpgrade(t *testing.T) {
	mode, switched, _ := DetectIntent("我想给猫咪选粮和减肥，每天喂多少合适", domain.AIModeAuto)
	if mode != domain.AIModeNutrition || !switched {
		t.Fatalf("期望识别为 NUTRITION，实际 mode=%s switched=%v", mode, switched)
	}

	// 营养咨询中途出现明显疾病症状，必须安全升级为 MEDICAL
	nextMode, upgraded, _ := DetectIntent("对了它从昨天开始一直拉稀呕吐，今天还不吃东西", domain.AIModeNutrition)
	if nextMode != domain.AIModeMedical || !upgraded {
		t.Fatalf("营养模式中出现异常症状应自动升级 MEDICAL，实际 mode=%s upgraded=%v", nextMode, upgraded)
	}
}

func TestSlotExtractionAndStateProgression(t *testing.T) {
	state := NewInitialState(domain.AIModeAuto)
	// 第一轮：仅说品种、年龄和症状，缺少体重、绝育、体征、病史
	mode, _, _ := DetectIntent("我家英短猫3个月大，昨天开始软便拉稀", state.Mode)
	state.Mode = mode
	ExtractSlotsFromText("我家英短猫3个月大，昨天开始软便拉稀", &state)
	EvaluateState(&state)

	if state.Profile.Species != SpeciesCat || state.Profile.Breed != "英短" {
		t.Fatalf("物种/品种抽取错误: %+v", state.Profile)
	}
	if state.Profile.Age != "3个月" {
		t.Fatalf("年龄抽取错误: %s", state.Profile.Age)
	}
	if state.Medical.Duration != "昨天" {
		t.Fatalf("持续时间不应被年龄3个月干扰，实际=%q", state.Medical.Duration)
	}
	if state.Stage != domain.AIStageCollectingProfile {
		t.Fatalf("缺少体重和绝育时应处于 COLLECTING_PROFILE，实际=%s", state.Stage)
	}

	// 第二轮：补齐体重（斤换算）与绝育
	ExtractSlotsFromText("体重4斤，未绝育", &state)
	EvaluateState(&state)
	if state.Profile.WeightKg == nil || *state.Profile.WeightKg != 2.0 {
		t.Fatalf("4斤应换算为 2.0kg，实际=%v", state.Profile.WeightKg)
	}
	if state.Profile.Neutered == nil || *state.Profile.Neutered != false {
		t.Fatalf("绝育抽取错误: %v", state.Profile.Neutered)
	}
	if state.Stage != domain.AIStageCollectingSlots {
		t.Fatalf("基础档案齐全后应进入 COLLECTING_SLOTS，实际=%s", state.Stage)
	}

	// 第三轮：补齐生命体征、疫苗驱虫与误食排查
	ExtractSlotsFromText("精神正常，食欲下降，喝水正常，已经打过疫苗并定期驱虫，确认没有乱吃东西", &state)
	EvaluateState(&state)
	if state.Stage != domain.AIStageReadyForAdvice {
		t.Fatalf("所有必填槽位齐全后应进入 READY_FOR_ADVICE，实际=%s missing=%+v", state.Stage, state.MissingSlots)
	}
	if state.CompletionRate != 100 {
		t.Fatalf("完成度应为 100，实际=%d", state.CompletionRate)
	}
}

func TestPrefillFromPetArchive(t *testing.T) {
	cat := "CAT"
	breed := "布偶"
	weight := money.Must("5.20")
	sterilized := true
	birthday := clock.Today().AddDate(-2, 0, 0)
	allergies := "鸡肉过敏"

	pet := domain.Pet{
		ID:         101,
		Name:       "雪球",
		Category:   &cat,
		Breed:      &breed,
		Birthday:   &birthday,
		WeightKg:   &weight,
		Sterilized: &sterilized,
		Allergies:  &allergies,
		Vaccines: []domain.VaccineRecord{
			{VaccineName: "猫三联", VaccinatedAt: clock.Today().AddDate(0, -3, 0)},
		},
	}

	state := NewInitialState(domain.AIModeNutrition)
	PrefillFromPet(&state, pet)
	EvaluateState(&state)

	if state.Profile.Species != SpeciesCat || state.Profile.Breed != "布偶" || state.Profile.WeightKg == nil || *state.Profile.WeightKg != 5.2 {
		t.Fatalf("宠物档案自动预填失败: %+v", state.Profile)
	}
	if state.Stage != domain.AIStageCollectingSlots {
		t.Fatalf("基础档案已全部预填完成，应直接进入 COLLECTING_SLOTS，实际=%s", state.Stage)
	}
	if state.NutritionPlan == nil || state.NutritionPlan.RER <= 0 {
		t.Fatalf("具备体重后应自动算出基础营养计划: %+v", state.NutritionPlan)
	}
}

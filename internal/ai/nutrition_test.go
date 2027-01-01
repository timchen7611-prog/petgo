package ai

import (
	"math"
	"strings"
	"testing"

	"wangmiao/pet-backend/internal/domain"
)

func TestCalculateNutritionPlanDeterministicFormula(t *testing.T) {
	w := 5.0
	neutered := true
	ageMonths := 36

	state := NewInitialState(domain.AIModeNutrition)
	state.Profile.Species = SpeciesCat
	state.Profile.WeightKg = &w
	state.Profile.Neutered = &neutered
	state.Profile.AgeMonths = &ageMonths
	state.Nutrition.Goal = NutritionGoalWeightLoss
	state.Nutrition.BodyCondition = BCSOverweight

	plan := CalculateNutritionPlan(&state)
	if plan == nil {
		t.Fatal("营养计算结果不应为 nil")
	}

	// RER = 70 * 5^0.75 ≈ 234.1
	expectedRER := math.Round(70.0*math.Pow(5.0, 0.75)*10) / 10
	if plan.RER != expectedRER {
		t.Fatalf("RER = %.1f，期望 %.1f", plan.RER, expectedRER)
	}
	if plan.Factor != 0.85 {
		t.Fatalf("猫咪减重系数 = %.2f，期望 0.85", plan.Factor)
	}
	if plan.DailyGramsMin <= 0 || plan.DailyGramsMax < plan.DailyGramsMin {
		t.Fatalf("每日克数区间不合法: %d~%d", plan.DailyGramsMin, plan.DailyGramsMax)
	}
	if plan.WaterMlMin != 200 || plan.WaterMlMax != 300 {
		t.Fatalf("每日建议饮水量应为 200~300ml，实际=%d~%d", plan.WaterMlMin, plan.WaterMlMax)
	}

	joinedNotes := strings.Join(plan.Notes, " ")
	if !strings.Contains(joinedNotes, "脂肪肝") {
		t.Fatalf("猫咪减重计划必须包含防脂肪肝警示: %s", joinedNotes)
	}
}

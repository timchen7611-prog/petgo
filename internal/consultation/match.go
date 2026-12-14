package consultation

import (
	"regexp"
	"sort"
	"time"

	"github.com/shopspring/decimal"
)

var (
	minAcceptance = decimal.RequireFromString("0.90")
	minSpecialty  = decimal.RequireFromString("0.80")
	digestTag     = regexp.MustCompile(`.*(呕吐|腹泻|食欲).*`)
	breathTag     = regexp.MustCompile(`.*(咳嗽|呼吸|流鼻涕).*`)
	skinTag       = regexp.MustCompile(`.*(皮肤|瘙痒).*`)
	erTag         = regexp.MustCompile(`.*(发烧|便血).*`)
)

const dailyOrderLimit = 50

type Candidate struct {
	UserID          int64
	Specializations string
	Availability    string
	Qualification   string
	AcceptanceRate  decimal.Decimal
	ResponseScore   decimal.Decimal
	Rating          decimal.Decimal
	SuspendedUntil  *time.Time
	AcceptedToday   int
}

func SelectCandidates(profiles []Candidate, symptomTags string, excluded map[int64]struct{}, now time.Time) []int64 {
	type scored struct {
		id    int64
		score decimal.Decimal
	}
	chosen := make([]scored, 0, len(profiles))
	for _, profile := range profiles {
		if _, skip := excluded[profile.UserID]; skip {
			continue
		}
		if profile.Qualification != "APPROVED" {
			continue
		}
		if profile.Availability != "FREE" && profile.Availability != "ACCEPTING" {
			continue
		}
		if profile.AcceptanceRate.Cmp(minAcceptance) < 0 {
			continue
		}
		if profile.SuspendedUntil != nil && !profile.SuspendedUntil.Before(now) {
			continue
		}
		if profile.AcceptedToday >= dailyOrderLimit {
			continue
		}
		specialty := SpecialtyMatch(profile.Specializations, symptomTags)
		if specialty.Cmp(minSpecialty) < 0 {
			continue
		}
		chosen = append(chosen, scored{id: profile.UserID, score: TotalScore(specialty, profile.ResponseScore, profile.Rating)})
	}
	sort.SliceStable(chosen, func(i, j int) bool {
		cmp := chosen[i].score.Cmp(chosen[j].score)
		if cmp == 0 {
			return chosen[i].id < chosen[j].id
		}
		return cmp > 0
	})
	if len(chosen) > 3 {
		chosen = chosen[:3]
	}
	ids := make([]int64, len(chosen))
	for i, item := range chosen {
		ids[i] = item.id
	}
	return ids
}

func SpecialtyMatch(specializations, symptomTags string) decimal.Decimal {
	if specializations == "" {
		specializations = ""
	}
	if contains(specializations, "全科") {
		return decimal.RequireFromString("0.85")
	}
	requirements := map[string]struct{}{}
	for _, tag := range splitTags(symptomTags) {
		requirements[trim(tag)] = struct{}{}
		if digestTag.MatchString(tag) {
			requirements["消化"] = struct{}{}
		}
		if breathTag.MatchString(tag) {
			requirements["呼吸"] = struct{}{}
		}
		if skinTag.MatchString(tag) {
			requirements["皮肤"] = struct{}{}
		}
		if erTag.MatchString(tag) {
			requirements["急诊"] = struct{}{}
		}
	}
	for requirement := range requirements {
		if contains(specializations, requirement) {
			return decimal.NewFromInt(1)
		}
	}
	return decimal.RequireFromString("0.50")
}

func TotalScore(specialty, response, rating decimal.Decimal) decimal.Decimal {
	ratingPart := rating.DivRound(decimal.NewFromInt(5), 4)
	return specialty.Mul(decimal.RequireFromString("0.40")).
		Add(response.Mul(decimal.RequireFromString("0.30"))).
		Add(ratingPart.Mul(decimal.RequireFromString("0.20"))).
		Add(decimal.RequireFromString("0.80").Mul(decimal.RequireFromString("0.10")))
}

func splitTags(value string) []string {
	if value == "" {
		return []string{""}
	}
	parts := make([]string, 0)
	start := 0
	for i := 0; i <= len(value); i++ {
		if i == len(value) || value[i] == ',' {
			parts = append(parts, value[start:i])
			start = i + 1
		}
	}
	for len(parts) > 1 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

func trim(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t') {
		s = s[:len(s)-1]
	}
	return s
}

func contains(s, part string) bool {
	return len(part) == 0 || (len(s) >= len(part) && indexOf(s, part) >= 0)
}

func indexOf(s, part string) int {
	for i := 0; i+len(part) <= len(s); i++ {
		if s[i:i+len(part)] == part {
			return i
		}
	}
	return -1
}

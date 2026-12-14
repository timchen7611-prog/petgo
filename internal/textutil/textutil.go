package textutil

import (
	"strconv"
	"strings"
)

func RuneLen(s string) int { return len([]rune(s)) }

func StrPtr(s string) *string { return &s }

func JoinComma(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return strings.Join(values, ",")
}

func JoinLines(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return strings.Join(values, "\n")
}

func SplitComma(value string) []string {
	if strings.TrimSpace(value) == "" {
		return []string{}
	}
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func SplitLines(value string) []string {
	if strings.TrimSpace(value) == "" {
		return []string{}
	}
	parts := strings.Split(value, "\n")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func ParseIDs(value string) []int64 {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	out := make([]int64, 0, len(parts))
	seen := map[int64]struct{}{}
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func JoinIDs(ids []int64) string {
	if len(ids) == 0 {
		return ""
	}
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(parts, ",")
}

func ContainsID(value string, id int64) bool {
	for _, item := range ParseIDs(value) {
		if item == id {
			return true
		}
	}
	return false
}

func AddID(value string, id int64) string {
	ids := ParseIDs(value)
	for _, item := range ids {
		if item == id {
			return JoinIDs(ids)
		}
	}
	return JoinIDs(append(ids, id))
}

func ContainsAll(set []int64, values []int64) bool {
	has := make(map[int64]struct{}, len(set))
	for _, id := range set {
		has[id] = struct{}{}
	}
	for _, id := range values {
		if _, ok := has[id]; !ok {
			return false
		}
	}
	return true
}

func IDSet(ids []int64) map[int64]struct{} {
	out := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		out[id] = struct{}{}
	}
	return out
}

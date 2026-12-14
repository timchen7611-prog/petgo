package content

import (
	"regexp"
	"strings"

	"wangmiao/pet-backend/internal/biz"
)

var blocked = []string{"假药", "微信号", "加微信", "外部链接"}

var urlPattern = regexp.MustCompile(`(?i)https?://\S+`)
var idCardPattern = regexp.MustCompile(`(\d{6})\d{8}(\d{3}[0-9Xx])`)
var bankCardPattern = regexp.MustCompile(`(\d{4})\d{8,12}(\d{4})`)

func Sanitize(value *string) (*string, error) {
	if value == nil {
		return nil, nil
	}
	content := *value
	for _, word := range blocked {
		if strings.Contains(content, word) {
			return nil, biz.New(400, "消息包含平台禁止发送的联系方式或医疗敏感词")
		}
	}
	if urlPattern.MatchString(content) {
		return nil, biz.New(400, "消息中不能发送外部链接")
	}
	masked := replaceBounded(content, idCardPattern, func(groups []string) string {
		return groups[1] + "********" + groups[2]
	})
	masked = replaceBounded(masked, bankCardPattern, func(groups []string) string {
		return groups[1] + "********" + groups[2]
	})
	return &masked, nil
}

func replaceBounded(s string, re *regexp.Regexp, repl func(groups []string) string) string {
	locs := re.FindAllStringSubmatchIndex(s, -1)
	if len(locs) == 0 {
		return s
	}
	var b strings.Builder
	last := 0
	for _, loc := range locs {
		start, end := loc[0], loc[1]
		if start > 0 && isDigit(s[start-1]) {
			continue
		}
		if end < len(s) && isDigit(s[end]) {
			continue
		}
		b.WriteString(s[last:start])
		groups := []string{s[start:end]}
		for i := 2; i+1 < len(loc); i += 2 {
			if loc[i] >= 0 {
				groups = append(groups, s[loc[i]:loc[i+1]])
			}
		}
		b.WriteString(repl(groups))
		last = end
	}
	b.WriteString(s[last:])
	return b.String()
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

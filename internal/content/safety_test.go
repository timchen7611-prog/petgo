package content

import "testing"

func TestSanitizeMasksAndBlocks(t *testing.T) {
	raw := "证件110101199001011234卡6222021234567890"
	got, err := Sanitize(&raw)
	if err != nil {
		t.Fatal(err)
	}
	if *got != "证件110101********1234卡6222********7890" {
		t.Fatalf("masked = %s", *got)
	}
	blocked := "加微信"
	if _, err := Sanitize(&blocked); err == nil {
		t.Fatal("敏感词应被拒绝")
	}
	link := "看 https://example.com/a"
	if _, err := Sanitize(&link); err == nil {
		t.Fatal("外链应被拒绝")
	}
}

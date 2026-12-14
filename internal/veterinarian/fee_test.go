package veterinarian

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestWithdrawalBreakdown(t *testing.T) {
	cases := []struct {
		amount, fee, tax, net string
	}{
		{"200", "0.00", "16.00", "184.00"},
		{"1000", "0.00", "80.00", "920.00"},
		{"1000.01", "10.00", "79.20", "910.81"},
		{"5000", "50.00", "396.00", "4554.00"},
		{"6000", "120.00", "470.40", "5409.60"},
	}
	for _, item := range cases {
		fee, tax, net := Breakdown(decimal.RequireFromString(item.amount))
		if fee.StringFixed(2) != item.fee || tax.StringFixed(2) != item.tax || net.StringFixed(2) != item.net {
			t.Fatalf("%s => fee %s tax %s net %s", item.amount, fee, tax, net)
		}
	}
}

func TestMaskBankAccount(t *testing.T) {
	masked, err := MaskBankAccount("6222 0212 3456 7890")
	if err != nil {
		t.Fatal(err)
	}
	if masked != "6222 **** **** 7890" {
		t.Fatalf("masked = %s", masked)
	}
	if _, err := MaskBankAccount("123"); err == nil {
		t.Fatal("短卡号应失败")
	}
}

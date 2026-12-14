package veterinarian

import (
	"strings"
	"unicode"

	"github.com/shopspring/decimal"

	"wangmiao/pet-backend/internal/biz"
	"wangmiao/pet-backend/internal/money"
)

func Breakdown(amount decimal.Decimal) (fee, tax, net decimal.Decimal) {
	limit1000 := decimal.RequireFromString("1000")
	limit5000 := decimal.RequireFromString("5000")
	var rate decimal.Decimal
	switch {
	case amount.Cmp(limit1000) <= 0:
		rate = decimal.Zero
	case amount.Cmp(limit5000) <= 0:
		rate = decimal.RequireFromString("0.01")
	default:
		rate = decimal.RequireFromString("0.02")
	}
	fee = amount.Mul(rate).Round(2)
	taxable := amount.Sub(fee)
	tax = taxable.Mul(decimal.RequireFromString("0.08")).Round(2)
	net = taxable.Sub(tax)
	return fee, tax, net
}

func MaskBankAccount(account string) (string, error) {
	clean := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, account)
	runes := []rune(clean)
	if len(runes) < 8 {
		return "", biz.New(400, "银行卡号格式不正确")
	}
	return string(runes[:4]) + " **** **** " + string(runes[len(runes)-4:]), nil
}

func ToMoney(value decimal.Decimal) money.Money {
	return money.FromDecimal(value.Round(2))
}

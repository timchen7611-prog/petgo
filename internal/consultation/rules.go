package consultation

import (
	"time"

	"github.com/shopspring/decimal"

	"wangmiao/pet-backend/internal/biz"
	"wangmiao/pet-backend/internal/domain"
	"wangmiao/pet-backend/internal/money"
)

func CancelSettlement(status string, paid decimal.Decimal, acceptedAt *time.Time, now time.Time) (refund, fee money.Money, next string, err error) {
	amount := money.FromDecimal(paid)
	switch status {
	case domain.OrderWaitingPayment:
		return money.Zero(), money.Zero(), domain.OrderCancelled, nil
	case domain.OrderWaitingAcceptance:
		return amount, money.Zero(), domain.OrderCancelled, nil
	case domain.OrderConsulting:
		if acceptedAt != nil && acceptedAt.Add(2*time.Minute).After(now) {
			fee = money.FromDecimal(paid.Mul(decimal.RequireFromString("0.20")).Round(2))
			return amount.Sub(fee), fee, domain.OrderCancelled, nil
		}
	}
	return money.Zero(), money.Zero(), "", biz.New(409, "兽医接单超过2分钟后不可直接取消，请发起投诉或联系客服")
}

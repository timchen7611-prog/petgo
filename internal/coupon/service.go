package coupon

import (
	"gorm.io/gorm"

	"wangmiao/pet-backend/internal/auth"
	"wangmiao/pet-backend/internal/domain"
	"wangmiao/pet-backend/internal/view"
)

type Service struct {
	DB *gorm.DB
}

func New(db *gorm.DB) *Service { return &Service{DB: db} }

func (s *Service) List(p auth.Principal) ([]view.CouponView, error) {
	var items []domain.Coupon
	err := s.DB.Where("owner_id = ?", p.UserID).Order("created_at desc").Find(&items).Error
	if err != nil {
		return nil, err
	}
	out := make([]view.CouponView, 0, len(items))
	for _, item := range items {
		out = append(out, view.CouponView{
			ID:        item.ID,
			Reason:    item.Reason,
			Amount:    item.Amount,
			ExpiresAt: item.ExpiresAt,
			Used:      item.Used,
		})
	}
	return out, nil
}

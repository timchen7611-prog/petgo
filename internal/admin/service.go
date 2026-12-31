package admin

import (
	"errors"
	"strconv"

	"gorm.io/gorm"

	"wangmiao/pet-backend/internal/auth"
	"wangmiao/pet-backend/internal/biz"
	"wangmiao/pet-backend/internal/clock"
	"wangmiao/pet-backend/internal/consultation"
	"wangmiao/pet-backend/internal/domain"
	"wangmiao/pet-backend/internal/money"
	"wangmiao/pet-backend/internal/textutil"
	"wangmiao/pet-backend/internal/view"
)

type Service struct {
	DB      *gorm.DB
	Consult *consultation.Service
}

func New(db *gorm.DB, consult *consultation.Service) *Service {
	return &Service{DB: db, Consult: consult}
}

func (s *Service) Orders(status string) ([]view.OrderView, error) {
	var orders []domain.ConsultationOrder
	q := s.DB.Preload("Pet.Vaccines").Preload("Owner").Preload("Veterinarian")
	if status == "" {
		q = q.Order("id asc")
	} else {
		q = q.Where("status = ?", status).Order("created_at desc")
	}
	if err := q.Find(&orders).Error; err != nil {
		return nil, err
	}
	return s.Consult.MapOrders(s.DB, orders)
}

func (s *Service) Statistics() (view.StatisticsView, error) {
	var users, pets int64
	if err := s.DB.Model(&domain.User{}).Count(&users).Error; err != nil {
		return view.StatisticsView{}, err
	}
	if err := s.DB.Model(&domain.Pet{}).Count(&pets).Error; err != nil {
		return view.StatisticsView{}, err
	}
	var orders []domain.ConsultationOrder
	if err := s.DB.Find(&orders).Error; err != nil {
		return view.StatisticsView{}, err
	}
	var active, completed int64
	gmv := money.Zero()
	platform := money.Zero()
	for _, order := range orders {
		switch order.Status {
		case domain.OrderWaitingPayment, domain.OrderWaitingAcceptance, domain.OrderConsulting:
			active++
		case domain.OrderCompleted:
			completed++
		}
		gmv = gmv.Add(order.PaidAmount)
		if order.PlatformIncome != nil {
			platform = platform.Add(*order.PlatformIncome)
		}
	}
	return view.StatisticsView{
		TotalUsers:            users,
		TotalPets:             pets,
		TotalOrders:           int64(len(orders)),
		ActiveOrders:          active,
		CompletedOrders:       completed,
		GrossMerchandiseValue: gmv,
		PlatformIncome:        platform,
	}, nil
}

func (s *Service) Qualifications(status string) ([]view.VetProfileView, error) {
	var profiles []domain.VetProfile
	q := s.DB.Preload("User")
	if status == "" {
		q = q.Order("id asc")
	} else {
		q = q.Where("qualification_status = ?", status).Order("id desc")
	}
	if err := q.Find(&profiles).Error; err != nil {
		return nil, err
	}
	out := make([]view.VetProfileView, 0, len(profiles))
	for _, profile := range profiles {
		out = append(out, view.VetProfile(profile))
	}
	return out, nil
}

func (s *Service) ReviewQualification(p auth.Principal, userID int64, req view.ReviewQualificationRequest) (view.VetProfileView, error) {
	if req.Remark != nil && textutil.RuneLen(*req.Remark) > 1000 {
		return view.VetProfileView{}, biz.New(400, "remark: 长度不能超过1000")
	}
	if req.Status != domain.AuditApproved && req.Status != domain.AuditRejected {
		if req.Status == domain.AuditPending {
			return view.VetProfileView{}, biz.New(400, "审核结果不能为待审核")
		}
		return view.VetProfileView{}, biz.New(400, "请求参数格式不正确")
	}
	var result view.VetProfileView
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		var profile domain.VetProfile
		err := tx.Preload("User").Where("user_id = ?", userID).First(&profile).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return biz.New(404, "兽医资质记录不存在")
		}
		if err != nil {
			return err
		}
		profile.QualificationStatus = req.Status
		profile.QualificationRemark = req.Remark
		if req.Status == domain.AuditApproved {
			profile.Availability = domain.AvailabilityFree
			// 审核通过时自动追加 veterinarian 角色，保留原有的 pet_owner 双角色
			var roleCount int64
			if err := tx.Model(&domain.UserRole{}).
				Where("user_id = ? AND role = ?", userID, domain.RoleVet).
				Count(&roleCount).Error; err != nil {
				return err
			}
			if roleCount == 0 {
				if err := tx.Create(&domain.UserRole{UserID: userID, Role: domain.RoleVet}).Error; err != nil {
					return err
				}
			}
		} else {
			profile.Availability = domain.AvailabilityOffline
			// 驳回/撤销时仅移除 veterinarian 角色，保留 pet_owner 不锁死账号
			if err := tx.Where("user_id = ? AND role = ?", userID, domain.RoleVet).
				Delete(&domain.UserRole{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Omit("User").Save(&profile).Error; err != nil {
			return err
		}
		if err := record(tx, p.UserID, "REVIEW_QUALIFICATION", "VET_PROFILE", strconv.FormatInt(profile.ID, 10), strPtr(req.Status)); err != nil {
			return err
		}
		result = view.VetProfile(profile)
		return nil
	})
	return result, err
}

func (s *Service) Withdrawals(status string) ([]view.WithdrawalView, error) {
	var items []domain.Withdrawal
	q := s.DB.Preload("Veterinarian")
	if status == "" {
		q = q.Order("id asc")
	} else {
		q = q.Where("status = ?", status).Order("created_at asc")
	}
	if err := q.Find(&items).Error; err != nil {
		return nil, err
	}
	out := make([]view.WithdrawalView, 0, len(items))
	for _, item := range items {
		out = append(out, view.Withdrawal(item))
	}
	return out, nil
}

func (s *Service) ReviewWithdrawal(p auth.Principal, id int64, req view.WithdrawalReviewRequest) (view.WithdrawalView, error) {
	if req.Remark != nil && textutil.RuneLen(*req.Remark) > 1000 {
		return view.WithdrawalView{}, biz.New(400, "remark: 长度不能超过1000")
	}
	var result view.WithdrawalView
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		var item domain.Withdrawal
		err := tx.Preload("Veterinarian").First(&item, id).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return biz.New(404, "提现申请不存在")
		}
		if err != nil {
			return err
		}
		if item.Status != domain.WithdrawalRisk && item.Status != domain.WithdrawalFinance {
			return biz.New(409, "当前提现状态不可审核")
		}
		if !req.Approved {
			item.Status = domain.WithdrawalRejected
			var profile domain.VetProfile
			err := tx.Where("user_id = ?", item.VeterinarianID).First(&profile).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return biz.New(404, "兽医档案不存在")
			}
			if err != nil {
				return err
			}
			profile.AvailableBalance = profile.AvailableBalance.Add(item.GrossAmount)
			if err := tx.Omit("User").Save(&profile).Error; err != nil {
				return err
			}
		} else if item.Status == domain.WithdrawalRisk {
			item.Status = domain.WithdrawalFinance
		} else {
			item.Status = domain.WithdrawalPaying
		}
		item.AuditRemark = req.Remark
		item.UpdatedAt = clock.At(clock.Now())
		if err := tx.Omit("Veterinarian").Save(&item).Error; err != nil {
			return err
		}
		if err := record(tx, p.UserID, "REVIEW_WITHDRAWAL", "WITHDRAWAL", strconv.FormatInt(id, 10), strPtr(item.Status)); err != nil {
			return err
		}
		result = view.Withdrawal(item)
		return nil
	})
	return result, err
}

func (s *Service) MarkPaid(p auth.Principal, id int64) (view.WithdrawalView, error) {
	var result view.WithdrawalView
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		var item domain.Withdrawal
		err := tx.Preload("Veterinarian").First(&item, id).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return biz.New(404, "提现申请不存在")
		}
		if err != nil {
			return err
		}
		if item.Status != domain.WithdrawalPaying {
			return biz.New(409, "提现尚未进入打款状态")
		}
		item.Status = domain.WithdrawalPaid
		item.UpdatedAt = clock.At(clock.Now())
		if err := tx.Omit("Veterinarian").Save(&item).Error; err != nil {
			return err
		}
		detail := "银行到账"
		if err := record(tx, p.UserID, "MARK_WITHDRAWAL_PAID", "WITHDRAWAL", strconv.FormatInt(id, 10), &detail); err != nil {
			return err
		}
		result = view.Withdrawal(item)
		return nil
	})
	return result, err
}

func (s *Service) ResolveComplaint(p auth.Principal, orderID int64, refund bool, remark string) (view.OrderView, error) {
	if textutil.RuneLen(remark) > 1000 {
		return view.OrderView{}, biz.New(400, "remark: 长度不能超过1000")
	}
	var result view.OrderView
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		order, err := s.Consult.LockOrder(tx, orderID)
		if err != nil {
			return err
		}
		if order.ComplaintContent == nil {
			return biz.New(409, "订单没有待处理投诉")
		}
		status := "RESOLVED_REJECTED"
		if refund {
			status = "RESOLVED_REFUND"
			order.RefundAmount = order.PaidAmount
			order.SetStatus(domain.OrderRefunded, clock.At(clock.Now()))
		}
		order.ComplaintStatus = &status
		if err := tx.Omit("Owner", "Pet", "Veterinarian").Save(&order).Error; err != nil {
			return err
		}
		if err := record(tx, p.UserID, "RESOLVE_COMPLAINT", "ORDER", strconv.FormatInt(orderID, 10), &remark); err != nil {
			return err
		}
		summary, err := s.Consult.Summary(tx, order.Veterinarian)
		if err != nil {
			return err
		}
		result = view.Order(order, summary)
		return nil
	})
	return result, err
}

func record(tx *gorm.DB, operatorID int64, action, targetType, targetID string, detail *string) error {
	entry := domain.AuditLog{
		OperatorID: &operatorID,
		Action:     action,
		TargetType: targetType,
		TargetID:   targetID,
		Detail:     detail,
		CreatedAt:  clock.At(clock.Now()),
	}
	return tx.Create(&entry).Error
}

func strPtr(v string) *string { return &v }

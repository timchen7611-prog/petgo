package veterinarian

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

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

func (s *Service) Profile(p auth.Principal) (view.VetProfileView, error) {
	profile, err := s.requireProfile(p)
	if err != nil {
		return view.VetProfileView{}, err
	}
	return view.VetProfile(profile), nil
}

// MyApplication 查询当前登录用户的兽医资质申请状态（不要求已拥有兽医角色）。
func (s *Service) MyApplication(p auth.Principal) (*view.VetProfileView, error) {
	var profile domain.VetProfile
	err := s.DB.Preload("User").Where("user_id = ?", p.UserID).First(&profile).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	v := view.VetProfile(profile)
	return &v, nil
}

// ApplyQualification 允许任意已登录用户申请成为兽医（管理员审核通过后授予 veterinarian 角色）。
func (s *Service) ApplyQualification(p auth.Principal, req view.QualificationRequest) (view.VetProfileView, error) {
	return s.saveQualification(p.UserID, req)
}

func (s *Service) SubmitQualification(p auth.Principal, req view.QualificationRequest) (view.VetProfileView, error) {
	if p.Role != domain.RoleVet {
		return view.VetProfileView{}, biz.New(403, "当前角色不是兽医")
	}
	return s.saveQualification(p.UserID, req)
}

func (s *Service) saveQualification(userID int64, req view.QualificationRequest) (view.VetProfileView, error) {
	var problems []string
	number := strings.TrimSpace(req.CertificateNumber)
	certURL := strings.TrimSpace(req.CertificateURL)
	specs := strings.TrimSpace(req.Specializations)
	if number == "" {
		problems = append(problems, "certificateNumber: 不能为空")
	} else if textutil.RuneLen(number) > 100 {
		problems = append(problems, "certificateNumber: 长度不能超过100")
	}
	if certURL == "" {
		problems = append(problems, "certificateUrl: 不能为空")
	} else if textutil.RuneLen(certURL) > 1000 {
		problems = append(problems, "certificateUrl: 长度不能超过1000")
	}
	if specs == "" {
		problems = append(problems, "specializations: 不能为空")
	} else if textutil.RuneLen(specs) > 1000 {
		problems = append(problems, "specializations: 长度不能超过1000")
	}
	if len(problems) > 0 {
		return view.VetProfileView{}, biz.New(400, strings.Join(problems, "; "))
	}
	var user domain.User
	if err := s.DB.First(&user, userID).Error; err != nil {
		return view.VetProfileView{}, err
	}
	var profile domain.VetProfile
	err := s.DB.Where("user_id = ?", userID).First(&profile).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		profile = domain.NewVetProfile(userID)
	} else if err != nil {
		return view.VetProfileView{}, err
	}
	profile.CertificateNumber = &number
	profile.CertificateURL = &certURL
	profile.Specializations = specs
	profile.QualificationStatus = domain.AuditPending
	profile.QualificationRemark = nil
	profile.Availability = domain.AvailabilityOffline
	profile.User = user
	if err := s.DB.Omit("User").Save(&profile).Error; err != nil {
		return view.VetProfileView{}, err
	}
	return view.VetProfile(profile), nil
}

func (s *Service) UpdateStatus(p auth.Principal, availability string) (view.VetProfileView, error) {
	if !validAvailability(availability) {
		return view.VetProfileView{}, biz.New(400, "请求参数格式不正确")
	}
	profile, err := s.requireProfile(p)
	if err != nil {
		return view.VetProfileView{}, err
	}
	if availability != domain.AvailabilityOffline && profile.QualificationStatus != domain.AuditApproved {
		return view.VetProfileView{}, biz.New(403, "资质审核通过后才能接单")
	}
	if profile.SuspendedUntil != nil && !profile.SuspendedUntil.Before(clock.Now()) && availability != domain.AvailabilityOffline {
		return view.VetProfileView{}, biz.New(403, "当前处于暂停接单期")
	}
	profile.Availability = availability
	if err := s.DB.Omit("User").Save(&profile).Error; err != nil {
		return view.VetProfileView{}, err
	}
	return view.VetProfile(profile), nil
}

func (s *Service) Orders(p auth.Principal, status string) ([]view.OrderView, error) {
	if _, err := s.requireProfile(p); err != nil {
		return nil, err
	}
	var orders []domain.ConsultationOrder
	q := s.DB.Preload("Pet.Vaccines").Preload("Owner").Preload("Veterinarian").
		Where("veterinarian_id = ?", p.UserID).Order("created_at desc")
	if status != "" {
		q = q.Where("status = ?", status)
	}
	if err := q.Find(&orders).Error; err != nil {
		return nil, err
	}
	return s.Consult.MapOrders(s.DB, orders)
}

func (s *Service) Earnings(p auth.Principal, period string) (view.EarningsView, error) {
	profile, err := s.requireProfile(p)
	if err != nil {
		return view.EarningsView{}, err
	}
	var orders []domain.ConsultationOrder
	if err := s.DB.Where("veterinarian_id = ?", profile.UserID).Order("created_at desc").Find(&orders).Error; err != nil {
		return view.EarningsView{}, err
	}
	now := clock.Now()
	start := clock.StartOfDay(now)
	end := clock.EndOfDay(now)
	todayIncome := money.Zero()
	var todayCount int64
	platform := money.Zero()
	for _, order := range orders {
		if order.PlatformIncome != nil {
			platform = platform.Add(*order.PlatformIncome)
		}
		if order.CompletedAt == nil {
			continue
		}
		completed := order.CompletedAt.T
		if !completed.Before(start) && !completed.After(end) {
			todayCount++
			if order.VeterinarianIncome != nil {
				todayIncome = todayIncome.Add(*order.VeterinarianIncome)
			}
		}
	}
	return view.EarningsView{
		TodayOrderCount:    todayCount,
		TodayIncome:        todayIncome,
		PendingBalance:     profile.PendingBalance,
		AvailableBalance:   profile.AvailableBalance,
		PlatformServiceFee: platform,
		Trend:              trend(orders, period, now),
	}, nil
}

func (s *Service) RequestWithdrawal(p auth.Principal, req view.WithdrawalRequest) (view.WithdrawalView, error) {
	if p.Role != domain.RoleVet {
		return view.WithdrawalView{}, biz.New(403, "当前角色不是兽医")
	}
	if strings.TrimSpace(req.BankAccount) == "" {
		return view.WithdrawalView{}, biz.New(400, "bankAccount: 不能为空")
	}
	if textutil.RuneLen(req.BankAccount) > 100 {
		return view.WithdrawalView{}, biz.New(400, "bankAccount: 长度不能超过100")
	}
	amount := req.Amount.Round2()
	if amount.Cmp(money.Must("200.00")) < 0 {
		return view.WithdrawalView{}, biz.New(400, "最低提现金额为200元")
	}
	masked, err := MaskBankAccount(req.BankAccount)
	if err != nil {
		return view.WithdrawalView{}, err
	}
	fee, tax, net := Breakdown(amount.Decimal())
	now := clock.At(clock.Now())
	var item domain.Withdrawal
	err = s.DB.Transaction(func(tx *gorm.DB) error {
		q := tx.Preload("User")
		if s.Consult != nil && s.Consult.Driver == "mysql" {
			q = q.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		var profile domain.VetProfile
		findErr := q.Where("user_id = ?", p.UserID).First(&profile).Error
		if errors.Is(findErr, gorm.ErrRecordNotFound) {
			return biz.New(404, "兽医档案不存在，请先提交资质")
		}
		if findErr != nil {
			return findErr
		}
		if amount.Cmp(profile.AvailableBalance) > 0 {
			return biz.New(400, "可提现余额不足")
		}
		item = domain.Withdrawal{
			VeterinarianID:    profile.UserID,
			Veterinarian:      profile.User,
			GrossAmount:       amount,
			HandlingFee:       ToMoney(fee),
			IncomeTax:         ToMoney(tax),
			NetAmount:         ToMoney(net),
			Status:            domain.WithdrawalRisk,
			BankAccountMasked: masked,
			CreatedAt:         now,
			UpdatedAt:         now,
		}
		profile.AvailableBalance = profile.AvailableBalance.Sub(amount)
		if err := tx.Omit("User").Save(&profile).Error; err != nil {
			return err
		}
		if err := tx.Omit("Veterinarian").Create(&item).Error; err != nil {
			return err
		}
		return consultation.RecordWalletLedger(tx, profile, domain.LedgerWithdrawFreeze, money.FromDecimal(amount.Decimal().Neg()), "WITHDRAWAL", strconv.FormatInt(item.ID, 10), "申请提现冻结余额")
	})
	if err != nil {
		return view.WithdrawalView{}, err
	}
	return view.Withdrawal(item), nil
}

// Ledgers 查询当前兽医的钱包收支流水明细。
func (s *Service) Ledgers(p auth.Principal) ([]view.WalletLedgerView, error) {
	if _, err := s.requireProfile(p); err != nil {
		return nil, err
	}
	var items []domain.WalletLedger
	if err := s.DB.Where("veterinarian_id = ?", p.UserID).Order("id desc").Limit(200).Find(&items).Error; err != nil {
		return nil, err
	}
	out := make([]view.WalletLedgerView, 0, len(items))
	for _, item := range items {
		out = append(out, view.WalletLedger(item))
	}
	return out, nil
}

func (s *Service) Withdrawals(p auth.Principal) ([]view.WithdrawalView, error) {
	if _, err := s.requireProfile(p); err != nil {
		return nil, err
	}
	var items []domain.Withdrawal
	err := s.DB.Preload("Veterinarian").Where("veterinarian_id = ?", p.UserID).Order("created_at desc").Find(&items).Error
	if err != nil {
		return nil, err
	}
	out := make([]view.WithdrawalView, 0, len(items))
	for _, item := range items {
		out = append(out, view.Withdrawal(item))
	}
	return out, nil
}

func (s *Service) requireProfile(p auth.Principal) (domain.VetProfile, error) {
	if p.Role != domain.RoleVet {
		return domain.VetProfile{}, biz.New(403, "当前角色不是兽医")
	}
	var profile domain.VetProfile
	err := s.DB.Preload("User").Where("user_id = ?", p.UserID).First(&profile).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.VetProfile{}, biz.New(404, "兽医档案不存在，请先提交资质")
	}
	return profile, err
}

func trend(orders []domain.ConsultationOrder, period string, now time.Time) []view.TrendPoint {
	normalized := strings.ToLower(strings.TrimSpace(period))
	points := 6
	switch normalized {
	case "week":
		points = 7
	case "month":
		points = 30
	default:
		normalized = "day"
	}
	out := make([]view.TrendPoint, 0, points)
	if normalized == "day" {
		start := clock.StartOfDay(now)
		for i := 0; i < points; i++ {
			from := start.Add(time.Duration(i*4) * time.Hour)
			to := from.Add(4 * time.Hour)
			out = append(out, point(from.Format("15:04"), orders, from, to))
		}
		return out
	}
	for offset := points - 1; offset >= 0; offset-- {
		day := clock.StartOfDay(now).AddDate(0, 0, -offset)
		out = append(out, point(day.Format("01-02"), orders, day, day.AddDate(0, 0, 1)))
	}
	return out
}

func point(label string, orders []domain.ConsultationOrder, from, to time.Time) view.TrendPoint {
	income := money.Zero()
	var count int64
	for _, order := range orders {
		if order.CompletedAt == nil {
			continue
		}
		completed := order.CompletedAt.T
		if !completed.Before(from) && completed.Before(to) {
			count++
			if order.VeterinarianIncome != nil {
				income = income.Add(*order.VeterinarianIncome)
			}
		}
	}
	return view.TrendPoint{Label: label, OrderCount: count, Income: income}
}

func validAvailability(value string) bool {
	switch value {
	case domain.AvailabilityOffline, domain.AvailabilityBusy, domain.AvailabilityAccepting, domain.AvailabilityFree:
		return true
	default:
		return false
	}
}

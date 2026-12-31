package consultation

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"wangmiao/pet-backend/internal/auth"
	"wangmiao/pet-backend/internal/biz"
	"wangmiao/pet-backend/internal/clock"
	"wangmiao/pet-backend/internal/content"
	"wangmiao/pet-backend/internal/domain"
	"wangmiao/pet-backend/internal/money"
	"wangmiao/pet-backend/internal/textutil"
	"wangmiao/pet-backend/internal/view"
	"wangmiao/pet-backend/internal/wxpay"
)

type Service struct {
	DB      *gorm.DB
	Driver  string
	FeeRate decimal.Decimal
	Hub     *Hub
	WxPay   *wxpay.Client
}

func New(db *gorm.DB, driver string, feeRate decimal.Decimal, hub *Hub) *Service {
	if hub == nil {
		hub = NewHub()
	}
	return &Service{DB: db, Driver: driver, FeeRate: feeRate, Hub: hub}
}

func (s *Service) Create(p auth.Principal, req view.CreateConsultationRequest) (view.OrderView, error) {
	if err := validateCreate(req); err != nil {
		return view.OrderView{}, err
	}
	var owner domain.User
	if err := s.DB.Preload("Roles").First(&owner, p.UserID).Error; err != nil {
		return view.OrderView{}, err
	}
	if !owner.HasRole(domain.RoleOwner) {
		return view.OrderView{}, biz.New(403, "仅宠物主可以发起问诊")
	}
	var pet domain.Pet
	err := s.DB.Preload("Vaccines").Where("id = ? AND owner_id = ?", req.PetID, p.UserID).First(&pet).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return view.OrderView{}, biz.New(404, "宠物档案不存在")
	}
	if err != nil {
		return view.OrderView{}, err
	}
	price, _, err := priceOf(req.Type)
	if err != nil {
		return view.OrderView{}, err
	}
	now := clock.At(clock.Now())
	payDeadline := clock.At(now.T.Add(30 * time.Minute))
	media := textutil.JoinLines(req.MediaURLs)
	var order domain.ConsultationOrder
	err = s.DB.Transaction(func(tx *gorm.DB) error {
		discount := money.Zero()
		var couponID *int64
		if req.CouponID != nil && *req.CouponID > 0 {
			var coupon domain.Coupon
			findErr := tx.Where("id = ? AND owner_id = ?", *req.CouponID, p.UserID).First(&coupon).Error
			if errors.Is(findErr, gorm.ErrRecordNotFound) {
				return biz.New(404, "所选优惠券不存在")
			}
			if findErr != nil {
				return findErr
			}
			if coupon.Used {
				return biz.New(409, "所选优惠券已被使用")
			}
			if !coupon.ExpiresAt.IsZero() && coupon.ExpiresAt.Before(now.T) {
				return biz.New(409, "所选优惠券已过期")
			}
			discount = coupon.Amount
			if discount.GreaterThan(price) {
				discount = price
			}
			coupon.Used = true
			if err := tx.Save(&coupon).Error; err != nil {
				return err
			}
			cid := coupon.ID
			couponID = &cid
		}

		order = domain.ConsultationOrder{
			OrderNumber:        orderNumber(now.T),
			OwnerID:            owner.ID,
			Owner:              owner,
			PetID:              pet.ID,
			Pet:                pet,
			Type:               req.Type,
			Status:             domain.OrderWaitingPayment,
			SymptomTags:        textutil.JoinComma(req.SymptomTags),
			SymptomDescription: strings.TrimSpace(req.SymptomDescription),
			SymptomDuration:    req.SymptomDuration,
			Medication:         req.Medication,
			ClinicExamination:  req.ClinicExamination,
			MediaURLs:          &media,
			Amount:             price,
			CouponID:           couponID,
			CouponDiscount:     discount,
			PaidAmount:         money.Zero(),
			RefundAmount:       money.Zero(),
			PaymentStatus:      domain.PayStatusUnpaid,
			PaymentDeadline:    &payDeadline,
			CreatedAt:          now,
			UpdatedAt:          now,
		}
		return tx.Omit("Owner", "Pet", "Veterinarian").Create(&order).Error
	})
	if err != nil {
		return view.OrderView{}, err
	}
	order.Pet = pet
	order.Owner = owner
	return view.Order(order, nil), nil
}

func (s *Service) Pay(p auth.Principal, id int64) (view.PaymentResult, error) {
	return s.PreparePayment(context.Background(), p, id, view.PayOrderRequest{
		OrderID:     id,
		Channel:     domain.PayChannelMock,
		ConfirmMock: true,
	})
}

func (s *Service) OwnerOrders(p auth.Principal, status string) ([]view.OrderView, error) {
	var orders []domain.ConsultationOrder
	q := s.DB.Preload("Pet.Vaccines").Preload("Owner").Preload("Veterinarian").
		Where("owner_id = ?", p.UserID).Order("created_at desc")
	if status != "" {
		q = q.Where("status = ?", status)
	}
	if err := q.Find(&orders).Error; err != nil {
		return nil, err
	}
	return s.MapOrders(s.DB, orders)
}

func (s *Service) Get(p auth.Principal, id int64) (view.OrderView, error) {
	order, err := s.loadOrder(s.DB, id)
	if err != nil {
		return view.OrderView{}, err
	}
	if err := requireParticipant(p, order); err != nil {
		return view.OrderView{}, err
	}
	summary, err := s.summary(s.DB, order.Veterinarian)
	if err != nil {
		return view.OrderView{}, err
	}
	return view.Order(order, summary), nil
}

func (s *Service) Cancel(p auth.Principal, id int64) (view.CancelResult, error) {
	return s.CancelWithReason(p, id, "用户主动取消订单")
}

func (s *Service) CandidateOrders(p auth.Principal) ([]view.OrderView, error) {
	var orders []domain.ConsultationOrder
	err := s.DB.Preload("Pet.Vaccines").Preload("Owner").Preload("Veterinarian").
		Where("status = ?", domain.OrderWaitingAcceptance).Order("created_at desc").Find(&orders).Error
	if err != nil {
		return nil, err
	}
	filtered := make([]domain.ConsultationOrder, 0)
	for _, order := range orders {
		// 双角色防自接单：候选单列表过滤本人发起的问诊
		if order.OwnerID == p.UserID {
			continue
		}
		if textutil.ContainsID(order.CandidateVetIds, p.UserID) && !textutil.ContainsID(order.RejectedVetIds, p.UserID) {
			filtered = append(filtered, order)
		}
	}
	return s.MapOrders(s.DB, filtered)
}

func (s *Service) Accept(p auth.Principal, id int64) (view.OrderView, error) {
	var result view.OrderView
	var publish func()
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		order, err := s.lockOrder(tx, id)
		if err != nil {
			return err
		}
		if order.Status != domain.OrderWaitingAcceptance {
			return biz.New(409, "订单已被其他兽医接取")
		}
		if order.OwnerID == p.UserID {
			return biz.New(403, "不能接取自己的问诊订单")
		}
		if !textutil.ContainsID(order.CandidateVetIds, p.UserID) || textutil.ContainsID(order.RejectedVetIds, p.UserID) {
			return biz.New(403, "该订单未分配给当前兽医")
		}
		profile, err := s.requireVet(tx, p.UserID)
		if err != nil {
			return err
		}
		if err := ensureCanAccept(profile, clock.Now()); err != nil {
			return err
		}
		now := clock.At(clock.Now())
		vetID := profile.UserID
		order.VeterinarianID = &vetID
		order.Veterinarian = &profile.User
		order.AcceptedAt = &now
		ends := now.Add(24 * time.Hour)
		order.ConsultationEndsAt = &ends
		order.SetStatus(domain.OrderConsulting, now)
		share := order.PaidAmount.MulRate(decimal.NewFromInt(1).Sub(s.FeeRate))
		profile.PendingBalance = profile.PendingBalance.Add(share)
		profile.Availability = domain.AvailabilityBusy
		profile.ConsecutiveRejects = 0
		pendingStatus := domain.SettlementPending
		order.SettlementStatus = &pendingStatus
		if err := tx.Omit("User").Save(&profile).Error; err != nil {
			return err
		}
		if share.GreaterThan(money.Zero()) {
			if err := RecordWalletLedger(tx, profile, domain.LedgerPendingIn, share, "ORDER", strconv.FormatInt(order.ID, 10), "接单待结算入账-"+order.OrderNumber); err != nil {
				return err
			}
		}
		if err := saveOrder(tx, &order); err != nil {
			return err
		}
		msg, err := s.addSystemMessage(tx, order, profile.UserID, profile.User.Nickname+"已接单，问诊会话已开始")
		if err != nil {
			return err
		}
		if err := upsertReadCursor(tx, order.ID, profile.UserID, msg.ID); err != nil {
			return err
		}
		summary, err := s.summary(tx, order.Veterinarian)
		if err != nil {
			return err
		}
		result = view.Order(order, summary)
		participants := orderParticipants(order)
		statusEvent := orderStatusEvent(order)
		ownerID := order.OwnerID
		publish = func() {
			s.Hub.PublishOrderMessage(order.ID, participants, msg)
			s.Hub.PublishOrderUpdate(order.ID, participants, statusEvent)
			s.pushUnread(auth.Principal{UserID: ownerID, Role: domain.RoleOwner})
		}
		return nil
	})
	if publish != nil {
		publish()
	}
	return result, err
}

func (s *Service) Reject(p auth.Principal, id int64) error {
	return s.DB.Transaction(func(tx *gorm.DB) error {
		order, err := s.lockOrder(tx, id)
		if err != nil {
			return err
		}
		if order.Status != domain.OrderWaitingAcceptance || !textutil.ContainsID(order.CandidateVetIds, p.UserID) {
			return biz.New(409, "订单不可拒绝")
		}
		order.RejectedVetIds = textutil.AddID(order.RejectedVetIds, p.UserID)
		profile, err := s.requireVet(tx, p.UserID)
		if err != nil {
			return err
		}
		profile.ConsecutiveRejects++
		if profile.ConsecutiveRejects >= 3 {
			until := clock.At(clock.Now().Add(time.Hour))
			profile.SuspendedUntil = &until
			profile.Availability = domain.AvailabilityOffline
		}
		if err := tx.Omit("User").Save(&profile).Error; err != nil {
			return err
		}
		rejected := textutil.ParseIDs(order.RejectedVetIds)
		candidates := textutil.ParseIDs(order.CandidateVetIds)
		if textutil.ContainsAll(rejected, candidates) {
			if _, err := s.match(tx, &order, textutil.IDSet(rejected), clock.Now()); err != nil {
				return err
			}
		}
		order.Touch(clock.At(clock.Now()))
		return saveOrder(tx, &order)
	})
}

func (s *Service) Complete(p auth.Principal, id int64, req view.CompleteRequest) (view.OrderView, error) {
	if err := validateComplete(req); err != nil {
		return view.OrderView{}, err
	}
	var result view.OrderView
	var publish func()
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		order, err := s.lockOrder(tx, id)
		if err != nil {
			return err
		}
		if order.VeterinarianID == nil || *order.VeterinarianID != p.UserID {
			return biz.New(403, "无权操作该订单")
		}
		if order.Status != domain.OrderConsulting {
			return biz.New(409, "当前订单不可完成")
		}
		platform := order.PaidAmount.MulRate(s.FeeRate)
		vetIncome := order.PaidAmount.Sub(platform)
		diagnosis := strings.TrimSpace(req.Diagnosis)
		order.Diagnosis = &diagnosis
		order.MedicationAdvice = req.MedicationAdvice
		order.PlatformIncome = &platform
		order.VeterinarianIncome = &vetIncome
		now := clock.At(clock.Now())
		order.CompletedAt = &now
		settledStatus := domain.SettlementSettled
		order.SettlementStatus = &settledStatus
		order.SetStatus(domain.OrderCompleted, now)
		profile, err := s.requireVet(tx, p.UserID)
		if err != nil {
			return err
		}
		profile.PendingBalance = profile.PendingBalance.Sub(vetIncome).MaxZero()
		profile.AvailableBalance = profile.AvailableBalance.Add(vetIncome)
		profile.Availability = domain.AvailabilityFree
		if err := tx.Omit("User").Save(&profile).Error; err != nil {
			return err
		}
		if vetIncome.GreaterThan(money.Zero()) {
			if err := RecordWalletLedger(tx, profile, domain.LedgerAvailableIn, vetIncome, "ORDER", strconv.FormatInt(order.ID, 10), "问诊完成结算入账-"+order.OrderNumber); err != nil {
				return err
			}
		}
		if err := saveOrder(tx, &order); err != nil {
			return err
		}
		msg, err := s.addSystemMessage(tx, order, p.UserID, "问诊已结束，诊断与用药建议已归档")
		if err != nil {
			return err
		}
		if err := upsertReadCursor(tx, order.ID, p.UserID, msg.ID); err != nil {
			return err
		}
		summary, err := s.summary(tx, order.Veterinarian)
		if err != nil {
			return err
		}
		result = view.Order(order, summary)
		participants := orderParticipants(order)
		statusEvent := orderStatusEvent(order)
		ownerID := order.OwnerID
		publish = func() {
			s.Hub.PublishOrderMessage(order.ID, participants, msg)
			s.Hub.PublishOrderUpdate(order.ID, participants, statusEvent)
			s.pushUnread(auth.Principal{UserID: ownerID, Role: domain.RoleOwner})
		}
		return nil
	})
	if publish != nil {
		publish()
	}
	return result, err
}

func (s *Service) Review(p auth.Principal, id int64, req view.ReviewRequest) (view.OrderView, error) {
	if req.Rating < 1 || req.Rating > 5 {
		return view.OrderView{}, biz.New(400, "rating: 必须在1到5之间")
	}
	if req.Comment != nil && textutil.RuneLen(*req.Comment) > 2000 {
		return view.OrderView{}, biz.New(400, "comment: 长度不能超过2000")
	}
	var result view.OrderView
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		order, err := s.lockOrder(tx, id)
		if err != nil {
			return err
		}
		if order.OwnerID != p.UserID {
			return biz.New(403, "无权访问该订单")
		}
		if order.Status != domain.OrderCompleted {
			return biz.New(409, "仅已完成订单可以评价")
		}
		if order.Rating != nil {
			return biz.New(409, "该订单已评价")
		}
		rating := req.Rating
		order.Rating = &rating
		order.ReviewComment = req.Comment
		if order.VeterinarianID != nil {
			var profile domain.VetProfile
			err := tx.Where("user_id = ?", *order.VeterinarianID).First(&profile).Error
			if err == nil {
				sum := profile.Rating.Decimal().Add(decimal.NewFromInt(int64(req.Rating)))
				profile.Rating = money.FromDecimal(sum.DivRound(decimal.NewFromInt(2), 2))
				if err := tx.Omit("User").Save(&profile).Error; err != nil {
					return err
				}
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}
		if err := saveOrder(tx, &order); err != nil {
			return err
		}
		summary, err := s.summary(tx, order.Veterinarian)
		if err != nil {
			return err
		}
		result = view.Order(order, summary)
		return nil
	})
	return result, err
}

func (s *Service) Complain(p auth.Principal, id int64, req view.ComplaintRequest) (view.OrderView, error) {
	contentText := strings.TrimSpace(req.Content)
	if contentText == "" {
		return view.OrderView{}, biz.New(400, "content: 不能为空")
	}
	if textutil.RuneLen(contentText) > 2000 {
		return view.OrderView{}, biz.New(400, "content: 长度不能超过2000")
	}
	sanitized, err := content.Sanitize(&contentText)
	if err != nil {
		return view.OrderView{}, err
	}
	var result view.OrderView
	err = s.DB.Transaction(func(tx *gorm.DB) error {
		order, err := s.lockOrder(tx, id)
		if err != nil {
			return err
		}
		if order.OwnerID != p.UserID {
			return biz.New(403, "无权访问该订单")
		}
		if !order.PaidAmount.IsNegative() && order.PaidAmount.IsZero() {
			return biz.New(409, "未支付订单不能投诉")
		}
		status := "PENDING"
		order.ComplaintContent = sanitized
		order.ComplaintStatus = &status
		if err := saveOrder(tx, &order); err != nil {
			return err
		}
		summary, err := s.summary(tx, order.Veterinarian)
		if err != nil {
			return err
		}
		result = view.Order(order, summary)
		return nil
	})
	return result, err
}

func (s *Service) Messages(p auth.Principal, orderID int64) ([]view.MessageView, error) {
	return s.MessagesAfter(p, orderID, 0)
}

func (s *Service) MessagesAfter(p auth.Principal, orderID int64, afterID int64) ([]view.MessageView, error) {
	order, err := s.loadOrder(s.DB, orderID)
	if err != nil {
		return nil, err
	}
	if err := requireParticipant(p, order); err != nil {
		return nil, err
	}
	var messages []domain.ConsultationMessage
	q := s.DB.Preload("Sender").Where("order_id = ?", orderID)
	if afterID > 0 {
		q = q.Where("id > ?", afterID)
	}
	err = q.Order("id asc").Find(&messages).Error
	if err != nil {
		return nil, err
	}
	out := make([]view.MessageView, 0, len(messages))
	for _, message := range messages {
		out = append(out, view.Message(message, message.Sender.Nickname))
	}
	return out, nil
}

func (s *Service) SendMessage(p auth.Principal, orderID int64, req view.MessageRequest) (view.MessageView, error) {
	if !validMessageType(req.Type) {
		return view.MessageView{}, biz.New(400, "请求参数格式不正确")
	}
	hasContent := req.Content != nil && strings.TrimSpace(*req.Content) != ""
	hasMedia := req.MediaURL != nil && strings.TrimSpace(*req.MediaURL) != ""
	switch req.Type {
	case domain.MessageText:
		if !hasContent {
			return view.MessageView{}, biz.New(400, "文字消息不能为空")
		}
	case domain.MessagePrescription:
		if !hasContent && !hasMedia {
			return view.MessageView{}, biz.New(400, "处方/建议内容不能为空")
		}
	case domain.MessageSystem:
		if !hasContent {
			return view.MessageView{}, biz.New(400, "系统消息不能为空")
		}
	default:
		if !hasMedia {
			return view.MessageView{}, biz.New(400, "媒体消息必须包含文件地址")
		}
	}
	if req.Content != nil && textutil.RuneLen(*req.Content) > 6000 {
		return view.MessageView{}, biz.New(400, "content: 长度不能超过6000")
	}
	if req.MediaURL != nil && textutil.RuneLen(*req.MediaURL) > 1000 {
		return view.MessageView{}, biz.New(400, "mediaUrl: 长度不能超过1000")
	}
	sanitized, err := content.Sanitize(req.Content)
	if err != nil {
		return view.MessageView{}, err
	}
	var result view.MessageView
	var publish func()
	err = s.DB.Transaction(func(tx *gorm.DB) error {
		order, err := s.lockOrder(tx, orderID)
		if err != nil {
			return err
		}
		if err := requireParticipant(p, order); err != nil {
			return err
		}
		if order.Status != domain.OrderConsulting {
			return biz.New(409, "当前会话不可发送消息")
		}
		var sender domain.User
		if err := tx.First(&sender, p.UserID).Error; err != nil {
			return err
		}
		now := clock.At(clock.Now())
		msg := domain.ConsultationMessage{
			OrderID:   order.ID,
			SenderID:  sender.ID,
			Sender:    sender,
			Type:      req.Type,
			Content:   sanitized,
			MediaURL:  req.MediaURL,
			CreatedAt: now,
		}
		if err := tx.Omit("Sender").Create(&msg).Error; err != nil {
			return err
		}
		if err := upsertReadCursor(tx, order.ID, sender.ID, msg.ID); err != nil {
			return err
		}
		order.Touch(now)
		if err := saveOrder(tx, &order); err != nil {
			return err
		}
		result = view.Message(msg, sender.Nickname)
		result.ClientMsgID = req.ClientMsgID

		participants := orderParticipants(order)
		peer := peerPrincipalOf(order, sender.ID)
		publish = func() {
			s.Hub.PublishOrderMessage(order.ID, participants, result)
			if peer.UserID > 0 {
				s.pushUnread(peer)
			}
		}
		return nil
	})
	if publish != nil {
		publish()
	}
	return result, err
}

// MarkRead 记录当前用户在指定问诊订单的已读水位，并实时通知对端更新已读回执与本端未读总数。
func (s *Service) MarkRead(p auth.Principal, orderID int64, lastMessageID *int64) (view.ReadReceiptView, error) {
	var receipt view.ReadReceiptView
	var publish func()
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		order, err := s.loadOrder(tx, orderID)
		if err != nil {
			return err
		}
		if err := requireParticipant(p, order); err != nil {
			return err
		}
		targetID := int64(0)
		if lastMessageID != nil && *lastMessageID > 0 {
			targetID = *lastMessageID
		} else {
			var latest domain.ConsultationMessage
			err := tx.Where("order_id = ?", orderID).Order("id desc").First(&latest).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			targetID = latest.ID
		}
		now := clock.At(clock.Now())
		finalID, err := upsertReadCursorWithReturn(tx, orderID, p.UserID, targetID, now)
		if err != nil {
			return err
		}
		receipt = view.ReadReceiptView{
			OrderID:       orderID,
			UserID:        p.UserID,
			LastReadMsgID: finalID,
			UpdatedAt:     now,
		}
		participants := orderParticipants(order)
		publish = func() {
			s.Hub.PublishRead(orderID, participants, receipt)
			s.pushUnread(p)
		}
		return nil
	})
	if publish != nil {
		publish()
	}
	return receipt, err
}

// ReadState 获取当前用户在某订单的本人与对端已读水位。
func (s *Service) ReadState(p auth.Principal, orderID int64) (view.ReadStateView, error) {
	order, err := s.loadOrder(s.DB, orderID)
	if err != nil {
		return view.ReadStateView{}, err
	}
	if err := requireParticipant(p, order); err != nil {
		return view.ReadStateView{}, err
	}
	var cursors []domain.ConsultationReadCursor
	if err := s.DB.Where("order_id = ?", orderID).Find(&cursors).Error; err != nil {
		return view.ReadStateView{}, err
	}
	state := view.ReadStateView{OrderID: orderID}
	peerID := peerUserIDOf(order, p.UserID)
	for _, cursor := range cursors {
		if cursor.UserID == p.UserID {
			state.MyLastReadMsgID = cursor.LastReadMsgID
		}
		if peerID > 0 && cursor.UserID == peerID {
			state.PeerLastReadMsgID = cursor.LastReadMsgID
		}
	}
	return state, nil
}

// Conversations 返回当前用户的 IM 问诊会话列表，包含最新消息预览、未读角标与对方已读水位，按最近活跃时间倒序。
func (s *Service) Conversations(p auth.Principal) ([]view.ConversationView, error) {
	orders, err := s.loadUserOrders(s.DB, p)
	if err != nil {
		return nil, err
	}
	if len(orders) == 0 {
		return []view.ConversationView{}, nil
	}
	orderIDs := make([]int64, len(orders))
	for i, o := range orders {
		orderIDs[i] = o.ID
	}

	var allMessages []domain.ConsultationMessage
	if err := s.DB.Preload("Sender").Where("order_id IN ?", orderIDs).Order("id asc").Find(&allMessages).Error; err != nil {
		return nil, err
	}
	var allCursors []domain.ConsultationReadCursor
	if err := s.DB.Where("order_id IN ?", orderIDs).Find(&allCursors).Error; err != nil {
		return nil, err
	}

	cursorMap := make(map[int64]map[int64]int64, len(orders))
	for _, c := range allCursors {
		if cursorMap[c.OrderID] == nil {
			cursorMap[c.OrderID] = map[int64]int64{}
		}
		cursorMap[c.OrderID][c.UserID] = c.LastReadMsgID
	}

	lastMsgMap := make(map[int64]domain.ConsultationMessage, len(orders))
	unreadMap := make(map[int64]int64, len(orders))
	for _, m := range allMessages {
		lastMsgMap[m.OrderID] = m
		myCursor := int64(0)
		if cm := cursorMap[m.OrderID]; cm != nil {
			myCursor = cm[p.UserID]
		}
		if m.ID > myCursor && m.SenderID != p.UserID {
			unreadMap[m.OrderID]++
		}
	}

	items := make([]view.ConversationView, 0, len(orders))
	for _, order := range orders {
		peerID, peerName, peerAvatar, peerRole := resolvePeer(order, p)
		var peerIDPtr *int64
		if peerID > 0 {
			idCopy := peerID
			peerIDPtr = &idCopy
		}
		item := view.ConversationView{
			OrderID:            order.ID,
			OrderNumber:        order.OrderNumber,
			OrderStatus:        order.Status,
			OrderType:          order.Type,
			PetID:              order.PetID,
			PetName:            order.Pet.Name,
			PetBreed:           order.Pet.Breed,
			PetAvatar:          order.Pet.AvatarURL,
			PeerUserID:         peerIDPtr,
			PeerName:           peerName,
			PeerAvatar:         peerAvatar,
			PeerRole:           peerRole,
			LastMessagePreview: defaultConversationPreview(order),
			UnreadCount:        unreadMap[order.ID],
			UpdatedAt:          order.UpdatedAt,
		}
		if peerID > 0 && cursorMap[order.ID] != nil {
			item.PeerLastReadMsgID = cursorMap[order.ID][peerID]
		}
		if lastMsg, ok := lastMsgMap[order.ID]; ok {
			mv := view.Message(lastMsg, lastMsg.Sender.Nickname)
			t := lastMsg.CreatedAt
			item.LastMessage = &mv
			item.LastMessagePreview = previewMessage(lastMsg)
			item.LastMessageAt = &t
		}
		items = append(items, item)
	}

	sort.SliceStable(items, func(i, j int) bool {
		ti := items[i].UpdatedAt.T
		if items[i].LastMessageAt != nil {
			ti = items[i].LastMessageAt.T
		}
		tj := items[j].UpdatedAt.T
		if items[j].LastMessageAt != nil {
			tj = items[j].LastMessageAt.T
		}
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		return items[i].OrderID > items[j].OrderID
	})
	return items, nil
}

// UnreadSummary 统计当前用户全部问诊会话的未读总数与各订单未读数。
func (s *Service) UnreadSummary(p auth.Principal) (view.UnreadSummaryView, error) {
	orders, err := s.loadUserOrders(s.DB, p)
	if err != nil {
		return view.UnreadSummaryView{}, err
	}
	byOrder := make(map[int64]int64)
	if len(orders) == 0 {
		return view.UnreadSummaryView{TotalUnread: 0, ByOrder: byOrder}, nil
	}
	orderIDs := make([]int64, len(orders))
	for i, o := range orders {
		orderIDs[i] = o.ID
	}

	var cursors []domain.ConsultationReadCursor
	if err := s.DB.Where("user_id = ? AND order_id IN ?", p.UserID, orderIDs).Find(&cursors).Error; err != nil {
		return view.UnreadSummaryView{}, err
	}
	cursorMap := make(map[int64]int64, len(cursors))
	for _, c := range cursors {
		cursorMap[c.OrderID] = c.LastReadMsgID
	}

	var messages []domain.ConsultationMessage
	if err := s.DB.Select("id", "order_id", "sender_id").Where("order_id IN ? AND sender_id <> ?", orderIDs, p.UserID).Find(&messages).Error; err != nil {
		return view.UnreadSummaryView{}, err
	}

	var total int64
	for _, m := range messages {
		if m.ID > cursorMap[m.OrderID] {
			byOrder[m.OrderID]++
			total++
		}
	}
	return view.UnreadSummaryView{
		TotalUnread: total,
		ByOrder:     byOrder,
	}, nil
}

func (s *Service) pushUnread(p auth.Principal) {
	if p.UserID <= 0 {
		return
	}
	summary, err := s.UnreadSummary(p)
	if err == nil {
		s.Hub.PublishUnreadUpdate(p.UserID, summary)
	}
}

func (s *Service) loadUserOrders(db *gorm.DB, p auth.Principal) ([]domain.ConsultationOrder, error) {
	var orders []domain.ConsultationOrder
	q := db.Preload("Pet").Preload("Owner").Preload("Veterinarian")
	switch p.Role {
	case domain.RoleVet:
		q = q.Where("veterinarian_id = ?", p.UserID).Order("updated_at desc")
	case domain.RoleAdmin:
		q = q.Order("updated_at desc").Limit(100)
	default:
		q = q.Where("owner_id = ?", p.UserID).Order("updated_at desc")
	}
	if err := q.Find(&orders).Error; err != nil {
		return nil, err
	}
	return orders, nil
}

func (s *Service) CanSubscribe(p auth.Principal, orderID int64) error {
	order, err := s.loadOrder(s.DB, orderID)
	if err != nil {
		return err
	}
	return requireParticipant(p, order)
}

func (s *Service) Expire() (int, int, error) {
	_, _ = s.expireUnpaid()
	refunded, err := s.expireOverdue()
	if err != nil {
		return 0, 0, err
	}
	closed, err := s.expireConsulting()
	return refunded, closed, err
}

func (s *Service) expireUnpaid() (int, error) {
	var orders []domain.ConsultationOrder
	if err := s.DB.Where("status = ?", domain.OrderWaitingPayment).Find(&orders).Error; err != nil {
		return 0, err
	}
	now := clock.Now()
	count := 0
	for _, item := range orders {
		deadline := item.CreatedAt.T.Add(30 * time.Minute)
		if item.PaymentDeadline != nil {
			deadline = item.PaymentDeadline.T
		}
		if !deadline.Before(now) {
			continue
		}
		var publish func()
		err := s.DB.Transaction(func(tx *gorm.DB) error {
			order, err := s.lockOrder(tx, item.ID)
			if err != nil {
				return err
			}
			if order.Status != domain.OrderWaitingPayment {
				return nil
			}
			moment := clock.At(clock.Now())
			if order.WxOutTradeNo != nil && s.WxPay != nil && !s.isWxPayMock() {
				_ = s.WxPay.CloseOrder(context.Background(), *order.WxOutTradeNo)
			}
			_, _ = returnCouponLocked(tx, order.CouponID)
			_ = tx.Model(&domain.PaymentOrder{}).
				Where("order_id = ? AND status = ?", order.ID, domain.PayStatusPrepay).
				Updates(map[string]any{"status": domain.PayStatusClosed, "closed_at": moment, "updated_at": moment}).Error
			reason := "超时未支付自动关闭"
			order.CancelReason = &reason
			order.CancelledAt = &moment
			order.PaymentStatus = domain.PayStatusClosed
			order.SetStatus(domain.OrderClosed, moment)
			if err := saveOrder(tx, &order); err != nil {
				return err
			}
			participants := orderParticipants(order)
			statusEvent := orderStatusEvent(order)
			publish = func() {
				s.Hub.PublishOrderUpdate(order.ID, participants, statusEvent)
			}
			count++
			return nil
		})
		if err != nil {
			return count, err
		}
		if publish != nil {
			publish()
		}
	}
	return count, nil
}

func (s *Service) expireOverdue() (int, error) {
	var orders []domain.ConsultationOrder
	if err := s.DB.Where("status = ?", domain.OrderWaitingAcceptance).Find(&orders).Error; err != nil {
		return 0, err
	}
	now := clock.Now()
	count := 0
	for _, item := range orders {
		if item.MatchDeadline == nil || !item.MatchDeadline.Before(now) {
			continue
		}
		var publish func()
		err := s.DB.Transaction(func(tx *gorm.DB) error {
			order, err := s.lockOrder(tx, item.ID)
			if err != nil {
				return err
			}
			if order.Status != domain.OrderWaitingAcceptance || order.MatchDeadline == nil || !order.MatchDeadline.Before(clock.Now()) {
				return nil
			}
			moment := clock.At(clock.Now())
			if order.PaidAmount.GreaterThan(money.Zero()) {
				if _, err := s.refundPaymentLocked(tx, &order, order.PaidAmount, money.Zero(), "问诊订单超时未接单自动全额退款"); err != nil {
					return err
				}
			}
			couponReturned, _ := returnCouponLocked(tx, order.CouponID)
			order.SetStatus(domain.OrderRefunded, moment)
			if err := saveOrder(tx, &order); err != nil {
				return err
			}
			coupon := domain.Coupon{
				OwnerID:   order.OwnerID,
				Reason:    "问诊订单超时未接单补偿",
				Amount:    money.Must("3.00"),
				ExpiresAt: clock.At(moment.T.AddDate(0, 3, 0)),
				CreatedAt: moment,
			}
			if err := tx.Create(&coupon).Error; err != nil {
				return err
			}
			tip := "订单超时未接单，已全额退款并发放3元优惠券"
			if couponReturned {
				tip += "（原抵扣券已退回）"
			}
			msg, err := s.addSystemMessage(tx, order, order.OwnerID, tip)
			if err != nil {
				return err
			}
			participants := orderParticipants(order)
			statusEvent := orderStatusEvent(order)
			publish = func() {
				s.Hub.PublishOrderMessage(order.ID, participants, msg)
				s.Hub.PublishOrderUpdate(order.ID, participants, statusEvent)
			}
			count++
			return nil
		})
		if err != nil {
			return count, err
		}
		if publish != nil {
			publish()
		}
	}
	return count, nil
}

func (s *Service) expireConsulting() (int, error) {
	var orders []domain.ConsultationOrder
	if err := s.DB.Where("status = ?", domain.OrderConsulting).Find(&orders).Error; err != nil {
		return 0, err
	}
	now := clock.Now()
	count := 0
	for _, item := range orders {
		if item.ConsultationEndsAt == nil || !item.ConsultationEndsAt.Before(now) {
			continue
		}
		var publish func()
		err := s.DB.Transaction(func(tx *gorm.DB) error {
			order, err := s.lockOrder(tx, item.ID)
			if err != nil {
				return err
			}
			if order.Status != domain.OrderConsulting || order.ConsultationEndsAt == nil || !order.ConsultationEndsAt.Before(clock.Now()) {
				return nil
			}
			moment := clock.At(clock.Now())
			if order.VeterinarianID != nil {
				var profile domain.VetProfile
				err := tx.Where("user_id = ?", *order.VeterinarianID).First(&profile).Error
				if err == nil {
					income := order.PaidAmount.MulRate(decimal.NewFromInt(1).Sub(s.FeeRate))
					if order.VeterinarianIncome != nil {
						income = *order.VeterinarianIncome
					} else {
						order.VeterinarianIncome = &income
						platform := order.PaidAmount.Sub(income)
						order.PlatformIncome = &platform
					}
					profile.PendingBalance = profile.PendingBalance.Sub(income).MaxZero()
					profile.AvailableBalance = profile.AvailableBalance.Add(income)
					profile.Availability = domain.AvailabilityFree
					if err := tx.Omit("User").Save(&profile).Error; err != nil {
						return err
					}
					if income.GreaterThan(money.Zero()) {
						if err := RecordWalletLedger(tx, profile, domain.LedgerAvailableIn, income, "ORDER", strconv.FormatInt(order.ID, 10), "问诊到期自动结算-"+order.OrderNumber); err != nil {
							return err
						}
					}
				} else if !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
			}
			order.CompletedAt = &moment
			settledStatus := domain.SettlementSettled
			order.SettlementStatus = &settledStatus
			order.SetStatus(domain.OrderClosed, moment)
			if err := saveOrder(tx, &order); err != nil {
				return err
			}
			msg, err := s.addSystemMessage(tx, order, order.OwnerID, "问诊时间已结束，会话已自动关闭")
			if err != nil {
				return err
			}
			participants := orderParticipants(order)
			statusEvent := orderStatusEvent(order)
			publish = func() {
				s.Hub.PublishOrderMessage(order.ID, participants, msg)
				s.Hub.PublishOrderUpdate(order.ID, participants, statusEvent)
			}
			count++
			return nil
		})
		if err != nil {
			return count, err
		}
		if publish != nil {
			publish()
		}
	}
	return count, nil
}

func (s *Service) match(tx *gorm.DB, order *domain.ConsultationOrder, excluded map[int64]struct{}, now time.Time) ([]int64, error) {
	var profiles []domain.VetProfile
	err := tx.Preload("User").Where("qualification_status = ? AND availability IN ?", domain.AuditApproved, []string{domain.AvailabilityFree, domain.AvailabilityAccepting}).Find(&profiles).Error
	if err != nil {
		return nil, err
	}
	candidates := make([]Candidate, 0, len(profiles))
	for _, profile := range profiles {
		accepted, err := s.acceptedToday(tx, profile.UserID, now)
		if err != nil {
			return nil, err
		}
		var suspended *time.Time
		if profile.SuspendedUntil != nil {
			t := profile.SuspendedUntil.T
			suspended = &t
		}
		response := profile.ResponseScore.Decimal()
		rating := profile.Rating.Decimal()
		candidates = append(candidates, Candidate{
			UserID:          profile.UserID,
			Specializations: profile.Specializations,
			Availability:    profile.Availability,
			Qualification:   profile.QualificationStatus,
			AcceptanceRate:  profile.AcceptanceRate.Decimal(),
			ResponseScore:   response,
			Rating:          rating,
			SuspendedUntil:  suspended,
			AcceptedToday:   accepted,
		})
	}
	mergedExcluded := make(map[int64]struct{}, len(excluded)+1)
	for id := range excluded {
		mergedExcluded[id] = struct{}{}
	}
	// 双角色防自接单：自动匹配候选兽医时排除订单宠物主本人
	if order.OwnerID > 0 {
		mergedExcluded[order.OwnerID] = struct{}{}
	}
	ids := SelectCandidates(candidates, order.SymptomTags, mergedExcluded, now)
	order.CandidateVetIds = textutil.JoinIDs(ids)
	if ids == nil {
		ids = []int64{}
	}
	return ids, nil
}

func (s *Service) acceptedToday(tx *gorm.DB, vetID int64, now time.Time) (int, error) {
	start := clock.At(clock.StartOfDay(now))
	end := clock.At(clock.EndOfDay(now))
	var n int64
	err := tx.Model(&domain.ConsultationOrder{}).
		Where("veterinarian_id = ? AND accepted_at >= ? AND accepted_at <= ?", vetID, start, end).
		Count(&n).Error
	return int(n), err
}

func (s *Service) LockOrder(tx *gorm.DB, id int64) (domain.ConsultationOrder, error) {
	return s.lockOrder(tx, id)
}

func (s *Service) Summary(tx *gorm.DB, user *domain.User) (*view.VetSummary, error) {
	return s.summary(tx, user)
}

func (s *Service) lockOrder(tx *gorm.DB, id int64) (domain.ConsultationOrder, error) {
	q := tx
	if s.Driver == "mysql" {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var order domain.ConsultationOrder
	err := q.First(&order, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return order, biz.New(404, "问诊订单不存在")
	}
	if err != nil {
		return order, err
	}
	err = tx.Preload("Pet.Vaccines").Preload("Owner").Preload("Veterinarian").First(&order, id).Error
	return order, err
}

func (s *Service) loadOrder(db *gorm.DB, id int64) (domain.ConsultationOrder, error) {
	var order domain.ConsultationOrder
	err := db.Preload("Pet.Vaccines").Preload("Owner").Preload("Veterinarian").First(&order, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return order, biz.New(404, "问诊订单不存在")
	}
	return order, err
}

func (s *Service) requireVet(tx *gorm.DB, userID int64) (domain.VetProfile, error) {
	var profile domain.VetProfile
	err := tx.Preload("User").Where("user_id = ?", userID).First(&profile).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return profile, biz.New(404, "兽医档案不存在")
	}
	return profile, err
}

func (s *Service) summary(tx *gorm.DB, user *domain.User) (*view.VetSummary, error) {
	if user == nil || user.ID == 0 {
		return nil, nil
	}
	summary := &view.VetSummary{ID: user.ID, Nickname: user.Nickname}
	var profile domain.VetProfile
	err := tx.Where("user_id = ?", user.ID).First(&profile).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return summary, nil
	}
	if err != nil {
		return nil, err
	}
	rating := profile.Rating
	status := profile.QualificationStatus
	summary.Rating = &rating
	summary.QualificationStatus = &status
	return summary, nil
}

func (s *Service) MapOrders(db *gorm.DB, orders []domain.ConsultationOrder) ([]view.OrderView, error) {
	out := make([]view.OrderView, 0, len(orders))
	for _, order := range orders {
		summary, err := s.summary(db, order.Veterinarian)
		if err != nil {
			return nil, err
		}
		out = append(out, view.Order(order, summary))
	}
	return out, nil
}

func (s *Service) addSystemMessage(tx *gorm.DB, order domain.ConsultationOrder, senderID int64, text string) (view.MessageView, error) {
	if senderID <= 0 {
		senderID = order.OwnerID
	}
	senderName := order.Owner.Nickname
	if order.Veterinarian != nil && order.Veterinarian.ID == senderID {
		senderName = order.Veterinarian.Nickname
	}
	contentText := text
	msg := domain.ConsultationMessage{
		OrderID:   order.ID,
		SenderID:  senderID,
		Type:      domain.MessageSystem,
		Content:   &contentText,
		CreatedAt: clock.At(clock.Now()),
	}
	if err := tx.Omit("Sender").Create(&msg).Error; err != nil {
		return view.MessageView{}, err
	}
	return view.Message(msg, senderName), nil
}

func upsertReadCursor(tx *gorm.DB, orderID, userID, msgID int64) error {
	_, err := upsertReadCursorWithReturn(tx, orderID, userID, msgID, clock.At(clock.Now()))
	return err
}

func upsertReadCursorWithReturn(tx *gorm.DB, orderID, userID, msgID int64, now clock.WallTime) (int64, error) {
	if orderID <= 0 || userID <= 0 {
		return 0, nil
	}
	var cursor domain.ConsultationReadCursor
	err := tx.Where("order_id = ? AND user_id = ?", orderID, userID).First(&cursor).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		cursor = domain.ConsultationReadCursor{
			OrderID:       orderID,
			UserID:        userID,
			LastReadMsgID: msgID,
			UpdatedAt:     now,
		}
		if err := tx.Create(&cursor).Error; err != nil {
			return 0, err
		}
		return cursor.LastReadMsgID, nil
	}
	if err != nil {
		return 0, err
	}
	if msgID > cursor.LastReadMsgID {
		cursor.LastReadMsgID = msgID
		cursor.UpdatedAt = now
		if err := tx.Save(&cursor).Error; err != nil {
			return 0, err
		}
	}
	return cursor.LastReadMsgID, nil
}

func orderParticipants(order domain.ConsultationOrder) []int64 {
	users := []int64{order.OwnerID}
	if order.VeterinarianID != nil && *order.VeterinarianID > 0 && *order.VeterinarianID != order.OwnerID {
		users = append(users, *order.VeterinarianID)
	}
	return users
}

func orderStatusEvent(order domain.ConsultationOrder) view.OrderStatusEventView {
	ev := view.OrderStatusEventView{
		OrderID:        order.ID,
		OrderNumber:    order.OrderNumber,
		Status:         order.Status,
		VeterinarianID: order.VeterinarianID,
	}
	if order.Veterinarian != nil {
		ev.VeterinarianName = order.Veterinarian.Nickname
	}
	return ev
}

func peerUserIDOf(order domain.ConsultationOrder, currentUserID int64) int64 {
	if currentUserID == order.OwnerID {
		if order.VeterinarianID != nil {
			return *order.VeterinarianID
		}
		return 0
	}
	if order.VeterinarianID != nil && currentUserID == *order.VeterinarianID {
		return order.OwnerID
	}
	return 0
}

func peerPrincipalOf(order domain.ConsultationOrder, currentUserID int64) auth.Principal {
	if currentUserID == order.OwnerID && order.VeterinarianID != nil {
		return auth.Principal{UserID: *order.VeterinarianID, Role: domain.RoleVet}
	}
	if order.VeterinarianID != nil && currentUserID == *order.VeterinarianID {
		return auth.Principal{UserID: order.OwnerID, Role: domain.RoleOwner}
	}
	return auth.Principal{}
}

func resolvePeer(order domain.ConsultationOrder, p auth.Principal) (int64, string, *string, string) {
	switch p.Role {
	case domain.RoleVet:
		name := order.Owner.Nickname
		if name == "" {
			name = "宠物主"
		}
		return order.OwnerID, name, order.Owner.AvatarURL, domain.RoleOwner
	case domain.RoleAdmin:
		ownerName := order.Owner.Nickname
		if order.Veterinarian != nil && order.Veterinarian.Nickname != "" {
			return order.OwnerID, ownerName + " ↔ " + order.Veterinarian.Nickname, order.Owner.AvatarURL, domain.RoleOwner
		}
		return order.OwnerID, ownerName + "（待接单）", order.Owner.AvatarURL, domain.RoleOwner
	default:
		if order.Veterinarian != nil && order.Veterinarian.ID > 0 {
			return order.Veterinarian.ID, order.Veterinarian.Nickname, order.Veterinarian.AvatarURL, domain.RoleVet
		}
		return 0, "等待匹配在线兽医", nil, domain.RoleVet
	}
}

func previewMessage(msg domain.ConsultationMessage) string {
	text := ""
	if msg.Content != nil {
		text = strings.TrimSpace(*msg.Content)
	}
	switch msg.Type {
	case domain.MessageImage:
		return "[图片]"
	case domain.MessageAudio:
		if text != "" {
			return "[语音] " + text
		}
		return "[语音消息]"
	case domain.MessageVideo:
		return "[视频]"
	case domain.MessageFile:
		if text != "" {
			return "[文件] " + text
		}
		return "[文件]"
	case domain.MessagePrescription:
		if text != "" {
			return "[处方建议] " + truncateRunes(text, 24)
		}
		return "[处方建议]"
	case domain.MessageSystem:
		return truncateRunes(text, 30)
	default:
		if text == "" {
			return "[消息]"
		}
		return truncateRunes(text, 30)
	}
}

func defaultConversationPreview(order domain.ConsultationOrder) string {
	if strings.TrimSpace(order.SymptomDescription) != "" {
		return "主诉：" + truncateRunes(strings.TrimSpace(order.SymptomDescription), 26)
	}
	return "点击进入问诊会话"
}

func truncateRunes(text string, max int) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return string(runes[:max]) + "..."
}

func saveOrder(tx *gorm.DB, order *domain.ConsultationOrder) error {
	return tx.Omit("Owner", "Pet", "Veterinarian").Save(order).Error
}

func ensureCanAccept(profile domain.VetProfile, now time.Time) error {
	if profile.QualificationStatus != domain.AuditApproved {
		return biz.New(403, "兽医资质尚未审核通过")
	}
	if profile.Availability != domain.AvailabilityFree && profile.Availability != domain.AvailabilityAccepting {
		return biz.New(409, "当前工作状态不可接单")
	}
	if profile.SuspendedUntil != nil && !profile.SuspendedUntil.Before(now) {
		return biz.New(403, "连续拒单已触发暂停接单，请稍后再试")
	}
	return nil
}

func requireParticipant(p auth.Principal, order domain.ConsultationOrder) error {
	if p.Role == domain.RoleAdmin || order.OwnerID == p.UserID || (order.VeterinarianID != nil && *order.VeterinarianID == p.UserID) {
		return nil
	}
	return biz.New(403, "无权访问该订单")
}

func priceOf(kind string) (money.Money, time.Duration, error) {
	switch kind {
	case domain.ConsultNormal:
		return money.Must("25.00"), 30 * time.Minute, nil
	case domain.ConsultUrgent:
		return money.Must("35.00"), 5 * time.Minute, nil
	default:
		return money.Money{}, 0, biz.New(400, "请求参数格式不正确")
	}
}

func mustPrice(kind string) (money.Money, time.Duration) {
	price, timeout, err := priceOf(kind)
	if err != nil {
		return money.Must("25.00"), 30 * time.Minute
	}
	return price, timeout
}

func validateCreate(req view.CreateConsultationRequest) error {
	var problems []string
	if req.PetID <= 0 {
		problems = append(problems, "petId: 不能为空")
	}
	if strings.TrimSpace(req.Type) == "" {
		problems = append(problems, "type: 不能为空")
	}
	if len(req.SymptomTags) == 0 {
		problems = append(problems, "symptomTags: 不能为空")
	}
	for _, tag := range req.SymptomTags {
		if strings.TrimSpace(tag) == "" {
			problems = append(problems, "symptomTags: 不能为空")
			break
		}
	}
	if strings.TrimSpace(req.SymptomDescription) == "" {
		problems = append(problems, "symptomDescription: 不能为空")
	} else if textutil.RuneLen(req.SymptomDescription) > 4000 {
		problems = append(problems, "symptomDescription: 长度不能超过4000")
	}
	if req.SymptomDuration != nil && textutil.RuneLen(*req.SymptomDuration) > 200 {
		problems = append(problems, "symptomDuration: 长度不能超过200")
	}
	if req.Medication != nil && textutil.RuneLen(*req.Medication) > 2000 {
		problems = append(problems, "medication: 长度不能超过2000")
	}
	if req.ClinicExamination != nil && textutil.RuneLen(*req.ClinicExamination) > 2000 {
		problems = append(problems, "clinicExamination: 长度不能超过2000")
	}
	for _, media := range req.MediaURLs {
		if textutil.RuneLen(media) > 1000 {
			problems = append(problems, "mediaUrls: 长度不能超过1000")
			break
		}
	}
	if len(problems) > 0 {
		return biz.New(400, strings.Join(problems, "; "))
	}
	if _, _, err := priceOf(req.Type); err != nil {
		return err
	}
	return nil
}

func validateComplete(req view.CompleteRequest) error {
	if strings.TrimSpace(req.Diagnosis) == "" {
		return biz.New(400, "diagnosis: 不能为空")
	}
	if textutil.RuneLen(req.Diagnosis) > 3000 {
		return biz.New(400, "diagnosis: 长度不能超过3000")
	}
	if req.MedicationAdvice != nil && textutil.RuneLen(*req.MedicationAdvice) > 3000 {
		return biz.New(400, "medicationAdvice: 长度不能超过3000")
	}
	return nil
}

func validMessageType(value string) bool {
	switch value {
	case domain.MessageText, domain.MessageImage, domain.MessageVideo, domain.MessageAudio, domain.MessageFile, domain.MessagePrescription, domain.MessageSystem:
		return true
	default:
		return false
	}
}

func orderNumber(now time.Time) string {
	raw := newUUID()
	if len(raw) > 10 {
		raw = raw[:10]
	}
	return "WM" + now.In(clock.Shanghai).Format("20060102") + strings.ToUpper(raw)
}

func paymentNumber() string {
	raw := strings.ReplaceAll(newUUID(), "-", "")
	if len(raw) > 18 {
		raw = raw[:18]
	}
	return "MOCKPAY" + raw
}

func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

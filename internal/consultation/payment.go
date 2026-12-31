package consultation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"wangmiao/pet-backend/internal/auth"
	"wangmiao/pet-backend/internal/biz"
	"wangmiao/pet-backend/internal/clock"
	"wangmiao/pet-backend/internal/domain"
	"wangmiao/pet-backend/internal/money"
	"wangmiao/pet-backend/internal/view"
	"wangmiao/pet-backend/internal/wxpay"
)

// SetWxPay 注入微信支付客户端（未注入时默认走 mock 沙箱模式）。
func (s *Service) SetWxPay(client *wxpay.Client) {
	s.WxPay = client
}

func (s *Service) isWxPayMock() bool {
	return s.WxPay == nil || s.WxPay.IsMock()
}

func moneyToFen(m money.Money) int64 {
	return m.Decimal().Mul(decimal.NewFromInt(100)).Round(0).IntPart()
}

func payableOf(order domain.ConsultationOrder) money.Money {
	return order.Amount.Sub(order.CouponDiscount).MaxZero()
}

func buildWxPayParams(p wxpay.PayParams) *view.WxPayParams {
	return &view.WxPayParams{
		TimeStamp: p.TimeStamp,
		NonceStr:  p.NonceStr,
		Package:   p.Package,
		SignType:  p.SignType,
		PaySign:   p.PaySign,
	}
}

func (s *Service) outTradeNo() string {
	raw := strings.ReplaceAll(newUUID(), "-", "")
	if len(raw) > 20 {
		raw = raw[:20]
	}
	return "WMP" + strings.ToUpper(raw)
}

func (s *Service) outRefundNo() string {
	raw := strings.ReplaceAll(newUUID(), "-", "")
	if len(raw) > 20 {
		raw = raw[:20]
	}
	return "WMR" + strings.ToUpper(raw)
}

// PreparePayment 发起微信支付预下单（或 0 元券全额抵扣直接成单 / mock 模式一步确认）。
func (s *Service) PreparePayment(ctx context.Context, p auth.Principal, id int64, req view.PayOrderRequest) (view.PaymentResult, error) {
	var owner domain.User
	if err := s.DB.First(&owner, p.UserID).Error; err != nil {
		return view.PaymentResult{}, err
	}
	wxBound := owner.WxOpenID != nil && strings.TrimSpace(*owner.WxOpenID) != ""

	order, err := s.loadOrder(s.DB, id)
	if err != nil {
		return view.PaymentResult{}, err
	}
	if order.OwnerID != p.UserID {
		return view.PaymentResult{}, biz.New(403, "无权访问该订单")
	}
	if order.Status != domain.OrderWaitingPayment {
		return view.PaymentResult{}, biz.New(409, "订单当前状态不可支付")
	}

	payable := payableOf(order)
	// 优惠券全额抵扣，直接完成支付并进入待接单匹配
	if payable.IsZero() {
		return s.completePayment(id, order.OrderNumber, "", "COUPON_FREE_"+order.OrderNumber, domain.PayChannelCouponFree, money.Zero(), true, "")
	}

	isMockServer := s.isWxPayMock()
	channel := strings.ToUpper(strings.TrimSpace(req.Channel))
	if channel == "" {
		channel = domain.PayChannelWechat
	}
	if channel != domain.PayChannelWechat && channel != domain.PayChannelMock {
		return view.PaymentResult{}, biz.New(400, "不支持的支付渠道")
	}
	if channel == domain.PayChannelMock && !isMockServer {
		return view.PaymentResult{}, biz.New(403, "当前环境已启用真实微信支付，不允许使用模拟支付")
	}

	useMock := isMockServer || channel == domain.PayChannelMock
	if useMock && req.ConfirmMock {
		// 兼容旧的直接支付接口与收银台一键模拟支付确认
		tradeNo := s.outTradeNo()
		if order.WxOutTradeNo != nil && strings.TrimSpace(*order.WxOutTradeNo) != "" {
			tradeNo = *order.WxOutTradeNo
		}
		if err := s.ensurePrepayRecord(order, tradeNo, channel, "", "", true); err != nil {
			return view.PaymentResult{}, err
		}
		return s.completePayment(id, tradeNo, "420000MOCK"+strings.TrimPrefix(tradeNo, "WMP"), tradeNo, channel, payable, true, "mock_confirm")
	}

	if !useMock && !wxBound {
		return view.PaymentResult{
			OrderID:                  order.ID,
			OrderNumber:              order.OrderNumber,
			Channel:                  domain.PayChannelWechat,
			Mock:                     false,
			Status:                   order.Status,
			PaymentStatus:            order.PaymentStatus,
			Amount:                   order.Amount,
			CouponDiscount:           order.CouponDiscount,
			PayableAmount:            payable,
			WxBound:                  false,
			NeedBindWx:               true,
			CandidateVeterinarianIds: []int64{},
		}, biz.New(400, "当前账号尚未绑定微信，请先授权绑定微信后再支付")
	}

	outTradeNo := s.outTradeNo()
	expireAt := clock.Now().Add(30 * time.Minute)
	if order.PaymentDeadline != nil && order.PaymentDeadline.T.After(clock.Now()) {
		expireAt = order.PaymentDeadline.T
	}
	desc := "汪喵铺子-在线问诊-" + order.Pet.Name
	if order.Type == domain.ConsultUrgent {
		desc = "汪喵铺子-紧急问诊-" + order.Pet.Name
	}

	openID := ""
	if owner.WxOpenID != nil {
		openID = strings.TrimSpace(*owner.WxOpenID)
	}
	var wxResp wxpay.JSAPIResponse
	if s.WxPay != nil {
		wxResp, err = s.WxPay.CreateJSAPIOrder(ctx, wxpay.JSAPIRequest{
			OutTradeNo:  outTradeNo,
			Description: desc,
			OpenID:      openID,
			AmountFen:   moneyToFen(payable),
			ExpireAt:    expireAt,
			Attach:      strconv.FormatInt(order.ID, 10),
		})
		if err != nil {
			return view.PaymentResult{}, biz.New(502, "微信支付下单失败: "+err.Error())
		}
	} else {
		fallback, _ := wxpay.New(wxpay.Config{Mode: wxpay.ModeMock})
		wxResp, _ = fallback.CreateJSAPIOrder(ctx, wxpay.JSAPIRequest{
			OutTradeNo:  outTradeNo,
			Description: desc,
			AmountFen:   moneyToFen(payable),
		})
	}

	effectiveChannel := domain.PayChannelWechat
	if channel == domain.PayChannelMock {
		effectiveChannel = domain.PayChannelMock
	}
	if err := s.ensurePrepayRecord(order, outTradeNo, effectiveChannel, wxResp.PrepayID, openID, wxResp.Mock); err != nil {
		return view.PaymentResult{}, err
	}

	return view.PaymentResult{
		OrderID:                  order.ID,
		OrderNumber:              order.OrderNumber,
		OutTradeNo:               outTradeNo,
		PaymentNumber:            outTradeNo,
		Channel:                  effectiveChannel,
		Mock:                     wxResp.Mock,
		Status:                   domain.OrderWaitingPayment,
		PaymentStatus:            domain.PayStatusPrepay,
		Amount:                   order.Amount,
		CouponDiscount:           order.CouponDiscount,
		PayableAmount:            payable,
		PayParams:                buildWxPayParams(wxResp.PayParams),
		WxBound:                  wxBound,
		NeedBindWx:               false,
		CandidateVeterinarianIds: []int64{},
	}, nil
}

func (s *Service) ensurePrepayRecord(order domain.ConsultationOrder, outTradeNo, channel, prepayID, openID string, mock bool) error {
	now := clock.At(clock.Now())
	payable := payableOf(order)
	return s.DB.Transaction(func(tx *gorm.DB) error {
		locked, err := s.lockOrder(tx, order.ID)
		if err != nil {
			return err
		}
		if locked.Status != domain.OrderWaitingPayment {
			return biz.New(409, "订单当前状态不可发起支付")
		}
		// 若已有未支付的旧流水，将其标记关闭，保证同一时间只有一个有效商户单号
		if err := tx.Model(&domain.PaymentOrder{}).
			Where("order_id = ? AND status = ? AND out_trade_no <> ?", locked.ID, domain.PayStatusPrepay, outTradeNo).
			Updates(map[string]any{"status": domain.PayStatusClosed, "closed_at": now, "updated_at": now}).Error; err != nil {
			return err
		}
		var existing domain.PaymentOrder
		findErr := tx.Where("out_trade_no = ?", outTradeNo).First(&existing).Error
		if errors.Is(findErr, gorm.ErrRecordNotFound) {
			var prepayPtr *string
			if strings.TrimSpace(prepayID) != "" {
				v := prepayID
				prepayPtr = &v
			}
			var openPtr *string
			if strings.TrimSpace(openID) != "" {
				v := openID
				openPtr = &v
			}
			record := domain.PaymentOrder{
				OrderID:       locked.ID,
				OrderNumber:   locked.OrderNumber,
				UserID:        locked.OwnerID,
				OutTradeNo:    outTradeNo,
				Channel:       channel,
				Status:        domain.PayStatusPrepay,
				Amount:        locked.Amount,
				CouponID:      locked.CouponID,
				Discount:      locked.CouponDiscount,
				PayableAmount: payable,
				PrepayID:      prepayPtr,
				OpenID:        openPtr,
				Mock:          mock,
				CreatedAt:     now,
				UpdatedAt:     now,
			}
			if err := tx.Create(&record).Error; err != nil {
				return err
			}
		} else if findErr != nil {
			return findErr
		}
		locked.PaymentChannel = &channel
		locked.PaymentStatus = domain.PayStatusPrepay
		locked.PaymentNumber = &outTradeNo
		locked.WxOutTradeNo = &outTradeNo
		if locked.PaymentDeadline == nil {
			dl := clock.At(now.T.Add(30 * time.Minute))
			locked.PaymentDeadline = &dl
		}
		locked.Touch(now)
		return saveOrder(tx, &locked)
	})
}

// SyncPayment 主动查询并同步微信支付结果（mock 模式下支持 confirmMock=true 确认沙箱支付）。
func (s *Service) SyncPayment(ctx context.Context, p auth.Principal, id int64, req view.SyncPaymentRequest) (view.PaymentResult, error) {
	order, err := s.loadOrder(s.DB, id)
	if err != nil {
		return view.PaymentResult{}, err
	}
	if p.Role != domain.RoleAdmin && order.OwnerID != p.UserID {
		return view.PaymentResult{}, biz.New(403, "无权访问该订单")
	}
	payable := payableOf(order)
	outTradeNo := ""
	if order.WxOutTradeNo != nil {
		outTradeNo = *order.WxOutTradeNo
	}
	if order.PaymentNumber != nil && outTradeNo == "" {
		outTradeNo = *order.PaymentNumber
	}
	channel := domain.PayChannelWechat
	if order.PaymentChannel != nil && *order.PaymentChannel != "" {
		channel = *order.PaymentChannel
	}

	// 已支付直接幂等返回
	if order.Status != domain.OrderWaitingPayment {
		return view.PaymentResult{
			OrderID:                  order.ID,
			OrderNumber:              order.OrderNumber,
			OutTradeNo:               outTradeNo,
			PaymentNumber:            outTradeNo,
			Channel:                  channel,
			Mock:                     s.isWxPayMock(),
			Status:                   order.Status,
			PaymentStatus:            order.PaymentStatus,
			Amount:                   order.Amount,
			CouponDiscount:           order.CouponDiscount,
			PayableAmount:            payable,
			CandidateVeterinarianIds: []int64{},
		}, nil
	}

	if s.isWxPayMock() {
		if req.ConfirmMock {
			if outTradeNo == "" {
				outTradeNo = s.outTradeNo()
				_ = s.ensurePrepayRecord(order, outTradeNo, channel, "", "", true)
			}
			return s.completePayment(order.ID, outTradeNo, "420000MOCK"+strings.TrimPrefix(outTradeNo, "WMP"), outTradeNo, channel, payable, true, "mock_sync_confirm")
		}
		return view.PaymentResult{
			OrderID:                  order.ID,
			OrderNumber:              order.OrderNumber,
			OutTradeNo:               outTradeNo,
			PaymentNumber:            outTradeNo,
			Channel:                  channel,
			Mock:                     true,
			Status:                   order.Status,
			PaymentStatus:            order.PaymentStatus,
			Amount:                   order.Amount,
			CouponDiscount:           order.CouponDiscount,
			PayableAmount:            payable,
			CandidateVeterinarianIds: []int64{},
		}, nil
	}

	if outTradeNo == "" {
		return view.PaymentResult{}, biz.New(409, "订单尚未发起微信支付")
	}
	wxRes, err := s.WxPay.QueryOrderByOutTradeNo(ctx, outTradeNo)
	if err != nil {
		return view.PaymentResult{}, biz.New(502, "查询微信支付状态失败: "+err.Error())
	}
	if wxRes.TradeState == "SUCCESS" {
		paidMoney := money.FromDecimal(decimal.NewFromInt(wxRes.Amount.Total).Div(decimal.NewFromInt(100)))
		rawJSON, _ := json.Marshal(wxRes)
		return s.completePayment(order.ID, outTradeNo, wxRes.TransactionID, outTradeNo, domain.PayChannelWechat, paidMoney, false, string(rawJSON))
	}
	return view.PaymentResult{
		OrderID:                  order.ID,
		OrderNumber:              order.OrderNumber,
		OutTradeNo:               outTradeNo,
		PaymentNumber:            outTradeNo,
		Channel:                  domain.PayChannelWechat,
		Mock:                     false,
		Status:                   order.Status,
		PaymentStatus:            order.PaymentStatus,
		Amount:                   order.Amount,
		CouponDiscount:           order.CouponDiscount,
		PayableAmount:            payable,
		CandidateVeterinarianIds: []int64{},
	}, nil
}

// HandleWxPayNotify 处理微信支付 APIv3 异步支付结果回调（验签、解密、校验金额、幂等流转）。
func (s *Service) HandleWxPayNotify(timestamp, nonce, serial, signature string, body []byte) error {
	if s.WxPay == nil {
		return biz.New(400, "未启用微信支付网关")
	}
	_, plain, err := s.WxPay.VerifyAndDecryptNotify(timestamp, nonce, serial, signature, body)
	if err != nil {
		return biz.New(400, err.Error())
	}
	var payload wxpay.QueryOrderResult
	if err := json.Unmarshal(plain, &payload); err != nil {
		return biz.New(400, "支付回调数据解析失败")
	}
	if payload.TradeState != "SUCCESS" {
		return nil
	}
	var payRecord domain.PaymentOrder
	if err := s.DB.Where("out_trade_no = ?", payload.OutTradeNo).First(&payRecord).Error; err != nil {
		return biz.New(404, "未找到对应的支付流水")
	}
	expectedFen := moneyToFen(payRecord.PayableAmount)
	if payload.Amount.Total != expectedFen {
		return biz.New(400, "支付回调金额与订单金额不一致")
	}
	paidMoney := money.FromDecimal(decimal.NewFromInt(payload.Amount.Total).Div(decimal.NewFromInt(100)))
	_, err = s.completePayment(
		payRecord.OrderID,
		payload.OutTradeNo,
		payload.TransactionID,
		payload.OutTradeNo,
		domain.PayChannelWechat,
		paidMoney,
		false,
		truncateString(string(plain), 1800),
	)
	return err
}

// HandleWxRefundNotify 处理微信支付 APIv3 退款结果异步回调。
func (s *Service) HandleWxRefundNotify(timestamp, nonce, serial, signature string, body []byte) error {
	if s.WxPay == nil {
		return biz.New(400, "未启用微信支付网关")
	}
	_, plain, err := s.WxPay.VerifyAndDecryptNotify(timestamp, nonce, serial, signature, body)
	if err != nil {
		return biz.New(400, err.Error())
	}
	var payload wxpay.RefundResult
	if err := json.Unmarshal(plain, &payload); err != nil {
		return biz.New(400, "退款回调数据解析失败")
	}
	rawSummary := truncateString(string(plain), 1800)
	var publish func()
	err = s.DB.Transaction(func(tx *gorm.DB) error {
		var refund domain.RefundOrder
		if err := tx.Where("out_refund_no = ?", payload.OutRefundNo).First(&refund).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		now := clock.At(clock.Now())
		status := domain.RefundStatusProcessing
		switch strings.ToUpper(payload.RefundStatus) {
		case "SUCCESS":
			status = domain.RefundStatusSuccess
		case "ABNORMAL", "CLOSED":
			status = domain.RefundStatusFailed
		}
		refund.Status = status
		if payload.RefundID != "" {
			rid := payload.RefundID
			refund.WxRefundID = &rid
		}
		refund.NotifyRaw = &rawSummary
		if status == domain.RefundStatusSuccess {
			refund.RefundedAt = &now
		}
		refund.UpdatedAt = now
		if err := tx.Save(&refund).Error; err != nil {
			return err
		}

		order, err := s.lockOrder(tx, refund.OrderID)
		if err != nil {
			return err
		}
		order.RefundStatus = &status
		if payload.RefundID != "" {
			rid := payload.RefundID
			order.WxRefundID = &rid
		}
		if status == domain.RefundStatusSuccess {
			order.RefundedAt = &now
			payRefunded := domain.PayStatusRefunded
			order.PaymentStatus = payRefunded
		}
		order.Touch(now)
		if err := saveOrder(tx, &order); err != nil {
			return err
		}
		if status == domain.RefundStatusSuccess {
			msg, err := s.addSystemMessage(tx, order, order.OwnerID, "微信原路退款已到账，金额：¥"+refund.RefundAmount.StringFixed2())
			if err != nil {
				return err
			}
			participants := orderParticipants(order)
			statusEvent := orderStatusEvent(order)
			publish = func() {
				s.Hub.PublishOrderMessage(order.ID, participants, msg)
				s.Hub.PublishOrderUpdate(order.ID, participants, statusEvent)
			}
		}
		return nil
	})
	if publish != nil {
		publish()
	}
	return err
}

// completePayment 幂等完成订单支付、更新支付流水、匹配候选兽医并推送实时通知。
func (s *Service) completePayment(orderID int64, outTradeNo, txID, paymentNo, channel string, paid money.Money, mock bool, notifyRaw string) (view.PaymentResult, error) {
	var result view.PaymentResult
	var publish func()
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		order, err := s.lockOrder(tx, orderID)
		if err != nil {
			return err
		}
		// 幂等保护：若已不是待支付状态，直接返回当前状态
		if order.Status != domain.OrderWaitingPayment {
			currentTrade := ""
			if order.WxOutTradeNo != nil {
				currentTrade = *order.WxOutTradeNo
			}
			currentNo := ""
			if order.PaymentNumber != nil {
				currentNo = *order.PaymentNumber
			}
			result = view.PaymentResult{
				OrderID:                  order.ID,
				OrderNumber:              order.OrderNumber,
				OutTradeNo:               currentTrade,
				PaymentNumber:            currentNo,
				Channel:                  channel,
				Mock:                     mock,
				Status:                   order.Status,
				PaymentStatus:            order.PaymentStatus,
				Amount:                   order.Amount,
				CouponDiscount:           order.CouponDiscount,
				PayableAmount:            payableOf(order),
				CandidateVeterinarianIds: []int64{},
			}
			return nil
		}

		now := clock.Now()
		nowWall := clock.At(now)
		_, timeout := mustPrice(order.Type)
		deadline := clock.At(now.Add(timeout))
		order.PaidAmount = paid
		order.PaymentNumber = &paymentNo
		order.PaymentChannel = &channel
		order.PaymentStatus = domain.PayStatusPaid
		if outTradeNo != "" {
			ot := outTradeNo
			order.WxOutTradeNo = &ot
		}
		if txID != "" {
			tid := txID
			order.WxTransactionID = &tid
		}
		order.PaidAt = &nowWall
		order.MatchDeadline = &deadline
		order.SetStatus(domain.OrderWaitingAcceptance, nowWall)
		ids, err := s.match(tx, &order, nil, now)
		if err != nil {
			return err
		}
		if err := saveOrder(tx, &order); err != nil {
			return err
		}

		// 同步更新支付流水
		if outTradeNo != "" {
			var po domain.PaymentOrder
			findErr := tx.Where("out_trade_no = ?", outTradeNo).First(&po).Error
			if errors.Is(findErr, gorm.ErrRecordNotFound) {
				var txPtr *string
				if txID != "" {
					v := txID
					txPtr = &v
				}
				var rawPtr *string
				if notifyRaw != "" {
					v := truncateString(notifyRaw, 1800)
					rawPtr = &v
				}
				po = domain.PaymentOrder{
					OrderID:       order.ID,
					OrderNumber:   order.OrderNumber,
					UserID:        order.OwnerID,
					OutTradeNo:    outTradeNo,
					Channel:       channel,
					Status:        domain.PayStatusPaid,
					Amount:        order.Amount,
					CouponID:      order.CouponID,
					Discount:      order.CouponDiscount,
					PayableAmount: paid,
					TransactionID: txPtr,
					Mock:          mock,
					NotifyRaw:     rawPtr,
					PaidAt:        &nowWall,
					CreatedAt:     nowWall,
					UpdatedAt:     nowWall,
				}
				if err := tx.Create(&po).Error; err != nil {
					return err
				}
			} else if findErr == nil {
				po.Status = domain.PayStatusPaid
				if txID != "" {
					v := txID
					po.TransactionID = &v
				}
				if notifyRaw != "" {
					v := truncateString(notifyRaw, 1800)
					po.NotifyRaw = &v
				}
				po.PaidAt = &nowWall
				po.UpdatedAt = nowWall
				if err := tx.Save(&po).Error; err != nil {
					return err
				}
			} else {
				return findErr
			}
		}

		tip := "支付成功，系统正在为您匹配兽医"
		if channel == domain.PayChannelCouponFree {
			tip = "优惠券全额抵扣成功，系统正在为您匹配兽医"
		}
		msg, err := s.addSystemMessage(tx, order, order.OwnerID, tip)
		if err != nil {
			return err
		}
		if ids == nil {
			ids = []int64{}
		}
		result = view.PaymentResult{
			OrderID:                  order.ID,
			OrderNumber:              order.OrderNumber,
			OutTradeNo:               outTradeNo,
			PaymentNumber:            paymentNo,
			Channel:                  channel,
			Mock:                     mock,
			Status:                   order.Status,
			PaymentStatus:            order.PaymentStatus,
			Amount:                   order.Amount,
			CouponDiscount:           order.CouponDiscount,
			PayableAmount:            paid,
			CandidateVeterinarianIds: ids,
		}
		notifyUsers := append([]int64{order.OwnerID}, ids...)
		statusEvent := orderStatusEvent(order)
		publish = func() {
			s.Hub.PublishOrderMessage(order.ID, []int64{order.OwnerID}, msg)
			s.Hub.PublishOrderUpdate(order.ID, notifyUsers, statusEvent)
		}
		return nil
	})
	if err != nil {
		return view.PaymentResult{}, err
	}
	if publish != nil {
		publish()
	}
	return result, nil
}

// refundPaymentLocked 在事务内执行退款记录写入、微信原路退款调用并更新订单退款字段。
func (s *Service) refundPaymentLocked(tx *gorm.DB, order *domain.ConsultationOrder, refundAmount, handlingFee money.Money, reason string) (domain.RefundOrder, error) {
	now := clock.At(clock.Now())
	refundNo := s.outRefundNo()
	channel := domain.PayChannelWechat
	if order.PaymentChannel != nil && *order.PaymentChannel != "" {
		channel = *order.PaymentChannel
	}
	outTradeNo := ""
	if order.WxOutTradeNo != nil {
		outTradeNo = *order.WxOutTradeNo
	}
	isMock := s.isWxPayMock() || channel != domain.PayChannelWechat
	status := domain.RefundStatusSuccess
	var wxRefundID *string

	if !refundAmount.IsZero() && !isMock && s.WxPay != nil && outTradeNo != "" {
		txID := ""
		if order.WxTransactionID != nil {
			txID = *order.WxTransactionID
		}
		wxRes, err := s.WxPay.Refund(context.Background(), wxpay.RefundRequest{
			OutTradeNo:    outTradeNo,
			TransactionID: txID,
			OutRefundNo:   refundNo,
			Reason:        reason,
			RefundFen:     moneyToFen(refundAmount),
			TotalFen:      moneyToFen(order.PaidAmount),
		})
		if err != nil {
			return domain.RefundOrder{}, biz.New(502, "微信退款发起失败: "+err.Error())
		}
		if wxRes.RefundID != "" {
			rid := wxRes.RefundID
			wxRefundID = &rid
		}
		if strings.ToUpper(wxRes.Status) == "PROCESSING" {
			status = domain.RefundStatusProcessing
		} else if strings.ToUpper(wxRes.Status) == "SUCCESS" {
			status = domain.RefundStatusSuccess
		}
	} else if !refundAmount.IsZero() {
		mockID := "500000MOCK" + strings.TrimPrefix(refundNo, "WMR")
		wxRefundID = &mockID
		status = domain.RefundStatusSuccess
	}

	record := domain.RefundOrder{
		OrderID:       order.ID,
		OrderNumber:   order.OrderNumber,
		UserID:        order.OwnerID,
		OutTradeNo:    outTradeNo,
		TransactionID: order.WxTransactionID,
		OutRefundNo:   refundNo,
		WxRefundID:    wxRefundID,
		Channel:       channel,
		Status:        status,
		RefundAmount:  refundAmount,
		HandlingFee:   handlingFee,
		Reason:        truncateString(reason, 250),
		Mock:          isMock,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if status == domain.RefundStatusSuccess {
		record.RefundedAt = &now
	}
	if err := tx.Create(&record).Error; err != nil {
		return domain.RefundOrder{}, err
	}

	order.RefundAmount = refundAmount
	order.RefundNumber = &refundNo
	order.WxRefundID = wxRefundID
	order.RefundStatus = &status
	rText := truncateString(reason, 250)
	order.RefundReason = &rText
	if status == domain.RefundStatusSuccess {
		order.RefundedAt = &now
		order.PaymentStatus = domain.PayStatusRefunded
	}
	return record, nil
}

// returnCouponLocked 退回订单锁定的优惠券（幂等）。
func returnCouponLocked(tx *gorm.DB, couponID *int64) (bool, error) {
	if couponID == nil || *couponID <= 0 {
		return false, nil
	}
	var c domain.Coupon
	err := tx.First(&c, *couponID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !c.Used {
		return false, nil
	}
	c.Used = false
	if err := tx.Save(&c).Error; err != nil {
		return false, err
	}
	return true, nil
}

// RecordWalletLedger 写入一条兽医钱包变动流水。
func RecordWalletLedger(tx *gorm.DB, profile domain.VetProfile, ledgerType string, amount money.Money, relatedType, relatedID, remark string) error {
	entry := domain.WalletLedger{
		VeterinarianID: profile.UserID,
		Type:           ledgerType,
		Amount:         amount,
		PendingAfter:   profile.PendingBalance,
		AvailableAfter: profile.AvailableBalance,
		RelatedType:    relatedType,
		RelatedID:      relatedID,
		Remark:         truncateString(remark, 250),
		CreatedAt:      clock.At(clock.Now()),
	}
	return tx.Create(&entry).Error
}

// RefundForComplaint 供管理员投诉结案时执行原路退款与兽医余额冲正。
func (s *Service) RefundForComplaint(tx *gorm.DB, order *domain.ConsultationOrder, reason string) (domain.RefundOrder, error) {
	refundAmt := order.PaidAmount
	var refund domain.RefundOrder
	var err error
	if refundAmt.GreaterThan(money.Zero()) {
		refund, err = s.refundPaymentLocked(tx, order, refundAmt, money.Zero(), reason)
		if err != nil {
			return domain.RefundOrder{}, err
		}
	}

	// 财务冲正：按订单原状态精确扣除待结算或可用余额，并清零平台/兽医收入避免报表虚高
	if order.VeterinarianID != nil && *order.VeterinarianID > 0 {
		var profile domain.VetProfile
		if err := tx.Where("user_id = ?", *order.VeterinarianID).First(&profile).Error; err == nil {
			share := order.PaidAmount.MulRate(decimal.NewFromInt(1).Sub(s.FeeRate))
			if order.VeterinarianIncome != nil {
				share = *order.VeterinarianIncome
			}
			switch order.Status {
			case domain.OrderConsulting:
				profile.PendingBalance = profile.PendingBalance.Sub(share).MaxZero()
				if profile.Availability == domain.AvailabilityBusy {
					profile.Availability = domain.AvailabilityFree
				}
				if err := tx.Omit("User").Save(&profile).Error; err != nil {
					return domain.RefundOrder{}, err
				}
				if err := RecordWalletLedger(tx, profile, domain.LedgerReversal, money.FromDecimal(share.Decimal().Neg()), "ORDER", strconv.FormatInt(order.ID, 10), "投诉退款冲正待结算-"+order.OrderNumber); err != nil {
					return domain.RefundOrder{}, err
				}
			case domain.OrderCompleted, domain.OrderClosed:
				profile.AvailableBalance = profile.AvailableBalance.Sub(share).MaxZero()
				if err := tx.Omit("User").Save(&profile).Error; err != nil {
					return domain.RefundOrder{}, err
				}
				if err := RecordWalletLedger(tx, profile, domain.LedgerReversal, money.FromDecimal(share.Decimal().Neg()), "ORDER", strconv.FormatInt(order.ID, 10), "投诉退款冲正已结算-"+order.OrderNumber); err != nil {
					return domain.RefundOrder{}, err
				}
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return domain.RefundOrder{}, err
		}
	}

	zero := money.Zero()
	order.PlatformIncome = &zero
	order.VeterinarianIncome = &zero
	rev := domain.SettlementReversed
	order.SettlementStatus = &rev
	return refund, nil
}

// NotifyComplaintResolved 广播投诉处理结果系统消息与订单更新。
func (s *Service) NotifyComplaintResolved(order domain.ConsultationOrder, text string) {
	var msg view.MessageView
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		var err error
		msg, err = s.addSystemMessage(tx, order, order.OwnerID, text)
		return err
	})
	participants := orderParticipants(order)
	statusEvent := orderStatusEvent(order)
	if err == nil {
		s.Hub.PublishOrderMessage(order.ID, participants, msg)
	}
	s.Hub.PublishOrderUpdate(order.ID, participants, statusEvent)
}

// ListPayments 返回当前用户的支付流水记录（管理员看全量）。
func (s *Service) ListPayments(p auth.Principal) ([]view.PaymentOrderView, error) {
	var items []domain.PaymentOrder
	q := s.DB.Order("created_at desc")
	if p.Role != domain.RoleAdmin {
		q = q.Where("user_id = ?", p.UserID)
	}
	if err := q.Limit(200).Find(&items).Error; err != nil {
		return nil, err
	}
	out := make([]view.PaymentOrderView, 0, len(items))
	for _, item := range items {
		out = append(out, view.PaymentOrder(item))
	}
	return out, nil
}

// ListOrderPayments 返回指定订单的支付流水。
func (s *Service) ListOrderPayments(p auth.Principal, orderID int64) ([]view.PaymentOrderView, error) {
	order, err := s.loadOrder(s.DB, orderID)
	if err != nil {
		return nil, err
	}
	if err := requireParticipant(p, order); err != nil {
		return nil, err
	}
	var items []domain.PaymentOrder
	if err := s.DB.Where("order_id = ?", orderID).Order("created_at desc").Find(&items).Error; err != nil {
		return nil, err
	}
	out := make([]view.PaymentOrderView, 0, len(items))
	for _, item := range items {
		out = append(out, view.PaymentOrder(item))
	}
	return out, nil
}

// ListRefunds 返回当前用户的退款流水记录（管理员看全量）。
func (s *Service) ListRefunds(p auth.Principal) ([]view.RefundOrderView, error) {
	var items []domain.RefundOrder
	q := s.DB.Order("created_at desc")
	if p.Role != domain.RoleAdmin {
		q = q.Where("user_id = ?", p.UserID)
	}
	if err := q.Limit(200).Find(&items).Error; err != nil {
		return nil, err
	}
	out := make([]view.RefundOrderView, 0, len(items))
	for _, item := range items {
		out = append(out, view.RefundOrder(item))
	}
	return out, nil
}

// CancelWithReason 支持带原因取消订单并完成退款/退券闭环。
func (s *Service) CancelWithReason(p auth.Principal, id int64, reason string) (view.CancelResult, error) {
	var result view.CancelResult
	var publish func()
	cleanReason := strings.TrimSpace(reason)
	if cleanReason == "" {
		cleanReason = "用户主动取消订单"
	}
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		order, err := s.lockOrder(tx, id)
		if err != nil {
			return err
		}
		if order.OwnerID != p.UserID {
			return biz.New(403, "无权访问该订单")
		}
		now := clock.Now()
		nowWall := clock.At(now)
		var accepted *time.Time
		if order.AcceptedAt != nil {
			t := order.AcceptedAt.T
			accepted = &t
		}
		refund, fee, next, err := CancelSettlement(order.Status, order.PaidAmount.Decimal(), accepted, now)
		if err != nil {
			return err
		}
		order.CancelledAt = &nowWall
		order.CancelReason = &cleanReason

		if order.Status == domain.OrderWaitingPayment {
			couponReturned, err := returnCouponLocked(tx, order.CouponID)
			if err != nil {
				return err
			}
			// 关闭关联预支付单
			if order.WxOutTradeNo != nil && s.WxPay != nil && !s.isWxPayMock() {
				_ = s.WxPay.CloseOrder(context.Background(), *order.WxOutTradeNo)
			}
			_ = tx.Model(&domain.PaymentOrder{}).
				Where("order_id = ? AND status = ?", order.ID, domain.PayStatusPrepay).
				Updates(map[string]any{"status": domain.PayStatusClosed, "closed_at": nowWall, "updated_at": nowWall}).Error
			order.PaymentStatus = domain.PayStatusClosed
			order.SetStatus(next, nowWall)
			if err := saveOrder(tx, &order); err != nil {
				return err
			}
			result = view.CancelResult{
				RefundAmount:   refund,
				HandlingFee:    fee,
				Status:         next,
				CouponReturned: couponReturned,
			}
			participants := orderParticipants(order)
			statusEvent := orderStatusEvent(order)
			publish = func() {
				s.Hub.PublishOrderUpdate(order.ID, participants, statusEvent)
			}
			return nil
		}

		// 待接单取消全额退 + 退还优惠券；接单2分钟内取消扣20%手续费不退券
		couponReturned := false
		if order.Status == domain.OrderWaitingAcceptance {
			var retErr error
			couponReturned, retErr = returnCouponLocked(tx, order.CouponID)
			if retErr != nil {
				return retErr
			}
		}

		var refundOrder domain.RefundOrder
		if refund.GreaterThan(money.Zero()) {
			refundOrder, err = s.refundPaymentLocked(tx, &order, refund, fee, cleanReason)
			if err != nil {
				return err
			}
		} else {
			order.RefundAmount = refund
		}
		order.PlatformIncome = &fee
		zero := money.Zero()
		order.VeterinarianIncome = &zero
		rev := domain.SettlementReversed
		order.SettlementStatus = &rev
		order.SetStatus(next, nowWall)

		if order.VeterinarianID != nil {
			var profile domain.VetProfile
			err := tx.Where("user_id = ?", *order.VeterinarianID).First(&profile).Error
			if err == nil {
				share := order.PaidAmount.MulRate(decimal.NewFromInt(1).Sub(s.FeeRate))
				profile.PendingBalance = profile.PendingBalance.Sub(share).MaxZero()
				if profile.Availability == domain.AvailabilityBusy {
					profile.Availability = domain.AvailabilityFree
				}
				if err := tx.Omit("User").Save(&profile).Error; err != nil {
					return err
				}
				if err := RecordWalletLedger(tx, profile, domain.LedgerReversal, money.FromDecimal(share.Decimal().Neg()), "ORDER", strconv.FormatInt(order.ID, 10), "用户取消冲正待结算-"+order.OrderNumber); err != nil {
					return err
				}
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}
		if err := saveOrder(tx, &order); err != nil {
			return err
		}
		tip := fmt.Sprintf("订单已取消，退款金额：¥%s", refund.StringFixed2())
		if couponReturned {
			tip += "（优惠券已退回）"
		}
		if refundOrder.OutRefundNo != "" {
			tip += fmt.Sprintf("，退款单号：%s", refundOrder.OutRefundNo)
		}
		msg, err := s.addSystemMessage(tx, order, order.OwnerID, tip)
		if err != nil {
			return err
		}
		result = view.CancelResult{
			RefundAmount:   refund,
			HandlingFee:    fee,
			Status:         next,
			RefundStatus:   refundOrder.Status,
			RefundNumber:   refundOrder.OutRefundNo,
			CouponReturned: couponReturned,
		}
		participants := orderParticipants(order)
		statusEvent := orderStatusEvent(order)
		var notifyVetID int64
		if order.VeterinarianID != nil {
			notifyVetID = *order.VeterinarianID
		}
		publish = func() {
			s.Hub.PublishOrderMessage(order.ID, participants, msg)
			s.Hub.PublishOrderUpdate(order.ID, participants, statusEvent)
			if notifyVetID > 0 {
				s.pushUnread(auth.Principal{UserID: notifyVetID, Role: domain.RoleVet})
			}
		}
		return nil
	})
	if publish != nil {
		publish()
	}
	return result, err
}

func truncateString(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max])
}

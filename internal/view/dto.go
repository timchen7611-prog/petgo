package view

import (
	"sort"

	"wangmiao/pet-backend/internal/clock"
	"wangmiao/pet-backend/internal/domain"
	"wangmiao/pet-backend/internal/money"
	"wangmiao/pet-backend/internal/textutil"
)

type RoleView struct {
	RoleID   string `json:"roleId"`
	RoleName string `json:"roleName"`
	DeptName string `json:"deptName"`
}

func RoleViews(roles []domain.RoleInfo) []RoleView {
	out := make([]RoleView, len(roles))
	for i, role := range roles {
		out[i] = RoleView{RoleID: role.ID, RoleName: role.Name, DeptName: "汪喵铺子"}
	}
	return out
}

type LoginResponse struct {
	UserID           int64      `json:"userId"`
	Username         string     `json:"username"`
	Nickname         string     `json:"nickname"`
	AccessToken      string     `json:"accessToken"`
	RefreshToken     string     `json:"refreshToken"`
	ExpiresTime      int64      `json:"expiresTime"`
	UserRoleDeptList []RoleView `json:"userRoleDeptList"`
}

type TokenResponse struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	ExpiresTime  int64  `json:"expiresTime"`
}

type ProfileView struct {
	ID               int64    `json:"id"`
	Username         string   `json:"username"`
	Nickname         string   `json:"nickname"`
	Phone            *string  `json:"phone,omitempty"`
	Avatar           *string  `json:"avatar,omitempty"`
	RealName         *string  `json:"realName,omitempty"`
	EmergencyContact *string  `json:"emergencyContact,omitempty"`
	WxBound          bool     `json:"wxBound"`
	Roles            []string `json:"roles"`
}

func Profile(user domain.User) ProfileView {
	roles := user.RoleInfos()
	ids := make([]string, len(roles))
	for i, role := range roles {
		ids[i] = role.ID
	}
	if ids == nil {
		ids = []string{}
	}
	wxBound := user.WxOpenID != nil && *user.WxOpenID != ""
	return ProfileView{
		ID:               user.ID,
		Username:         user.Username,
		Nickname:         user.Nickname,
		Phone:            user.Phone,
		Avatar:           user.AvatarURL,
		RealName:         user.RealName,
		EmergencyContact: user.EmergencyContact,
		WxBound:          wxBound,
		Roles:            ids,
	}
}

type SimpleUser struct {
	ID       int64   `json:"id"`
	Username string  `json:"username"`
	Nickname string  `json:"nickname"`
	Avatar   *string `json:"avatar,omitempty"`
}

type VaccineView struct {
	ID   int64       `json:"id"`
	Name string      `json:"name"`
	Date *clock.Date `json:"date,omitempty"`
}

type PetView struct {
	ID             int64          `json:"id"`
	Name           string         `json:"name"`
	Gender         *string        `json:"gender,omitempty"`
	Category       *string        `json:"category,omitempty"`
	Breed          *string        `json:"breed,omitempty"`
	Birthday       *clock.Date    `json:"birthday,omitempty"`
	Age            string         `json:"age"`
	WeightKg       *money.Money   `json:"weightKg,omitempty"`
	Sterilized     *bool          `json:"sterilized,omitempty"`
	AvatarURL      *string        `json:"avatarUrl,omitempty"`
	ChipNumber     *string        `json:"chipNumber,omitempty"`
	MedicalHistory *string        `json:"medicalHistory,omitempty"`
	Allergies      *string        `json:"allergies,omitempty"`
	Vaccines       []VaccineView  `json:"vaccines"`
	CreatedAt      clock.WallTime `json:"createdAt"`
	UpdatedAt      clock.WallTime `json:"updatedAt"`
}

func Pet(pet domain.Pet) PetView {
	vaccines := append([]domain.VaccineRecord(nil), pet.Vaccines...)
	sort.SliceStable(vaccines, func(i, j int) bool {
		return vaccines[i].VaccinatedAt.T.After(vaccines[j].VaccinatedAt.T)
	})
	items := make([]VaccineView, len(vaccines))
	for i, vaccine := range vaccines {
		item := VaccineView{ID: vaccine.ID, Name: vaccine.VaccineName}
		if !vaccine.VaccinatedAt.IsZero() {
			date := vaccine.VaccinatedAt
			item.Date = &date
		}
		items[i] = item
	}
	if items == nil {
		items = []VaccineView{}
	}
	age := "未知"
	if pet.Birthday != nil {
		age = clock.Age(*pet.Birthday, clock.Today())
	}
	return PetView{
		ID:             pet.ID,
		Name:           pet.Name,
		Gender:         pet.Gender,
		Category:       pet.Category,
		Breed:          pet.Breed,
		Birthday:       pet.Birthday,
		Age:            age,
		WeightKg:       pet.WeightKg,
		Sterilized:     pet.Sterilized,
		AvatarURL:      pet.AvatarURL,
		ChipNumber:     pet.ChipNumber,
		MedicalHistory: pet.MedicalHistory,
		Allergies:      pet.Allergies,
		Vaccines:       items,
		CreatedAt:      pet.CreatedAt,
		UpdatedAt:      pet.UpdatedAt,
	}
}

type VetSummary struct {
	ID                  int64        `json:"id"`
	Nickname            string       `json:"nickname"`
	Rating              *money.Money `json:"rating,omitempty"`
	QualificationStatus *string      `json:"qualificationStatus,omitempty"`
}

type OrderView struct {
	ID                  int64           `json:"id"`
	OrderNumber         string          `json:"orderNumber"`
	Status              string          `json:"status"`
	Type                string          `json:"type"`
	Amount              money.Money     `json:"amount"`
	CouponID            *int64          `json:"couponId,omitempty"`
	CouponDiscount      money.Money     `json:"couponDiscount"`
	PayableAmount       money.Money     `json:"payableAmount"`
	PaidAmount          money.Money     `json:"paidAmount"`
	RefundAmount        money.Money     `json:"refundAmount"`
	VeterinarianIncome  *money.Money    `json:"veterinarianIncome,omitempty"`
	PlatformIncome      *money.Money    `json:"platformIncome,omitempty"`
	PaymentChannel      *string         `json:"paymentChannel,omitempty"`
	PaymentStatus       string          `json:"paymentStatus"`
	PaymentNumber       *string         `json:"paymentNumber,omitempty"`
	WxOutTradeNo        *string         `json:"wxOutTradeNo,omitempty"`
	WxTransactionID     *string         `json:"wxTransactionId,omitempty"`
	PaidAt              *clock.WallTime `json:"paidAt,omitempty"`
	PaymentDeadline     *clock.WallTime `json:"paymentDeadline,omitempty"`
	RefundNumber        *string         `json:"refundNumber,omitempty"`
	WxRefundID          *string         `json:"wxRefundId,omitempty"`
	RefundStatus        *string         `json:"refundStatus,omitempty"`
	RefundReason        *string         `json:"refundReason,omitempty"`
	RefundedAt          *clock.WallTime `json:"refundedAt,omitempty"`
	SettlementStatus    *string         `json:"settlementStatus,omitempty"`
	Pet                 PetView         `json:"pet"`
	Veterinarian        *VetSummary     `json:"veterinarian,omitempty"`
	SymptomTags         []string        `json:"symptomTags"`
	SymptomDescription  string          `json:"symptomDescription"`
	SymptomDuration     *string         `json:"symptomDuration,omitempty"`
	Medication          *string         `json:"medication,omitempty"`
	ClinicExamination   *string         `json:"clinicExamination,omitempty"`
	MediaURLs           []string        `json:"mediaUrls"`
	MatchDeadline       *clock.WallTime `json:"matchDeadline,omitempty"`
	AcceptedAt          *clock.WallTime `json:"acceptedAt,omitempty"`
	ConsultationEndsAt  *clock.WallTime `json:"consultationEndsAt,omitempty"`
	CompletedAt         *clock.WallTime `json:"completedAt,omitempty"`
	CancelledAt         *clock.WallTime `json:"cancelledAt,omitempty"`
	CancelReason        *string         `json:"cancelReason,omitempty"`
	Diagnosis           *string         `json:"diagnosis,omitempty"`
	MedicationAdvice    *string         `json:"medicationAdvice,omitempty"`
	Rating              *int            `json:"rating,omitempty"`
	ReviewComment       *string         `json:"reviewComment,omitempty"`
	ComplaintContent    *string         `json:"complaintContent,omitempty"`
	ComplaintStatus     *string         `json:"complaintStatus,omitempty"`
	ComplaintRemark     *string         `json:"complaintRemark,omitempty"`
	ComplaintResolvedAt *clock.WallTime `json:"complaintResolvedAt,omitempty"`
	CreatedAt           clock.WallTime  `json:"createdAt"`
}

func Order(order domain.ConsultationOrder, vet *VetSummary) OrderView {
	tags := textutil.SplitComma(order.SymptomTags)
	media := []string{}
	if order.MediaURLs != nil {
		media = textutil.SplitLines(*order.MediaURLs)
	}
	payable := order.Amount.Sub(order.CouponDiscount).MaxZero()
	payStatus := order.PaymentStatus
	if payStatus == "" {
		if !order.PaidAmount.IsZero() {
			payStatus = domain.PayStatusPaid
		} else {
			payStatus = domain.PayStatusUnpaid
		}
	}
	return OrderView{
		ID:                  order.ID,
		OrderNumber:         order.OrderNumber,
		Status:              order.Status,
		Type:                order.Type,
		Amount:              order.Amount,
		CouponID:            order.CouponID,
		CouponDiscount:      order.CouponDiscount,
		PayableAmount:       payable,
		PaidAmount:          order.PaidAmount,
		RefundAmount:        order.RefundAmount,
		VeterinarianIncome:  order.VeterinarianIncome,
		PlatformIncome:      order.PlatformIncome,
		PaymentChannel:      order.PaymentChannel,
		PaymentStatus:       payStatus,
		PaymentNumber:       order.PaymentNumber,
		WxOutTradeNo:        order.WxOutTradeNo,
		WxTransactionID:     order.WxTransactionID,
		PaidAt:              order.PaidAt,
		PaymentDeadline:     order.PaymentDeadline,
		RefundNumber:        order.RefundNumber,
		WxRefundID:          order.WxRefundID,
		RefundStatus:        order.RefundStatus,
		RefundReason:        order.RefundReason,
		RefundedAt:          order.RefundedAt,
		SettlementStatus:    order.SettlementStatus,
		Pet:                 Pet(order.Pet),
		Veterinarian:        vet,
		SymptomTags:         tags,
		SymptomDescription:  order.SymptomDescription,
		SymptomDuration:     order.SymptomDuration,
		Medication:          order.Medication,
		ClinicExamination:   order.ClinicExamination,
		MediaURLs:           media,
		MatchDeadline:       order.MatchDeadline,
		AcceptedAt:          order.AcceptedAt,
		ConsultationEndsAt:  order.ConsultationEndsAt,
		CompletedAt:         order.CompletedAt,
		CancelledAt:         order.CancelledAt,
		CancelReason:        order.CancelReason,
		Diagnosis:           order.Diagnosis,
		MedicationAdvice:    order.MedicationAdvice,
		Rating:              order.Rating,
		ReviewComment:       order.ReviewComment,
		ComplaintContent:    order.ComplaintContent,
		ComplaintStatus:     order.ComplaintStatus,
		ComplaintRemark:     order.ComplaintRemark,
		ComplaintResolvedAt: order.ComplaintResolvedAt,
		CreatedAt:           order.CreatedAt,
	}
}

type WxPayParams struct {
	TimeStamp string `json:"timeStamp"`
	NonceStr  string `json:"nonceStr"`
	Package   string `json:"package"`
	SignType  string `json:"signType"`
	PaySign   string `json:"paySign"`
}

type PaymentResult struct {
	OrderID                  int64        `json:"orderId"`
	OrderNumber              string       `json:"orderNumber"`
	OutTradeNo               string       `json:"outTradeNo"`
	PaymentNumber            string       `json:"paymentNumber"`
	Channel                  string       `json:"channel"`
	Mock                     bool         `json:"mock"`
	Status                   string       `json:"status"`
	PaymentStatus            string       `json:"paymentStatus"`
	Amount                   money.Money  `json:"amount"`
	CouponDiscount           money.Money  `json:"couponDiscount"`
	PayableAmount            money.Money  `json:"payableAmount"`
	PayParams                *WxPayParams `json:"payParams,omitempty"`
	WxBound                  bool         `json:"wxBound"`
	NeedBindWx               bool         `json:"needBindWx"`
	CandidateVeterinarianIds []int64      `json:"candidateVeterinarianIds"`
}

type CancelResult struct {
	RefundAmount   money.Money `json:"refundAmount"`
	HandlingFee    money.Money `json:"handlingFee"`
	Status         string      `json:"status"`
	RefundStatus   string      `json:"refundStatus,omitempty"`
	RefundNumber   string      `json:"refundNumber,omitempty"`
	CouponReturned bool        `json:"couponReturned"`
}

type PaymentOrderView struct {
	ID            int64           `json:"id"`
	OrderID       int64           `json:"orderId"`
	OrderNumber   string          `json:"orderNumber"`
	OutTradeNo    string          `json:"outTradeNo"`
	Channel       string          `json:"channel"`
	Status        string          `json:"status"`
	Amount        money.Money     `json:"amount"`
	Discount      money.Money     `json:"discount"`
	PayableAmount money.Money     `json:"payableAmount"`
	TransactionID *string         `json:"transactionId,omitempty"`
	Mock          bool            `json:"mock"`
	PaidAt        *clock.WallTime `json:"paidAt,omitempty"`
	ClosedAt      *clock.WallTime `json:"closedAt,omitempty"`
	CreatedAt     clock.WallTime  `json:"createdAt"`
}

func PaymentOrder(item domain.PaymentOrder) PaymentOrderView {
	return PaymentOrderView{
		ID:            item.ID,
		OrderID:       item.OrderID,
		OrderNumber:   item.OrderNumber,
		OutTradeNo:    item.OutTradeNo,
		Channel:       item.Channel,
		Status:        item.Status,
		Amount:        item.Amount,
		Discount:      item.Discount,
		PayableAmount: item.PayableAmount,
		TransactionID: item.TransactionID,
		Mock:          item.Mock,
		PaidAt:        item.PaidAt,
		ClosedAt:      item.ClosedAt,
		CreatedAt:     item.CreatedAt,
	}
}

type RefundOrderView struct {
	ID            int64           `json:"id"`
	OrderID       int64           `json:"orderId"`
	OrderNumber   string          `json:"orderNumber"`
	OutTradeNo    string          `json:"outTradeNo"`
	TransactionID *string         `json:"transactionId,omitempty"`
	OutRefundNo   string          `json:"outRefundNo"`
	WxRefundID    *string         `json:"wxRefundId,omitempty"`
	Channel       string          `json:"channel"`
	Status        string          `json:"status"`
	RefundAmount  money.Money     `json:"refundAmount"`
	HandlingFee   money.Money     `json:"handlingFee"`
	Reason        string          `json:"reason"`
	Mock          bool            `json:"mock"`
	RefundedAt    *clock.WallTime `json:"refundedAt,omitempty"`
	CreatedAt     clock.WallTime  `json:"createdAt"`
}

func RefundOrder(item domain.RefundOrder) RefundOrderView {
	return RefundOrderView{
		ID:            item.ID,
		OrderID:       item.OrderID,
		OrderNumber:   item.OrderNumber,
		OutTradeNo:    item.OutTradeNo,
		TransactionID: item.TransactionID,
		OutRefundNo:   item.OutRefundNo,
		WxRefundID:    item.WxRefundID,
		Channel:       item.Channel,
		Status:        item.Status,
		RefundAmount:  item.RefundAmount,
		HandlingFee:   item.HandlingFee,
		Reason:        item.Reason,
		Mock:          item.Mock,
		RefundedAt:    item.RefundedAt,
		CreatedAt:     item.CreatedAt,
	}
}

type WalletLedgerView struct {
	ID             int64          `json:"id"`
	VeterinarianID int64          `json:"veterinarianId"`
	Type           string         `json:"type"`
	Amount         money.Money    `json:"amount"`
	PendingAfter   money.Money    `json:"pendingAfter"`
	AvailableAfter money.Money    `json:"availableAfter"`
	RelatedType    string         `json:"relatedType"`
	RelatedID      string         `json:"relatedId"`
	Remark         string         `json:"remark"`
	CreatedAt      clock.WallTime `json:"createdAt"`
}

func WalletLedger(item domain.WalletLedger) WalletLedgerView {
	return WalletLedgerView{
		ID:             item.ID,
		VeterinarianID: item.VeterinarianID,
		Type:           item.Type,
		Amount:         item.Amount,
		PendingAfter:   item.PendingAfter,
		AvailableAfter: item.AvailableAfter,
		RelatedType:    item.RelatedType,
		RelatedID:      item.RelatedID,
		Remark:         item.Remark,
		CreatedAt:      item.CreatedAt,
	}
}

type MessageView struct {
	ID           int64          `json:"id"`
	OrderID      int64          `json:"orderId"`
	SenderID     int64          `json:"senderId"`
	SenderName   string         `json:"senderName"`
	SenderAvatar *string        `json:"senderAvatar,omitempty"`
	Type         string         `json:"type"`
	Content      *string        `json:"content,omitempty"`
	MediaURL     *string        `json:"mediaUrl,omitempty"`
	ClientMsgID  *string        `json:"clientMsgId,omitempty"`
	CreatedAt    clock.WallTime `json:"createdAt"`
}

func Message(message domain.ConsultationMessage, senderName string) MessageView {
	var avatar *string
	if message.Sender.ID != 0 {
		avatar = message.Sender.AvatarURL
	}
	return MessageView{
		ID:           message.ID,
		OrderID:      message.OrderID,
		SenderID:     message.SenderID,
		SenderName:   senderName,
		SenderAvatar: avatar,
		Type:         message.Type,
		Content:      message.Content,
		MediaURL:     message.MediaURL,
		CreatedAt:    message.CreatedAt,
	}
}

type ConversationView struct {
	OrderID            int64           `json:"orderId"`
	OrderNumber        string          `json:"orderNumber"`
	OrderStatus        string          `json:"orderStatus"`
	OrderType          string          `json:"orderType"`
	PetID              int64           `json:"petId"`
	PetName            string          `json:"petName"`
	PetBreed           *string         `json:"petBreed,omitempty"`
	PetAvatar          *string         `json:"petAvatar,omitempty"`
	PeerUserID         *int64          `json:"peerUserId,omitempty"`
	PeerName           string          `json:"peerName"`
	PeerAvatar         *string         `json:"peerAvatar,omitempty"`
	PeerRole           string          `json:"peerRole"`
	LastMessage        *MessageView    `json:"lastMessage,omitempty"`
	LastMessagePreview string          `json:"lastMessagePreview"`
	LastMessageAt      *clock.WallTime `json:"lastMessageAt,omitempty"`
	UnreadCount        int64           `json:"unreadCount"`
	PeerLastReadMsgID  int64           `json:"peerLastReadMsgId"`
	UpdatedAt          clock.WallTime  `json:"updatedAt"`
}

type UnreadSummaryView struct {
	TotalUnread int64           `json:"totalUnread"`
	ByOrder     map[int64]int64 `json:"byOrder"`
}

type ReadReceiptView struct {
	OrderID       int64          `json:"orderId"`
	UserID        int64          `json:"userId"`
	LastReadMsgID int64          `json:"lastReadMsgId"`
	UpdatedAt     clock.WallTime `json:"updatedAt"`
}

type ReadStateView struct {
	OrderID           int64 `json:"orderId"`
	MyLastReadMsgID   int64 `json:"myLastReadMsgId"`
	PeerLastReadMsgID int64 `json:"peerLastReadMsgId"`
}

type OrderStatusEventView struct {
	OrderID          int64  `json:"orderId"`
	OrderNumber      string `json:"orderNumber"`
	Status           string `json:"status"`
	VeterinarianID   *int64 `json:"veterinarianId,omitempty"`
	VeterinarianName string `json:"veterinarianName,omitempty"`
}

type VetProfileView struct {
	UserID              int64           `json:"userId"`
	Nickname            string          `json:"nickname"`
	Specializations     string          `json:"specializations"`
	Availability        string          `json:"availability"`
	QualificationStatus string          `json:"qualificationStatus"`
	CertificateNumber   *string         `json:"certificateNumber,omitempty"`
	CertificateURL      *string         `json:"certificateUrl,omitempty"`
	QualificationRemark *string         `json:"qualificationRemark,omitempty"`
	AcceptanceRate      money.Money     `json:"acceptanceRate"`
	ResponseScore       money.Money     `json:"responseScore"`
	Rating              money.Money     `json:"rating"`
	ConsecutiveRejects  int             `json:"consecutiveRejects"`
	SuspendedUntil      *clock.WallTime `json:"suspendedUntil,omitempty"`
	PendingBalance      money.Money     `json:"pendingBalance"`
	AvailableBalance    money.Money     `json:"availableBalance"`
}

func VetProfile(profile domain.VetProfile) VetProfileView {
	return VetProfileView{
		UserID:              profile.UserID,
		Nickname:            profile.User.Nickname,
		Specializations:     profile.Specializations,
		Availability:        profile.Availability,
		QualificationStatus: profile.QualificationStatus,
		CertificateNumber:   profile.CertificateNumber,
		CertificateURL:      profile.CertificateURL,
		QualificationRemark: profile.QualificationRemark,
		AcceptanceRate:      profile.AcceptanceRate,
		ResponseScore:       profile.ResponseScore,
		Rating:              profile.Rating,
		ConsecutiveRejects:  profile.ConsecutiveRejects,
		SuspendedUntil:      profile.SuspendedUntil,
		PendingBalance:      profile.PendingBalance,
		AvailableBalance:    profile.AvailableBalance,
	}
}

type WithdrawalView struct {
	ID                int64          `json:"id"`
	VeterinarianID    int64          `json:"veterinarianId"`
	VeterinarianName  string         `json:"veterinarianName"`
	GrossAmount       money.Money    `json:"grossAmount"`
	HandlingFee       money.Money    `json:"handlingFee"`
	IncomeTax         money.Money    `json:"incomeTax"`
	NetAmount         money.Money    `json:"netAmount"`
	Status            string         `json:"status"`
	BankAccountMasked string         `json:"bankAccountMasked"`
	AuditRemark       *string        `json:"auditRemark,omitempty"`
	CreatedAt         clock.WallTime `json:"createdAt"`
	UpdatedAt         clock.WallTime `json:"updatedAt"`
}

func Withdrawal(item domain.Withdrawal) WithdrawalView {
	return WithdrawalView{
		ID:                item.ID,
		VeterinarianID:    item.VeterinarianID,
		VeterinarianName:  item.Veterinarian.Nickname,
		GrossAmount:       item.GrossAmount,
		HandlingFee:       item.HandlingFee,
		IncomeTax:         item.IncomeTax,
		NetAmount:         item.NetAmount,
		Status:            item.Status,
		BankAccountMasked: item.BankAccountMasked,
		AuditRemark:       item.AuditRemark,
		CreatedAt:         item.CreatedAt,
		UpdatedAt:         item.UpdatedAt,
	}
}

type TrendPoint struct {
	Label      string      `json:"label"`
	OrderCount int64       `json:"orderCount"`
	Income     money.Money `json:"income"`
}

type EarningsView struct {
	TodayOrderCount    int64        `json:"todayOrderCount"`
	TodayIncome        money.Money  `json:"todayIncome"`
	PendingBalance     money.Money  `json:"pendingBalance"`
	AvailableBalance   money.Money  `json:"availableBalance"`
	PlatformServiceFee money.Money  `json:"platformServiceFee"`
	Trend              []TrendPoint `json:"trend"`
}

type StatisticsView struct {
	TotalUsers            int64       `json:"totalUsers"`
	TotalPets             int64       `json:"totalPets"`
	TotalOrders           int64       `json:"totalOrders"`
	ActiveOrders          int64       `json:"activeOrders"`
	CompletedOrders       int64       `json:"completedOrders"`
	PendingQualifications int64       `json:"pendingQualifications"`
	PendingWithdrawals    int64       `json:"pendingWithdrawals"`
	PendingComplaints     int64       `json:"pendingComplaints"`
	GrossMerchandiseValue money.Money `json:"grossMerchandiseValue"`
	TotalRefundAmount     money.Money `json:"totalRefundAmount"`
	PlatformIncome        money.Money `json:"platformIncome"`
}

type CouponView struct {
	ID        int64          `json:"id"`
	Reason    string         `json:"reason"`
	Amount    money.Money    `json:"amount"`
	ExpiresAt clock.WallTime `json:"expiresAt"`
	Used      bool           `json:"used"`
}

type DictItem struct {
	DictType   string `json:"dictType"`
	Label      string `json:"label"`
	Value      string `json:"value"`
	IsOptional bool   `json:"isOptional"`
}

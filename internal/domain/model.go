package domain

import (
	"sort"
	"strings"

	"wangmiao/pet-backend/internal/clock"
	"wangmiao/pet-backend/internal/money"
)

const (
	RoleOwner = "pet_owner"
	RoleVet   = "veterinarian"
	RoleAdmin = "admin"

	OrderWaitingPayment    = "WAITING_PAYMENT"
	OrderWaitingAcceptance = "WAITING_ACCEPTANCE"
	OrderConsulting        = "CONSULTING"
	OrderCompleted         = "COMPLETED"
	OrderCancelled         = "CANCELLED"
	OrderRefunded          = "REFUNDED"
	OrderClosed            = "CLOSED"

	ConsultNormal = "NORMAL"
	ConsultUrgent = "URGENT"

	AvailabilityOffline   = "OFFLINE"
	AvailabilityBusy      = "BUSY"
	AvailabilityAccepting = "ACCEPTING"
	AvailabilityFree      = "FREE"

	AuditPending  = "PENDING"
	AuditApproved = "APPROVED"
	AuditRejected = "REJECTED"

	WithdrawalRisk     = "RISK_REVIEW"
	WithdrawalFinance  = "FINANCE_REVIEW"
	WithdrawalPaying   = "PAYING"
	WithdrawalPaid     = "PAID"
	WithdrawalRejected = "REJECTED"

	MessageText         = "TEXT"
	MessageImage        = "IMAGE"
	MessageVideo        = "VIDEO"
	MessageAudio        = "AUDIO"
	MessageFile         = "FILE"
	MessagePrescription = "PRESCRIPTION"
	MessageSystem       = "SYSTEM"

	PayChannelWechat     = "WECHAT"
	PayChannelMock       = "MOCK"
	PayChannelCouponFree = "COUPON_FREE"

	PayStatusUnpaid   = "UNPAID"
	PayStatusPrepay   = "PREPAY"
	PayStatusPaid     = "PAID"
	PayStatusRefunded = "REFUNDED"
	PayStatusClosed   = "CLOSED"

	RefundStatusNone       = "NONE"
	RefundStatusProcessing = "PROCESSING"
	RefundStatusSuccess    = "SUCCESS"
	RefundStatusFailed     = "FAILED"

	SettlementNone     = "NONE"
	SettlementPending  = "PENDING"
	SettlementSettled  = "SETTLED"
	SettlementReversed = "REVERSED"

	LedgerPendingIn      = "PENDING_IN"
	LedgerPendingOut     = "PENDING_OUT"
	LedgerAvailableIn    = "AVAILABLE_IN"
	LedgerReversal       = "REVERSAL"
	LedgerWithdrawFreeze = "WITHDRAW_FREEZE"
	LedgerWithdrawRefund = "WITHDRAW_REFUND"
	LedgerWithdrawPaid   = "WITHDRAW_PAID"

	AIModeAuto      = "AUTO"
	AIModeMedical   = "MEDICAL"
	AIModeNutrition = "NUTRITION"

	AIStageInit              = "INIT"
	AIStageCollectingProfile = "COLLECTING_PROFILE"
	AIStageCollectingSlots   = "COLLECTING_SLOTS"
	AIStageReadyForAdvice    = "READY_FOR_ADVICE"
	AIStageFollowUp          = "FOLLOW_UP"
	AIStageEmergencyStop     = "EMERGENCY_STOP"

	AIRiskLow      = "LOW"
	AIRiskMedium   = "MEDIUM"
	AIRiskHigh     = "HIGH"
	AIRiskCritical = "CRITICAL"

	AISessionActive = "ACTIVE"
	AISessionClosed = "CLOSED"

	AIMsgRoleUser      = "USER"
	AIMsgRoleAssistant = "ASSISTANT"
	AIMsgRoleSystem    = "SYSTEM"
)

type RoleInfo struct {
	ID       string
	Name     string
	Ordinal  int
	EnumName string
}

var Roles = []RoleInfo{
	{ID: RoleOwner, Name: "宠物主", Ordinal: 0, EnumName: "PET_OWNER"},
	{ID: RoleVet, Name: "兽医", Ordinal: 1, EnumName: "VETERINARIAN"},
	{ID: RoleAdmin, Name: "平台管理员", Ordinal: 2, EnumName: "ADMIN"},
}

func ParseRole(raw string) (RoleInfo, bool) {
	for _, role := range Roles {
		if strings.EqualFold(role.ID, raw) || strings.EqualFold(role.EnumName, raw) {
			return role, true
		}
	}
	return RoleInfo{}, false
}

type User struct {
	ID               int64          `gorm:"primaryKey;autoIncrement"`
	Username         string         `gorm:"size:64;uniqueIndex;not null"`
	PasswordHash     string         `gorm:"not null"`
	Nickname         string         `gorm:"size:64;not null"`
	Phone            *string        `gorm:"size:32"`
	AvatarURL        *string        `gorm:"column:avatar_url"`
	RealName         *string        `gorm:"column:real_name;size:64"`
	EmergencyContact *string        `gorm:"column:emergency_contact;size:64"`
	WxOpenID         *string        `gorm:"column:wx_openid;size:64;uniqueIndex"`
	WxUnionID        *string        `gorm:"column:wx_unionid;size:64"`
	Enabled          bool           `gorm:"not null;default:true"`
	CreatedAt        clock.WallTime `gorm:"column:created_at;autoCreateTime:false"`
	UpdatedAt        clock.WallTime `gorm:"column:updated_at;autoUpdateTime:false"`
	Roles            []UserRole     `gorm:"foreignKey:UserID"`
}

func (User) TableName() string { return "wm_user" }

func (u User) HasRole(id string) bool {
	for _, role := range u.Roles {
		if role.Role == id {
			return true
		}
	}
	return false
}

func (u User) RoleInfos() []RoleInfo {
	infos := make([]RoleInfo, 0, len(u.Roles))
	for _, role := range u.Roles {
		info, ok := ParseRole(role.Role)
		if ok {
			infos = append(infos, info)
		}
	}
	sort.Slice(infos, func(i, j int) bool { return infos[i].Ordinal < infos[j].Ordinal })
	return infos
}

type UserRole struct {
	UserID int64  `gorm:"primaryKey;column:user_id"`
	Role   string `gorm:"primaryKey;column:role;size:32"`
}

func (UserRole) TableName() string { return "wm_user_role" }

type VetProfile struct {
	ID                  int64           `gorm:"primaryKey;autoIncrement"`
	UserID              int64           `gorm:"column:user_id;uniqueIndex;not null"`
	User                User            `gorm:"foreignKey:UserID"`
	Specializations     string          `gorm:"size:1000"`
	Availability        string          `gorm:"size:32;not null"`
	QualificationStatus string          `gorm:"column:qualification_status;size:32;not null"`
	CertificateNumber   *string         `gorm:"column:certificate_number"`
	CertificateURL      *string         `gorm:"column:certificate_url"`
	QualificationRemark *string         `gorm:"column:qualification_remark"`
	AcceptanceRate      money.Money     `gorm:"column:acceptance_rate;type:decimal(12,2);not null"`
	ResponseScore       money.Money     `gorm:"column:response_score;type:decimal(12,2);not null"`
	Rating              money.Money     `gorm:"type:decimal(12,2);not null"`
	Longitude           *money.Money    `gorm:"type:decimal(12,6)"`
	Latitude            *money.Money    `gorm:"type:decimal(12,6)"`
	ConsecutiveRejects  int             `gorm:"column:consecutive_rejects;not null"`
	SuspendedUntil      *clock.WallTime `gorm:"column:suspended_until;autoCreateTime:false"`
	PendingBalance      money.Money     `gorm:"column:pending_balance;type:decimal(12,2);not null"`
	AvailableBalance    money.Money     `gorm:"column:available_balance;type:decimal(12,2);not null"`
}

func (VetProfile) TableName() string { return "wm_vet_profile" }

func NewVetProfile(userID int64) VetProfile {
	return VetProfile{
		UserID:              userID,
		Availability:        AvailabilityOffline,
		QualificationStatus: AuditPending,
		AcceptanceRate:      money.Must("1.00"),
		ResponseScore:       money.Must("0.90"),
		Rating:              money.Must("5.00"),
		PendingBalance:      money.Zero(),
		AvailableBalance:    money.Zero(),
	}
}

type Pet struct {
	ID             int64           `gorm:"primaryKey;autoIncrement"`
	OwnerID        int64           `gorm:"column:owner_id;not null;index"`
	Owner          User            `gorm:"foreignKey:OwnerID"`
	Name           string          `gorm:"size:50;not null"`
	Gender         *string         `gorm:"size:10"`
	Category       *string         `gorm:"size:20"`
	Breed          *string         `gorm:"size:100"`
	Birthday       *clock.Date     `gorm:"column:birthday"`
	WeightKg       *money.Money    `gorm:"column:weight_kg;type:decimal(10,2)"`
	Sterilized     *bool           `gorm:"column:sterilized"`
	AvatarURL      *string         `gorm:"column:avatar_url"`
	ChipNumber     *string         `gorm:"column:chip_number;size:100"`
	MedicalHistory *string         `gorm:"column:medical_history;size:3000"`
	Allergies      *string         `gorm:"size:1000"`
	CreatedAt      clock.WallTime  `gorm:"column:created_at;autoCreateTime:false"`
	UpdatedAt      clock.WallTime  `gorm:"column:updated_at;autoUpdateTime:false"`
	Vaccines       []VaccineRecord `gorm:"foreignKey:PetID"`
}

func (Pet) TableName() string { return "wm_pet" }

type VaccineRecord struct {
	ID           int64      `gorm:"primaryKey;autoIncrement"`
	PetID        int64      `gorm:"column:pet_id;not null;index"`
	VaccineName  string     `gorm:"column:vaccine_name;size:100"`
	VaccinatedAt clock.Date `gorm:"column:vaccinated_at"`
}

func (VaccineRecord) TableName() string { return "wm_vaccine_record" }

type ConsultationOrder struct {
	ID                 int64           `gorm:"primaryKey;autoIncrement"`
	Version            int64           `gorm:"column:version;not null;default:0"`
	OrderNumber        string          `gorm:"column:order_number;size:40;uniqueIndex;not null"`
	OwnerID            int64           `gorm:"column:owner_id;not null;index"`
	Owner              User            `gorm:"foreignKey:OwnerID"`
	PetID              int64           `gorm:"column:pet_id;not null"`
	Pet                Pet             `gorm:"foreignKey:PetID"`
	VeterinarianID     *int64          `gorm:"column:veterinarian_id"`
	Veterinarian       *User           `gorm:"foreignKey:VeterinarianID"`
	Type               string          `gorm:"size:32;not null"`
	Status             string          `gorm:"size:32;not null;index"`
	SymptomTags        string          `gorm:"column:symptom_tags;size:1000;not null"`
	SymptomDescription string          `gorm:"column:symptom_description;size:4000;not null"`
	SymptomDuration    *string         `gorm:"column:symptom_duration;size:200"`
	Medication         *string         `gorm:"size:2000"`
	ClinicExamination  *string         `gorm:"column:clinic_examination;size:2000"`
	MediaURLs          *string         `gorm:"column:media_urls;size:4000"`
	Amount              money.Money     `gorm:"type:decimal(10,2);not null"`
	CouponID            *int64          `gorm:"column:coupon_id"`
	CouponDiscount      money.Money     `gorm:"column:coupon_discount;type:decimal(10,2);not null"`
	PaidAmount          money.Money     `gorm:"column:paid_amount;type:decimal(10,2);not null"`
	RefundAmount        money.Money     `gorm:"column:refund_amount;type:decimal(10,2);not null"`
	PlatformIncome      *money.Money    `gorm:"column:platform_income;type:decimal(10,2)"`
	VeterinarianIncome  *money.Money    `gorm:"column:veterinarian_income;type:decimal(10,2)"`
	PaymentNumber       *string         `gorm:"column:payment_number;size:64"`
	PaymentChannel      *string         `gorm:"column:payment_channel;size:32"`
	PaymentStatus       string          `gorm:"column:payment_status;size:32;not null;default:'UNPAID'"`
	WxOutTradeNo        *string         `gorm:"column:wx_out_trade_no;size:64;index"`
	WxTransactionID     *string         `gorm:"column:wx_transaction_id;size:64"`
	PaidAt              *clock.WallTime `gorm:"column:paid_at;autoCreateTime:false"`
	PaymentDeadline     *clock.WallTime `gorm:"column:payment_deadline;autoCreateTime:false"`
	RefundNumber        *string         `gorm:"column:refund_number;size:64"`
	WxRefundID          *string         `gorm:"column:wx_refund_id;size:64"`
	RefundStatus        *string         `gorm:"column:refund_status;size:32"`
	RefundReason        *string         `gorm:"column:refund_reason;size:255"`
	RefundedAt          *clock.WallTime `gorm:"column:refunded_at;autoCreateTime:false"`
	SettlementStatus    *string         `gorm:"column:settlement_status;size:32"`
	CandidateVetIds     string          `gorm:"column:candidate_vet_ids;size:1000"`
	RejectedVetIds      string          `gorm:"column:rejected_vet_ids;size:1000"`
	MatchDeadline       *clock.WallTime `gorm:"column:match_deadline;autoCreateTime:false"`
	AcceptedAt          *clock.WallTime `gorm:"column:accepted_at;autoCreateTime:false"`
	ConsultationEndsAt  *clock.WallTime `gorm:"column:consultation_ends_at;autoCreateTime:false"`
	CompletedAt         *clock.WallTime `gorm:"column:completed_at;autoCreateTime:false"`
	CancelledAt         *clock.WallTime `gorm:"column:cancelled_at;autoCreateTime:false"`
	CancelReason        *string         `gorm:"column:cancel_reason;size:500"`
	CreatedAt           clock.WallTime  `gorm:"column:created_at;autoCreateTime:false"`
	UpdatedAt           clock.WallTime  `gorm:"column:updated_at;autoUpdateTime:false"`
	Diagnosis           *string         `gorm:"size:3000"`
	MedicationAdvice    *string         `gorm:"column:medication_advice;size:3000"`
	Rating              *int
	ReviewComment       *string         `gorm:"column:review_comment;size:2000"`
	ComplaintContent    *string         `gorm:"column:complaint_content;size:2000"`
	ComplaintStatus     *string         `gorm:"column:complaint_status;size:32"`
	ComplaintRemark     *string         `gorm:"column:complaint_remark;size:1000"`
	ComplaintResolvedAt *clock.WallTime `gorm:"column:complaint_resolved_at;autoCreateTime:false"`
}

func (ConsultationOrder) TableName() string { return "wm_consultation_order" }

func (o *ConsultationOrder) Touch(now clock.WallTime) { o.UpdatedAt = now }

func (o *ConsultationOrder) SetStatus(status string, now clock.WallTime) {
	o.Status = status
	o.Touch(now)
}

type ConsultationMessage struct {
	ID        int64          `gorm:"primaryKey;autoIncrement"`
	OrderID   int64          `gorm:"column:order_id;not null;index"`
	SenderID  int64          `gorm:"column:sender_id;not null"`
	Sender    User           `gorm:"foreignKey:SenderID"`
	Type      string         `gorm:"size:32;not null"`
	Content   *string        `gorm:"size:6000"`
	MediaURL  *string        `gorm:"column:media_url"`
	CreatedAt clock.WallTime `gorm:"column:created_at;autoCreateTime:false"`
}

func (ConsultationMessage) TableName() string { return "wm_consultation_message" }

type ConsultationReadCursor struct {
	OrderID       int64          `gorm:"primaryKey;column:order_id"`
	UserID        int64          `gorm:"primaryKey;column:user_id"`
	LastReadMsgID int64          `gorm:"column:last_read_msg_id;not null;default:0"`
	UpdatedAt     clock.WallTime `gorm:"column:updated_at;autoCreateTime:false"`
}

func (ConsultationReadCursor) TableName() string { return "wm_consultation_read_cursor" }

type Coupon struct {
	ID        int64          `gorm:"primaryKey;autoIncrement"`
	OwnerID   int64          `gorm:"column:owner_id;not null;index"`
	Reason    string         `gorm:"size:200"`
	Amount    money.Money    `gorm:"type:decimal(10,2);not null"`
	ExpiresAt clock.WallTime `gorm:"column:expires_at;autoCreateTime:false"`
	Used      bool           `gorm:"not null"`
	CreatedAt clock.WallTime `gorm:"column:created_at;autoCreateTime:false"`
}

func (Coupon) TableName() string { return "wm_coupon" }

type Withdrawal struct {
	ID                int64          `gorm:"primaryKey;autoIncrement"`
	VeterinarianID    int64          `gorm:"column:veterinarian_id;not null;index"`
	Veterinarian      User           `gorm:"foreignKey:VeterinarianID"`
	GrossAmount       money.Money    `gorm:"column:gross_amount;type:decimal(12,2);not null"`
	HandlingFee       money.Money    `gorm:"column:handling_fee;type:decimal(12,2);not null"`
	IncomeTax         money.Money    `gorm:"column:income_tax;type:decimal(12,2);not null"`
	NetAmount         money.Money    `gorm:"column:net_amount;type:decimal(12,2);not null"`
	Status            string         `gorm:"size:32;not null;index"`
	BankAccountMasked string         `gorm:"column:bank_account_masked;size:64"`
	AuditRemark       *string        `gorm:"column:audit_remark;size:1000"`
	CreatedAt         clock.WallTime `gorm:"column:created_at;autoCreateTime:false"`
	UpdatedAt         clock.WallTime `gorm:"column:updated_at;autoUpdateTime:false"`
}

func (Withdrawal) TableName() string { return "wm_withdrawal" }

type AuditLog struct {
	ID         int64          `gorm:"primaryKey;autoIncrement"`
	OperatorID *int64         `gorm:"column:operator_id"`
	Action     string         `gorm:"size:64"`
	TargetType string         `gorm:"column:target_type;size:64"`
	TargetID   string         `gorm:"column:target_id;size:64"`
	Detail     *string        `gorm:"size:1000"`
	CreatedAt  clock.WallTime `gorm:"column:created_at;autoCreateTime:false"`
}

func (AuditLog) TableName() string { return "wm_audit_log" }

type PaymentOrder struct {
	ID            int64           `gorm:"primaryKey;autoIncrement"`
	OrderID       int64           `gorm:"column:order_id;not null;index"`
	OrderNumber   string          `gorm:"column:order_number;size:40;not null"`
	UserID        int64           `gorm:"column:user_id;not null;index"`
	OutTradeNo    string          `gorm:"column:out_trade_no;size:64;uniqueIndex;not null"`
	Channel       string          `gorm:"column:channel;size:32;not null"`
	Status        string          `gorm:"column:status;size:32;not null;index"`
	Amount        money.Money     `gorm:"column:amount;type:decimal(10,2);not null"`
	CouponID      *int64          `gorm:"column:coupon_id"`
	Discount      money.Money     `gorm:"column:discount;type:decimal(10,2);not null"`
	PayableAmount money.Money     `gorm:"column:payable_amount;type:decimal(10,2);not null"`
	PrepayID      *string         `gorm:"column:prepay_id;size:128"`
	TransactionID *string         `gorm:"column:transaction_id;size:64"`
	OpenID        *string         `gorm:"column:open_id;size:64"`
	Mock          bool            `gorm:"column:mock;not null;default:false"`
	NotifyRaw     *string         `gorm:"column:notify_raw;size:2000"`
	PaidAt        *clock.WallTime `gorm:"column:paid_at;autoCreateTime:false"`
	ClosedAt      *clock.WallTime `gorm:"column:closed_at;autoCreateTime:false"`
	CreatedAt     clock.WallTime  `gorm:"column:created_at;autoCreateTime:false"`
	UpdatedAt     clock.WallTime  `gorm:"column:updated_at;autoUpdateTime:false"`
}

func (PaymentOrder) TableName() string { return "wm_payment_order" }

type RefundOrder struct {
	ID            int64           `gorm:"primaryKey;autoIncrement"`
	OrderID       int64           `gorm:"column:order_id;not null;index"`
	OrderNumber   string          `gorm:"column:order_number;size:40;not null"`
	UserID        int64           `gorm:"column:user_id;not null;index"`
	OutTradeNo    string          `gorm:"column:out_trade_no;size:64"`
	TransactionID *string         `gorm:"column:transaction_id;size:64"`
	OutRefundNo   string          `gorm:"column:out_refund_no;size:64;uniqueIndex;not null"`
	WxRefundID    *string         `gorm:"column:wx_refund_id;size:64"`
	Channel       string          `gorm:"column:channel;size:32;not null"`
	Status        string          `gorm:"column:status;size:32;not null;index"`
	RefundAmount  money.Money     `gorm:"column:refund_amount;type:decimal(10,2);not null"`
	HandlingFee   money.Money     `gorm:"column:handling_fee;type:decimal(10,2);not null"`
	Reason        string          `gorm:"column:reason;size:255"`
	Mock          bool            `gorm:"column:mock;not null;default:false"`
	NotifyRaw     *string         `gorm:"column:notify_raw;size:2000"`
	RefundedAt    *clock.WallTime `gorm:"column:refunded_at;autoCreateTime:false"`
	CreatedAt     clock.WallTime  `gorm:"column:created_at;autoCreateTime:false"`
	UpdatedAt     clock.WallTime  `gorm:"column:updated_at;autoUpdateTime:false"`
}

func (RefundOrder) TableName() string { return "wm_refund_order" }

type WalletLedger struct {
	ID               int64          `gorm:"primaryKey;autoIncrement"`
	VeterinarianID   int64          `gorm:"column:veterinarian_id;not null;index"`
	Type             string         `gorm:"column:type;size:32;not null;index"`
	Amount           money.Money    `gorm:"column:amount;type:decimal(12,2);not null"`
	PendingAfter     money.Money    `gorm:"column:pending_after;type:decimal(12,2);not null"`
	AvailableAfter   money.Money    `gorm:"column:available_after;type:decimal(12,2);not null"`
	RelatedType      string         `gorm:"column:related_type;size:32"`
	RelatedID        string         `gorm:"column:related_id;size:64"`
	Remark           string         `gorm:"column:remark;size:255"`
	CreatedAt        clock.WallTime `gorm:"column:created_at;autoCreateTime:false"`
}

func (WalletLedger) TableName() string { return "wm_wallet_ledger" }

// AISession 宠物智能问诊与营养咨询会话（含状态机持久化快照）
type AISession struct {
	ID               int64          `gorm:"primaryKey;autoIncrement"`
	SessionNo        string         `gorm:"column:session_no;size:40;uniqueIndex;not null"`
	OwnerID          int64          `gorm:"column:owner_id;not null;index"`
	Owner            User           `gorm:"foreignKey:OwnerID"`
	PetID            *int64         `gorm:"column:pet_id;index"`
	Pet              *Pet           `gorm:"foreignKey:PetID"`
	Mode             string         `gorm:"size:32;not null;default:'AUTO';index"`
	Stage            string         `gorm:"size:32;not null;default:'INIT'"`
	Status           string         `gorm:"size:32;not null;default:'ACTIVE';index"`
	RiskLevel        string         `gorm:"column:risk_level;size:32;not null;default:'LOW';index"`
	EmergencyFlag    bool           `gorm:"column:emergency_flag;not null;default:false"`
	EmergencyCode    *string        `gorm:"column:emergency_code;size:64"`
	EmergencySummary *string        `gorm:"column:emergency_summary;size:1000"`
	Title            string         `gorm:"size:120;not null"`
	StateJSON        string         `gorm:"column:state_json;type:text;not null"`
	LinkedOrderID    *int64         `gorm:"column:linked_order_id;index"`
	TurnCount        int            `gorm:"column:turn_count;not null;default:0"`
	LastActiveAt     clock.WallTime `gorm:"column:last_active_at;autoCreateTime:false"`
	CreatedAt        clock.WallTime `gorm:"column:created_at;autoCreateTime:false"`
	UpdatedAt        clock.WallTime `gorm:"column:updated_at;autoUpdateTime:false"`
}

func (AISession) TableName() string { return "wm_ai_session" }

// AIMessage 宠物智能问诊与营养咨询消息记录
type AIMessage struct {
	ID           int64          `gorm:"primaryKey;autoIncrement"`
	SessionID    int64          `gorm:"column:session_id;not null;index"`
	Role         string         `gorm:"size:20;not null"`
	Content      string         `gorm:"type:text;not null"`
	Mode         string         `gorm:"size:32;not null"`
	Stage        string         `gorm:"size:32;not null"`
	RiskLevel    string         `gorm:"column:risk_level;size:32;not null;default:'LOW'"`
	GuardrailHit bool           `gorm:"column:guardrail_hit;not null;default:false"`
	Provider     string         `gorm:"size:32"`
	Model        string         `gorm:"size:64"`
	MetadataJSON *string        `gorm:"column:metadata_json;type:text"`
	CreatedAt    clock.WallTime `gorm:"column:created_at;autoCreateTime:false"`
}

func (AIMessage) TableName() string { return "wm_ai_message" }

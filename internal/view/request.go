package view

import "wangmiao/pet-backend/internal/money"

type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Capcha   string `json:"capcha"`
}

type WxLoginRequest struct {
	Code string `json:"code"`
}

type UpdateProfileRequest struct {
	Nickname         *string `json:"nickname"`
	Phone            *string `json:"phone"`
	RealName         *string `json:"realName"`
	EmergencyContact *string `json:"emergencyContact"`
}

type UpdatePasswordRequest struct {
	OldPassword string `json:"oldPassword"`
	NewPassword string `json:"newPassword"`
}

type VaccineRequest struct {
	Name string `json:"name"`
	Date string `json:"date"`
}

type PetRequest struct {
	Name           string           `json:"name"`
	Gender         string           `json:"gender"`
	Category       string           `json:"category"`
	Breed          string           `json:"breed"`
	Birthday       *string          `json:"birthday"`
	WeightKg       *money.Money     `json:"weightKg"`
	Sterilized     *bool            `json:"sterilized"`
	AvatarURL      *string          `json:"avatarUrl"`
	ChipNumber     *string          `json:"chipNumber"`
	MedicalHistory *string          `json:"medicalHistory"`
	Allergies      *string          `json:"allergies"`
	Vaccines       []VaccineRequest `json:"vaccines"`
}

type CreateConsultationRequest struct {
	PetID              int64    `json:"petId"`
	Type               string   `json:"type"`
	CouponID           *int64   `json:"couponId"`
	SymptomTags        []string `json:"symptomTags"`
	SymptomDescription string   `json:"symptomDescription"`
	SymptomDuration    *string  `json:"symptomDuration"`
	Medication         *string  `json:"medication"`
	ClinicExamination  *string  `json:"clinicExamination"`
	MediaURLs          []string `json:"mediaUrls"`
}

type PayOrderRequest struct {
	OrderID     int64  `json:"orderId"`
	Channel     string `json:"channel"`
	Code        string `json:"code"`
	ConfirmMock bool   `json:"confirmMock"`
}

type SyncPaymentRequest struct {
	ConfirmMock bool `json:"confirmMock"`
}

type CancelOrderRequest struct {
	Reason *string `json:"reason"`
}

type CompleteRequest struct {
	Diagnosis        string  `json:"diagnosis"`
	MedicationAdvice *string `json:"medicationAdvice"`
}

type ReviewRequest struct {
	Rating  int     `json:"rating"`
	Comment *string `json:"comment"`
}

type ComplaintRequest struct {
	Content string `json:"content"`
}

type MessageRequest struct {
	Type        string  `json:"type"`
	Content     *string `json:"content"`
	MediaURL    *string `json:"mediaUrl"`
	ClientMsgID *string `json:"clientMsgId"`
}

type MarkReadRequest struct {
	LastMessageID *int64 `json:"lastMessageId"`
}

type QualificationRequest struct {
	CertificateNumber string `json:"certificateNumber"`
	CertificateURL    string `json:"certificateUrl"`
	Specializations   string `json:"specializations"`
}

type StatusRequest struct {
	Availability string `json:"availability"`
}

type WithdrawalRequest struct {
	Amount      money.Money `json:"amount"`
	BankAccount string      `json:"bankAccount"`
}

type ReviewQualificationRequest struct {
	Status string  `json:"status"`
	Remark *string `json:"remark"`
}

type WithdrawalReviewRequest struct {
	Approved bool    `json:"approved"`
	Remark   *string `json:"remark"`
}

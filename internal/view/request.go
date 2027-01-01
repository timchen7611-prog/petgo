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

// ==================== AI 智能问诊与营养咨询 ====================

type CreateAISessionRequest struct {
	PetID          *int64  `json:"petId"`
	Mode           string  `json:"mode"` // AUTO | MEDICAL | NUTRITION
	InitialMessage *string `json:"initialMessage"`
}

type SendAIMessageRequest struct {
	Content string `json:"content"`
}

type UpdateAIStateRequest struct {
	PetID               *int64   `json:"petId"`
	Mode                *string  `json:"mode"`
	Species             *string  `json:"species"`
	Breed               *string  `json:"breed"`
	Age                 *string  `json:"age"`
	AgeMonths           *int     `json:"ageMonths"`
	WeightKg            *float64 `json:"weightKg"`
	Neutered            *bool    `json:"neutered"`
	Gender              *string  `json:"gender"`
	Allergies           *string  `json:"allergies"`
	MedicalHistory      *string  `json:"medicalHistory"`
	ChiefComplaint      *string  `json:"chiefComplaint"`
	SymptomTags         []string `json:"symptomTags"`
	Duration            *string  `json:"duration"`
	MentalState         *string  `json:"mentalState"`
	Appetite            *string  `json:"appetite"`
	WaterIntake         *string  `json:"waterIntake"`
	Excretion           *string  `json:"excretion"`
	VaccineDeworm       *string  `json:"vaccineDeworm"`
	PastHistory         *string  `json:"pastHistory"`
	SuspectedIngestion  *string  `json:"suspectedIngestion"`
	NutritionGoal       *string  `json:"nutritionGoal"`
	CurrentDiet         *string  `json:"currentDiet"`
	ActivityLevel       *string  `json:"activityLevel"`
	BodyCondition       *string  `json:"bodyCondition"`
	DietaryRestrictions *string  `json:"dietaryRestrictions"`
}

type AIHandoffRequest struct {
	PetID       *int64  `json:"petId"`
	Type        *string `json:"type"` // NORMAL | URGENT，缺省由后端按风险等级自动推荐
	CouponID    *int64  `json:"couponId"`
	ExtraNote   *string `json:"extraNote"`
	CreateOrder bool    `json:"createOrder"` // true=直接创建人工问诊订单，false=仅返回预填摘要
}

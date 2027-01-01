package ai

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"gorm.io/gorm"

	"wangmiao/pet-backend/internal/auth"
	"wangmiao/pet-backend/internal/biz"
	"wangmiao/pet-backend/internal/clock"
	"wangmiao/pet-backend/internal/config"
	"wangmiao/pet-backend/internal/consultation"
	"wangmiao/pet-backend/internal/content"
	"wangmiao/pet-backend/internal/domain"
	"wangmiao/pet-backend/internal/textutil"
	"wangmiao/pet-backend/internal/view"
)

// Service 宠物智能问诊与营养咨询核心编排服务
type Service struct {
	DB              *gorm.DB
	Store           SessionStore
	LLM             LLMClient
	Consult         *consultation.Service
	MaxHistoryTurns int
}

// New 创建 AI 服务实例（默认使用 DBSessionStore 与按环境变量自动装配的多模型 LLMClient）
func New(db *gorm.DB, cfg config.Config, consult *consultation.Service) *Service {
	maxTurns := cfg.AIMaxHistoryTurns
	if maxTurns <= 0 {
		maxTurns = 12
	}
	return &Service{
		DB:              db,
		Store:           NewDBSessionStore(db),
		LLM:             NewLLMClient(cfg),
		Consult:         consult,
		MaxHistoryTurns: maxTurns,
	}
}

// ==================== 响应视图结构 ====================

type SessionView struct {
	ID               int64           `json:"id"`
	SessionNo        string          `json:"sessionNo"`
	PetID            *int64          `json:"petId,omitempty"`
	PetName          string          `json:"petName,omitempty"`
	Mode             string          `json:"mode"`
	Stage            string          `json:"stage"`
	Status           string          `json:"status"`
	RiskLevel        string          `json:"riskLevel"`
	EmergencyFlag    bool            `json:"emergencyFlag"`
	EmergencyCode    *string         `json:"emergencyCode,omitempty"`
	EmergencySummary *string         `json:"emergencySummary,omitempty"`
	Title            string          `json:"title"`
	CompletionRate   int             `json:"completionRate"`
	LinkedOrderID    *int64          `json:"linkedOrderId,omitempty"`
	TurnCount        int             `json:"turnCount"`
	State            SessionState    `json:"state"`
	QuickReplies     []string        `json:"quickReplies"`
	LastActiveAt     clock.WallTime  `json:"lastActiveAt"`
	CreatedAt        clock.WallTime  `json:"createdAt"`
	UpdatedAt        clock.WallTime  `json:"updatedAt"`
}

type MessageView struct {
	ID           int64          `json:"id"`
	SessionID    int64          `json:"sessionId"`
	Role         string         `json:"role"`
	Content      string         `json:"content"`
	Mode         string         `json:"mode"`
	Stage        string         `json:"stage"`
	RiskLevel    string         `json:"riskLevel"`
	GuardrailHit bool           `json:"guardrailHit"`
	Provider     string         `json:"provider,omitempty"`
	Model        string         `json:"model,omitempty"`
	Meta         *MessageMeta   `json:"meta,omitempty"`
	CreatedAt    clock.WallTime `json:"createdAt"`
}

type SessionDetailView struct {
	Session  SessionView   `json:"session"`
	Messages []MessageView `json:"messages"`
}

type CreateSessionResult struct {
	Session    SessionView   `json:"session"`
	FirstReply *ChatTurnView `json:"firstReply,omitempty"`
}

type ChatTurnView struct {
	Session          SessionView     `json:"session"`
	UserMessage      MessageView     `json:"userMessage"`
	AssistantMessage MessageView     `json:"assistantMessage"`
	GuardrailHit     bool            `json:"guardrailHit"`
	ModeSwitched     bool            `json:"modeSwitched"`
	ModeSwitchReason string          `json:"modeSwitchReason,omitempty"`
	ExtractedSlots   []string        `json:"extractedSlots"`
	MissingSlots     []MissingSlot   `json:"missingSlots"`
	QuickReplies     []string        `json:"quickReplies"`
	Emergency        *EmergencyAlert `json:"emergency,omitempty"`
	Triage           *MedicalTriage  `json:"triage,omitempty"`
	NutritionPlan    *NutritionPlan  `json:"nutritionPlan,omitempty"`
	SuggestHandoff   bool            `json:"suggestHandoff"`
	RecommendedOrder string          `json:"recommendedOrderType,omitempty"`
}

type HandoffPrefillView struct {
	PetID              *int64   `json:"petId,omitempty"`
	Type               string   `json:"type"` // NORMAL | URGENT
	SymptomTags        []string `json:"symptomTags"`
	SymptomDescription string   `json:"symptomDescription"`
	SymptomDuration    string   `json:"symptomDuration,omitempty"`
	RiskLevel          string   `json:"riskLevel"`
	EmergencyFlag      bool     `json:"emergencyFlag"`
}

type HandoffResultView struct {
	SessionID int64              `json:"sessionId"`
	Prefill   HandoffPrefillView `json:"prefill"`
	Order     *view.OrderView    `json:"order,omitempty"`
}

// ==================== 核心业务方法 ====================

// CreateSession 创建 AI 问诊/营养咨询会话；传入 petId 时自动读取宠物档案预填槽位
func (s *Service) CreateSession(ctx context.Context, p auth.Principal, req view.CreateAISessionRequest) (CreateSessionResult, error) {
	mode := normalizeModeParam(req.Mode)
	state := NewInitialState(mode)

	var petID *int64
	title := "智能宠物健康咨询"
	if mode == domain.AIModeMedical {
		title = "宠物智能问诊"
	} else if mode == domain.AIModeNutrition {
		title = "宠物营养与喂养咨询"
	}

	if req.PetID != nil && *req.PetID > 0 {
		var pet domain.Pet
		err := s.DB.WithContext(ctx).Preload("Vaccines").Where("id = ? AND owner_id = ?", *req.PetID, p.UserID).First(&pet).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return CreateSessionResult{}, biz.New(404, "宠物档案不存在")
		}
		if err != nil {
			return CreateSessionResult{}, err
		}
		PrefillFromPet(&state, pet)
		id := pet.ID
		petID = &id
		title = fmt.Sprintf("%s · %s", pet.Name, title)
	}

	EvaluateState(&state)
	stateRaw, err := json.Marshal(&state)
	if err != nil {
		return CreateSessionResult{}, err
	}

	now := clock.At(clock.Now())
	session := domain.AISession{
		SessionNo:    generateSessionNo(now.T),
		OwnerID:      p.UserID,
		PetID:        petID,
		Mode:         state.Mode,
		Stage:        state.Stage,
		Status:       domain.AISessionActive,
		RiskLevel:    state.RiskLevel,
		Title:        truncateRunes(title, 100),
		StateJSON:    string(stateRaw),
		LastActiveAt: now,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.DB.WithContext(ctx).Omit("Owner", "Pet").Create(&session).Error; err != nil {
		return CreateSessionResult{}, err
	}

	result := CreateSessionResult{
		Session: toSessionView(session, state),
	}

	if req.InitialMessage != nil && strings.TrimSpace(*req.InitialMessage) != "" {
		turn, err := s.SendMessage(ctx, p, session.ID, view.SendAIMessageRequest{Content: *req.InitialMessage})
		if err != nil {
			return CreateSessionResult{}, err
		}
		result.Session = turn.Session
		result.FirstReply = &turn
	}
	return result, nil
}

// ListSessions 查询当前用户的 AI 会话列表
func (s *Service) ListSessions(p auth.Principal, mode, riskLevel string) ([]SessionView, error) {
	query := s.DB.Where("owner_id = ?", p.UserID)
	if mode != "" {
		query = query.Where("mode = ?", mode)
	}
	if riskLevel != "" {
		query = query.Where("risk_level = ?", riskLevel)
	}
	var rows []domain.AISession
	if err := query.Order("last_active_at desc, id desc").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]SessionView, 0, len(rows))
	for _, row := range rows {
		state := decodeSessionState(row)
		out = append(out, toSessionView(row, state))
	}
	return out, nil
}

// GetSession 获取会话详情、当前状态机与历史消息
func (s *Service) GetSession(p auth.Principal, sessionID int64) (SessionDetailView, error) {
	session, err := s.requireOwnedSession(p.UserID, sessionID)
	if err != nil {
		return SessionDetailView{}, err
	}
	state := decodeSessionState(session)
	var msgs []domain.AIMessage
	if err := s.DB.Where("session_id = ?", session.ID).Order("id asc").Find(&msgs).Error; err != nil {
		return SessionDetailView{}, err
	}
	items := make([]MessageView, 0, len(msgs))
	for _, m := range msgs {
		items = append(items, toMessageView(m))
	}
	return SessionDetailView{
		Session:  toSessionView(session, state),
		Messages: items,
	}, nil
}

// UpdateState 允许前端通过结构化表单/气泡选项直接补充槽位、绑定宠物档案或切换模式
func (s *Service) UpdateState(ctx context.Context, p auth.Principal, sessionID int64, req view.UpdateAIStateRequest) (SessionView, error) {
	session, err := s.requireOwnedSession(p.UserID, sessionID)
	if err != nil {
		return SessionView{}, err
	}
	if session.Status == domain.AISessionClosed {
		return SessionView{}, biz.New(409, "该 AI 会话已关闭")
	}

	statePtr, err := s.Store.GetState(ctx, session.ID)
	if err != nil {
		return SessionView{}, err
	}
	state := *statePtr

	// 支持在会话中途绑定宠物档案并自动预填
	if req.PetID != nil && *req.PetID > 0 {
		var pet domain.Pet
		findErr := s.DB.WithContext(ctx).Preload("Vaccines").Where("id = ? AND owner_id = ?", *req.PetID, p.UserID).First(&pet).Error
		if errors.Is(findErr, gorm.ErrRecordNotFound) {
			return SessionView{}, biz.New(404, "宠物档案不存在")
		}
		if findErr != nil {
			return SessionView{}, findErr
		}
		PrefillFromPet(&state, pet)
		pid := pet.ID
		session.PetID = &pid
	}

	patch := SlotPatch{
		Mode:                req.Mode,
		Species:             req.Species,
		Breed:               req.Breed,
		Age:                 req.Age,
		AgeMonths:           req.AgeMonths,
		WeightKg:            req.WeightKg,
		Neutered:            req.Neutered,
		Gender:              req.Gender,
		Allergies:           req.Allergies,
		MedicalHistory:      req.MedicalHistory,
		ChiefComplaint:      req.ChiefComplaint,
		SymptomTags:         req.SymptomTags,
		Duration:            req.Duration,
		MentalState:         req.MentalState,
		Appetite:            req.Appetite,
		WaterIntake:         req.WaterIntake,
		Excretion:           req.Excretion,
		VaccineDeworm:       req.VaccineDeworm,
		PastHistory:         req.PastHistory,
		SuspectedIngestion:  req.SuspectedIngestion,
		NutritionGoal:       req.NutritionGoal,
		CurrentDiet:         req.CurrentDiet,
		ActivityLevel:       req.ActivityLevel,
		BodyCondition:       req.BodyCondition,
		DietaryRestrictions: req.DietaryRestrictions,
	}
	ApplySlotPatch(&state, patch)
	EvaluateState(&state)

	if err := s.Store.SaveState(ctx, session.ID, &state); err != nil {
		return SessionView{}, err
	}
	if req.PetID != nil && *req.PetID > 0 {
		_ = s.DB.WithContext(ctx).Model(&domain.AISession{}).Where("id = ?", session.ID).Update("pet_id", session.PetID).Error
	}
	updatedSession, err := s.requireOwnedSession(p.UserID, session.ID)
	if err != nil {
		return SessionView{}, err
	}
	return toSessionView(updatedSession, state), nil
}

// SendMessage 同步对话入口：执行前置急症拦截 -> 意图识别 -> 槽位抽取 -> 状态机推进 -> LLM/兜底回复 -> 后置安全校验
func (s *Service) SendMessage(ctx context.Context, p auth.Principal, sessionID int64, req view.SendAIMessageRequest) (ChatTurnView, error) {
	return s.processMessage(ctx, p, sessionID, req, nil)
}

// SendMessageStream SSE 流式对话入口：急症拦截时毫秒级推送 emergency+done；正常问答流式推送 meta -> delta -> done
func (s *Service) SendMessageStream(ctx context.Context, p auth.Principal, sessionID int64, req view.SendAIMessageRequest, emit func(event string, data any) error) (ChatTurnView, error) {
	return s.processMessage(ctx, p, sessionID, req, emit)
}

func (s *Service) processMessage(
	ctx context.Context,
	p auth.Principal,
	sessionID int64,
	req view.SendAIMessageRequest,
	emit func(event string, data any) error,
) (ChatTurnView, error) {
	rawText := strings.TrimSpace(req.Content)
	if rawText == "" {
		return ChatTurnView{}, biz.New(400, "提问内容不能为空")
	}
	if textutil.RuneLen(rawText) > 2000 {
		return ChatTurnView{}, biz.New(400, "单次输入不能超过 2000 字")
	}
	sanitizedPtr, err := content.Sanitize(&rawText)
	if err != nil {
		return ChatTurnView{}, err
	}
	userText := *sanitizedPtr

	session, err := s.requireOwnedSession(p.UserID, sessionID)
	if err != nil {
		return ChatTurnView{}, err
	}
	if session.Status == domain.AISessionClosed {
		return ChatTurnView{}, biz.New(409, "该 AI 会话已关闭，请新建会话")
	}

	statePtr, err := s.Store.GetState(ctx, session.ID)
	if err != nil {
		return ChatTurnView{}, err
	}
	state := *statePtr

	now := clock.At(clock.Now())
	userMsg := domain.AIMessage{
		SessionID: session.ID,
		Role:      domain.AIMsgRoleUser,
		Content:   userText,
		Mode:      state.Mode,
		Stage:     state.Stage,
		RiskLevel: state.RiskLevel,
		CreatedAt: now,
	}
	if err := s.DB.WithContext(ctx).Create(&userMsg).Error; err != nil {
		return ChatTurnView{}, err
	}

	// ==================== 第一道防线：宠物急危重症前置安全拦截（毫秒级短路，跳过大模型） ====================
	if alert := CheckPreGuardrail(userText, &state); alert != nil {
		state.Mode = domain.AIModeMedical
		state.EmergencyFlag = true
		state.Emergency = alert
		state.RiskLevel = domain.AIRiskCritical
		state.Stage = domain.AIStageEmergencyStop
		if state.Medical.ChiefComplaint == "" {
			state.Medical.ChiefComplaint = truncateRunes(userText, 180)
		}
		state.Medical.SymptomTags = appendUniqueStrings(state.Medical.SymptomTags, alert.MatchedRule)
		state.Triage = BuildMedicalTriage(&state)
		EvaluateState(&state)

		emergencyReply := FormatEmergencyMessage(alert)
		quickReplies := QuickRepliesForState(&state)
		meta := MessageMeta{
			GuardrailHit:     true,
			ExtractedSlots:   []string{"emergency." + alert.Code},
			MissingSlots:     []MissingSlot{},
			QuickReplies:     quickReplies,
			Emergency:        alert,
			Triage:           state.Triage,
			SuggestHandoff:   true,
			RecommendedOrder: domain.ConsultUrgent,
		}
		meta.Normalize()

		assistantMsg, updatedSession, err := s.persistAssistantTurn(ctx, session, &state, emergencyReply, "guardrail", alert.Code, true, meta)
		if err != nil {
			return ChatTurnView{}, err
		}

		// 写入平台审计日志便于急症案例追踪
		s.recordEmergencyAudit(p.UserID, session.ID, alert)

		turn := buildChatTurnView(updatedSession, state, userMsg, assistantMsg, meta)
		if emit != nil {
			_ = emit("emergency", alert)
			_ = emit("delta", map[string]string{"text": emergencyReply})
			_ = emit("done", turn)
		}
		return turn, nil
	}

	// ==================== 第二道流程：双模式意图分流 ====================
	nextMode, modeSwitched, switchReason := DetectIntent(userText, state.Mode)
	if nextMode != "" {
		state.Mode = nextMode
	}

	// ==================== 第三道流程：结构化槽位抽取与合并 ====================
	extracted := ExtractSlotsFromText(userText, &state)
	EvaluateState(&state)

	// 若配置了真实大模型且仍有缺失槽位，额外执行一次轻量级 JSON 槽位补抽（失败不影响主流程）
	if !s.LLM.IsMock() && len(state.MissingSlots) > 0 && state.Mode != domain.AIModeAuto {
		extractCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		rawJSON, extractErr := s.LLM.Chat(extractCtx, BuildExtractionMessages(&state, userText), ChatOptions{
			Temperature: 0.0,
			MaxTokens:   400,
			JSONMode:    true,
		})
		cancel()
		if extractErr == nil {
			if patch, ok := ParseSlotPatchJSON(rawJSON); ok {
				more := ApplySlotPatch(&state, patch)
				extracted = appendUniqueStrings(extracted, more...)
				EvaluateState(&state)
			}
		}
	}

	// 当核心槽位齐备且处于问诊模式，构建结构化分诊对象
	if state.Mode == domain.AIModeMedical && (state.Stage == domain.AIStageReadyForAdvice || state.Stage == domain.AIStageFollowUp) {
		state.Triage = BuildMedicalTriage(&state)
	}

	if emit != nil {
		_ = emit("meta", map[string]any{
			"sessionId":        session.ID,
			"mode":             state.Mode,
			"stage":            state.Stage,
			"riskLevel":        state.RiskLevel,
			"completionRate":   state.CompletionRate,
			"modeSwitched":     modeSwitched,
			"modeSwitchReason": switchReason,
			"extractedSlots":   extracted,
			"missingSlots":     state.MissingSlots,
			"nutritionPlan":    state.NutritionPlan,
			"triage":           state.Triage,
		})
	}

	// ==================== 第四道流程：受控回复生成（槽位未满严禁给结论） ====================
	var replyText string
	providerName := s.LLM.Provider()
	modelName := s.LLM.Model()

	if s.LLM.IsMock() {
		replyText = BuildDeterministicReply(&state, userText)
		if emit != nil {
			if err := streamTextInChunks(replyText, 48, func(piece string) error {
				return emit("delta", map[string]string{"text": piece})
			}); err != nil {
				return ChatTurnView{}, err
			}
		}
	} else {
		llmMessages := s.buildLLMMessages(ctx, session.ID, &state)
		opts := ChatOptions{Temperature: 0.3, MaxTokens: 1200}
		if emit != nil {
			streamed, callErr := s.LLM.ChatStream(ctx, llmMessages, opts, func(piece string) error {
				return emit("delta", map[string]string{"text": piece})
			})
			if callErr != nil || strings.TrimSpace(streamed) == "" {
				log.Printf("AI 流式调用失败，降级到本地确定性引擎: %v", callErr)
				providerName = "fallback"
				modelName = "petgo-rule-engine-v1"
				replyText = BuildDeterministicReply(&state, userText)
				_ = emit("delta", map[string]string{"text": replyText})
			} else {
				replyText = streamed
			}
		} else {
			generated, callErr := s.LLM.Chat(ctx, llmMessages, opts)
			if callErr != nil || strings.TrimSpace(generated) == "" {
				log.Printf("AI 同步调用失败，降级到本地确定性引擎: %v", callErr)
				providerName = "fallback"
				modelName = "petgo-rule-engine-v1"
				replyText = BuildDeterministicReply(&state, userText)
			} else {
				replyText = generated
			}
		}
	}

	// ==================== 第五道防线：后置安全护栏（拦截危险人用药推荐 + 合规免责声明） ====================
	finalReply, outputSanitized := SanitizeLLMOutput(state.Mode, replyText)

	// 槽位齐备并输出首轮完整建议后，推进至随访阶段
	if state.Stage == domain.AIStageReadyForAdvice {
		state.AdviceGiven = true
		state.Stage = domain.AIStageFollowUp
	}

	suggestHandoff := false
	recommendedOrder := ""
	if state.Mode == domain.AIModeMedical && state.Triage != nil {
		suggestHandoff = state.Triage.SuggestHumanConsult
		recommendedOrder = state.Triage.RecommendedOrderType
	} else if state.EmergencyFlag {
		suggestHandoff = true
		recommendedOrder = domain.ConsultUrgent
	}

	meta := MessageMeta{
		GuardrailHit:     false,
		OutputSanitized:  outputSanitized,
		ModeSwitched:     modeSwitched,
		ModeSwitchReason: switchReason,
		ExtractedSlots:   extracted,
		MissingSlots:     state.MissingSlots,
		QuickReplies:     QuickRepliesForState(&state),
		Emergency:        state.Emergency,
		Triage:           state.Triage,
		NutritionPlan:    state.NutritionPlan,
		SuggestHandoff:   suggestHandoff,
		RecommendedOrder: recommendedOrder,
	}
	meta.Normalize()

	assistantMsg, updatedSession, err := s.persistAssistantTurn(ctx, session, &state, finalReply, providerName, modelName, false, meta)
	if err != nil {
		return ChatTurnView{}, err
	}

	turn := buildChatTurnView(updatedSession, state, userMsg, assistantMsg, meta)
	if emit != nil {
		_ = emit("done", turn)
	}
	return turn, nil
}

// HandoffToConsultation 一键转人工问诊：根据 AI 已采集的结构化病历预填问诊参数，支持直接创建 ConsultationOrder
func (s *Service) HandoffToConsultation(ctx context.Context, p auth.Principal, sessionID int64, req view.AIHandoffRequest) (HandoffResultView, error) {
	session, err := s.requireOwnedSession(p.UserID, sessionID)
	if err != nil {
		return HandoffResultView{}, err
	}
	statePtr, err := s.Store.GetState(ctx, session.ID)
	if err != nil {
		return HandoffResultView{}, err
	}
	state := *statePtr

	orderType := domain.ConsultNormal
	if state.EmergencyFlag || state.RiskLevel == domain.AIRiskCritical || state.RiskLevel == domain.AIRiskHigh {
		orderType = domain.ConsultUrgent
	}
	if req.Type != nil {
		t := strings.ToUpper(strings.TrimSpace(*req.Type))
		if t == domain.ConsultNormal || t == domain.ConsultUrgent {
			orderType = t
		}
	}

	tags := append([]string(nil), state.Medical.SymptomTags...)
	if len(tags) == 0 {
		if state.Emergency != nil {
			tags = []string{state.Emergency.Title}
		} else if state.Mode == domain.AIModeNutrition {
			tags = []string{"营养与喂养咨询"}
		} else {
			tags = []string{"AI预问诊转人工"}
		}
	}
	if len(tags) > 5 {
		tags = tags[:5]
	}

	desc := buildHandoffDescription(&state, req.ExtraNote)
	petID := session.PetID
	if req.PetID != nil && *req.PetID > 0 {
		id := *req.PetID
		petID = &id
	}

	prefill := HandoffPrefillView{
		PetID:              petID,
		Type:               orderType,
		SymptomTags:        tags,
		SymptomDescription: desc,
		SymptomDuration:    state.Medical.Duration,
		RiskLevel:          state.RiskLevel,
		EmergencyFlag:      state.EmergencyFlag,
	}

	result := HandoffResultView{
		SessionID: session.ID,
		Prefill:   prefill,
	}

	if req.CreateOrder {
		if s.Consult == nil {
			return HandoffResultView{}, biz.New(500, "人工问诊服务未初始化")
		}
		if petID == nil || *petID <= 0 {
			return HandoffResultView{}, biz.New(400, "直接创建人工问诊订单需要先选择或绑定宠物档案 petId")
		}
		var durPtr *string
		if strings.TrimSpace(prefill.SymptomDuration) != "" {
			d := prefill.SymptomDuration
			durPtr = &d
		}
		order, createErr := s.Consult.Create(p, view.CreateConsultationRequest{
			PetID:              *petID,
			Type:               orderType,
			CouponID:           req.CouponID,
			SymptomTags:        tags,
			SymptomDescription: desc,
			SymptomDuration:    durPtr,
			MediaURLs:          []string{},
		})
		if createErr != nil {
			return HandoffResultView{}, createErr
		}
		oid := order.ID
		_ = s.DB.WithContext(ctx).Model(&domain.AISession{}).
			Where("id = ?", session.ID).
			Updates(map[string]any{
				"linked_order_id": oid,
				"pet_id":          *petID,
				"updated_at":      clock.At(clock.Now()),
			}).Error
		result.Order = &order
	}

	return result, nil
}

// CloseSession 关闭/归档 AI 会话
func (s *Service) CloseSession(ctx context.Context, p auth.Principal, sessionID int64) error {
	session, err := s.requireOwnedSession(p.UserID, sessionID)
	if err != nil {
		return err
	}
	return s.Store.DeleteState(ctx, session.ID)
}

// ==================== 内部辅助方法 ====================

func (s *Service) requireOwnedSession(ownerID, sessionID int64) (domain.AISession, error) {
	var session domain.AISession
	err := s.DB.Where("id = ? AND owner_id = ?", sessionID, ownerID).First(&session).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.AISession{}, biz.New(404, "AI 会话不存在")
	}
	return session, err
}

func (s *Service) buildLLMMessages(ctx context.Context, sessionID int64, state *SessionState) []LLMMessage {
	msgs := []LLMMessage{
		{Role: "system", Content: BuildSystemPrompt(state)},
	}
	limit := s.MaxHistoryTurns * 2
	if limit <= 0 {
		limit = 24
	}
	var history []domain.AIMessage
	_ = s.DB.WithContext(ctx).Where("session_id = ?", sessionID).Order("id desc").Limit(limit).Find(&history).Error
	// 反转回正序
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i]
		role := "user"
		if m.Role == domain.AIMsgRoleAssistant {
			role = "assistant"
		} else if m.Role == domain.AIMsgRoleSystem {
			continue
		}
		msgs = append(msgs, LLMMessage{Role: role, Content: m.Content})
	}
	return msgs
}

func (s *Service) persistAssistantTurn(
	ctx context.Context,
	session domain.AISession,
	state *SessionState,
	reply string,
	provider string,
	model string,
	guardrailHit bool,
	meta MessageMeta,
) (domain.AIMessage, domain.AISession, error) {
	now := clock.At(clock.Now())
	metaRaw, _ := json.Marshal(meta)
	metaStr := string(metaRaw)

	assistantMsg := domain.AIMessage{
		SessionID:    session.ID,
		Role:         domain.AIMsgRoleAssistant,
		Content:      reply,
		Mode:         state.Mode,
		Stage:        state.Stage,
		RiskLevel:    state.RiskLevel,
		GuardrailHit: guardrailHit,
		Provider:     provider,
		Model:        model,
		MetadataJSON: &metaStr,
		CreatedAt:    now,
	}
	if err := s.DB.WithContext(ctx).Create(&assistantMsg).Error; err != nil {
		return domain.AIMessage{}, domain.AISession{}, err
	}

	if err := s.Store.SaveState(ctx, session.ID, state); err != nil {
		return domain.AIMessage{}, domain.AISession{}, err
	}

	title := session.Title
	if session.TurnCount == 0 {
		if state.Emergency != nil {
			title = "【高危急症】" + truncateRunes(state.Emergency.Title, 40)
		} else if state.Medical.ChiefComplaint != "" {
			title = "问诊 · " + truncateRunes(state.Medical.ChiefComplaint, 32)
		} else if state.Mode == domain.AIModeNutrition {
			title = "营养 · " + GoalDisplayName(state.Nutrition.Goal)
		}
	}

	updates := map[string]any{
		"title":          truncateRunes(title, 100),
		"turn_count":     session.TurnCount + 1,
		"last_active_at": now,
		"updated_at":     now,
	}
	if err := s.DB.WithContext(ctx).Model(&domain.AISession{}).Where("id = ?", session.ID).Updates(updates).Error; err != nil {
		return domain.AIMessage{}, domain.AISession{}, err
	}

	var refreshed domain.AISession
	if err := s.DB.WithContext(ctx).First(&refreshed, session.ID).Error; err != nil {
		return domain.AIMessage{}, domain.AISession{}, err
	}
	return assistantMsg, refreshed, nil
}

func (s *Service) recordEmergencyAudit(userID, sessionID int64, alert *EmergencyAlert) {
	if alert == nil {
		return
	}
	detail := fmt.Sprintf("AI前置安全拦截触发: code=%s, rule=%s, title=%s", alert.Code, alert.MatchedRule, alert.Title)
	uid := userID
	_ = s.DB.Create(&domain.AuditLog{
		OperatorID: &uid,
		Action:     "AI_EMERGENCY_INTERCEPT",
		TargetType: "AI_SESSION",
		TargetID:   fmt.Sprintf("%d", sessionID),
		Detail:     &detail,
		CreatedAt:  clock.At(clock.Now()),
	}).Error
}

func buildHandoffDescription(state *SessionState, extraNote *string) string {
	var b strings.Builder
	b.WriteString("【AI 预问诊结构化病历摘要】\n")
	if state.EmergencyFlag && state.Emergency != nil {
		b.WriteString(fmt.Sprintf("高危急症拦截：%s（命中规则：%s）\n", state.Emergency.Title, state.Emergency.MatchedRule))
	}
	b.WriteString(formatStateSummary(state))
	if extraNote != nil && strings.TrimSpace(*extraNote) != "" {
		b.WriteString(fmt.Sprintf("- 宠主补充说明：%s\n", strings.TrimSpace(*extraNote)))
	}
	out := strings.TrimSpace(b.String())
	if textutil.RuneLen(out) > 1000 {
		out = truncateRunes(out, 980)
	}
	return out
}

func decodeSessionState(session domain.AISession) SessionState {
	state := NewInitialState(session.Mode)
	if session.StateJSON != "" {
		_ = json.Unmarshal([]byte(session.StateJSON), &state)
	}
	state.Normalize()
	return state
}

func toSessionView(session domain.AISession, state SessionState) SessionView {
	state.Normalize()
	return SessionView{
		ID:               session.ID,
		SessionNo:        session.SessionNo,
		PetID:            session.PetID,
		PetName:          state.Profile.PetName,
		Mode:             session.Mode,
		Stage:            session.Stage,
		Status:           session.Status,
		RiskLevel:        session.RiskLevel,
		EmergencyFlag:    session.EmergencyFlag,
		EmergencyCode:    session.EmergencyCode,
		EmergencySummary: session.EmergencySummary,
		Title:            session.Title,
		CompletionRate:   state.CompletionRate,
		LinkedOrderID:    session.LinkedOrderID,
		TurnCount:        session.TurnCount,
		State:            state,
		QuickReplies:     QuickRepliesForState(&state),
		LastActiveAt:     session.LastActiveAt,
		CreatedAt:        session.CreatedAt,
		UpdatedAt:        session.UpdatedAt,
	}
}

func toMessageView(msg domain.AIMessage) MessageView {
	var meta *MessageMeta
	if msg.MetadataJSON != nil && strings.TrimSpace(*msg.MetadataJSON) != "" {
		var parsed MessageMeta
		if err := json.Unmarshal([]byte(*msg.MetadataJSON), &parsed); err == nil {
			parsed.Normalize()
			meta = &parsed
		}
	}
	return MessageView{
		ID:           msg.ID,
		SessionID:    msg.SessionID,
		Role:         msg.Role,
		Content:      msg.Content,
		Mode:         msg.Mode,
		Stage:        msg.Stage,
		RiskLevel:    msg.RiskLevel,
		GuardrailHit: msg.GuardrailHit,
		Provider:     msg.Provider,
		Model:        msg.Model,
		Meta:         meta,
		CreatedAt:    msg.CreatedAt,
	}
}

func buildChatTurnView(session domain.AISession, state SessionState, userMsg, assistantMsg domain.AIMessage, meta MessageMeta) ChatTurnView {
	meta.Normalize()
	return ChatTurnView{
		Session:          toSessionView(session, state),
		UserMessage:      toMessageView(userMsg),
		AssistantMessage: toMessageView(assistantMsg),
		GuardrailHit:     meta.GuardrailHit,
		ModeSwitched:     meta.ModeSwitched,
		ModeSwitchReason: meta.ModeSwitchReason,
		ExtractedSlots:   meta.ExtractedSlots,
		MissingSlots:     meta.MissingSlots,
		QuickReplies:     meta.QuickReplies,
		Emergency:        meta.Emergency,
		Triage:           meta.Triage,
		NutritionPlan:    meta.NutritionPlan,
		SuggestHandoff:   meta.SuggestHandoff,
		RecommendedOrder: meta.RecommendedOrder,
	}
}

func normalizeModeParam(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case domain.AIModeMedical:
		return domain.AIModeMedical
	case domain.AIModeNutrition:
		return domain.AIModeNutrition
	default:
		return domain.AIModeAuto
	}
}

func generateSessionNo(now time.Time) string {
	buf := make([]byte, 3)
	_, _ = rand.Read(buf)
	return fmt.Sprintf("AI%s%02X%02X%02X", now.Format("20060102150405"), buf[0], buf[1], buf[2])
}

func streamTextInChunks(text string, chunkRunes int, emit func(piece string) error) error {
	runes := []rune(text)
	if len(runes) == 0 {
		return nil
	}
	if chunkRunes <= 0 {
		chunkRunes = 48
	}
	for i := 0; i < len(runes); i += chunkRunes {
		end := i + chunkRunes
		if end > len(runes) {
			end = len(runes)
		}
		if err := emit(string(runes[i:end])); err != nil {
			return err
		}
	}
	return nil
}

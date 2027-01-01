package ai

import (
	"context"
	"encoding/json"
	"errors"

	"gorm.io/gorm"

	"wangmiao/pet-backend/internal/clock"
	"wangmiao/pet-backend/internal/domain"
)

// SessionStore AI 会话结构化状态存储接口。
// 当前默认实现为基于 GORM 的 DBSessionStore（零外部依赖，兼容 SQLite/MySQL）；
// 后续生产高并发场景下可直接替换为 RedisSessionStore（带 TTL 与 DB 异步落盘）而无需改动业务编排层。
type SessionStore interface {
	GetState(ctx context.Context, sessionID int64) (*SessionState, error)
	SaveState(ctx context.Context, sessionID int64, state *SessionState) error
	DeleteState(ctx context.Context, sessionID int64) error
}

// DBSessionStore 基于现有关系型数据库 wm_ai_session.state_json 的持久化状态存储实现
type DBSessionStore struct {
	DB *gorm.DB
}

func NewDBSessionStore(db *gorm.DB) *DBSessionStore {
	return &DBSessionStore{DB: db}
}

func (s *DBSessionStore) GetState(ctx context.Context, sessionID int64) (*SessionState, error) {
	var row domain.AISession
	err := s.DB.WithContext(ctx).Select("id", "mode", "stage", "risk_level", "emergency_flag", "state_json").First(&row, sessionID).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, gorm.ErrRecordNotFound
		}
		return nil, err
	}
	state := NewInitialState(row.Mode)
	if row.StateJSON != "" {
		if err := json.Unmarshal([]byte(row.StateJSON), &state); err != nil {
			// 状态反序列化异常时回退到安全初始态
			state = NewInitialState(row.Mode)
		}
	}
	state.Normalize()
	return &state, nil
}

func (s *DBSessionStore) SaveState(ctx context.Context, sessionID int64, state *SessionState) error {
	if state == nil {
		return nil
	}
	state.Normalize()
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	updates := map[string]any{
		"mode":           state.Mode,
		"stage":          state.Stage,
		"risk_level":     state.RiskLevel,
		"emergency_flag": state.EmergencyFlag,
		"state_json":     string(raw),
		"updated_at":     clock.At(clock.Now()),
	}
	if state.Emergency != nil {
		updates["emergency_code"] = state.Emergency.Code
		updates["emergency_summary"] = state.Emergency.Title
	}
	return s.DB.WithContext(ctx).Model(&domain.AISession{}).Where("id = ?", sessionID).Updates(updates).Error
}

func (s *DBSessionStore) DeleteState(ctx context.Context, sessionID int64) error {
	return s.DB.WithContext(ctx).Model(&domain.AISession{}).
		Where("id = ?", sessionID).
		Updates(map[string]any{
			"status":     domain.AISessionClosed,
			"updated_at": clock.At(clock.Now()),
		}).Error
}

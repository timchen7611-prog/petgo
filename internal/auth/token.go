package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"wangmiao/pet-backend/internal/biz"
	"wangmiao/pet-backend/internal/domain"
)

const (
	TokenAccess  = "ACCESS"
	TokenRefresh = "REFRESH"
)

var jwtHeader = base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))

type Principal struct {
	UserID   int64
	Username string
	Role     string
}

const ContextKey = "principal"

type Claims struct {
	UserID    int64
	Username  string
	Role      string
	Type      string
	ExpiresAt time.Time
}

type Pair struct {
	AccessToken  string
	RefreshToken string
	ExpiresTime  int64
}

type Tokens struct {
	secret        []byte
	accessMinutes int
	refreshDays   int
}

func NewTokens(secret string, accessMinutes, refreshDays int) *Tokens {
	return &Tokens{secret: []byte(secret), accessMinutes: accessMinutes, refreshDays: refreshDays}
}

func (t *Tokens) Issue(user domain.User, role string) (Pair, error) {
	now := time.Now()
	accessExp := now.Add(time.Duration(t.accessMinutes) * time.Minute)
	refreshExp := now.Add(time.Duration(t.refreshDays) * 24 * time.Hour)
	access, err := t.create(user, role, TokenAccess, accessExp)
	if err != nil {
		return Pair{}, err
	}
	refresh, err := t.create(user, role, TokenRefresh, refreshExp)
	if err != nil {
		return Pair{}, err
	}
	return Pair{AccessToken: access, RefreshToken: refresh, ExpiresTime: accessExp.UnixMilli()}, nil
}

func (t *Tokens) Verify(token, expectedType string) (Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Claims{}, biz.New(401, "登录凭证无效")
	}
	expected := t.sign(parts[0] + "." + parts[1])
	supplied, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !hmac.Equal(expected, supplied) {
		return Claims{}, biz.New(401, "登录凭证无效")
	}
	body, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, biz.New(401, "登录凭证无效")
	}
	var payload struct {
		Sub  string `json:"sub"`
		UID  int64  `json:"uid"`
		Role string `json:"role"`
		Type string `json:"type"`
		Exp  int64  `json:"exp"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return Claims{}, biz.New(401, "登录凭证无效")
	}
	if payload.Type != expectedType {
		return Claims{}, biz.New(401, "登录凭证类型错误")
	}
	expires := time.Unix(payload.Exp, 0)
	if expires.Before(time.Now()) {
		return Claims{}, biz.New(401, "登录已过期，请重新登录")
	}
	role, ok := domain.ParseRole(payload.Role)
	if !ok {
		return Claims{}, biz.New(401, "登录凭证无效")
	}
	return Claims{
		UserID:    payload.UID,
		Username:  payload.Sub,
		Role:      role.ID,
		Type:      payload.Type,
		ExpiresAt: expires,
	}, nil
}

func (t *Tokens) create(user domain.User, role, tokenType string, expiry time.Time) (string, error) {
	payload := struct {
		Sub  string `json:"sub"`
		UID  int64  `json:"uid"`
		Role string `json:"role"`
		Type string `json:"type"`
		Iat  int64  `json:"iat"`
		Exp  int64  `json:"exp"`
		Jti  string `json:"jti"`
	}{
		Sub:  user.Username,
		UID:  user.ID,
		Role: role,
		Type: tokenType,
		Iat:  time.Now().Unix(),
		Exp:  expiry.Unix(),
		Jti:  newJTI(),
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("签发登录凭证: %w", err)
	}
	body := base64.RawURLEncoding.EncodeToString(raw)
	unsigned := jwtHeader + "." + body
	sig := base64.RawURLEncoding.EncodeToString(t.sign(unsigned))
	return unsigned + "." + sig, nil
}

func (t *Tokens) sign(value string) []byte {
	mac := hmac.New(sha256.New, t.secret)
	_, _ = mac.Write([]byte(value))
	return mac.Sum(nil)
}

func newJTI() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

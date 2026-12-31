package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"wangmiao/pet-backend/internal/biz"
	"wangmiao/pet-backend/internal/clock"
	"wangmiao/pet-backend/internal/domain"
	"wangmiao/pet-backend/internal/view"
)

type Service struct {
	DB              *gorm.DB
	Tokens          *Tokens
	WechatAppID     string
	WechatAppSecret string
	WechatMockLogin bool
	HTTPClient      *http.Client
}

func NewService(db *gorm.DB, tokens *Tokens) *Service {
	return &Service{DB: db, Tokens: tokens, WechatMockLogin: true}
}

func (s *Service) SetWechat(appID, appSecret string, mockLogin bool) {
	s.WechatAppID = strings.TrimSpace(appID)
	s.WechatAppSecret = strings.TrimSpace(appSecret)
	s.WechatMockLogin = mockLogin
}

func (s *Service) Login(username, password string) (view.LoginResponse, error) {
	var missing []string
	if username == "" {
		missing = append(missing, "username: 账号不能为空")
	}
	if password == "" {
		missing = append(missing, "password: 密码不能为空")
	}
	if len(missing) > 0 {
		return view.LoginResponse{}, biz.New(400, join(missing))
	}
	user, err := s.findByUsername(username)
	if err != nil {
		return view.LoginResponse{}, err
	}
	if !user.Enabled || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		return view.LoginResponse{}, biz.New(400, "账号或密码错误")
	}
	roles := user.RoleInfos()
	if len(roles) == 0 {
		return view.LoginResponse{}, biz.New(403, "账号未分配角色")
	}
	pair, err := s.Tokens.Issue(user, roles[0].ID)
	if err != nil {
		return view.LoginResponse{}, err
	}
	return view.LoginResponse{
		UserID:           user.ID,
		Username:         user.Username,
		Nickname:         user.Nickname,
		AccessToken:      pair.AccessToken,
		RefreshToken:     pair.RefreshToken,
		ExpiresTime:      pair.ExpiresTime,
		UserRoleDeptList: view.RoleViews(roles),
	}, nil
}

// WxLogin 微信小程序免注册登录：首次登录自动创建仅含 pet_owner 角色的账号。
func (s *Service) WxLogin(code string) (view.LoginResponse, error) {
	openID, unionID, err := s.resolveWechatIdentity(code)
	if err != nil {
		return view.LoginResponse{}, err
	}
	user, err := s.findOrCreateWechatUser(openID, unionID)
	if err != nil {
		return view.LoginResponse{}, err
	}
	if !user.Enabled {
		return view.LoginResponse{}, biz.New(403, "账号已停用")
	}
	roles := user.RoleInfos()
	if len(roles) == 0 {
		return view.LoginResponse{}, biz.New(403, "账号未分配角色")
	}
	pair, err := s.Tokens.Issue(user, roles[0].ID)
	if err != nil {
		return view.LoginResponse{}, err
	}
	return view.LoginResponse{
		UserID:           user.ID,
		Username:         user.Username,
		Nickname:         user.Nickname,
		AccessToken:      pair.AccessToken,
		RefreshToken:     pair.RefreshToken,
		ExpiresTime:      pair.ExpiresTime,
		UserRoleDeptList: view.RoleViews(roles),
	}, nil
}

// BindWechat 为已登录账号绑定微信小程序 openid。
func (s *Service) BindWechat(userID int64, code string) (string, error) {
	openID, unionID, err := s.resolveWechatIdentity(code)
	if err != nil {
		return "", err
	}
	err = s.DB.Transaction(func(tx *gorm.DB) error {
		var existing domain.User
		findErr := tx.Where("wx_openid = ? AND id <> ?", openID, userID).First(&existing).Error
		if findErr == nil {
			return biz.New(409, "该微信已绑定其他账号")
		}
		if findErr != nil && !errors.Is(findErr, gorm.ErrRecordNotFound) {
			return findErr
		}
		updates := map[string]any{
			"wx_openid":  openID,
			"updated_at": clock.At(clock.Now()),
		}
		if unionID != "" {
			updates["wx_unionid"] = unionID
		}
		return tx.Model(&domain.User{}).Where("id = ?", userID).Updates(updates).Error
	})
	if err != nil {
		return "", err
	}
	return openID, nil
}

func (s *Service) resolveWechatIdentity(code string) (string, string, error) {
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return "", "", biz.New(400, "微信登录凭证 code 不能为空")
	}
	if s.WechatMockLogin {
		sum := sha256.Sum256([]byte(trimmed))
		return "mock_" + hex.EncodeToString(sum[:8]), "", nil
	}
	if s.WechatAppID == "" || s.WechatAppSecret == "" {
		return "", "", biz.New(500, "服务端未配置微信 AppID 或 AppSecret")
	}
	query := url.Values{}
	query.Set("appid", s.WechatAppID)
	query.Set("secret", s.WechatAppSecret)
	query.Set("js_code", trimmed)
	query.Set("grant_type", "authorization_code")
	endpoint := "https://api.weixin.qq.com/sns/jscode2session?" + query.Encode()

	client := s.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Get(endpoint)
	if err != nil {
		return "", "", biz.New(502, "微信登录服务连接失败，请稍后重试")
	}
	defer resp.Body.Close()

	var payload struct {
		OpenID  string `json:"openid"`
		UnionID string `json:"unionid"`
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return "", "", biz.New(502, "微信登录响应解析失败")
	}
	if payload.ErrCode != 0 || strings.TrimSpace(payload.OpenID) == "" {
		msg := strings.TrimSpace(payload.ErrMsg)
		if msg == "" {
			msg = "微信登录凭证无效或已过期"
		}
		return "", "", biz.New(400, "微信登录失败: "+msg)
	}
	return strings.TrimSpace(payload.OpenID), strings.TrimSpace(payload.UnionID), nil
}

func (s *Service) findOrCreateWechatUser(openID, unionID string) (domain.User, error) {
	var user domain.User
	err := s.DB.Preload("Roles").Where("wx_openid = ?", openID).First(&user).Error
	if err == nil {
		if unionID != "" && (user.WxUnionID == nil || *user.WxUnionID == "") {
			_ = s.DB.Model(&domain.User{}).Where("id = ?", user.ID).Updates(map[string]any{
				"wx_unionid": unionID,
				"updated_at": clock.At(clock.Now()),
			}).Error
		}
		return user, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.User{}, err
	}

	rawPwd := make([]byte, 24)
	if _, randErr := rand.Read(rawPwd); randErr != nil {
		return domain.User{}, randErr
	}
	hash, hashErr := bcrypt.GenerateFromPassword([]byte(hex.EncodeToString(rawPwd)), bcrypt.DefaultCost)
	if hashErr != nil {
		return domain.User{}, hashErr
	}
	sum := sha256.Sum256([]byte(openID))
	hexDigest := hex.EncodeToString(sum[:])
	username := "wx_" + hexDigest[:16]
	nickname := "微信用户" + strings.ToUpper(hexDigest[len(hexDigest)-4:])
	now := clock.At(clock.Now())
	openIDCopy := openID
	var unionPtr *string
	if unionID != "" {
		u := unionID
		unionPtr = &u
	}

	err = s.DB.Transaction(func(tx *gorm.DB) error {
		created := domain.User{
			Username:     username,
			PasswordHash: string(hash),
			Nickname:     nickname,
			WxOpenID:     &openIDCopy,
			WxUnionID:    unionPtr,
			Enabled:      true,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if createErr := tx.Create(&created).Error; createErr != nil {
			// 并发重复登录时回查一次
			var again domain.User
			if lookupErr := tx.Preload("Roles").Where("wx_openid = ?", openID).First(&again).Error; lookupErr == nil {
				user = again
				return nil
			}
			return createErr
		}
		role := domain.UserRole{UserID: created.ID, Role: domain.RoleOwner}
		if roleErr := tx.Create(&role).Error; roleErr != nil {
			return roleErr
		}
		created.Roles = []domain.UserRole{role}
		user = created
		return nil
	})
	if err != nil {
		return domain.User{}, err
	}
	return user, nil
}

func (s *Service) ChooseRole(refreshToken, roleID string) (view.TokenResponse, error) {
	if refreshToken == "" || roleID == "" {
		return view.TokenResponse{}, biz.New(400, "请求参数格式不正确")
	}
	claims, err := s.Tokens.Verify(refreshToken, TokenRefresh)
	if err != nil {
		return view.TokenResponse{}, err
	}
	user, err := s.requireUser(claims.UserID)
	if err != nil {
		return view.TokenResponse{}, err
	}
	role, ok := domain.ParseRole(roleID)
	if !ok {
		return view.TokenResponse{}, biz.New(400, "未知角色: "+roleID)
	}
	if !user.HasRole(role.ID) {
		return view.TokenResponse{}, biz.New(403, "该账号没有此角色")
	}
	return s.issue(user, role.ID)
}

func (s *Service) Refresh(refreshToken string) (view.TokenResponse, error) {
	if refreshToken == "" {
		return view.TokenResponse{}, biz.New(400, "请求参数格式不正确")
	}
	claims, err := s.Tokens.Verify(refreshToken, TokenRefresh)
	if err != nil {
		return view.TokenResponse{}, err
	}
	user, err := s.requireUser(claims.UserID)
	if err != nil {
		return view.TokenResponse{}, err
	}
	if !user.HasRole(claims.Role) {
		return view.TokenResponse{}, biz.New(403, "角色权限已被移除")
	}
	return s.issue(user, claims.Role)
}

func (s *Service) Permissions(role string) []string {
	switch role {
	case domain.RoleOwner:
		return []string{"pet:read", "pet:write", "consultation:create", "consultation:read"}
	case domain.RoleVet:
		return []string{"vet:orders", "vet:consult", "vet:earnings", "vet:withdraw"}
	case domain.RoleAdmin:
		return []string{"admin:orders", "admin:qualification", "admin:finance", "admin:statistics", "admin:audit"}
	default:
		return []string{}
	}
}

func (s *Service) issue(user domain.User, role string) (view.TokenResponse, error) {
	pair, err := s.Tokens.Issue(user, role)
	if err != nil {
		return view.TokenResponse{}, err
	}
	return view.TokenResponse{AccessToken: pair.AccessToken, RefreshToken: pair.RefreshToken, ExpiresTime: pair.ExpiresTime}, nil
}

func (s *Service) findByUsername(username string) (domain.User, error) {
	var user domain.User
	err := s.DB.Preload("Roles").Where("username = ?", username).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.User{}, biz.New(400, "账号或密码错误")
	}
	if err != nil {
		return domain.User{}, err
	}
	return user, nil
}

func (s *Service) requireUser(id int64) (domain.User, error) {
	var user domain.User
	err := s.DB.Preload("Roles").First(&user, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.User{}, biz.New(401, "用户不存在")
	}
	if err != nil {
		return domain.User{}, err
	}
	if !user.Enabled {
		return domain.User{}, biz.New(403, "账号已停用")
	}
	return user, nil
}

func join(parts []string) string {
	out := parts[0]
	for _, part := range parts[1:] {
		out += "; " + part
	}
	return out
}

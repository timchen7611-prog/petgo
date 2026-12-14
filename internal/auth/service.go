package auth

import (
	"errors"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"wangmiao/pet-backend/internal/biz"
	"wangmiao/pet-backend/internal/domain"
	"wangmiao/pet-backend/internal/view"
)

type Service struct {
	DB     *gorm.DB
	Tokens *Tokens
}

func NewService(db *gorm.DB, tokens *Tokens) *Service {
	return &Service{DB: db, Tokens: tokens}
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

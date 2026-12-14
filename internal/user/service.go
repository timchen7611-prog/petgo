package user

import (
	"errors"
	"strings"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"wangmiao/pet-backend/internal/auth"
	"wangmiao/pet-backend/internal/biz"
	"wangmiao/pet-backend/internal/clock"
	"wangmiao/pet-backend/internal/domain"
	"wangmiao/pet-backend/internal/textutil"
	"wangmiao/pet-backend/internal/view"
)

type Service struct {
	DB *gorm.DB
}

func New(db *gorm.DB) *Service { return &Service{DB: db} }

func (s *Service) Profile(p auth.Principal) (view.ProfileView, error) {
	user, err := s.load(p.UserID)
	if err != nil {
		return view.ProfileView{}, err
	}
	return view.Profile(user), nil
}

func (s *Service) Update(p auth.Principal, req view.UpdateProfileRequest) (view.ProfileView, error) {
	var problems []string
	nickname := ""
	if req.Nickname != nil {
		nickname = strings.TrimSpace(*req.Nickname)
	}
	if nickname == "" {
		problems = append(problems, "nickname: 昵称不能为空")
	} else if textutil.RuneLen(nickname) > 64 {
		problems = append(problems, "nickname: 长度不能超过64")
	}
	if req.Phone != nil && textutil.RuneLen(*req.Phone) > 32 {
		problems = append(problems, "phone: 长度不能超过32")
	}
	if req.RealName != nil && textutil.RuneLen(*req.RealName) > 64 {
		problems = append(problems, "realName: 长度不能超过64")
	}
	if req.EmergencyContact != nil && textutil.RuneLen(*req.EmergencyContact) > 64 {
		problems = append(problems, "emergencyContact: 长度不能超过64")
	}
	if len(problems) > 0 {
		return view.ProfileView{}, biz.New(400, strings.Join(problems, "; "))
	}
	user, err := s.load(p.UserID)
	if err != nil {
		return view.ProfileView{}, err
	}
	user.Nickname = nickname
	user.Phone = req.Phone
	user.RealName = req.RealName
	user.EmergencyContact = req.EmergencyContact
	user.UpdatedAt = clock.At(clock.Now())
	if err := s.DB.Omit("Roles").Save(&user).Error; err != nil {
		return view.ProfileView{}, err
	}
	return view.Profile(user), nil
}

func (s *Service) UpdatePassword(p auth.Principal, oldPassword, newPassword string) error {
	var problems []string
	if strings.TrimSpace(oldPassword) == "" {
		problems = append(problems, "oldPassword: 不能为空")
	}
	if strings.TrimSpace(newPassword) == "" {
		problems = append(problems, "newPassword: 不能为空")
	} else if textutil.RuneLen(newPassword) < 6 || textutil.RuneLen(newPassword) > 64 {
		problems = append(problems, "newPassword: 长度必须在6到64之间")
	}
	if len(problems) > 0 {
		return biz.New(400, strings.Join(problems, "; "))
	}
	user, err := s.load(p.UserID)
	if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(oldPassword)) != nil {
		return biz.New(400, "原密码不正确")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	user.PasswordHash = string(hash)
	user.UpdatedAt = clock.At(clock.Now())
	return s.DB.Omit("Roles").Save(&user).Error
}

func (s *Service) UpdateAvatar(p auth.Principal, avatarURL string) (view.ProfileView, error) {
	user, err := s.load(p.UserID)
	if err != nil {
		return view.ProfileView{}, err
	}
	user.AvatarURL = &avatarURL
	user.UpdatedAt = clock.At(clock.Now())
	if err := s.DB.Omit("Roles").Save(&user).Error; err != nil {
		return view.ProfileView{}, err
	}
	return view.Profile(user), nil
}

func (s *Service) Roles(p auth.Principal) ([]view.RoleView, error) {
	user, err := s.load(p.UserID)
	if err != nil {
		return nil, err
	}
	return view.RoleViews(user.RoleInfos()), nil
}

func (s *Service) SimpleUsers() ([]view.SimpleUser, error) {
	var users []domain.User
	if err := s.DB.Where("enabled = ?", true).Order("id asc").Find(&users).Error; err != nil {
		return nil, err
	}
	out := make([]view.SimpleUser, 0, len(users))
	for _, user := range users {
		out = append(out, view.SimpleUser{
			ID:       user.ID,
			Username: user.Username,
			Nickname: user.Nickname,
			Avatar:   user.AvatarURL,
		})
	}
	return out, nil
}

func (s *Service) load(id int64) (domain.User, error) {
	var user domain.User
	err := s.DB.Preload("Roles").First(&user, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.User{}, biz.New(401, "用户不存在")
	}
	return user, err
}

package pet

import (
	"errors"
	"strings"

	"gorm.io/gorm"

	"wangmiao/pet-backend/internal/auth"
	"wangmiao/pet-backend/internal/biz"
	"wangmiao/pet-backend/internal/clock"
	"wangmiao/pet-backend/internal/domain"
	"wangmiao/pet-backend/internal/money"
	"wangmiao/pet-backend/internal/textutil"
	"wangmiao/pet-backend/internal/view"
)

type Service struct {
	DB *gorm.DB
}

func New(db *gorm.DB) *Service { return &Service{DB: db} }

func (s *Service) List(p auth.Principal) ([]view.PetView, error) {
	var pets []domain.Pet
	err := s.DB.Preload("Vaccines").Where("owner_id = ?", p.UserID).Order("created_at desc").Find(&pets).Error
	if err != nil {
		return nil, err
	}
	out := make([]view.PetView, 0, len(pets))
	for _, item := range pets {
		out = append(out, view.Pet(item))
	}
	return out, nil
}

func (s *Service) Count(p auth.Principal) (int64, error) {
	var n int64
	err := s.DB.Model(&domain.Pet{}).Where("owner_id = ?", p.UserID).Count(&n).Error
	return n, err
}

func (s *Service) Get(p auth.Principal, id int64) (view.PetView, error) {
	item, err := s.requireOwned(p.UserID, id)
	if err != nil {
		return view.PetView{}, err
	}
	return view.Pet(item), nil
}

func (s *Service) Create(p auth.Principal, req view.PetRequest) (view.PetView, error) {
	if err := validate(req); err != nil {
		return view.PetView{}, err
	}
	now := clock.At(clock.Now())
	item := domain.Pet{OwnerID: p.UserID, CreatedAt: now, UpdatedAt: now}
	apply(&item, req)
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit("Owner", "Vaccines").Create(&item).Error; err != nil {
			return err
		}
		return replaceVaccines(tx, &item, req.Vaccines)
	})
	if err != nil {
		return view.PetView{}, err
	}
	return view.Pet(item), nil
}

func (s *Service) Update(p auth.Principal, id int64, req view.PetRequest) (view.PetView, error) {
	if err := validate(req); err != nil {
		return view.PetView{}, err
	}
	item, err := s.requireOwned(p.UserID, id)
	if err != nil {
		return view.PetView{}, err
	}
	apply(&item, req)
	item.UpdatedAt = clock.At(clock.Now())
	err = s.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit("Owner", "Vaccines").Save(&item).Error; err != nil {
			return err
		}
		return replaceVaccines(tx, &item, req.Vaccines)
	})
	if err != nil {
		return view.PetView{}, err
	}
	return view.Pet(item), nil
}

func (s *Service) Delete(p auth.Principal, id int64) error {
	item, err := s.requireOwned(p.UserID, id)
	if err != nil {
		return err
	}
	var orders int64
	if err := s.DB.Model(&domain.ConsultationOrder{}).Where("pet_id = ?", item.ID).Count(&orders).Error; err != nil {
		return err
	}
	if orders > 0 {
		return biz.New(409, "宠物档案仍被问诊订单引用")
	}
	return s.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("pet_id = ?", item.ID).Delete(&domain.VaccineRecord{}).Error; err != nil {
			return err
		}
		return tx.Delete(&domain.Pet{}, item.ID).Error
	})
}

func (s *Service) requireOwned(ownerID, id int64) (domain.Pet, error) {
	var item domain.Pet
	err := s.DB.Preload("Vaccines").Where("id = ? AND owner_id = ?", id, ownerID).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.Pet{}, biz.New(404, "宠物档案不存在")
	}
	return item, err
}

func validate(req view.PetRequest) error {
	var problems []string
	name := strings.TrimSpace(req.Name)
	if name == "" {
		problems = append(problems, "name: 不能为空")
	} else if textutil.RuneLen(name) > 50 {
		problems = append(problems, "name: 长度不能超过50")
	}
	if strings.TrimSpace(req.Gender) == "" {
		problems = append(problems, "gender: 不能为空")
	} else if textutil.RuneLen(req.Gender) > 10 {
		problems = append(problems, "gender: 长度不能超过10")
	}
	if strings.TrimSpace(req.Category) == "" {
		problems = append(problems, "category: 不能为空")
	} else if textutil.RuneLen(req.Category) > 20 {
		problems = append(problems, "category: 长度不能超过20")
	}
	if strings.TrimSpace(req.Breed) == "" {
		problems = append(problems, "breed: 不能为空")
	} else if textutil.RuneLen(req.Breed) > 100 {
		problems = append(problems, "breed: 长度不能超过100")
	}
	if req.AvatarURL != nil && textutil.RuneLen(*req.AvatarURL) > 1000 {
		problems = append(problems, "avatarUrl: 长度不能超过1000")
	}
	if req.ChipNumber != nil && textutil.RuneLen(*req.ChipNumber) > 100 {
		problems = append(problems, "chipNumber: 长度不能超过100")
	}
	if req.MedicalHistory != nil && textutil.RuneLen(*req.MedicalHistory) > 3000 {
		problems = append(problems, "medicalHistory: 长度不能超过3000")
	}
	if req.Allergies != nil && textutil.RuneLen(*req.Allergies) > 1000 {
		problems = append(problems, "allergies: 长度不能超过1000")
	}
	for _, vaccine := range req.Vaccines {
		if strings.TrimSpace(vaccine.Name) == "" || textutil.RuneLen(vaccine.Name) > 100 {
			problems = append(problems, "vaccines: 疫苗名称不能为空且不超过100字")
			break
		}
		if strings.TrimSpace(vaccine.Date) == "" {
			problems = append(problems, "vaccines: 接种日期不能为空")
			break
		}
		if _, err := clock.ParseDate(vaccine.Date); err != nil {
			return biz.New(400, "请求参数格式不正确")
		}
	}
	if len(problems) > 0 {
		return biz.New(400, strings.Join(problems, "; "))
	}
	if req.Gender != "公" && req.Gender != "母" {
		return biz.New(400, "性别只能是公或母")
	}
	if req.Category != "猫" && req.Category != "狗" && req.Category != "小宠" {
		return biz.New(400, "宠物类别不正确")
	}
	if req.Birthday != nil && strings.TrimSpace(*req.Birthday) != "" {
		birthday, err := clock.ParseDate(*req.Birthday)
		if err != nil {
			return biz.New(400, "请求参数格式不正确")
		}
		if birthday.After(clock.Today()) {
			return biz.New(400, "出生日期不能晚于今天")
		}
	}
	if req.WeightKg != nil {
		if req.WeightKg.Cmp(money.Must("0.01")) < 0 || req.WeightKg.Cmp(money.Must("300")) > 0 {
			return biz.New(400, "体重必须在0到300公斤之间")
		}
	}
	return nil
}

func apply(item *domain.Pet, req view.PetRequest) {
	name := strings.TrimSpace(req.Name)
	item.Name = name
	item.Gender = textutil.StrPtr(req.Gender)
	item.Category = textutil.StrPtr(req.Category)
	item.Breed = textutil.StrPtr(req.Breed)
	item.WeightKg = req.WeightKg
	item.Sterilized = req.Sterilized
	item.AvatarURL = req.AvatarURL
	item.ChipNumber = req.ChipNumber
	item.MedicalHistory = req.MedicalHistory
	item.Allergies = req.Allergies
	if req.Birthday == nil || strings.TrimSpace(*req.Birthday) == "" {
		item.Birthday = nil
		return
	}
	birthday, err := clock.ParseDate(*req.Birthday)
	if err == nil {
		item.Birthday = &birthday
	}
}

func replaceVaccines(tx *gorm.DB, item *domain.Pet, requests []view.VaccineRequest) error {
	if err := tx.Where("pet_id = ?", item.ID).Delete(&domain.VaccineRecord{}).Error; err != nil {
		return err
	}
	records := make([]domain.VaccineRecord, 0, len(requests))
	for _, vaccine := range requests {
		date, err := clock.ParseDate(vaccine.Date)
		if err != nil {
			return biz.New(400, "请求参数格式不正确")
		}
		records = append(records, domain.VaccineRecord{
			PetID:        item.ID,
			VaccineName:  vaccine.Name,
			VaccinatedAt: date,
		})
	}
	if len(records) > 0 {
		if err := tx.Create(&records).Error; err != nil {
			return err
		}
	}
	item.Vaccines = records
	return nil
}

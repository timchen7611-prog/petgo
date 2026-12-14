package seed

import (
	"strings"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"wangmiao/pet-backend/internal/clock"
	"wangmiao/pet-backend/internal/domain"
	"wangmiao/pet-backend/internal/money"
)

func Ensure(db *gorm.DB) error {
	var count int64
	if err := db.Model(&domain.User{}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		owner, err := createUser(tx, "owner", "owner123", "小白家长", domain.RoleOwner)
		if err != nil {
			return err
		}
		if _, err := createUser(tx, "admin", "admin123", "平台管理员", domain.RoleAdmin); err != nil {
			return err
		}
		if err := createVet(tx, "vet", "张医生", "消化,呼吸,急诊,全科", money.Must("1000.00")); err != nil {
			return err
		}
		if err := createVet(tx, "vet2", "李医生", "皮肤,消化,全科", money.Must("300.00")); err != nil {
			return err
		}
		if err := createVet(tx, "vet3", "王医生", "呼吸,急诊,全科", money.Must("500.00")); err != nil {
			return err
		}
		now := clock.At(clock.Now())
		sterilized := true
		weight := money.Must("4.50")
		history := "无重大既往病史"
		pet := domain.Pet{
			OwnerID:        owner.ID,
			Name:           "小白",
			Gender:         str("公"),
			Category:       str("猫"),
			Breed:          str("英国短毛猫"),
			Birthday:       clock.DatePtr(clock.Today().AddDate(-2, 0, 0)),
			WeightKg:       &weight,
			Sterilized:     &sterilized,
			MedicalHistory: &history,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		if err := tx.Omit("Owner", "Vaccines").Create(&pet).Error; err != nil {
			return err
		}
		vaccine := domain.VaccineRecord{
			PetID:        pet.ID,
			VaccineName:  "猫三联",
			VaccinatedAt: clock.Today().AddDate(0, -2, 0),
		}
		return tx.Create(&vaccine).Error
	})
}

func createUser(tx *gorm.DB, username, password, nickname, role string) (domain.User, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return domain.User{}, err
	}
	now := clock.At(clock.Now())
	user := domain.User{
		Username:     username,
		PasswordHash: string(hash),
		Nickname:     nickname,
		Enabled:      true,
		CreatedAt:    now,
		UpdatedAt:    now,
		Roles:        []domain.UserRole{{Role: role}},
	}
	if err := tx.Create(&user).Error; err != nil {
		return domain.User{}, err
	}
	return user, nil
}

func createVet(tx *gorm.DB, username, nickname, specializations string, balance money.Money) error {
	user, err := createUser(tx, username, "vet123", nickname, domain.RoleVet)
	if err != nil {
		return err
	}
	number := "DEMO-" + strings.ToUpper(username)
	url := "https://example.invalid/demo-certificate/" + username
	remark := "演示数据：已人工复核"
	profile := domain.NewVetProfile(user.ID)
	profile.UserID = user.ID
	profile.Specializations = specializations
	profile.QualificationStatus = domain.AuditApproved
	profile.CertificateNumber = &number
	profile.CertificateURL = &url
	profile.QualificationRemark = &remark
	profile.Availability = domain.AvailabilityFree
	profile.AvailableBalance = balance
	return tx.Omit("User").Create(&profile).Error
}

func str(v string) *string { return &v }

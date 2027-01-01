package db

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"wangmiao/pet-backend/internal/config"
	"wangmiao/pet-backend/internal/domain"
)

func Open(cfg config.Config) (*gorm.DB, error) {
	if cfg.DBDriver != "sqlite" && cfg.DBDriver != "mysql" {
		return nil, fmt.Errorf("不支持的 DB_DRIVER: %s", cfg.DBDriver)
	}
	if strings.TrimSpace(cfg.DBDSN) == "" {
		return nil, fmt.Errorf("DB_DSN 不能为空")
	}
	logLevel := logger.Warn
	if cfg.Env == "test" {
		logLevel = logger.Silent
	}
	gcfg := &gorm.Config{
		Logger:                                   logger.Default.LogMode(logLevel),
		DisableForeignKeyConstraintWhenMigrating: true,
	}
	var dialector gorm.Dialector
	switch cfg.DBDriver {
	case "sqlite":
		ensureSQLiteDir(cfg.DBDSN)
		dialector = sqlite.Open(cfg.DBDSN)
	default:
		dialector = mysql.Open(cfg.DBDSN)
	}
	database, err := gorm.Open(dialector, gcfg)
	if err != nil {
		return nil, err
	}
	sqlDB, err := database.DB()
	if err != nil {
		return nil, err
	}
	if cfg.DBDriver == "sqlite" {
		sqlDB.SetMaxOpenConns(1)
		if err := database.Exec("PRAGMA foreign_keys = ON").Error; err != nil {
			return nil, err
		}
	}
	if cfg.AutoMigrate {
		if err := database.AutoMigrate(
			&domain.User{},
			&domain.UserRole{},
			&domain.VetProfile{},
			&domain.Pet{},
			&domain.VaccineRecord{},
			&domain.ConsultationOrder{},
			&domain.ConsultationMessage{},
			&domain.ConsultationReadCursor{},
			&domain.Coupon{},
			&domain.Withdrawal{},
			&domain.PaymentOrder{},
			&domain.RefundOrder{},
			&domain.WalletLedger{},
			&domain.AuditLog{},
			&domain.AISession{},
			&domain.AIMessage{},
		); err != nil {
			return nil, err
		}
	} else if !database.Migrator().HasTable(&domain.User{}) {
		return nil, fmt.Errorf("数据库表尚未创建，请先用 APP_ENV=dev 启动一次以创建表结构")
	}
	return database, nil
}

func ensureSQLiteDir(dsn string) {
	path := dsn
	if strings.HasPrefix(path, "file:") {
		path = strings.TrimPrefix(path, "file:")
	}
	if i := strings.Index(path, "?"); i >= 0 {
		path = path[:i]
	}
	if path == "" || strings.Contains(path, "mode=memory") || strings.Contains(path, ":memory:") {
		return
	}
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o755)
	}
}

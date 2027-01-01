package app

import (
	"context"
	"log"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"wangmiao/pet-backend/internal/admin"
	"wangmiao/pet-backend/internal/ai"
	"wangmiao/pet-backend/internal/auth"
	"wangmiao/pet-backend/internal/config"
	"wangmiao/pet-backend/internal/consultation"
	"wangmiao/pet-backend/internal/coupon"
	"wangmiao/pet-backend/internal/file"
	"wangmiao/pet-backend/internal/httpx"
	"wangmiao/pet-backend/internal/pet"
	"wangmiao/pet-backend/internal/seed"
	"wangmiao/pet-backend/internal/user"
	"wangmiao/pet-backend/internal/veterinarian"
	"wangmiao/pet-backend/internal/wxpay"
)

type App struct {
	Config  config.Config
	DB      *gorm.DB
	Engine  *gin.Engine
	Consult *consultation.Service
	AI      *ai.Service
}

func New(cfg config.Config, database *gorm.DB) (*App, error) {
	if err := seed.Ensure(database); err != nil {
		return nil, err
	}
	tokens := auth.NewTokens(cfg.TokenSecret, cfg.AccessTokenMinutes, cfg.RefreshTokenDays)
	authSvc := auth.NewService(database, tokens)
	authSvc.SetWechat(cfg.WechatAppID, cfg.WechatAppSecret, cfg.WechatMockLogin)
	hub := consultation.NewHub()
	consult := consultation.New(database, cfg.DBDriver, cfg.PlatformFeeRate, hub)
	wxPayClient, err := wxpay.New(wxpay.Config{
		Mode:            cfg.WechatPayMode,
		AppID:           cfg.WechatAppID,
		MchID:           cfg.WechatPayMchID,
		SerialNo:        cfg.WechatPaySerialNo,
		APIv3Key:        cfg.WechatPayAPIv3Key,
		PrivateKeyPEM:   cfg.WechatPayPrivateKey,
		PrivateKeyPath:  cfg.WechatPayPrivateKeyPath,
		PlatformKeyID:   cfg.WechatPayPlatformKeyID,
		PlatformPubPEM:  cfg.WechatPayPlatformPubKey,
		PlatformPubPath: cfg.WechatPayPlatformPubPath,
		NotifyURL:       cfg.WechatPayNotifyURL,
		RefundNotifyURL: cfg.WechatPayRefundNotifyURL,
	})
	if err != nil {
		return nil, err
	}
	consult.SetWxPay(wxPayClient)
	aiSvc := ai.New(database, cfg, consult)
	application := &App{
		Config:  cfg,
		DB:      database,
		Consult: consult,
		AI:      aiSvc,
		Engine: httpx.NewEngine(httpx.Deps{
			Env:       cfg.Env,
			Origins:   cfg.AllowedOriginPatterns,
			UploadDir: cfg.UploadDir,
			DB:        database,
			Tokens:    tokens,
			Auth:      authSvc,
			Users:     user.New(database),
			Pets:      pet.New(database),
			Consult:   consult,
			AI:        aiSvc,
			Vets:      veterinarian.New(database, consult),
			Admin:     admin.New(database, consult),
			Files:     file.New(cfg),
			Coupons:   coupon.New(database),
		}),
	}
	return application, nil
}

func (a *App) StartScheduler(ctx context.Context) {
	interval := a.Config.OrderTimeoutScan
	if interval <= 0 {
		interval = 30 * time.Second
	}
	go func() {
		a.scan()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.scan()
			}
		}
	}()
}

func (a *App) scan() {
	if _, _, err := a.Consult.Expire(); err != nil {
		log.Printf("订单超时扫描失败: %v", err)
	}
}

package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

const DefaultTokenSecret = "change-this-secret-before-production-7fa8f5d51f1a"

type Config struct {
	Env                   string
	Port                  string
	DBDriver              string
	DBDSN                 string
	AutoMigrate           bool
	TokenSecret           string
	AccessTokenMinutes    int
	RefreshTokenDays      int
	UploadDir             string
	PublicBaseURL         string
	AllowedOriginPatterns []string
	PlatformFeeRate       decimal.Decimal
	OrderTimeoutScan      time.Duration
	WechatAppID              string
	WechatAppSecret          string
	WechatMockLogin          bool
	WechatPayMode            string
	WechatPayMchID           string
	WechatPaySerialNo        string
	WechatPayAPIv3Key        string
	WechatPayPrivateKey      string
	WechatPayPrivateKeyPath  string
	WechatPayPlatformKeyID   string
	WechatPayPlatformPubKey  string
	WechatPayPlatformPubPath string
	WechatPayNotifyURL       string
	WechatPayRefundNotifyURL string
	AIProvider               string
	AIAPIKey                 string
	AIBaseURL                string
	AIModel                  string
	AITimeoutSeconds         int
	AIMaxHistoryTurns        int
}

func Load() Config {
	env := getenv("APP_ENV", "dev")
	driver := strings.ToLower(getenv("DB_DRIVER", "sqlite"))
	dsn := os.Getenv("DB_DSN")
	if dsn == "" && driver == "sqlite" {
		dsn = "file:./data/petdb.sqlite?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	}
	fee := decimal.RequireFromString("0.30")
	if raw := os.Getenv("PLATFORM_FEE_RATE"); raw != "" {
		parsed, err := decimal.NewFromString(raw)
		if err == nil {
			fee = parsed
		}
	}
	scanMS := getenvInt("ORDER_TIMEOUT_SCAN_MS", 30000)
	autoMigrate := env != "prod"
	if raw := strings.TrimSpace(os.Getenv("AUTO_MIGRATE")); raw != "" {
		if parsed, err := strconv.ParseBool(raw); err == nil {
			autoMigrate = parsed
		}
	}
	wechatMock := env != "prod"
	if raw := strings.TrimSpace(os.Getenv("WECHAT_MOCK_LOGIN")); raw != "" {
		if parsed, err := strconv.ParseBool(raw); err == nil {
			wechatMock = parsed
		}
	}
	wechatPayMode := strings.ToLower(getenv("WECHAT_PAY_MODE", "mock"))
	if wechatPayMode != "real" {
		wechatPayMode = "mock"
	}
	aiAPIKey := strings.TrimSpace(os.Getenv("AI_API_KEY"))
	aiProvider := strings.ToLower(getenv("AI_PROVIDER", "auto"))
	if aiProvider == "auto" {
		if aiAPIKey != "" {
			aiProvider = "gemini"
		} else {
			aiProvider = "mock"
		}
	}
	return Config{
		Env:                      env,
		Port:                     getenv("SERVER_PORT", getenv("PORT", "8080")),
		DBDriver:                 driver,
		DBDSN:                    dsn,
		AutoMigrate:              autoMigrate,
		TokenSecret:              getenv("TOKEN_SECRET", DefaultTokenSecret),
		AccessTokenMinutes:       getenvInt("ACCESS_TOKEN_MINUTES", 120),
		RefreshTokenDays:         getenvInt("REFRESH_TOKEN_DAYS", 30),
		UploadDir:                getenv("UPLOAD_DIR", "./uploads"),
		PublicBaseURL:            getenv("PUBLIC_BASE_URL", "http://localhost:8080/admin-api"),
		AllowedOriginPatterns:    splitPatterns(getenv("ALLOWED_ORIGIN_PATTERNS", "*")),
		PlatformFeeRate:          fee,
		OrderTimeoutScan:         time.Duration(scanMS) * time.Millisecond,
		WechatAppID:              getenv("WECHAT_APP_ID", "wx88e16bbae8a5372f"),
		WechatAppSecret:          os.Getenv("WECHAT_APP_SECRET"),
		WechatMockLogin:          wechatMock,
		WechatPayMode:            wechatPayMode,
		WechatPayMchID:           os.Getenv("WECHAT_PAY_MCH_ID"),
		WechatPaySerialNo:        os.Getenv("WECHAT_PAY_SERIAL_NO"),
		WechatPayAPIv3Key:        os.Getenv("WECHAT_PAY_API_V3_KEY"),
		WechatPayPrivateKey:      os.Getenv("WECHAT_PAY_PRIVATE_KEY"),
		WechatPayPrivateKeyPath:  os.Getenv("WECHAT_PAY_PRIVATE_KEY_PATH"),
		WechatPayPlatformKeyID:   os.Getenv("WECHAT_PAY_PLATFORM_KEY_ID"),
		WechatPayPlatformPubKey:  os.Getenv("WECHAT_PAY_PLATFORM_PUB_KEY"),
		WechatPayPlatformPubPath: os.Getenv("WECHAT_PAY_PLATFORM_PUB_KEY_PATH"),
		WechatPayNotifyURL:       os.Getenv("WECHAT_PAY_NOTIFY_URL"),
		WechatPayRefundNotifyURL: os.Getenv("WECHAT_PAY_REFUND_NOTIFY_URL"),
		AIProvider:               aiProvider,
		AIAPIKey:                 aiAPIKey,
		AIBaseURL:                strings.TrimSpace(os.Getenv("AI_BASE_URL")),
		AIModel:                  strings.TrimSpace(os.Getenv("AI_MODEL")),
		AITimeoutSeconds:         getenvInt("AI_TIMEOUT_SECONDS", 30),
		AIMaxHistoryTurns:        getenvInt("AI_MAX_HISTORY_TURNS", 12),
	}
}

func (c Config) Validate() error {
	if c.Env != "prod" {
		return nil
	}
	if c.TokenSecret == "" || c.TokenSecret == DefaultTokenSecret {
		return fmt.Errorf("生产环境必须设置 TOKEN_SECRET")
	}
	if c.DBDriver != "mysql" || strings.TrimSpace(c.DBDSN) == "" {
		return fmt.Errorf("生产环境必须设置 DB_DRIVER=mysql 和 DB_DSN")
	}
	if c.PlatformFeeRate.IsNegative() {
		return fmt.Errorf("PLATFORM_FEE_RATE 不正确")
	}
	if !c.WechatMockLogin && (strings.TrimSpace(c.WechatAppID) == "" || strings.TrimSpace(c.WechatAppSecret) == "") {
		return fmt.Errorf("生产环境启用真实微信登录时必须设置 WECHAT_APP_ID 和 WECHAT_APP_SECRET")
	}
	if c.WechatPayMode == "real" {
		if strings.TrimSpace(c.WechatPayMchID) == "" ||
			strings.TrimSpace(c.WechatPaySerialNo) == "" ||
			len(strings.TrimSpace(c.WechatPayAPIv3Key)) != 32 ||
			(strings.TrimSpace(c.WechatPayPrivateKey) == "" && strings.TrimSpace(c.WechatPayPrivateKeyPath) == "") ||
			strings.TrimSpace(c.WechatPayNotifyURL) == "" {
			return fmt.Errorf("生产环境启用真实微信支付时必须设置 WECHAT_PAY_MCH_ID、WECHAT_PAY_SERIAL_NO、32位 WECHAT_PAY_API_V3_KEY、商户私钥与 WECHAT_PAY_NOTIFY_URL")
		}
	}
	return nil
}

func getenv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getenvInt(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return n
}

func splitPatterns(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	if len(out) == 0 {
		return []string{"*"}
	}
	return out
}

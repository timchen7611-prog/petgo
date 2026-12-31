package wxpay

import (
	"bytes"
	"context"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	ModeMock = "mock"
	ModeReal = "real"

	defaultBaseURL = "https://api.mch.weixin.qq.com"
)

// Config 描述微信小程序支付 APIv3 所需配置。
type Config struct {
	Mode            string
	AppID           string
	MchID           string
	SerialNo        string
	APIv3Key        string
	PrivateKeyPEM   string
	PrivateKeyPath  string
	PlatformKeyID   string
	PlatformPubPEM  string
	PlatformPubPath string
	NotifyURL       string
	RefundNotifyURL string
	BaseURL         string
}

// Client 是零外部依赖的微信支付 APIv3（JSAPI 小程序支付）客户端，支持 mock 与 real 双模式。
type Client struct {
	cfg            Config
	httpClient     *http.Client
	privateKey     *rsa.PrivateKey
	platformPubKey *rsa.PublicKey
	baseURL        string
}

// PayParams 对应微信小程序 wx.requestPayment / uni.requestPayment 入参。
type PayParams struct {
	TimeStamp string `json:"timeStamp"`
	NonceStr  string `json:"nonceStr"`
	Package   string `json:"package"`
	SignType  string `json:"signType"`
	PaySign   string `json:"paySign"`
}

// JSAPIRequest 表示发起小程序预支付下单的入参。
type JSAPIRequest struct {
	OutTradeNo  string
	Description string
	OpenID      string
	AmountFen   int64
	ExpireAt    time.Time
	Attach      string
}

// JSAPIResponse 表示发起预支付后的返回值。
type JSAPIResponse struct {
	PrepayID  string
	PayParams PayParams
	Mock      bool
}

// QueryOrderResult 表示查询微信支付订单的结果。
type QueryOrderResult struct {
	OutTradeNo    string `json:"out_trade_no"`
	TransactionID string `json:"transaction_id"`
	TradeState    string `json:"trade_state"`
	TradeDesc     string `json:"trade_state_desc"`
	SuccessTime   string `json:"success_time"`
	Payer         struct {
		OpenID string `json:"openid"`
	} `json:"payer"`
	Amount struct {
		Total      int64  `json:"total"`
		PayerTotal int64  `json:"payer_total"`
		Currency   string `json:"currency"`
	} `json:"amount"`
}

// RefundRequest 表示发起原路退款的入参。
type RefundRequest struct {
	OutTradeNo    string
	TransactionID string
	OutRefundNo   string
	Reason        string
	RefundFen     int64
	TotalFen      int64
}

// RefundResult 表示微信退款受理/回调解密后的结果。
type RefundResult struct {
	RefundID      string `json:"refund_id"`
	OutRefundNo   string `json:"out_refund_no"`
	TransactionID string `json:"transaction_id"`
	OutTradeNo    string `json:"out_trade_no"`
	Status        string `json:"status"`
	RefundStatus  string `json:"refund_status"`
	SuccessTime   string `json:"success_time"`
	Amount        struct {
		Total  int64 `json:"total"`
		Refund int64 `json:"refund"`
	} `json:"amount"`
}

// NotifyEnvelope 是微信支付 APIv3 异步回调的外层 JSON 结构。
type NotifyEnvelope struct {
	ID           string `json:"id"`
	CreateTime   string `json:"create_time"`
	ResourceType string `json:"resource_type"`
	EventType    string `json:"event_type"`
	Summary      string `json:"summary"`
	Resource     struct {
		Algorithm      string `json:"algorithm"`
		Ciphertext     string `json:"ciphertext"`
		AssociatedData string `json:"associated_data"`
		OriginalType   string `json:"original_type"`
		Nonce          string `json:"nonce"`
	} `json:"resource"`
}

// New 创建微信支付客户端。mock 模式下无需私钥和证书即可初始化。
func New(cfg Config) (*Client, error) {
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode != ModeReal {
		mode = ModeMock
	}
	cfg.Mode = mode
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	client := &Client{
		cfg:        cfg,
		baseURL:    baseURL,
		httpClient: &http.Client{Timeout: 15 * time.Second},
	}
	if mode == ModeMock {
		return client, nil
	}
	if strings.TrimSpace(cfg.AppID) == "" ||
		strings.TrimSpace(cfg.MchID) == "" ||
		strings.TrimSpace(cfg.SerialNo) == "" ||
		len(cfg.APIv3Key) != 32 {
		return nil, errors.New("微信支付 real 模式必须配置 AppID、MchID、SerialNo 和 32 位 APIv3Key")
	}
	privPEM, err := loadPEM(cfg.PrivateKeyPEM, cfg.PrivateKeyPath)
	if err != nil {
		return nil, fmt.Errorf("读取微信支付商户私钥失败: %w", err)
	}
	privKey, err := parsePrivateKey(privPEM)
	if err != nil {
		return nil, fmt.Errorf("解析微信支付商户私钥失败: %w", err)
	}
	client.privateKey = privKey

	pubPEM, pubErr := loadPEM(cfg.PlatformPubPEM, cfg.PlatformPubPath)
	if pubErr == nil && len(pubPEM) > 0 {
		pubKey, parseErr := parsePublicKey(pubPEM)
		if parseErr != nil {
			return nil, fmt.Errorf("解析微信支付平台公钥/证书失败: %w", parseErr)
		}
		client.platformPubKey = pubKey
	}
	return client, nil
}

// IsMock 返回当前是否处于微信支付沙箱模拟模式。
func (c *Client) IsMock() bool {
	return c == nil || c.cfg.Mode != ModeReal
}

// Mode 返回当前微信支付模式（mock / real）。
func (c *Client) Mode() string {
	if c.IsMock() {
		return ModeMock
	}
	return ModeReal
}

// CreateJSAPIOrder 发起微信小程序支付预下单并生成拉起支付参数。
func (c *Client) CreateJSAPIOrder(ctx context.Context, req JSAPIRequest) (JSAPIResponse, error) {
	if req.OutTradeNo == "" || req.AmountFen <= 0 {
		return JSAPIResponse{}, errors.New("支付单号或金额无效")
	}
	if c.IsMock() {
		prepayID := "wx_mock_prepay_" + randomHex(10)
		nonce := randomHex(16)
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		return JSAPIResponse{
			PrepayID: prepayID,
			Mock:     true,
			PayParams: PayParams{
				TimeStamp: ts,
				NonceStr:  nonce,
				Package:   "prepay_id=" + prepayID,
				SignType:  "RSA",
				PaySign:   "MOCK_SIGN_" + randomHex(12),
			},
		}, nil
	}
	if strings.TrimSpace(req.OpenID) == "" {
		return JSAPIResponse{}, errors.New("缺少用户微信 OpenID，请先绑定微信")
	}
	if strings.TrimSpace(c.cfg.NotifyURL) == "" {
		return JSAPIResponse{}, errors.New("服务端未配置 WECHAT_PAY_NOTIFY_URL")
	}
	body := map[string]any{
		"appid":        c.cfg.AppID,
		"mchid":        c.cfg.MchID,
		"description":  truncate(req.Description, 120),
		"out_trade_no": req.OutTradeNo,
		"notify_url":   c.cfg.NotifyURL,
		"amount": map[string]any{
			"total":    req.AmountFen,
			"currency": "CNY",
		},
		"payer": map[string]any{
			"openid": req.OpenID,
		},
	}
	if !req.ExpireAt.IsZero() {
		body["time_expire"] = req.ExpireAt.Format(time.RFC3339)
	}
	if strings.TrimSpace(req.Attach) != "" {
		body["attach"] = truncate(req.Attach, 120)
	}

	rawResp, err := c.doJSON(ctx, http.MethodPost, "/v3/pay/transactions/jsapi", body)
	if err != nil {
		return JSAPIResponse{}, err
	}
	var parsed struct {
		PrepayID string `json:"prepay_id"`
	}
	if err := json.Unmarshal(rawResp, &parsed); err != nil || strings.TrimSpace(parsed.PrepayID) == "" {
		return JSAPIResponse{}, fmt.Errorf("微信预支付响应解析失败: %s", string(rawResp))
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	nonce := randomHex(16)
	pkg := "prepay_id=" + parsed.PrepayID
	signMsg := c.cfg.AppID + "\n" + ts + "\n" + nonce + "\n" + pkg + "\n"
	paySign, err := c.signSHA256RSA(signMsg)
	if err != nil {
		return JSAPIResponse{}, err
	}
	return JSAPIResponse{
		PrepayID: parsed.PrepayID,
		Mock:     false,
		PayParams: PayParams{
			TimeStamp: ts,
			NonceStr:  nonce,
			Package:   pkg,
			SignType:  "RSA",
			PaySign:   paySign,
		},
	}, nil
}

// QueryOrderByOutTradeNo 根据商户单号主动查询微信支付状态。
func (c *Client) QueryOrderByOutTradeNo(ctx context.Context, outTradeNo string) (QueryOrderResult, error) {
	if c.IsMock() {
		return QueryOrderResult{
			OutTradeNo:    outTradeNo,
			TransactionID: "420000MOCK" + randomHex(8),
			TradeState:    "NOTPAY",
			TradeDesc:     "沙箱订单待确认",
		}, nil
	}
	path := fmt.Sprintf("/v3/pay/transactions/out-trade-no/%s?mchid=%s", url.PathEscape(outTradeNo), url.QueryEscape(c.cfg.MchID))
	rawResp, err := c.doJSON(ctx, http.MethodGet, path, nil)
	if err != nil {
		return QueryOrderResult{}, err
	}
	var res QueryOrderResult
	if err := json.Unmarshal(rawResp, &res); err != nil {
		return QueryOrderResult{}, err
	}
	return res, nil
}

// CloseOrder 关闭微信支付未支付订单。
func (c *Client) CloseOrder(ctx context.Context, outTradeNo string) error {
	if c.IsMock() || strings.TrimSpace(outTradeNo) == "" {
		return nil
	}
	path := fmt.Sprintf("/v3/pay/transactions/out-trade-no/%s/close", url.PathEscape(outTradeNo))
	_, err := c.doJSON(ctx, http.MethodPost, path, map[string]any{"mchid": c.cfg.MchID})
	return err
}

// Refund 发起微信支付原路退款。
func (c *Client) Refund(ctx context.Context, req RefundRequest) (RefundResult, error) {
	if req.RefundFen <= 0 || req.OutRefundNo == "" {
		return RefundResult{}, errors.New("退款参数无效")
	}
	if c.IsMock() {
		return RefundResult{
			RefundID:      "500000MOCK" + randomHex(8),
			OutRefundNo:   req.OutRefundNo,
			TransactionID: req.TransactionID,
			OutTradeNo:    req.OutTradeNo,
			Status:        "SUCCESS",
			RefundStatus:  "SUCCESS",
			SuccessTime:   time.Now().Format(time.RFC3339),
		}, nil
	}
	body := map[string]any{
		"out_refund_no": req.OutRefundNo,
		"reason":        truncate(req.Reason, 80),
		"amount": map[string]any{
			"refund":   req.RefundFen,
			"total":    req.TotalFen,
			"currency": "CNY",
		},
	}
	if strings.TrimSpace(req.TransactionID) != "" {
		body["transaction_id"] = req.TransactionID
	} else {
		body["out_trade_no"] = req.OutTradeNo
	}
	if strings.TrimSpace(c.cfg.RefundNotifyURL) != "" {
		body["notify_url"] = c.cfg.RefundNotifyURL
	}
	rawResp, err := c.doJSON(ctx, http.MethodPost, "/v3/refund/domestic/refunds", body)
	if err != nil {
		return RefundResult{}, err
	}
	var res RefundResult
	if err := json.Unmarshal(rawResp, &res); err != nil {
		return RefundResult{}, err
	}
	return res, nil
}

// VerifyAndDecryptNotify 校验微信支付 v3 回调签名并解密 AES-256-GCM 密文。
func (c *Client) VerifyAndDecryptNotify(timestamp, nonce, serial, signature string, body []byte) (NotifyEnvelope, []byte, error) {
	var env NotifyEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return env, nil, fmt.Errorf("回调报文不是合法 JSON: %w", err)
	}
	if c.IsMock() {
		return env, nil, errors.New("当前为 mock 支付模式，不接受真实微信回调")
	}
	if c.platformPubKey == nil {
		return env, nil, errors.New("服务端未配置微信支付平台公钥/证书，无法验签")
	}
	if c.cfg.PlatformKeyID != "" && serial != "" && !strings.EqualFold(c.cfg.PlatformKeyID, serial) {
		return env, nil, errors.New("微信支付回调证书序列号不匹配")
	}
	if err := c.verifySignature(timestamp, nonce, body, signature); err != nil {
		return env, nil, err
	}
	plain, err := decryptAESGCM(c.cfg.APIv3Key, env.Resource.AssociatedData, env.Resource.Nonce, env.Resource.Ciphertext)
	if err != nil {
		return env, nil, fmt.Errorf("解密微信支付回调失败: %w", err)
	}
	return env, plain, nil
}

func (c *Client) doJSON(ctx context.Context, method, pathWithQuery string, payload any) ([]byte, error) {
	var bodyBytes []byte
	var err error
	if payload != nil {
		bodyBytes, err = json.Marshal(payload)
		if err != nil {
			return nil, err
		}
	}
	reqURL := c.baseURL + pathWithQuery
	req, err := http.NewRequestWithContext(ctx, method, reqURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	authHeader, err := c.buildAuthorization(method, pathWithQuery, string(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", authHeader)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("微信支付网关请求失败: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var wxErr struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(respBody, &wxErr)
		if wxErr.Message != "" {
			return nil, fmt.Errorf("微信支付返回错误 (%d %s): %s", resp.StatusCode, wxErr.Code, wxErr.Message)
		}
		return nil, fmt.Errorf("微信支付HTTP异常 (%d): %s", resp.StatusCode, string(respBody))
	}
	return respBody, nil
}

func (c *Client) buildAuthorization(method, canonicalURL, body string) (string, error) {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	nonce := randomHex(16)
	message := method + "\n" + canonicalURL + "\n" + ts + "\n" + nonce + "\n" + body + "\n"
	sig, err := c.signSHA256RSA(message)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(
		`WECHATPAY2-SHA256-RSA2048 mchid="%s",nonce_str="%s",signature="%s",timestamp="%s",serial_no="%s"`,
		c.cfg.MchID, nonce, sig, ts, c.cfg.SerialNo,
	), nil
}

func (c *Client) signSHA256RSA(message string) (string, error) {
	if c.privateKey == nil {
		return "", errors.New("未加载微信支付商户私钥")
	}
	digest := sha256.Sum256([]byte(message))
	sig, err := rsa.SignPKCS1v15(rand.Reader, c.privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(sig), nil
}

func (c *Client) verifySignature(timestamp, nonce string, body []byte, signatureB64 string) error {
	if timestamp == "" || nonce == "" || signatureB64 == "" {
		return errors.New("缺少微信支付回调签名请求头")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(signatureB64))
	if err != nil {
		return errors.New("微信支付回调签名不是合法 Base64")
	}
	message := timestamp + "\n" + nonce + "\n" + string(body) + "\n"
	digest := sha256.Sum256([]byte(message))
	if err := rsa.VerifyPKCS1v15(c.platformPubKey, crypto.SHA256, digest[:], sig); err != nil {
		return errors.New("微信支付回调签名校验失败")
	}
	return nil
}

func decryptAESGCM(apiV3Key, associatedData, nonce, ciphertextB64 string) ([]byte, error) {
	if len(apiV3Key) != 32 {
		return nil, errors.New("APIv3Key 长度必须为 32 字节")
	}
	cipherData, err := base64.StdEncoding.DecodeString(ciphertextB64)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher([]byte(apiV3Key))
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return gcm.Open(nil, []byte(nonce), cipherData, []byte(associatedData))
}

func loadPEM(inline, path string) ([]byte, error) {
	if trimmed := strings.TrimSpace(inline); trimmed != "" {
		// 支持通过环境变量传入带字面量 \n 的 PEM 字符串
		normalized := strings.ReplaceAll(trimmed, `\n`, "\n")
		return []byte(normalized), nil
	}
	if trimmedPath := strings.TrimSpace(path); trimmedPath != "" {
		return os.ReadFile(trimmedPath)
	}
	return nil, errors.New("PEM 内容与路径均为空")
}

func parsePrivateKey(pemBytes []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("无效的私钥 PEM")
	}
	if key, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		rsaKey, ok := key.(*rsa.PrivateKey)
		if !ok {
			return nil, errors.New("私钥不是 RSA 类型")
		}
		return rsaKey, nil
	}
	return x509.ParsePKCS1PrivateKey(block.Bytes)
}

func parsePublicKey(pemBytes []byte) (*rsa.PublicKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("无效的公钥/证书 PEM")
	}
	if cert, err := x509.ParseCertificate(block.Bytes); err == nil {
		rsaKey, ok := cert.PublicKey.(*rsa.PublicKey)
		if !ok {
			return nil, errors.New("证书公钥不是 RSA 类型")
		}
		return rsaKey, nil
	}
	if pub, err := x509.ParsePKIXPublicKey(block.Bytes); err == nil {
		rsaKey, ok := pub.(*rsa.PublicKey)
		if !ok {
			return nil, errors.New("公钥不是 RSA 类型")
		}
		return rsaKey, nil
	}
	return nil, errors.New("无法识别的微信支付平台公钥/证书格式")
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func truncate(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max])
}

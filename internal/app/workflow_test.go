package app

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"wangmiao/pet-backend/internal/clock"
	"wangmiao/pet-backend/internal/config"
	"wangmiao/pet-backend/internal/db"
	"wangmiao/pet-backend/internal/domain"
	"wangmiao/pet-backend/internal/money"
)

func TestOwnerConsultationEarningsFlow(t *testing.T) {
	application := newTestApp(t)
	owner := login(t, application, "owner", "owner123")
	pets := get(t, application, "/admin-api/pet/pets", owner)
	petID := pets.arr(t)[0].(map[string]any)["id"]
	count := get(t, application, "/admin-api/pet/pets/count", owner)
	if count.num(t) < 1 {
		t.Fatalf("宠物数量 = %v", count.Data)
	}

	created := post(t, application, "/admin-api/consultations", owner, map[string]any{
		"petId": petID, "type": "NORMAL",
		"symptomTags":        []string{"呕吐", "食欲不振"},
		"symptomDescription": "最近两天食欲下降并偶尔呕吐",
		"symptomDuration":    "2天", "medication": "暂无", "clinicExamination": "尚未线下检查",
		"mediaUrls": []string{},
	})
	order := created.obj(t)
	if order["status"] != "WAITING_PAYMENT" {
		t.Fatalf("status = %v", order["status"])
	}
	if !dec(order["amount"]).Equal(decimal.RequireFromString("25")) {
		t.Fatalf("amount = %v", order["amount"])
	}
	orderID := idOf(order["id"])

	payment := post(t, application, "/admin-api/consultations/"+orderID+"/pay", owner, nil).obj(t)
	if payment["status"] != "WAITING_ACCEPTANCE" {
		t.Fatalf("payment = %v", payment["status"])
	}
	candidates, _ := payment["candidateVeterinarianIds"].([]any)
	if len(candidates) < 1 || len(candidates) > 3 {
		t.Fatalf("candidates = %v", payment["candidateVeterinarianIds"])
	}

	vet := login(t, application, "vet", "vet123")
	listed := get(t, application, "/admin-api/veterinarian/orders/candidates", vet)
	if len(listed.arr(t)) == 0 {
		t.Fatal("兽医没有候选订单")
	}
	accepted := post(t, application, "/admin-api/veterinarian/orders/"+orderID+"/accept", vet, nil).obj(t)
	if accepted["status"] != "CONSULTING" {
		t.Fatalf("accepted = %v", accepted["status"])
	}
	vetSummary := accepted["veterinarian"].(map[string]any)
	if vetSummary["nickname"] != "张医生" {
		t.Fatalf("nickname = %v", vetSummary["nickname"])
	}

	message := post(t, application, "/admin-api/consultations/"+orderID+"/messages", owner, map[string]any{
		"type": "TEXT", "content": "宠物今天喝水量也减少了",
	}).obj(t)
	if !strings.Contains(message["content"].(string), "喝水量") {
		t.Fatalf("message = %v", message["content"])
	}
	completed := post(t, application, "/admin-api/veterinarian/orders/"+orderID+"/complete", vet, map[string]any{
		"diagnosis": "疑似急性胃肠不适", "medicationAdvice": "少量多次饮水，持续呕吐请立即线下就医",
	}).obj(t)
	if completed["status"] != "COMPLETED" {
		t.Fatalf("completed = %v", completed["status"])
	}
	reviewed := post(t, application, "/admin-api/consultations/"+orderID+"/review", owner, map[string]any{
		"rating": 5, "comment": "响应及时",
	}).obj(t)
	if reviewed["rating"] != float64(5) && reviewed["rating"] != json.Number("5") {
		t.Fatalf("rating = %v", reviewed["rating"])
	}
	earnings := get(t, application, "/admin-api/veterinarian/earnings?period=day", vet).obj(t)
	if !dec(earnings["availableBalance"]).GreaterThan(decimal.RequireFromString("1000")) {
		t.Fatalf("balance = %v", earnings["availableBalance"])
	}
	if dec(earnings["todayOrderCount"]).LessThan(decimal.NewFromInt(1)) {
		t.Fatalf("today = %v", earnings["todayOrderCount"])
	}
}

func TestBusinessErrorEnvelope(t *testing.T) {
	application := newTestApp(t)
	res := postRaw(t, application, http.MethodPost, "/admin-api/system/auth/login", "", map[string]any{
		"username": "owner", "password": "wrong-password",
	})
	if res.Code != 200 {
		t.Fatalf("http = %d", res.Code)
	}
	body := decode(t, res.Body)
	if body.code != 400 || !strings.Contains(body.msg, "账号或密码错误") {
		t.Fatalf("body = %+v", body)
	}
	missing := getRaw(t, application, "/admin-api/pet/pets", "")
	if missing.code != 401 || missing.msg != "请先登录" {
		t.Fatalf("未登录 = %+v", missing)
	}
	owner := login(t, application, "owner", "owner123")
	denied := getRaw(t, application, "/admin-api/admin/statistics", owner)
	if denied.code != 403 {
		t.Fatalf("越权 = %+v", denied)
	}
}

func TestCancelRefundAndTimeoutCoupon(t *testing.T) {
	application := newTestApp(t)
	owner := login(t, application, "owner", "owner123")
	petID := get(t, application, "/admin-api/pet/pets", owner).arr(t)[0].(map[string]any)["id"]
	unpaid := createOrder(t, application, owner, petID)
	cancelled := post(t, application, "/admin-api/consultations/"+idOf(unpaid)+"/cancel", owner, nil).obj(t)
	if cancelled["status"] != "CANCELLED" || !dec(cancelled["refundAmount"]).IsZero() {
		t.Fatalf("未支付取消 = %v", cancelled)
	}

	waiting := createOrder(t, application, owner, petID)
	post(t, application, "/admin-api/consultations/"+idOf(waiting)+"/pay", owner, nil)
	refunded := post(t, application, "/admin-api/consultations/"+idOf(waiting)+"/cancel", owner, nil).obj(t)
	if refunded["status"] != "CANCELLED" || !dec(refunded["refundAmount"]).Equal(decimal.RequireFromString("25")) {
		t.Fatalf("待接单取消 = %v", refunded)
	}

	consulting := createOrder(t, application, owner, petID)
	post(t, application, "/admin-api/consultations/"+idOf(consulting)+"/pay", owner, nil)
	vet := login(t, application, "vet", "vet123")
	post(t, application, "/admin-api/veterinarian/orders/"+idOf(consulting)+"/accept", vet, nil)
	early := post(t, application, "/admin-api/consultations/"+idOf(consulting)+"/cancel", owner, nil).obj(t)
	if !dec(early["handlingFee"]).Equal(decimal.RequireFromString("5")) || !dec(early["refundAmount"]).Equal(decimal.RequireFromString("20")) {
		t.Fatalf("接单后取消 = %v", early)
	}

	expired := createOrder(t, application, owner, petID)
	post(t, application, "/admin-api/consultations/"+idOf(expired)+"/pay", owner, nil)
	past := clock.At(clock.Now().Add(-time.Minute))
	if err := application.DB.Model(&domain.ConsultationOrder{}).Where("id = ?", idOf(expired)).Update("match_deadline", past).Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := application.Consult.Expire(); err != nil {
		t.Fatal(err)
	}
	order := get(t, application, "/admin-api/consultations/"+idOf(expired), owner).obj(t)
	if order["status"] != "REFUNDED" {
		t.Fatalf("超时状态 = %v", order["status"])
	}
	coupons := get(t, application, "/admin-api/coupons", owner).arr(t)
	if len(coupons) == 0 || !dec(coupons[0].(map[string]any)["amount"]).Equal(decimal.RequireFromString("3")) {
		t.Fatalf("优惠券 = %v", coupons)
	}
}

func TestWithdrawalReview(t *testing.T) {
	application := newTestApp(t)
	vet := login(t, application, "vet", "vet123")
	created := post(t, application, "/admin-api/veterinarian/withdrawals", vet, map[string]any{
		"amount": "200.00", "bankAccount": "6222021234567890",
	}).obj(t)
	if !dec(created["handlingFee"]).IsZero() || !dec(created["incomeTax"]).Equal(decimal.RequireFromString("16")) || !dec(created["netAmount"]).Equal(decimal.RequireFromString("184")) {
		t.Fatalf("提现 = %v", created)
	}
	if created["bankAccountMasked"] != "6222 **** **** 7890" {
		t.Fatalf("卡号 = %v", created["bankAccountMasked"])
	}
	earnings := get(t, application, "/admin-api/veterinarian/earnings", vet).obj(t)
	if !dec(earnings["availableBalance"]).Equal(decimal.RequireFromString("800")) {
		t.Fatalf("余额 = %v", earnings["availableBalance"])
	}
	adminToken := login(t, application, "admin", "admin123")
	withdrawalID := idOf(created["id"])
	finance := post(t, application, "/admin-api/admin/withdrawals/"+withdrawalID+"/review", adminToken, map[string]any{"approved": true, "remark": "风控通过"}).obj(t)
	if finance["status"] != "FINANCE_REVIEW" {
		t.Fatalf("财务审核前 = %v", finance["status"])
	}
	paying := post(t, application, "/admin-api/admin/withdrawals/"+withdrawalID+"/review", adminToken, map[string]any{"approved": true}).obj(t)
	if paying["status"] != "PAYING" {
		t.Fatalf("打款前 = %v", paying["status"])
	}
	paid := post(t, application, "/admin-api/admin/withdrawals/"+withdrawalID+"/paid", adminToken, nil).obj(t)
	if paid["status"] != "PAID" {
		t.Fatalf("已打款 = %v", paid["status"])
	}
}

func TestRejectSuspendsAfterThree(t *testing.T) {
	application := newTestApp(t)
	owner := login(t, application, "owner", "owner123")
	vet := login(t, application, "vet", "vet123")
	petID := get(t, application, "/admin-api/pet/pets", owner).arr(t)[0].(map[string]any)["id"]
	for i := 0; i < 3; i++ {
		orderID := idOf(createOrder(t, application, owner, petID))
		post(t, application, "/admin-api/consultations/"+orderID+"/pay", owner, nil)
		post(t, application, "/admin-api/veterinarian/orders/"+orderID+"/reject", vet, nil)
	}
	profile := get(t, application, "/admin-api/veterinarian/profile", vet).obj(t)
	if dec(profile["consecutiveRejects"]).LessThan(decimal.NewFromInt(3)) || profile["availability"] != "OFFLINE" {
		t.Fatalf("拒单后档案 = %v", profile)
	}
	if profile["suspendedUntil"] == nil {
		t.Fatal("应设置暂停时间")
	}
}

func TestFileUpload(t *testing.T) {
	application := newTestApp(t)
	owner := login(t, application, "owner", "owner123")
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile("file", "note.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("png")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/admin-api/infra/file/upload", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+owner)
	res := httptest.NewRecorder()
	application.Engine.ServeHTTP(res, req)
	payload := decode(t, res.Body.Bytes())
	if payload.code != 0 {
		t.Fatalf("upload = %+v", payload)
	}
	var data map[string]any
	if err := json.Unmarshal(payload.data, &data); err != nil {
		t.Fatal(err)
	}
	url, _ := data["url"].(string)
	if !strings.Contains(url, "/files/") || !strings.HasSuffix(url, ".png") {
		t.Fatalf("url = %s", url)
	}
}

func TestWxLoginVetApplyDualRoleAndNoSelfAccept(t *testing.T) {
	application := newTestApp(t)

	// 1. 微信登录首次自动建号，默认仅授予 pet_owner
	wx1 := post(t, application, "/admin-api/system/auth/wx-login", "", map[string]any{"code": "wx-demo-code-001"}).obj(t)
	ownerToken, _ := wx1["accessToken"].(string)
	refreshToken, _ := wx1["refreshToken"].(string)
	userID := idOf(wx1["userId"])
	roles1, _ := wx1["userRoleDeptList"].([]any)
	if len(roles1) != 1 || roles1[0].(map[string]any)["roleId"] != "pet_owner" {
		t.Fatalf("首次微信登录角色应仅为 pet_owner，实际 = %v", roles1)
	}

	// 2. 相同 code 再次登录应命中同一账号
	wx2 := post(t, application, "/admin-api/system/auth/wx-login", "", map[string]any{"code": "wx-demo-code-001"}).obj(t)
	if idOf(wx2["userId"]) != userID {
		t.Fatalf("重复微信登录应命中同一用户: %s != %s", idOf(wx2["userId"]), userID)
	}

	// 3. 普通用户提交兽医申请（无需预先拥有 veterinarian 角色）
	appRes := post(t, application, "/admin-api/veterinarian/apply", ownerToken, map[string]any{
		"certificateNumber": "VET-WX-2026-009",
		"certificateUrl":    "http://localhost:8080/admin-api/files/cert.png",
		"specializations":   "皮肤,全科",
	}).obj(t)
	if appRes["qualificationStatus"] != "PENDING" {
		t.Fatalf("申请状态应为 PENDING，实际 = %v", appRes["qualificationStatus"])
	}
	myApp := get(t, application, "/admin-api/veterinarian/application", ownerToken).obj(t)
	if myApp["certificateNumber"] != "VET-WX-2026-009" {
		t.Fatalf("查询本人申请记录失败 = %v", myApp)
	}

	// 4. 管理员审核通过 -> 自动追加 veterinarian 角色并保留 pet_owner 双角色
	adminToken := login(t, application, "admin", "admin123")
	reviewed := post(t, application, "/admin-api/admin/qualifications/"+userID+"/review", adminToken, map[string]any{
		"status": "APPROVED", "remark": "证件核验通过",
	}).obj(t)
	if reviewed["qualificationStatus"] != "APPROVED" {
		t.Fatalf("审核后状态应为 APPROVED，实际 = %v", reviewed["qualificationStatus"])
	}
	roleList := get(t, application, "/admin-api/system/user/role-dept", ownerToken).arr(t)
	if len(roleList) != 2 {
		t.Fatalf("审核通过后应保留双角色，实际 = %v", roleList)
	}
	chosen := post(t, application, "/admin-api/system/auth/choose-role?refreshToken="+refreshToken+"&roleId=veterinarian", "", nil).obj(t)
	vetToken, _ := chosen["accessToken"].(string)
	if vetToken == "" {
		t.Fatal("切换到 veterinarian 角色未返回 accessToken")
	}

	// 5. 防自接单校验：自己下单后，候选列表不含本人，强行接单返回 403
	pet := post(t, application, "/admin-api/pet/pets", ownerToken, map[string]any{
		"name": "汤圆", "gender": "公", "category": "猫", "breed": "布偶", "vaccines": []any{},
	}).obj(t)
	orderID := idOf(createOrder(t, application, ownerToken, pet["id"]))
	pay := post(t, application, "/admin-api/consultations/"+orderID+"/pay", ownerToken, nil).obj(t)
	for _, cid := range pay["candidateVeterinarianIds"].([]any) {
		if idOf(cid) == userID {
			t.Fatalf("匹配候选兽医不应包含订单宠物主本人: %s", userID)
		}
	}
	cands := get(t, application, "/admin-api/veterinarian/orders/candidates", vetToken).arr(t)
	for _, item := range cands {
		if idOf(item.(map[string]any)["id"]) == orderID {
			t.Fatal("兽医候选单不应出现自己的问诊订单")
		}
	}
	denied := postRaw(t, application, http.MethodPost, "/admin-api/veterinarian/orders/"+orderID+"/accept", vetToken, nil)
	if decode(t, denied.Body).code != 403 {
		t.Fatalf("自接单应返回 403，实际 = %s", denied.Body)
	}

	// 6. 管理员驳回/撤销后移除 veterinarian，仍保留 pet_owner
	post(t, application, "/admin-api/admin/qualifications/"+userID+"/review", adminToken, map[string]any{
		"status": "REJECTED", "remark": "证件过期",
	})
	roleListAfter := get(t, application, "/admin-api/system/user/role-dept", ownerToken).arr(t)
	if len(roleListAfter) != 1 || roleListAfter[0].(map[string]any)["roleId"] != "pet_owner" {
		t.Fatalf("驳回后应仅保留 pet_owner，实际 = %v", roleListAfter)
	}
}

func TestWxPayCouponComplaintRefundAndLedger(t *testing.T) {
	application := newTestApp(t)
	owner := login(t, application, "owner", "owner123")
	vet := login(t, application, "vet", "vet123")
	adminToken := login(t, application, "admin", "admin123")
	petID := get(t, application, "/admin-api/pet/pets", owner).arr(t)[0].(map[string]any)["id"]

	// 1. 准备一张 3 元优惠券，下单并验证抵扣
	now := clock.At(clock.Now())
	var ownerUser domain.User
	if err := application.DB.Where("username = ?", "owner").First(&ownerUser).Error; err != nil {
		t.Fatal(err)
	}
	coupon := domain.Coupon{
		OwnerID:   ownerUser.ID,
		Reason:    "测试补偿券",
		Amount:    decimalAmount("3.00"),
		ExpiresAt: clock.At(now.T.AddDate(0, 1, 0)),
		CreatedAt: now,
	}
	if err := application.DB.Create(&coupon).Error; err != nil {
		t.Fatal(err)
	}
	order := post(t, application, "/admin-api/consultations", owner, map[string]any{
		"petId": petID, "type": "NORMAL", "couponId": coupon.ID,
		"symptomTags": []string{"呕吐"}, "symptomDescription": "测试优惠券微信支付",
		"mediaUrls": []string{},
	}).obj(t)
	orderID := idOf(order["id"])
	if !dec(order["couponDiscount"]).Equal(decimal.RequireFromString("3")) || !dec(order["payableAmount"]).Equal(decimal.RequireFromString("22")) {
		t.Fatalf("优惠券计算错误 = %v", order)
	}

	// 2. 微信支付预下单 -> 返回 payParams 与 PREPAY 状态
	prepay := post(t, application, "/admin-api/pay/wx/prepay", owner, map[string]any{
		"orderId": order["id"], "channel": "WECHAT",
	}).obj(t)
	if prepay["paymentStatus"] != "PREPAY" || prepay["payParams"] == nil {
		t.Fatalf("预下单异常 = %v", prepay)
	}

	// 3. 同步确认支付（沙箱 mock）-> WAITING_ACCEPTANCE & 实付 22
	synced := post(t, application, "/admin-api/consultations/"+orderID+"/pay/sync", owner, map[string]any{
		"confirmMock": true,
	}).obj(t)
	if synced["status"] != "WAITING_ACCEPTANCE" || !dec(synced["payableAmount"]).Equal(decimal.RequireFromString("22")) {
		t.Fatalf("支付同步异常 = %v", synced)
	}

	// 4. 兽医接单并完成，核验可用余额增加 22 * 0.7 = 15.40
	beforeBal := dec(get(t, application, "/admin-api/veterinarian/earnings", vet).obj(t)["availableBalance"])
	post(t, application, "/admin-api/veterinarian/orders/"+orderID+"/accept", vet, nil)
	post(t, application, "/admin-api/veterinarian/orders/"+orderID+"/complete", vet, map[string]any{
		"diagnosis": "轻微不适", "medicationAdvice": "多饮水",
	})
	afterCompleteBal := dec(get(t, application, "/admin-api/veterinarian/earnings", vet).obj(t)["availableBalance"])
	if !afterCompleteBal.Sub(beforeBal).Equal(decimal.RequireFromString("15.40")) {
		t.Fatalf("结算收益异常: before=%v after=%v", beforeBal, afterCompleteBal)
	}

	// 5. 投诉退款结案 -> 订单变 REFUNDED，兽医余额冲正回原值，并产生退款记录与钱包流水
	post(t, application, "/admin-api/consultations/"+orderID+"/complaints", owner, map[string]any{"content": "服务不满"})
	resolved := post(t, application, "/admin-api/admin/orders/"+orderID+"/complaints/resolve?refund=true&remark=核实退款", adminToken, nil).obj(t)
	if resolved["status"] != "REFUNDED" || resolved["complaintStatus"] != "RESOLVED_REFUND" || resolved["complaintRemark"] != "核实退款" {
		t.Fatalf("投诉退款结案异常 = %v", resolved)
	}
	afterRefundBal := dec(get(t, application, "/admin-api/veterinarian/earnings", vet).obj(t)["availableBalance"])
	if !afterRefundBal.Equal(beforeBal) {
		t.Fatalf("投诉退款后兽医余额应冲正: want=%v got=%v", beforeBal, afterRefundBal)
	}
	refunds := get(t, application, "/admin-api/refunds", owner).arr(t)
	if len(refunds) == 0 {
		t.Fatal("应生成退款流水")
	}
	ledgers := get(t, application, "/admin-api/veterinarian/ledgers", vet).arr(t)
	if len(ledgers) < 3 {
		t.Fatalf("应生成待结算/结算/冲正钱包流水，实际=%d", len(ledgers))
	}
}

func newTestApp(t *testing.T) *App {
	t.Helper()
	name := strings.NewReplacer("/", "_", " ", "_").Replace(t.Name())
	cfg := config.Config{
		Env:                   "test",
		Port:                  "0",
		DBDriver:              "sqlite",
		DBDSN:                 "file:" + name + "?mode=memory&cache=shared&_pragma=foreign_keys(1)",
		AutoMigrate:           true,
		TokenSecret:           "test-secret",
		AccessTokenMinutes:    120,
		RefreshTokenDays:      30,
		UploadDir:             t.TempDir(),
		PublicBaseURL:         "http://localhost:8080/admin-api",
		AllowedOriginPatterns: []string{"*"},
		PlatformFeeRate:       decimal.RequireFromString("0.30"),
		OrderTimeoutScan:      time.Hour,
		WechatMockLogin:       true,
	}
	database, err := db.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	application, err := New(cfg, database)
	if err != nil {
		t.Fatal(err)
	}
	return application
}

func createOrder(t *testing.T, application *App, token string, petID any) any {
	t.Helper()
	return post(t, application, "/admin-api/consultations", token, map[string]any{
		"petId": petID, "type": "NORMAL", "symptomTags": []string{"呕吐"},
		"symptomDescription": "呕吐", "mediaUrls": []string{},
	}).obj(t)["id"]
}

func login(t *testing.T, application *App, username, password string) string {
	t.Helper()
	body := post(t, application, "/admin-api/system/auth/login", "", map[string]any{
		"username": username, "password": password, "capcha": "ABCD",
	}).obj(t)
	token, _ := body["accessToken"].(string)
	if token == "" {
		t.Fatal("登录没有返回 accessToken")
	}
	return token
}

type result struct {
	code int
	msg  string
	data json.RawMessage
	Data any
}

func (r result) obj(t *testing.T) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(r.data, &out); err != nil {
		t.Fatalf("对象解析失败: %v body=%s", err, r.data)
	}
	return out
}

func (r result) arr(t *testing.T) []any {
	t.Helper()
	var out []any
	if err := json.Unmarshal(r.data, &out); err != nil {
		t.Fatalf("数组解析失败: %v body=%s", err, r.data)
	}
	return out
}

func (r result) num(t *testing.T) int64 {
	t.Helper()
	return dec(json.RawMessage(r.data)).IntPart()
}

func get(t *testing.T, application *App, path, token string) result {
	t.Helper()
	body := getRaw(t, application, path, token)
	if body.code != 0 {
		t.Fatalf("GET %s => %d %s", path, body.code, body.msg)
	}
	return body
}

func post(t *testing.T, application *App, path, token string, payload any) result {
	t.Helper()
	res := postRaw(t, application, http.MethodPost, path, token, payload)
	body := decode(t, res.Body)
	if res.Code != http.StatusOK || body.code != 0 {
		t.Fatalf("POST %s => http %d code %d %s", path, res.Code, body.code, body.msg)
	}
	return body
}

func getRaw(t *testing.T, application *App, path, token string) result {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	application.Engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s http %d", path, rec.Code)
	}
	return decode(t, rec.Body.Bytes())
}

func postRaw(t *testing.T, application *App, method, path, token string, payload any) recorded {
	t.Helper()
	var reader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	application.Engine.ServeHTTP(rec, req)
	return recorded{Code: rec.Code, Body: rec.Body.Bytes()}
}

type recorded struct {
	Code int
	Body []byte
}

func decode(t *testing.T, body []byte) result {
	t.Helper()
	var payload struct {
		Code int             `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("响应不是 JSON: %s", body)
	}
	return result{code: payload.Code, msg: payload.Msg, data: payload.Data}
}

func dec(value any) decimal.Decimal {
	switch n := value.(type) {
	case json.RawMessage:
		text := strings.Trim(string(n), `"`)
		parsed, err := decimal.NewFromString(text)
		if err != nil {
			return decimal.Zero
		}
		return parsed
	case float64:
		return decimal.NewFromFloat(n)
	case string:
		parsed, err := decimal.NewFromString(n)
		if err != nil {
			return decimal.Zero
		}
		return parsed
	case json.Number:
		parsed, err := decimal.NewFromString(string(n))
		if err != nil {
			return decimal.Zero
		}
		return parsed
	default:
		parsed, err := decimal.NewFromString(stringify(value))
		if err != nil {
			return decimal.Zero
		}
		return parsed
	}
}

func idOf(value any) string {
	switch n := value.(type) {
	case float64:
		return strconv.FormatInt(int64(n), 10)
	case json.Number:
		return n.String()
	case string:
		return n
	default:
		return stringify(value)
	}
}

func stringify(value any) string {
	raw, _ := json.Marshal(value)
	return strings.Trim(string(raw), `"`)
}

func decimalAmount(raw string) money.Money {
	return money.Must(raw)
}

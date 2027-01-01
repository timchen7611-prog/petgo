package httpx

import (
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"wangmiao/pet-backend/internal/admin"
	"wangmiao/pet-backend/internal/ai"
	"wangmiao/pet-backend/internal/auth"
	"wangmiao/pet-backend/internal/biz"
	"wangmiao/pet-backend/internal/consultation"
	"wangmiao/pet-backend/internal/coupon"
	"wangmiao/pet-backend/internal/domain"
	"wangmiao/pet-backend/internal/file"
	"wangmiao/pet-backend/internal/pet"
	"wangmiao/pet-backend/internal/user"
	"wangmiao/pet-backend/internal/veterinarian"
	"wangmiao/pet-backend/internal/view"
)

type Deps struct {
	Env       string
	Origins   []string
	UploadDir string
	DB        *gorm.DB
	Tokens    *auth.Tokens
	Auth      *auth.Service
	Users     *user.Service
	Pets      *pet.Service
	Consult   *consultation.Service
	AI        *ai.Service
	Vets      *veterinarian.Service
	Admin     *admin.Service
	Files     *file.Service
	Coupons   *coupon.Service
}

func NewEngine(deps Deps) *gin.Engine {
	if deps.Env == "prod" {
		gin.SetMode(gin.ReleaseMode)
	} else if deps.Env == "test" {
		gin.SetMode(gin.TestMode)
	}
	engine := gin.New()
	_ = engine.SetTrustedProxies(nil)
	engine.Use(gin.CustomRecovery(func(c *gin.Context, recovered any) {
		Fail(c, 500, "服务器内部错误")
	}))
	if deps.Env != "test" {
		engine.Use(gin.Logger())
	}
	engine.Use(cors.New(corsConfig(deps.Origins)))
	engine.MaxMultipartMemory = 20 << 20

	engine.GET("/", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"service": "wangmiao-pet-backend",
			"status":  "UP",
			"health":  "/admin-api/actuator/health",
		})
	})

	api := engine.Group("/admin-api")
	api.GET("/actuator/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "UP"})
	})
	api.POST("/system/auth/login", func(c *gin.Context) {
		var req view.LoginRequest
		if err := Bind(c, &req); err != nil {
			WriteErr(c, err)
			return
		}
		data, err := deps.Auth.Login(req.Username, req.Password)
		Write(c, data, err)
	})
	api.POST("/system/auth/wx-login", func(c *gin.Context) {
		code := strings.TrimSpace(c.Query("code"))
		if code == "" && c.Request.ContentLength > 0 {
			var req view.WxLoginRequest
			if err := Bind(c, &req); err != nil {
				WriteErr(c, err)
				return
			}
			code = strings.TrimSpace(req.Code)
		}
		data, err := deps.Auth.WxLogin(code)
		Write(c, data, err)
	})
	api.POST("/system/auth/choose-role", func(c *gin.Context) {
		data, err := deps.Auth.ChooseRole(c.Query("refreshToken"), c.Query("roleId"))
		Write(c, data, err)
	})
	api.POST("/system/auth/refresh-token", func(c *gin.Context) {
		data, err := deps.Auth.Refresh(c.Query("refreshToken"))
		Write(c, data, err)
	})
	api.GET("/files/*filepath", func(c *gin.Context) { serveUpload(c, deps.UploadDir) })
	// 微信支付 APIv3 异步回调（公开路由，由微信签名 + AES-256-GCM 验签解密）
	api.POST("/pay/wx/notify", func(c *gin.Context) {
		body, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": "FAIL", "message": "读取请求体失败"})
			return
		}
		err = deps.Consult.HandleWxPayNotify(
			c.GetHeader("Wechatpay-Timestamp"),
			c.GetHeader("Wechatpay-Nonce"),
			c.GetHeader("Wechatpay-Serial"),
			c.GetHeader("Wechatpay-Signature"),
			body,
		)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": "FAIL", "message": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"code": "SUCCESS", "message": "成功"})
	})
	api.POST("/pay/wx/refund-notify", func(c *gin.Context) {
		body, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": "FAIL", "message": "读取请求体失败"})
			return
		}
		err = deps.Consult.HandleWxRefundNotify(
			c.GetHeader("Wechatpay-Timestamp"),
			c.GetHeader("Wechatpay-Nonce"),
			c.GetHeader("Wechatpay-Serial"),
			c.GetHeader("Wechatpay-Signature"),
			body,
		)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": "FAIL", "message": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"code": "SUCCESS", "message": "成功"})
	})
	// WebSocket 实时 IM 长连接（同时支持 Header Authorization 与 ?token= 鉴权）
	api.GET("/im/ws", handleGlobalWS(deps))
	api.GET("/consultations/:id/ws", handleOrderWS(deps))

	authed := api.Group("")
	authed.Use(RequireAuth(deps.DB, deps.Tokens))
	authed.POST("/system/auth/logout", func(c *gin.Context) { OK(c, nil) })
	authed.GET("/system/auth/get-permission-info", func(c *gin.Context) {
		principal, _ := Principal(c)
		OK(c, deps.Auth.Permissions(principal.Role))
	})
	authed.POST("/system/wx/mini-app/wx-login", func(c *gin.Context) {
		code := strings.TrimSpace(c.Query("code"))
		if code == "" && c.Request.ContentLength > 0 {
			var req view.WxLoginRequest
			if err := Bind(c, &req); err != nil {
				WriteErr(c, err)
				return
			}
			code = strings.TrimSpace(req.Code)
		}
		if code == "" {
			Fail(c, 400, "请求参数格式不正确")
			return
		}
		principal, _ := Principal(c)
		openID, err := deps.Auth.BindWechat(principal.UserID, code)
		if err != nil {
			WriteErr(c, err)
			return
		}
		OK(c, gin.H{"bound": true, "openId": openID, "mock": deps.Auth.WechatMockLogin})
	})
	// 任意已登录用户均可申请成为兽医并查询申请进度
	authed.GET("/veterinarian/application", func(c *gin.Context) {
		principal, _ := Principal(c)
		data, err := deps.Vets.MyApplication(principal)
		Write(c, data, err)
	})
	authed.POST("/veterinarian/apply", func(c *gin.Context) {
		var req view.QualificationRequest
		if err := Bind(c, &req); err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Vets.ApplyQualification(principal, req)
		Write(c, data, err)
	})
	registerUser(authed, deps)
	registerDict(authed)
	registerPet(authed, deps)
	registerConsult(authed, deps)
	registerAI(authed, deps)
	registerFile(authed, deps)
	registerCoupon(authed, deps)

	vet := authed.Group("/veterinarian")
	vet.Use(RequireRole(domain.RoleVet))
	registerVet(vet, deps)

	admins := authed.Group("/admin")
	admins.Use(RequireRole(domain.RoleAdmin))
	registerAdmin(admins, deps)

	engine.NoRoute(func(c *gin.Context) { Fail(c, 404, "接口不存在") })
	return engine
}

func registerUser(g *gin.RouterGroup, deps Deps) {
	g.GET("/system/user/profile/get", func(c *gin.Context) {
		principal, _ := Principal(c)
		data, err := deps.Users.Profile(principal)
		Write(c, data, err)
	})
	g.PUT("/system/user/profile/update", func(c *gin.Context) {
		var req view.UpdateProfileRequest
		if err := Bind(c, &req); err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Users.Update(principal, req)
		Write(c, data, err)
	})
	g.PUT("/system/user/profile/update-password", func(c *gin.Context) {
		var req view.UpdatePasswordRequest
		if err := Bind(c, &req); err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		Write(c, nil, deps.Users.UpdatePassword(principal, req.OldPassword, req.NewPassword))
	})
	g.POST("/system/user/profile/update-avatar", func(c *gin.Context) {
		header, err := c.FormFile("avatarFile")
		if err != nil {
			WriteErr(c, biz.New(400, "上传文件不能为空"))
			return
		}
		opened, err := header.Open()
		if err != nil {
			WriteErr(c, biz.New(400, "上传文件不能为空"))
			return
		}
		defer opened.Close()
		url, err := deps.Files.Store(header.Filename, opened, header.Size)
		if err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Users.UpdateAvatar(principal, url)
		Write(c, data, err)
	})
	g.GET("/system/user/role-dept", func(c *gin.Context) {
		principal, _ := Principal(c)
		data, err := deps.Users.Roles(principal)
		Write(c, data, err)
	})
	g.GET("/system/user/user-role-type", func(c *gin.Context) {
		principal, _ := Principal(c)
		OK(c, gin.H{"roleId": principal.Role})
	})
	g.POST("/system/user/user-all-list", func(c *gin.Context) {
		data, err := deps.Users.SimpleUsers()
		Write(c, data, err)
	})
	g.POST("/system/user/user-name-list", func(c *gin.Context) {
		data, err := deps.Users.SimpleUsers()
		Write(c, data, err)
	})
}

func registerDict(g *gin.RouterGroup) {
	g.GET("/system/dict-data/simple-list", func(c *gin.Context) {
		OK(c, []view.DictItem{
			dict("pet_gender", "公", "MALE"), dict("pet_gender", "母", "FEMALE"),
			dict("pet_category", "猫", "CAT"), dict("pet_category", "狗", "DOG"), dict("pet_category", "小宠", "OTHER"),
			dict("consultation_type", "普通问诊", "NORMAL"), dict("consultation_type", "紧急问诊", "URGENT"),
			dict("vet_availability", "空闲", "FREE"), dict("vet_availability", "接单中", "ACCEPTING"),
			dict("vet_availability", "忙碌", "BUSY"), dict("vet_availability", "离线", "OFFLINE"),
		})
	})
	g.GET("/system/dict-type/dict-version", func(c *gin.Context) {
		OK(c, "2026.08.29.1")
	})
}

func registerPet(g *gin.RouterGroup, deps Deps) {
	g.GET("/pet/pets/count", func(c *gin.Context) {
		principal, _ := Principal(c)
		data, err := deps.Pets.Count(principal)
		Write(c, data, err)
	})
	g.GET("/pet/pets", func(c *gin.Context) {
		principal, _ := Principal(c)
		data, err := deps.Pets.List(principal)
		Write(c, data, err)
	})
	g.GET("/pet/pets/:id", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Pets.Get(principal, id)
		Write(c, data, err)
	})
	g.POST("/pet/pets", func(c *gin.Context) {
		var req view.PetRequest
		if err := Bind(c, &req); err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Pets.Create(principal, req)
		Write(c, data, err)
	})
	g.PUT("/pet/pets/:id", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		var req view.PetRequest
		if err := Bind(c, &req); err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Pets.Update(principal, id, req)
		Write(c, data, err)
	})
	g.DELETE("/pet/pets/:id", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		Write(c, nil, deps.Pets.Delete(principal, id))
	})
}

func registerConsult(g *gin.RouterGroup, deps Deps) {
	g.POST("/consultations", func(c *gin.Context) {
		var req view.CreateConsultationRequest
		if err := Bind(c, &req); err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Consult.Create(principal, req)
		Write(c, data, err)
	})
	g.POST("/pay/wx/prepay", func(c *gin.Context) {
		var req view.PayOrderRequest
		if err := Bind(c, &req); err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		if strings.TrimSpace(req.Code) != "" {
			if _, bindErr := deps.Auth.BindWechat(principal.UserID, req.Code); bindErr != nil {
				WriteErr(c, bindErr)
				return
			}
		}
		data, err := deps.Consult.PreparePayment(c.Request.Context(), principal, req.OrderID, req)
		Write(c, data, err)
	})
	g.GET("/payments", func(c *gin.Context) {
		principal, _ := Principal(c)
		data, err := deps.Consult.ListPayments(principal)
		Write(c, data, err)
	})
	g.GET("/refunds", func(c *gin.Context) {
		principal, _ := Principal(c)
		data, err := deps.Consult.ListRefunds(principal)
		Write(c, data, err)
	})
	g.POST("/consultations/:id/pay", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		var req view.PayOrderRequest
		if c.Request.ContentLength > 0 {
			if err := Bind(c, &req); err != nil {
				WriteErr(c, err)
				return
			}
		} else {
			// 无请求体时保持向后兼容（mock 模式下直接完成支付）
			req.Channel = domain.PayChannelMock
			req.ConfirmMock = true
		}
		req.OrderID = id
		principal, _ := Principal(c)
		if strings.TrimSpace(req.Code) != "" {
			if _, bindErr := deps.Auth.BindWechat(principal.UserID, req.Code); bindErr != nil {
				WriteErr(c, bindErr)
				return
			}
		}
		data, err := deps.Consult.PreparePayment(c.Request.Context(), principal, id, req)
		Write(c, data, err)
	})
	g.POST("/consultations/:id/pay/sync", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		var req view.SyncPaymentRequest
		if c.Request.ContentLength > 0 {
			if err := Bind(c, &req); err != nil {
				WriteErr(c, err)
				return
			}
		}
		principal, _ := Principal(c)
		data, err := deps.Consult.SyncPayment(c.Request.Context(), principal, id, req)
		Write(c, data, err)
	})
	g.GET("/consultations/:id/payments", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Consult.ListOrderPayments(principal, id)
		Write(c, data, err)
	})
	g.GET("/consultations", func(c *gin.Context) {
		status, err := optionalEnum(c, orderStatuses)
		if err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Consult.OwnerOrders(principal, status)
		Write(c, data, err)
	})
	g.GET("/consultations/:id", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Consult.Get(principal, id)
		Write(c, data, err)
	})
	g.POST("/consultations/:id/cancel", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		reason := ""
		if c.Request.ContentLength > 0 {
			var req view.CancelOrderRequest
			if err := Bind(c, &req); err != nil {
				WriteErr(c, err)
				return
			}
			if req.Reason != nil {
				reason = *req.Reason
			}
		}
		principal, _ := Principal(c)
		data, err := deps.Consult.CancelWithReason(principal, id, reason)
		Write(c, data, err)
	})
	g.POST("/consultations/:id/review", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		var req view.ReviewRequest
		if err := Bind(c, &req); err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Consult.Review(principal, id, req)
		Write(c, data, err)
	})
	g.POST("/consultations/:id/complaints", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		var req view.ComplaintRequest
		if err := Bind(c, &req); err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Consult.Complain(principal, id, req)
		Write(c, data, err)
	})
	g.GET("/im/conversations", func(c *gin.Context) {
		principal, _ := Principal(c)
		data, err := deps.Consult.Conversations(principal)
		Write(c, data, err)
	})
	g.GET("/im/unread-count", func(c *gin.Context) {
		principal, _ := Principal(c)
		data, err := deps.Consult.UnreadSummary(principal)
		Write(c, data, err)
	})
	g.GET("/consultations/:id/messages", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		var afterID int64
		if raw := strings.TrimSpace(c.Query("afterId")); raw != "" {
			parsed, parseErr := strconv.ParseInt(raw, 10, 64)
			if parseErr != nil || parsed < 0 {
				WriteErr(c, biz.New(400, "请求参数格式不正确"))
				return
			}
			afterID = parsed
		}
		principal, _ := Principal(c)
		data, err := deps.Consult.MessagesAfter(principal, id, afterID)
		Write(c, data, err)
	})
	g.POST("/consultations/:id/read", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		var req view.MarkReadRequest
		if c.Request.ContentLength > 0 {
			if err := Bind(c, &req); err != nil {
				WriteErr(c, err)
				return
			}
		}
		principal, _ := Principal(c)
		data, err := deps.Consult.MarkRead(principal, id, req.LastMessageID)
		Write(c, data, err)
	})
	g.GET("/consultations/:id/read-state", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Consult.ReadState(principal, id)
		Write(c, data, err)
	})
	g.POST("/consultations/:id/messages", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		var req view.MessageRequest
		if err := Bind(c, &req); err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Consult.SendMessage(principal, id, req)
		Write(c, data, err)
	})
	g.GET("/consultations/:id/messages/stream", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		if err := deps.Consult.CanSubscribe(principal, id); err != nil {
			WriteErr(c, err)
			return
		}
		sub, cancel := deps.Consult.Hub.Subscribe(id)
		defer cancel()
		c.Writer.Header().Set("Content-Type", "text/event-stream")
		c.Writer.Header().Set("Cache-Control", "no-cache")
		c.Writer.Header().Set("Connection", "keep-alive")
		c.Status(http.StatusOK)
		_, _ = c.Writer.Write(consultation.FormatSSE("connected", gin.H{"orderId": id}))
		flusher, _ := c.Writer.(http.Flusher)
		if flusher != nil {
			flusher.Flush()
		}
		timer := time.NewTimer(30 * time.Minute)
		defer timer.Stop()
		for {
			select {
			case <-c.Request.Context().Done():
				return
			case <-timer.C:
				return
			case payload, ok := <-sub.Events():
				if !ok {
					return
				}
				if _, err := c.Writer.Write(payload); err != nil {
					return
				}
				if flusher != nil {
					flusher.Flush()
				}
			}
		}
	})
}

func registerVet(g *gin.RouterGroup, deps Deps) {
	g.GET("/profile", func(c *gin.Context) {
		principal, _ := Principal(c)
		data, err := deps.Vets.Profile(principal)
		Write(c, data, err)
	})
	g.POST("/qualification", func(c *gin.Context) {
		var req view.QualificationRequest
		if err := Bind(c, &req); err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Vets.SubmitQualification(principal, req)
		Write(c, data, err)
	})
	g.PUT("/status", func(c *gin.Context) {
		var req view.StatusRequest
		if err := Bind(c, &req); err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Vets.UpdateStatus(principal, req.Availability)
		Write(c, data, err)
	})
	g.GET("/orders/candidates", func(c *gin.Context) {
		principal, _ := Principal(c)
		data, err := deps.Consult.CandidateOrders(principal)
		Write(c, data, err)
	})
	g.GET("/orders", func(c *gin.Context) {
		status, err := optionalEnum(c, orderStatuses)
		if err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Vets.Orders(principal, status)
		Write(c, data, err)
	})
	g.POST("/orders/:id/accept", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Consult.Accept(principal, id)
		Write(c, data, err)
	})
	g.POST("/orders/:id/reject", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		Write(c, nil, deps.Consult.Reject(principal, id))
	})
	g.POST("/orders/:id/complete", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		var req view.CompleteRequest
		if err := Bind(c, &req); err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Consult.Complete(principal, id, req)
		Write(c, data, err)
	})
	g.GET("/earnings", func(c *gin.Context) {
		principal, _ := Principal(c)
		data, err := deps.Vets.Earnings(principal, c.DefaultQuery("period", "day"))
		Write(c, data, err)
	})
	g.POST("/withdrawals", func(c *gin.Context) {
		var req view.WithdrawalRequest
		if err := Bind(c, &req); err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Vets.RequestWithdrawal(principal, req)
		Write(c, data, err)
	})
	g.GET("/withdrawals", func(c *gin.Context) {
		principal, _ := Principal(c)
		data, err := deps.Vets.Withdrawals(principal)
		Write(c, data, err)
	})
	g.GET("/ledgers", func(c *gin.Context) {
		principal, _ := Principal(c)
		data, err := deps.Vets.Ledgers(principal)
		Write(c, data, err)
	})
}

func registerAdmin(g *gin.RouterGroup, deps Deps) {
	g.GET("/orders", func(c *gin.Context) {
		status, err := optionalEnum(c, orderStatuses)
		if err != nil {
			WriteErr(c, err)
			return
		}
		data, err := deps.Admin.Orders(status)
		Write(c, data, err)
	})
	g.GET("/statistics", func(c *gin.Context) {
		data, err := deps.Admin.Statistics()
		Write(c, data, err)
	})
	g.GET("/qualifications", func(c *gin.Context) {
		status, err := optionalEnum(c, auditStatuses)
		if err != nil {
			WriteErr(c, err)
			return
		}
		data, err := deps.Admin.Qualifications(status)
		Write(c, data, err)
	})
	g.POST("/qualifications/:userId/review", func(c *gin.Context) {
		id, err := PathID(c, "userId")
		if err != nil {
			WriteErr(c, err)
			return
		}
		var req view.ReviewQualificationRequest
		if err := Bind(c, &req); err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Admin.ReviewQualification(principal, id, req)
		Write(c, data, err)
	})
	g.GET("/withdrawals", func(c *gin.Context) {
		status, err := optionalEnum(c, withdrawalStatuses)
		if err != nil {
			WriteErr(c, err)
			return
		}
		data, err := deps.Admin.Withdrawals(status)
		Write(c, data, err)
	})
	g.POST("/withdrawals/:id/review", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		var req view.WithdrawalReviewRequest
		if err := Bind(c, &req); err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Admin.ReviewWithdrawal(principal, id, req)
		Write(c, data, err)
	})
	g.POST("/withdrawals/:id/paid", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.Admin.MarkPaid(principal, id)
		Write(c, data, err)
	})
	g.POST("/orders/:id/complaints/resolve", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		refund := false
		if raw, ok := c.GetQuery("refund"); ok {
			parsed, err := strconv.ParseBool(raw)
			if err != nil {
				WriteErr(c, biz.New(400, "请求参数格式不正确"))
				return
			}
			refund = parsed
		}
		principal, _ := Principal(c)
		data, err := deps.Admin.ResolveComplaint(principal, id, refund, c.DefaultQuery("remark", "已人工处理"))
		Write(c, data, err)
	})
}

func registerFile(g *gin.RouterGroup, deps Deps) {
	g.GET("/infra/file/get-private-url", func(c *gin.Context) {
		url, err := deps.Files.PublicURL(c.Query("path"))
		Write(c, url, err)
	})
	g.GET("/infra/file/presigned-url", func(c *gin.Context) {
		url, err := deps.Files.PublicURL(c.Query("path"))
		if err != nil {
			WriteErr(c, err)
			return
		}
		OK(c, gin.H{"configId": 1, "uploadUrl": "/admin-api/infra/file/upload", "url": url, "mock": true})
	})
	g.POST("/infra/file/upload", func(c *gin.Context) {
		header, err := c.FormFile("file")
		if err != nil {
			WriteErr(c, biz.New(400, "上传文件不能为空"))
			return
		}
		opened, err := header.Open()
		if err != nil {
			WriteErr(c, biz.New(400, "上传文件不能为空"))
			return
		}
		defer opened.Close()
		url, err := deps.Files.Store(header.Filename, opened, header.Size)
		if err != nil {
			WriteErr(c, err)
			return
		}
		OK(c, gin.H{"url": url})
	})
	g.POST("/infra/file/create", func(c *gin.Context) {
		body := map[string]any{}
		if c.Request.ContentLength > 0 {
			if err := Bind(c, &body); err != nil {
				WriteErr(c, err)
				return
			}
		}
		path := ""
		if raw, ok := body["path"]; ok && raw != nil {
			if text, ok := raw.(string); ok {
				path = text
			}
		}
		url, err := deps.Files.PublicURL(path)
		if err != nil {
			WriteErr(c, err)
			return
		}
		OK(c, gin.H{"id": time.Now().UnixMilli(), "url": url})
	})
}

func registerCoupon(g *gin.RouterGroup, deps Deps) {
	g.GET("/coupons", func(c *gin.Context) {
		principal, _ := Principal(c)
		data, err := deps.Coupons.List(principal)
		Write(c, data, err)
	})
}

func registerAI(g *gin.RouterGroup, deps Deps) {
	if deps.AI == nil {
		return
	}
	g.POST("/ai/sessions", func(c *gin.Context) {
		var req view.CreateAISessionRequest
		if c.Request.ContentLength > 0 {
			if err := Bind(c, &req); err != nil {
				WriteErr(c, err)
				return
			}
		}
		principal, _ := Principal(c)
		data, err := deps.AI.CreateSession(c.Request.Context(), principal, req)
		Write(c, data, err)
	})
	g.GET("/ai/sessions", func(c *gin.Context) {
		mode := strings.ToUpper(strings.TrimSpace(c.Query("mode")))
		if mode != "" {
			if _, ok := aiModes[mode]; !ok {
				WriteErr(c, biz.New(400, "请求参数格式不正确"))
				return
			}
		}
		riskLevel := strings.ToUpper(strings.TrimSpace(c.Query("riskLevel")))
		if riskLevel != "" {
			if _, ok := aiRiskLevels[riskLevel]; !ok {
				WriteErr(c, biz.New(400, "请求参数格式不正确"))
				return
			}
		}
		principal, _ := Principal(c)
		data, err := deps.AI.ListSessions(principal, mode, riskLevel)
		Write(c, data, err)
	})
	g.GET("/ai/sessions/:id", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.AI.GetSession(principal, id)
		Write(c, data, err)
	})
	g.POST("/ai/sessions/:id/messages", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		var req view.SendAIMessageRequest
		if err := Bind(c, &req); err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.AI.SendMessage(c.Request.Context(), principal, id, req)
		Write(c, data, err)
	})
	g.POST("/ai/sessions/:id/messages/stream", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		var req view.SendAIMessageRequest
		if err := Bind(c, &req); err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		flusher, _ := c.Writer.(http.Flusher)
		streamStarted := false
		emit := func(event string, payload any) error {
			if !streamStarted {
				c.Writer.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
				c.Writer.Header().Set("Cache-Control", "no-cache")
				c.Writer.Header().Set("Connection", "keep-alive")
				c.Status(http.StatusOK)
				streamStarted = true
			}
			if _, wErr := c.Writer.Write(consultation.FormatSSE(event, payload)); wErr != nil {
				return wErr
			}
			if flusher != nil {
				flusher.Flush()
			}
			return nil
		}
		if _, err := deps.AI.SendMessageStream(c.Request.Context(), principal, id, req, emit); err != nil {
			if !streamStarted {
				WriteErr(c, err)
				return
			}
			code := 500
			msg := "服务器内部错误"
			if bErr, ok := biz.As(err); ok {
				code = bErr.Code
				msg = bErr.Msg
			}
			_ = emit("error", gin.H{"code": code, "msg": msg})
		}
	})
	g.PUT("/ai/sessions/:id/state", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		var req view.UpdateAIStateRequest
		if err := Bind(c, &req); err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		data, err := deps.AI.UpdateState(c.Request.Context(), principal, id, req)
		Write(c, data, err)
	})
	g.POST("/ai/sessions/:id/handoff", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		var req view.AIHandoffRequest
		if c.Request.ContentLength > 0 {
			if err := Bind(c, &req); err != nil {
				WriteErr(c, err)
				return
			}
		}
		principal, _ := Principal(c)
		data, err := deps.AI.HandoffToConsultation(c.Request.Context(), principal, id, req)
		Write(c, data, err)
	})
	g.DELETE("/ai/sessions/:id", func(c *gin.Context) {
		id, err := PathID(c, "id")
		if err != nil {
			WriteErr(c, err)
			return
		}
		principal, _ := Principal(c)
		Write(c, nil, deps.AI.CloseSession(c.Request.Context(), principal, id))
	})
}

func serveUpload(c *gin.Context, uploadDir string) {
	name := strings.TrimPrefix(c.Param("filepath"), "/")
	name = filepath.Clean(name)
	if name == "." || name == "" || strings.HasPrefix(name, "..") || strings.Contains(name, "..") {
		c.Status(http.StatusNotFound)
		return
	}
	root, err := filepath.Abs(uploadDir)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	target := filepath.Join(root, name)
	rel, err := filepath.Rel(root, target)
	if err != nil || strings.HasPrefix(rel, "..") {
		c.Status(http.StatusNotFound)
		return
	}
	c.File(target)
}

func corsConfig(patterns []string) cors.Config {
	allowAll := false
	for _, pattern := range patterns {
		if pattern == "*" {
			allowAll = true
		}
	}
	cfg := cors.Config{
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Authorization", "Accept", "X-Requested-With", "Cache-Control"},
		ExposeHeaders:    []string{"Content-Disposition"},
		AllowCredentials: false,
	}
	if allowAll {
		cfg.AllowAllOrigins = true
		return cfg
	}
	cfg.AllowOriginFunc = func(origin string) bool { return OriginAllowed(origin, patterns) }
	return cfg
}

func dict(kind, label, value string) view.DictItem {
	return view.DictItem{DictType: kind, Label: label, Value: value, IsOptional: true}
}

var orderStatuses = map[string]struct{}{
	domain.OrderWaitingPayment: {}, domain.OrderWaitingAcceptance: {}, domain.OrderConsulting: {},
	domain.OrderCompleted: {}, domain.OrderCancelled: {}, domain.OrderRefunded: {}, domain.OrderClosed: {},
}

var auditStatuses = map[string]struct{}{
	domain.AuditPending: {}, domain.AuditApproved: {}, domain.AuditRejected: {},
}

var withdrawalStatuses = map[string]struct{}{
	domain.WithdrawalRisk: {}, domain.WithdrawalFinance: {}, domain.WithdrawalPaying: {},
	domain.WithdrawalPaid: {}, domain.WithdrawalRejected: {},
}

var aiModes = map[string]struct{}{
	domain.AIModeAuto: {}, domain.AIModeMedical: {}, domain.AIModeNutrition: {},
}

var aiRiskLevels = map[string]struct{}{
	domain.AIRiskLow: {}, domain.AIRiskMedium: {}, domain.AIRiskHigh: {}, domain.AIRiskCritical: {},
}

func optionalEnum(c *gin.Context, allowed map[string]struct{}) (string, error) {
	value := c.Query("status")
	if value == "" {
		return "", nil
	}
	if _, ok := allowed[value]; !ok {
		return "", biz.New(400, "请求参数格式不正确")
	}
	return value, nil
}

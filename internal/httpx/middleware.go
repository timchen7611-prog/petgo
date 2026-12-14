package httpx

import (
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"wangmiao/pet-backend/internal/auth"
	"wangmiao/pet-backend/internal/biz"
	"wangmiao/pet-backend/internal/domain"
)

func Bearer(header string) (string, bool) {
	if len(header) < 7 || !strings.EqualFold(header[:7], "bearer ") {
		return "", false
	}
	token := strings.TrimSpace(header[7:])
	if token == "" {
		return "", false
	}
	return token, true
}

func RequireAuth(db *gorm.DB, tokens *auth.Tokens) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := Bearer(c.GetHeader("Authorization"))
		if !ok {
			Fail(c, 401, "请先登录")
			c.Abort()
			return
		}
		claims, err := tokens.Verify(token, auth.TokenAccess)
		if err != nil {
			Fail(c, 401, "请先登录")
			c.Abort()
			return
		}
		var user domain.User
		if err := db.Preload("Roles").First(&user, claims.UserID).Error; err != nil || !user.Enabled || !user.HasRole(claims.Role) {
			Fail(c, 401, "请先登录")
			c.Abort()
			return
		}
		c.Set(auth.ContextKey, auth.Principal{UserID: user.ID, Username: user.Username, Role: claims.Role})
		c.Next()
	}
}

func RequireRole(role string) gin.HandlerFunc {
	return func(c *gin.Context) {
		principal, ok := Principal(c)
		if !ok || principal.Role != role {
			Fail(c, 403, "无权执行此操作")
			c.Abort()
			return
		}
		c.Next()
	}
}

func Principal(c *gin.Context) (auth.Principal, bool) {
	value, ok := c.Get(auth.ContextKey)
	if !ok {
		return auth.Principal{}, false
	}
	principal, ok := value.(auth.Principal)
	return principal, ok
}

func PathID(c *gin.Context, name string) (int64, error) {
	if name == "" {
		name = "id"
	}
	id, err := strconv.ParseInt(c.Param(name), 10, 64)
	if err != nil || id <= 0 {
		return 0, biz.New(400, "请求参数格式不正确")
	}
	return id, nil
}

func OriginAllowed(origin string, patterns []string) bool {
	for _, pattern := range patterns {
		if pattern == "*" || pattern == origin {
			return true
		}
		if ok, _ := path.Match(pattern, origin); ok {
			return true
		}
	}
	return false
}

func NoContent(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNotFound)
}

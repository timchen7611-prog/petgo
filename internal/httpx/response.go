package httpx

import (
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"

	"wangmiao/pet-backend/internal/biz"
)

type Envelope struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data any    `json:"data,omitempty"`
}

func OK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, Envelope{Code: 0, Msg: "success", Data: data})
}

func Fail(c *gin.Context, code int, msg string) {
	c.JSON(http.StatusOK, Envelope{Code: code, Msg: msg})
}

func Write(c *gin.Context, data any, err error) {
	if err != nil {
		WriteErr(c, err)
		return
	}
	OK(c, data)
}

func WriteErr(c *gin.Context, err error) {
	var business *biz.Error
	if errors.As(err, &business) {
		Fail(c, business.Code, business.Msg)
		return
	}
	log.Printf("请求处理失败: %v", err)
	Fail(c, 500, "服务器内部错误")
}

func Bind(c *gin.Context, dst any) error {
	if err := c.ShouldBindJSON(dst); err != nil {
		return biz.New(400, "请求参数格式不正确")
	}
	return nil
}

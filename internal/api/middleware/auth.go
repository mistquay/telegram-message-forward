package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// TokenValidator 校验 API token 是否有效。
type TokenValidator interface {
	Validate(token string) bool
}

// Auth 校验 Authorization: Bearer <token> 或浏览器会话 Cookie。管理 API 必须经过此中间件。
// 使用 Cookie 的写操作还必须携带 CSRFHeader。
func Auth(v TokenValidator) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, fromCookie := RequestToken(c)
		if token == "" || !v.Validate(token) {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": "unauthorized",
			})
			return
		}
		if !CSRFSafe(c, fromCookie) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "缺少请求来源校验头"})
			return
		}
		c.Next()
	}
}

func bearerToken(header string) string {
	const prefix = "Bearer "
	if strings.HasPrefix(header, prefix) {
		return strings.TrimSpace(header[len(prefix):])
	}
	return ""
}

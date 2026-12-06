package middleware

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	// SessionCookieName 是浏览器会话 Cookie 名。Cookie 为 HttpOnly，前端脚本无法读取。
	SessionCookieName = "tmf_session"
	// CSRFHeader 是使用会话 Cookie 发起写操作时必须携带的请求头。
	// 跨站页面无法在不触发 CORS 预检的情况下设置自定义头，而服务端不放行跨域，
	// 因此可阻止跨站请求伪造。
	CSRFHeader = "X-TMF-Request"
)

// RequestToken 返回请求携带的凭证：优先 Authorization: Bearer，其次会话 Cookie。
func RequestToken(c *gin.Context) (token string, fromCookie bool) {
	if token := bearerToken(c.GetHeader("Authorization")); token != "" {
		return token, false
	}
	if cookie, err := c.Cookie(SessionCookieName); err == nil && strings.TrimSpace(cookie) != "" {
		return strings.TrimSpace(cookie), true
	}
	return "", false
}

// CSRFSafe 判断请求是否满足 CSRF 防护：Bearer 凭证、只读方法或携带了 CSRFHeader。
func CSRFSafe(c *gin.Context, fromCookie bool) bool {
	if !fromCookie {
		return true
	}
	switch c.Request.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	return c.GetHeader(CSRFHeader) != ""
}

// SetSessionCookie 写入浏览器会话 Cookie。
func SetSessionCookie(c *gin.Context, token string, expiresAt time.Time) {
	maxAge := int(time.Until(expiresAt).Seconds())
	if maxAge < 1 {
		maxAge = 1
	}
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expiresAt,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   isHTTPS(c),
		SameSite: http.SameSiteStrictMode,
	})
}

// ClearSessionCookie 删除浏览器会话 Cookie。
func ClearSessionCookie(c *gin.Context) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   isHTTPS(c),
		SameSite: http.SameSiteStrictMode,
	})
}

func isHTTPS(c *gin.Context) bool {
	return c.Request.TLS != nil || strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https")
}

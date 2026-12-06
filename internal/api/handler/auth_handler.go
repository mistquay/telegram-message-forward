package handler

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"telegram-message-forward/internal/api/dto"
	"telegram-message-forward/internal/api/middleware"
	appauth "telegram-message-forward/internal/app/auth"
	domainadmin "telegram-message-forward/internal/domain/admin"
)

// AuthHandler 处理管理后台登录相关请求。
//
// 这些端点不经过 Auth 中间件：登录前必须可访问，用于识别鉴权模式、
// 初始化首个管理凭证与校验 token。
type AuthHandler struct {
	svc *appauth.Service
}

// NewAuthHandler 创建 auth handler。
func NewAuthHandler(svc *appauth.Service) *AuthHandler {
	return &AuthHandler{svc: svc}
}

// BootstrapStatus GET /auth/bootstrap — 返回是否可初始化首个管理员。
func (h *AuthHandler) BootstrapStatus(c *gin.Context) {
	status, err := h.svc.BootstrapStatus(c.Request.Context())
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": dto.BootstrapStatusDTO{
		AuthEnabled:  status.AuthEnabled,
		CanBootstrap: status.CanBootstrap,
	}})
}

// Bootstrap POST /auth/bootstrap — 创建首个管理员并返回浏览器会话。
func (h *AuthHandler) Bootstrap(c *gin.Context) {
	var req dto.BootstrapRequest
	if !bindJSON(c, &req) {
		return
	}
	res, err := h.svc.BootstrapFrom(c.Request.Context(), c.ClientIP(), strings.TrimSpace(req.Username), req.Password, req.SetupCode)
	if err != nil {
		var closed appauth.ErrBootstrapClosed
		switch {
		case respondTooManyAttempts(c, err):
		case errors.As(err, &closed):
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		case errors.Is(err, appauth.ErrSetupCode):
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		case errors.Is(err, appauth.ErrInitialPassword), errors.Is(err, appauth.ErrNewUsername):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		default:
			respondError(c, err)
		}
		return
	}
	middleware.SetSessionCookie(c, res.Token, res.ExpiresAt)
	c.JSON(http.StatusCreated, gin.H{"data": dto.LoginResultDTO{
		Authenticated: res.Authenticated,
		Token:         res.Token,
		Username:      res.Username,
		ExpiresAt:     res.ExpiresAt,
	}})
}

// Login POST /auth/login — 校验用户名密码并签发浏览器会话。
func (h *AuthHandler) Login(c *gin.Context) {
	var req dto.LoginRequest
	if !bindJSON(c, &req) {
		return
	}
	res, err := h.svc.LoginFrom(c.Request.Context(), c.ClientIP(), strings.TrimSpace(req.Username), req.Password)
	if err != nil {
		if respondTooManyAttempts(c, err) {
			return
		}
		if errors.Is(err, appauth.ErrInvalidCredential) || errors.Is(err, domainadmin.ErrCredentialChanged) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
			return
		}
		respondError(c, err)
		return
	}
	middleware.SetSessionCookie(c, res.Token, res.ExpiresAt)
	c.JSON(http.StatusOK, gin.H{"data": dto.LoginResultDTO{
		Authenticated: res.Authenticated,
		Token:         res.Token,
		Username:      res.Username,
		ExpiresAt:     res.ExpiresAt,
	}})
}

// ChangePassword POST /auth/password — 验证当前密码，改密成功后所有浏览器会话失效。
func (h *AuthHandler) ChangePassword(c *gin.Context) {
	var req dto.ChangePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写当前密码和新密码"})
		return
	}
	token, ok := sessionTokenForWrite(c)
	if !ok {
		return
	}
	err := h.svc.ChangePassword(c.Request.Context(), token, req.CurrentPassword, req.NewPassword)
	if err != nil {
		switch {
		case errors.Is(err, appauth.ErrSessionRequired):
			c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
		case errors.Is(err, appauth.ErrCurrentPassword), errors.Is(err, appauth.ErrNewPassword), errors.Is(err, appauth.ErrSamePassword):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "修改密码失败，请稍后重试"})
		}
		return
	}
	middleware.ClearSessionCookie(c)
	c.Status(http.StatusNoContent)
}

// ChangeUsername 验证当前密码，改名成功后全部浏览器会话失效。
func (h *AuthHandler) ChangeUsername(c *gin.Context) {
	var req dto.ChangeUsernameRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写当前密码和新用户名"})
		return
	}
	token, ok := sessionTokenForWrite(c)
	if !ok {
		return
	}
	err := h.svc.ChangeUsername(c.Request.Context(), token, req.CurrentPassword, req.NewUsername)
	if err != nil {
		switch {
		case errors.Is(err, appauth.ErrSessionRequired):
			c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
		case errors.Is(err, appauth.ErrCurrentPassword), errors.Is(err, appauth.ErrNewUsername), errors.Is(err, appauth.ErrSameUsername):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		case errors.Is(err, domainadmin.ErrUsernameTaken):
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "修改用户名失败，请稍后重试"})
		}
		return
	}
	middleware.ClearSessionCookie(c)
	c.Status(http.StatusNoContent)
}

// Me GET /auth/me — 返回当前登录身份状态。
func (h *AuthHandler) Me(c *gin.Context) {
	token, _ := middleware.RequestToken(c)
	id, err := h.svc.Me(c.Request.Context(), token)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": dto.MeDTO{
		AuthEnabled:    id.AuthEnabled,
		Authenticated:  id.Authenticated,
		CanBootstrap:   id.CanBootstrap,
		Username:       id.Username,
		CredentialType: id.CredentialType,
	}})
}

// Logout POST /auth/logout — 吊销当前浏览器会话，前端清理本地凭证。
func (h *AuthHandler) Logout(c *gin.Context) {
	token, ok := sessionTokenForWrite(c)
	if !ok {
		return
	}
	if err := h.svc.Logout(c.Request.Context(), token); err != nil {
		respondError(c, err)
		return
	}
	middleware.ClearSessionCookie(c)
	c.Status(http.StatusNoContent)
}

// sessionTokenForWrite 取出凭证，并对使用 Cookie 的写操作执行 CSRF 校验；校验失败时已写出 403。
func sessionTokenForWrite(c *gin.Context) (string, bool) {
	token, fromCookie := middleware.RequestToken(c)
	if !middleware.CSRFSafe(c, fromCookie) {
		c.JSON(http.StatusForbidden, gin.H{"error": "缺少请求来源校验头"})
		return "", false
	}
	return token, true
}

// respondTooManyAttempts 把登录防护错误转换为 429，并给出 Retry-After。
func respondTooManyAttempts(c *gin.Context, err error) bool {
	var limited appauth.ErrTooManyAttempts
	if !errors.As(err, &limited) {
		return false
	}
	seconds := int(math.Ceil(limited.RetryAfter.Seconds()))
	if seconds < 1 {
		seconds = 1
	}
	c.Header("Retry-After", strconv.Itoa(seconds))
	c.JSON(http.StatusTooManyRequests, gin.H{"error": err.Error()})
	return true
}

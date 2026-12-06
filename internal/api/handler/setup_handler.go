package handler

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"telegram-message-forward/internal/api/dto"
	appsetup "telegram-message-forward/internal/app/setup"
)

// SetupHandler 处理零配置启动的安装向导请求（安装模式下使用）。
type SetupHandler struct {
	svc *appsetup.Service
}

// NewSetupHandler 创建安装向导 handler。
func NewSetupHandler(svc *appsetup.Service) *SetupHandler {
	return &SetupHandler{svc: svc}
}

// Status GET /setup/status — 返回安装向导状态。
func (h *SetupHandler) Status(c *gin.Context) {
	st := h.svc.Status()
	c.JSON(http.StatusOK, gin.H{"data": dto.SetupStatusDTO{
		NeedsSetup:     st.NeedsSetup,
		Phase:          st.Phase,
		DatabaseSource: st.DatabaseSource,
		KeySource:      st.KeySource,
	}})
}

// Database POST /setup/database — 校验初始化码、测试数据库并写入配置文件。
func (h *SetupHandler) Database(c *gin.Context) {
	var req dto.SetupDatabaseRequest
	if !bindJSON(c, &req) {
		return
	}
	err := h.svc.Configure(c.Request.Context(), appsetup.Input{
		SetupCode:     req.SetupCode,
		DSN:           req.DSN,
		EncryptionKey: req.EncryptionKey,
		ClientIP:      c.ClientIP(),
	})
	var dbErr appsetup.DatabaseError
	switch {
	case err == nil:
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"ok": true}})
	case respondTooManyAttempts(c, err):
	case errors.Is(err, appsetup.ErrSetupCode):
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
	case errors.Is(err, appsetup.ErrInvalidDSN), errors.Is(err, appsetup.ErrInvalidKey):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, appsetup.ErrKeyRequired), errors.Is(err, appsetup.ErrKeyMismatch),
		errors.Is(err, appsetup.ErrAlreadyConfigured), errors.Is(err, appsetup.ErrBusy):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	case errors.As(err, &dbErr):
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
	default:
		respondError(c, err)
	}
}

// SetupReady GET /setup/status（正常运行模式）— 服务已配置并运行。
func SetupReady(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"data": dto.SetupStatusDTO{
		NeedsSetup:     false,
		Phase:          "ready",
		DatabaseSource: "",
		KeySource:      "",
	}})
}

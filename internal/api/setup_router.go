package api

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"telegram-message-forward/internal/api/handler"
	"telegram-message-forward/internal/api/middleware"
)

// SetupDeps 是安装模式路由的依赖。
type SetupDeps struct {
	Logger *slog.Logger
	WebDir string
	Setup  *handler.SetupHandler
}

// NewSetupRouter 构建安装模式路由：只提供安装向导接口与前端页面。
//
// 安装模式下数据库尚不可用，其余管理 API 一律返回 503。
func NewSetupRouter(deps SetupDeps) *gin.Engine {
	r := gin.New()
	// 安装模式不信任任何代理头，限流只按 TCP 对端地址。
	_ = r.SetTrustedProxies(nil)
	r.Use(middleware.RequestID())
	r.Use(middleware.SecurityHeaders())
	r.Use(middleware.Recovery(deps.Logger))

	r.GET("/healthz", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok", "mode": "setup"}) })
	r.GET("/readyz", func(c *gin.Context) {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "setup_required"})
	})

	setup := r.Group("/api/v1/setup")
	{
		setup.GET("/status", deps.Setup.Status)
		setup.POST("/database", deps.Setup.Database)
	}
	unavailable := func(c *gin.Context) {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "服务尚未完成安装，请先在页面完成初始设置", "code": "setup_required"})
	}
	r.Any("/api/v1/auth/*path", unavailable)

	mountWebStatic(r, deps.WebDir, deps.Logger)
	return r
}

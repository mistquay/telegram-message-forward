package middleware

import "github.com/gin-gonic/gin"

// contentSecurityPolicy 限制管理后台可加载的资源来源，降低 XSS 的利用面：
// 脚本只允许同源文件；样式允许内联（Naive UI 运行时注入）与 Google Fonts；
// 图片与音视频允许外部地址（消息预览会引用远程媒体）。
const contentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self'; " +
	"style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; " +
	"font-src 'self' data: https://fonts.gstatic.com; " +
	"img-src 'self' data: blob: http: https:; " +
	"media-src 'self' blob: http: https:; " +
	"connect-src 'self'; " +
	"worker-src 'self' blob:; " +
	"manifest-src 'self'; " +
	"object-src 'none'; " +
	"base-uri 'self'; " +
	"form-action 'self'; " +
	"frame-ancestors 'none'"

// SecurityHeaders 为所有响应设置基础安全头。个别端点（如 /media）可再覆盖。
func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		c.Next()
	}
}

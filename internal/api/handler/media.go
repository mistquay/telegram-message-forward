package handler

import (
	"context"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// MediaFileStore 是媒体端点所需的最小存储能力（由本地媒体存储实现）。
type MediaFileStore interface {
	VerifySignedPath(key string, expires int64, sig string) bool
	Open(ctx context.Context, key string) (io.ReadCloser, error)
}

// MediaHandler 对外提供带签名校验的媒体文件访问。
type MediaHandler struct {
	store MediaFileStore
}

// NewMediaHandler 创建媒体 handler。
func NewMediaHandler(store MediaFileStore) *MediaHandler {
	return &MediaHandler{store: store}
}

// Serve 处理 GET /media/*key：校验 HMAC 签名与有效期后返回文件内容。
// 该端点不走管理后台鉴权——下游渠道（钉钉、Bark 等）的服务器需要能直接拉取。
func (h *MediaHandler) Serve(c *gin.Context) {
	key := strings.TrimPrefix(c.Param("key"), "/")
	expires, err := strconv.ParseInt(c.Query("e"), 10, 64)
	if err != nil || !h.store.VerifySignedPath(key, expires, c.Query("s")) {
		c.JSON(http.StatusForbidden, gin.H{"error": "签名无效或已过期"})
		return
	}

	rc, err := h.store.Open(c.Request.Context(), key)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "媒体不存在"})
		return
	}
	defer rc.Close()

	contentType, inline := mediaContentType(key)
	c.Header("Content-Type", contentType)
	c.Header("X-Content-Type-Options", "nosniff")
	// 媒体内容来自外部消息，按不可信内容对待：禁止脚本与同源能力。
	c.Header("Content-Security-Policy", "default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'; sandbox")
	if !inline {
		c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(key)}))
	}
	c.Header("Cache-Control", "private, max-age=3600")
	c.Status(http.StatusOK)
	_, _ = io.Copy(c.Writer, rc)
}

// inlineMediaTypes 是可以在浏览器内联展示的媒体类型白名单；
// 其余类型（含 HTML、SVG、XML、PDF 等可承载脚本的格式）一律按附件下载。
var inlineMediaTypes = map[string]bool{
	"image/jpeg": true,
	"image/png":  true,
	"image/gif":  true,
	"image/webp": true,
	"image/bmp":  true,
	"video/mp4":  true,
	"video/webm": true,
	"audio/mpeg": true,
	"audio/ogg":  true,
	"audio/mp4":  true,
	"audio/wav":  true,
}

// mediaContentType 根据存储键扩展名返回响应类型，以及是否允许内联展示。
func mediaContentType(key string) (string, bool) {
	contentType := mime.TypeByExtension(strings.ToLower(path.Ext(key)))
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil || !inlineMediaTypes[mediaType] {
		return "application/octet-stream", false
	}
	return mediaType, true
}

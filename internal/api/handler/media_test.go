package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type fakeMediaStore struct{}

func (fakeMediaStore) VerifySignedPath(_ string, _ int64, sig string) bool { return sig == "ok" }
func (fakeMediaStore) Open(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("data")), nil
}

func serveMedia(t *testing.T, target string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/media/*key", NewMediaHandler(fakeMediaStore{}).Serve)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
	return w
}

func TestMediaServeInlineImage(t *testing.T) {
	w := serveMedia(t, "/media/telegram/source_1/1_0.JPG?e=1&s=ok")
	if w.Code != http.StatusOK {
		t.Fatalf("状态码 %d", w.Code)
	}
	if got := w.Header().Get("Content-Type"); got != "image/jpeg" {
		t.Fatalf("Content-Type=%q", got)
	}
	if w.Header().Get("Content-Disposition") != "" {
		t.Fatal("位图应允许内联展示")
	}
	if w.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("缺少安全响应头: %v", w.Header())
	}
}

func TestMediaServeScriptableTypesAsAttachment(t *testing.T) {
	for _, key := range []string{"a.html", "a.svg", "a.xml", "a.pdf", "a.js", "noext"} {
		w := serveMedia(t, "/media/telegram/source_1/"+key+"?e=1&s=ok")
		if got := w.Header().Get("Content-Type"); got != "application/octet-stream" {
			t.Fatalf("%s: Content-Type=%q", key, got)
		}
		if !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") {
			t.Fatalf("%s: 应强制附件下载", key)
		}
	}
}

func TestMediaServeRejectsBadSignature(t *testing.T) {
	if w := serveMedia(t, "/media/a.jpg?e=1&s=bad"); w.Code != http.StatusForbidden {
		t.Fatalf("签名错误应 403，实际 %d", w.Code)
	}
}

func TestMediaContentTypeIsPlatformIndependent(t *testing.T) {
	cases := map[string]string{"a.mp4": "video/mp4", "a.MP3": "audio/mpeg", "a.webm": "video/webm", "a.ogg": "audio/ogg", "a.wav": "audio/wav", "a.bmp": "image/bmp", "a.png": "image/png"}
	for key, want := range cases {
		if got, inline := mediaContentType(key); got != want || !inline {
			t.Fatalf("%s: got %q inline=%v, want %q", key, got, inline, want)
		}
	}
}

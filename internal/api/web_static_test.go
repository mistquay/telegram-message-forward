package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestWebStaticCacheHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "index-abc123.js"), []byte("console.log(1)"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	mountWebStatic(r, dir, nil)

	cases := []struct{ path, want string }{
		{"/assets/index-abc123.js", "public, max-age=31536000, immutable"},
		{"/", "no-cache"},
		{"/flows", "no-cache"},
		// 发版后旧的哈希文件不存在时回落到 index.html，不能被长期缓存。
		{"/assets/missing-old.js", "no-cache"},
	}
	for _, c := range cases {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, c.path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%s status = %d", c.path, w.Code)
		}
		if got := w.Header().Get("Cache-Control"); got != c.want {
			t.Fatalf("%s Cache-Control = %q, want %q", c.path, got, c.want)
		}
	}
}

package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"telegram-message-forward/internal/api/middleware"
)

func cookieRequest(t *testing.T, r http.Handler, method, path string, cookie *http.Cookie, csrf bool, body any) *httptest.ResponseRecorder {
	t.Helper()
	var payload []byte
	if body != nil {
		payload, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if csrf {
		req.Header.Set(middleware.CSRFHeader, "1")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func sessionCookie(t *testing.T, w *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if c.Name == middleware.SessionCookieName {
			return c
		}
	}
	t.Fatalf("响应未设置会话 Cookie: %v", w.Header())
	return nil
}

// 浏览器会话通过 HttpOnly Cookie 维持；写操作必须携带 CSRF 头；退出后 Cookie 失效。
func TestSessionCookieFlow(t *testing.T) {
	r := buildRouter(t, true, newFakeTokenRepo())
	w := cookieRequest(t, r, http.MethodPost, "/api/v1/auth/bootstrap", nil, false,
		map[string]any{"username": "admin", "password": "secret-password-123", "setup_code": testSetupCode})
	if w.Code != http.StatusCreated {
		t.Fatalf("初始化失败: %d %s", w.Code, w.Body.String())
	}
	cookie := sessionCookie(t, w)
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" {
		t.Fatalf("会话 Cookie 属性不正确: %+v", cookie)
	}

	if w := cookieRequest(t, r, http.MethodGet, "/api/v1/sinks", cookie, false, nil); w.Code != http.StatusOK {
		t.Fatalf("Cookie 会话读取应成功，实际 %d", w.Code)
	}
	if w := cookieRequest(t, r, http.MethodGet, "/api/v1/auth/me", cookie, false, nil); !bytes.Contains(w.Body.Bytes(), []byte(`"authenticated":true`)) {
		t.Fatalf("Cookie 会话应被识别为已登录: %s", w.Body.String())
	}

	sink := map[string]any{"type": "webhook", "name": "cookie-sink", "config": map[string]any{"url": "http://example.com/hook"}}
	if w := cookieRequest(t, r, http.MethodPost, "/api/v1/sinks", cookie, false, sink); w.Code != http.StatusForbidden {
		t.Fatalf("缺少 CSRF 头的写操作应 403，实际 %d", w.Code)
	}
	// 测试路由未注册渠道插件，业务层会返回 400；这里只验证鉴权与 CSRF 校验已放行。
	if w := cookieRequest(t, r, http.MethodPost, "/api/v1/sinks", cookie, true, sink); w.Code == http.StatusUnauthorized || w.Code == http.StatusForbidden {
		t.Fatalf("携带 CSRF 头的写操作应通过鉴权，实际 %d %s", w.Code, w.Body.String())
	}

	if w := cookieRequest(t, r, http.MethodPost, "/api/v1/auth/logout", cookie, false, nil); w.Code != http.StatusForbidden {
		t.Fatalf("缺少 CSRF 头的退出应 403，实际 %d", w.Code)
	}
	w = cookieRequest(t, r, http.MethodPost, "/api/v1/auth/logout", cookie, true, nil)
	if w.Code != http.StatusNoContent {
		t.Fatalf("退出应 204，实际 %d", w.Code)
	}
	if cleared := sessionCookie(t, w); cleared.MaxAge >= 0 {
		t.Fatalf("退出应清除 Cookie: %+v", cleared)
	}
	if w := cookieRequest(t, r, http.MethodGet, "/api/v1/sinks", cookie, false, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("退出后旧 Cookie 应失效，实际 %d", w.Code)
	}
}

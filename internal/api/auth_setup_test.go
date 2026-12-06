package api_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	apptoken "telegram-message-forward/internal/app/apitoken"
	appauth "telegram-message-forward/internal/app/auth"
)

// 首次初始化必须提供正确的初始化码，且初始密码遵循与改密一致的强度要求。
func TestBootstrapRequiresSetupCodeAndStrongPassword(t *testing.T) {
	r := buildRouter(t, true, newFakeTokenRepo())
	const path = "/api/v1/auth/bootstrap"

	cases := []struct {
		name string
		body map[string]any
		want int
	}{
		{"缺少初始化码", map[string]any{"username": "admin", "password": "secret-password-123"}, http.StatusForbidden},
		{"初始化码错误", map[string]any{"username": "admin", "password": "secret-password-123", "setup_code": "WRONG"}, http.StatusForbidden},
		{"密码过短", map[string]any{"username": "admin", "password": "short", "setup_code": testSetupCode}, http.StatusBadRequest},
		{"用户名含空白", map[string]any{"username": "ad min", "password": "secret-password-123", "setup_code": testSetupCode}, http.StatusBadRequest},
		{"用户名为空", map[string]any{"username": "  ", "password": "secret-password-123", "setup_code": testSetupCode}, http.StatusBadRequest},
	}
	for _, c := range cases {
		if code, _ := do(t, r, http.MethodPost, path, "", c.body); code != c.want {
			t.Fatalf("%s: 期望 %d，实际 %d", c.name, c.want, code)
		}
	}
	// 初始化码大小写与首尾空白不敏感。
	body := map[string]any{"username": "admin", "password": "secret-password-123", "setup_code": "  test-setup-code "}
	if code, _ := do(t, r, http.MethodPost, path, "", body); code != http.StatusCreated {
		t.Fatalf("正确初始化码应创建成功，实际 %d", code)
	}
	if code, _ := do(t, r, http.MethodPost, path, "", body); code != http.StatusConflict {
		t.Fatalf("已初始化后应返回 409，实际 %d", code)
	}
}

func TestEnsureSetupCodeGeneratesUntilAdminExists(t *testing.T) {
	ctx := context.Background()
	tokens := newFakeTokenRepo()
	svc := appauth.NewService(newFakeAdminRepo(), tokens, apptoken.NewService(tokens), true)

	code, needed, generated, err := svc.EnsureSetupCode(ctx)
	if err != nil || !needed || !generated {
		t.Fatalf("无管理员时应生成初始化码: needed=%v generated=%v err=%v", needed, generated, err)
	}
	if !regexp.MustCompile(`^[A-Z2-9]{4}-[A-Z2-9]{4}-[A-Z2-9]{4}$`).MatchString(code) {
		t.Fatalf("初始化码格式不正确: %q", code)
	}
	again, _, generatedAgain, _ := svc.EnsureSetupCode(ctx)
	if again != code || generatedAgain {
		t.Fatal("同一进程内初始化码应保持不变")
	}
	if _, err := svc.Bootstrap(ctx, "admin", "secret-password-123", "WRONG-CODE"); !errors.Is(err, appauth.ErrSetupCode) {
		t.Fatalf("错误初始化码应被拒绝: %v", err)
	}
	if _, err := svc.Bootstrap(ctx, "admin", "secret-password-123", code); err != nil {
		t.Fatal(err)
	}
	if _, needed, _, err := svc.EnsureSetupCode(ctx); err != nil || needed {
		t.Fatalf("已有管理员后不再需要初始化码: needed=%v err=%v", needed, err)
	}
}

// 未配置也未生成初始化码时，初始化入口保持关闭。
func TestBootstrapWithoutPreparedSetupCodeIsRejected(t *testing.T) {
	tokens := newFakeTokenRepo()
	svc := appauth.NewService(newFakeAdminRepo(), tokens, apptoken.NewService(tokens), true)
	if _, err := svc.Bootstrap(context.Background(), "admin", "secret-password-123", ""); !errors.Is(err, appauth.ErrSetupCode) {
		t.Fatalf("未准备初始化码时应拒绝: %v", err)
	}
}

// 同一来源连续输错密码后返回 429 与 Retry-After，且不再进行密码校验。
func TestLoginLockoutReturnsTooManyRequests(t *testing.T) {
	r := buildRouter(t, true, newFakeTokenRepo())
	body := map[string]any{"username": "admin", "password": "secret-password-123", "setup_code": testSetupCode}
	if code, _ := do(t, r, http.MethodPost, "/api/v1/auth/bootstrap", "", body); code != http.StatusCreated {
		t.Fatalf("初始化失败: %d", code)
	}
	wrong := map[string]any{"username": "admin", "password": "wrong-password"}
	for i := 0; i < 5; i++ {
		if code, _ := do(t, r, http.MethodPost, "/api/v1/auth/login", "", wrong); code != http.StatusUnauthorized {
			t.Fatalf("第 %d 次错误密码应 401，实际 %d", i+1, code)
		}
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"username":"admin","password":"secret-password-123"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Fatalf("锁定期内应返回 429 与 Retry-After，实际 %d %v", w.Code, w.Header())
	}
}

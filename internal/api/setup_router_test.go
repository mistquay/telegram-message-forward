package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"telegram-message-forward/internal/api/handler"
	appsetup "telegram-message-forward/internal/app/setup"
)

func TestSetupRouterExposesWizardOnly(t *testing.T) {
	svc := appsetup.NewService(appsetup.Options{
		SetupCode:  "ABCD-EFGH-JKMN",
		NeedsSetup: true,
		DSNSource:  appsetup.SourceEnv,
		KeySource:  appsetup.SourceNone,
	})
	r := NewSetupRouter(SetupDeps{Setup: handler.NewSetupHandler(svc)})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/setup/status", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status code = %d", w.Code)
	}
	var body struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data["needs_setup"] != true || body.Data["database_source"] != "env" || body.Data["phase"] != "setup" {
		t.Fatalf("unexpected status: %v", body.Data)
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("auth endpoint in setup mode = %d, want 503", w.Code)
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/setup/database", strings.NewReader(`{"setup_code":"WRONG"}`)))
	if w.Code != http.StatusForbidden {
		t.Fatalf("wrong setup code = %d, want 403", w.Code)
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("healthz = %d", w.Code)
	}
}

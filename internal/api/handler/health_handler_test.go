package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	apphealth "telegram-message-forward/internal/app/health"
	domaindelivery "telegram-message-forward/internal/domain/delivery"
)

type okPinger struct{}

func (okPinger) PingContext(context.Context) error { return nil }

type emptyQueue struct{}

func (emptyQueue) CountQueue(context.Context) (int64, int64, int64, error)     { return 5, 0, 0, nil }
func (emptyQueue) Count(context.Context, domaindelivery.Status) (int64, error) { return 0, nil }
func (emptyQueue) OldestDueAt(context.Context) (*time.Time, error)             { return nil, nil }

func TestReadyzAndMetrics(t *testing.T) {
	gin.SetMode(gin.TestMode)
	held := false
	h := NewHealthHandler(apphealth.NewService(apphealth.Deps{
		DB: okPinger{}, Queue: emptyQueue{}, LockHeld: func() bool { return held },
		RunnerStatuses: func() []string { return []string{"running"} },
	}))
	r := gin.New()
	r.GET("/readyz", h.Ready)
	r.GET("/metrics", h.Metrics)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("未持锁时应返回 503，实际 %d", w.Code)
	}
	held = true
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("就绪时应返回 200，实际 %d", w.Code)
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := w.Body.String()
	for _, want := range []string{"tmf_database_up 1", `tmf_delivery_tasks{status="pending"} 5`, `tmf_source_runners{status="running"} 1`} {
		if !strings.Contains(body, want) {
			t.Fatalf("指标缺少 %q:\n%s", want, body)
		}
	}
}

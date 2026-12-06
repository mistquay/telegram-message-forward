// Package handler 实现 HTTP handler。
//
// handler 只处理 HTTP 协议与 DTO，调用 app service，不直接访问 GORM。
package handler

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	apphealth "telegram-message-forward/internal/app/health"
)

// HealthHandler 提供存活、就绪检查与运行指标。
type HealthHandler struct {
	svc *apphealth.Service
}

// NewHealthHandler 创建健康检查 handler。svc 为空时只提供存活检查。
func NewHealthHandler(svc ...*apphealth.Service) *HealthHandler {
	h := &HealthHandler{}
	if len(svc) > 0 {
		h.svc = svc[0]
	}
	return h
}

// Health 返回服务存活状态（进程可响应即视为存活）。
func (h *HealthHandler) Health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// Ready GET /readyz：数据库可用且持有单实例锁时返回 200，否则 503。
func (h *HealthHandler) Ready(c *gin.Context) {
	if h.svc == nil {
		c.JSON(http.StatusOK, gin.H{"status": "ready"})
		return
	}
	r := h.svc.Ready(c.Request.Context())
	checks := gin.H{}
	for _, check := range r.Checks {
		if check.OK {
			checks[check.Name] = "ok"
		} else {
			checks[check.Name] = check.Error
		}
	}
	status, code := "ready", http.StatusOK
	if !r.Ready {
		status, code = "not_ready", http.StatusServiceUnavailable
	}
	c.JSON(code, gin.H{"status": status, "checks": checks})
}

// Metrics GET /api/v1/metrics：Prometheus 文本格式的运行指标（需鉴权）。
func (h *HealthHandler) Metrics(c *gin.Context) {
	if h.svc == nil {
		c.Status(http.StatusNotFound)
		return
	}
	m := h.svc.Collect(c.Request.Context())
	var b strings.Builder
	gauge := func(name, help string) {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s gauge\n", name, help, name)
	}
	boolValue := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	gauge("tmf_database_up", "Whether the database is reachable.")
	fmt.Fprintf(&b, "tmf_database_up %d\n", boolValue(m.DatabaseUp))
	gauge("tmf_runtime_lock_held", "Whether this instance holds the single-instance lock.")
	fmt.Fprintf(&b, "tmf_runtime_lock_held %d\n", boolValue(m.RuntimeLockHeld))
	if !m.QueueStatsFailure && m.DatabaseUp {
		gauge("tmf_delivery_tasks", "Delivery tasks by status.")
		fmt.Fprintf(&b, "tmf_delivery_tasks{status=\"pending\"} %d\n", m.Pending)
		fmt.Fprintf(&b, "tmf_delivery_tasks{status=\"processing\"} %d\n", m.Processing)
		fmt.Fprintf(&b, "tmf_delivery_tasks{status=\"retrying\"} %d\n", m.Retrying)
		fmt.Fprintf(&b, "tmf_delivery_tasks{status=\"dead\"} %d\n", m.Dead)
		gauge("tmf_delivery_oldest_due_age_seconds", "Age of the oldest delivery task waiting to be processed.")
		fmt.Fprintf(&b, "tmf_delivery_oldest_due_age_seconds %.0f\n", m.OldestDueAgeSecs)
	}
	gauge("tmf_source_runners", "Source runners by status.")
	for _, status := range m.SortedRunnerStatuses() {
		fmt.Fprintf(&b, "tmf_source_runners{status=%q} %d\n", status, m.RunnersByStatus[status])
	}
	c.Data(http.StatusOK, "text/plain; version=0.0.4; charset=utf-8", []byte(b.String()))
}

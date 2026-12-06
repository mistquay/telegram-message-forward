// Package health 提供就绪检查与运行指标。
package health

import (
	"context"
	"sort"
	"time"

	domaindelivery "telegram-message-forward/internal/domain/delivery"
)

// Pinger 检查数据库连通性（*sql.DB 满足该接口）。
type Pinger interface {
	PingContext(ctx context.Context) error
}

// QueueStats 提供投递队列统计。
type QueueStats interface {
	CountQueue(ctx context.Context) (pending, processing, retrying int64, err error)
	Count(ctx context.Context, status domaindelivery.Status) (int64, error)
	// OldestDueAt 返回最早一条已到期待处理任务的创建时间；没有时返回 nil。
	OldestDueAt(ctx context.Context) (*time.Time, error)
}

// Deps 汇总健康检查依赖。函数型依赖由装配层提供，避免反向依赖 bootstrap。
type Deps struct {
	DB    Pinger
	Queue QueueStats
	// LockHeld 返回运行时单实例锁当前是否确认持有。
	LockHeld func() bool
	// RunnerStatuses 返回各 source 的 runner 状态（running / error 等）。
	RunnerStatuses func() []string
	Now            func() time.Time
}

// Service 是健康检查服务。
type Service struct {
	deps Deps
}

// NewService 创建健康检查服务。
func NewService(deps Deps) *Service {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	return &Service{deps: deps}
}

// Check 是单项检查结果。
type Check struct {
	Name  string
	OK    bool
	Error string
}

// Readiness 是就绪检查结果：数据库可用且持有单实例锁时才算就绪。
type Readiness struct {
	Ready  bool
	Checks []Check
}

const checkTimeout = 2 * time.Second

// Ready 执行就绪检查。
func (s *Service) Ready(ctx context.Context) Readiness {
	out := Readiness{Ready: true}
	add := func(c Check) {
		out.Checks = append(out.Checks, c)
		if !c.OK {
			out.Ready = false
		}
	}

	db := Check{Name: "database", OK: true}
	if s.deps.DB != nil {
		pingCtx, cancel := context.WithTimeout(ctx, checkTimeout)
		if err := s.deps.DB.PingContext(pingCtx); err != nil {
			db.OK, db.Error = false, "数据库不可用"
		}
		cancel()
	}
	add(db)

	if s.deps.LockHeld != nil {
		lock := Check{Name: "runtime_lock", OK: s.deps.LockHeld()}
		if !lock.OK {
			lock.Error = "未确认持有单实例锁"
		}
		add(lock)
	}
	return out
}

// Metrics 是运行指标快照。
type Metrics struct {
	DatabaseUp        bool
	RuntimeLockHeld   bool
	Pending           int64
	Processing        int64
	Retrying          int64
	Dead              int64
	OldestDueAgeSecs  float64
	RunnersByStatus   map[string]int
	QueueStatsFailure bool
}

// Collect 采集运行指标。队列统计失败不影响其他指标输出。
func (s *Service) Collect(ctx context.Context) Metrics {
	ready := s.Ready(ctx)
	m := Metrics{RunnersByStatus: map[string]int{}}
	for _, c := range ready.Checks {
		switch c.Name {
		case "database":
			m.DatabaseUp = c.OK
		case "runtime_lock":
			m.RuntimeLockHeld = c.OK
		}
	}
	if s.deps.LockHeld == nil {
		m.RuntimeLockHeld = true
	}

	if s.deps.Queue != nil && m.DatabaseUp {
		qctx, cancel := context.WithTimeout(ctx, checkTimeout)
		defer cancel()
		var err error
		m.Pending, m.Processing, m.Retrying, err = s.deps.Queue.CountQueue(qctx)
		if err == nil {
			m.Dead, err = s.deps.Queue.Count(qctx, domaindelivery.StatusDead)
		}
		var oldest *time.Time
		if err == nil {
			oldest, err = s.deps.Queue.OldestDueAt(qctx)
		}
		if err != nil {
			m.QueueStatsFailure = true
		} else if oldest != nil {
			m.OldestDueAgeSecs = max(s.deps.Now().Sub(*oldest).Seconds(), 0)
		}
	}

	if s.deps.RunnerStatuses != nil {
		for _, status := range s.deps.RunnerStatuses() {
			m.RunnersByStatus[status]++
		}
	}
	return m
}

// SortedRunnerStatuses 返回按名称排序的 runner 状态键，便于稳定输出。
func (m Metrics) SortedRunnerStatuses() []string {
	keys := make([]string, 0, len(m.RunnersByStatus))
	for k := range m.RunnersByStatus {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

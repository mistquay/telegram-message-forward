package health

import (
	"context"
	"errors"
	"testing"
	"time"

	domaindelivery "telegram-message-forward/internal/domain/delivery"
)

type fakePinger struct{ err error }

func (p fakePinger) PingContext(context.Context) error { return p.err }

type fakeQueue struct {
	oldest *time.Time
	err    error
}

func (q fakeQueue) CountQueue(context.Context) (int64, int64, int64, error) { return 3, 1, 2, q.err }
func (q fakeQueue) Count(context.Context, domaindelivery.Status) (int64, error) {
	return 4, nil
}
func (q fakeQueue) OldestDueAt(context.Context) (*time.Time, error) { return q.oldest, nil }

func TestReadyRequiresDatabaseAndLock(t *testing.T) {
	held := true
	svc := NewService(Deps{DB: fakePinger{}, LockHeld: func() bool { return held }})
	if r := svc.Ready(context.Background()); !r.Ready {
		t.Fatalf("数据库可用且持锁时应就绪: %+v", r)
	}
	held = false
	if r := svc.Ready(context.Background()); r.Ready {
		t.Fatal("未持锁时不应就绪")
	}
	svc = NewService(Deps{DB: fakePinger{err: errors.New("down")}})
	if r := svc.Ready(context.Background()); r.Ready || r.Checks[0].Error == "" {
		t.Fatalf("数据库不可用时不应就绪: %+v", r)
	}
}

func TestCollectMetrics(t *testing.T) {
	now := time.Unix(1_700_000_100, 0)
	oldest := now.Add(-90 * time.Second)
	svc := NewService(Deps{
		DB: fakePinger{}, Queue: fakeQueue{oldest: &oldest},
		LockHeld:       func() bool { return true },
		RunnerStatuses: func() []string { return []string{"running", "running", "error"} },
		Now:            func() time.Time { return now },
	})
	m := svc.Collect(context.Background())
	if !m.DatabaseUp || !m.RuntimeLockHeld || m.Pending != 3 || m.Processing != 1 || m.Retrying != 2 || m.Dead != 4 {
		t.Fatalf("指标不正确: %+v", m)
	}
	if m.OldestDueAgeSecs != 90 || m.RunnersByStatus["running"] != 2 || m.RunnersByStatus["error"] != 1 {
		t.Fatalf("积压时长或 runner 统计不正确: %+v", m)
	}
}

func TestCollectSkipsQueueWhenDatabaseDown(t *testing.T) {
	svc := NewService(Deps{DB: fakePinger{err: errors.New("down")}, Queue: fakeQueue{err: errors.New("unused")}})
	m := svc.Collect(context.Background())
	if m.DatabaseUp || m.QueueStatsFailure || m.Pending != 0 {
		t.Fatalf("数据库不可用时不应查询队列: %+v", m)
	}
}

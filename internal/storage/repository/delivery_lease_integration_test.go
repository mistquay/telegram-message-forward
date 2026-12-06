package repository_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	domaindelivery "telegram-message-forward/internal/domain/delivery"
	domainmessage "telegram-message-forward/internal/domain/message"
	"telegram-message-forward/internal/storage/pgtest"
	"telegram-message-forward/internal/storage/repository"

	"gorm.io/gorm"
)

func createLeaseTestTasks(t *testing.T, db *gorm.DB, n int, maxAttempts int) *repository.DeliveryRepository {
	t.Helper()
	ctx := context.Background()
	var sinkID int64
	if err := db.Raw("INSERT INTO sinks (type, name) VALUES ('webhook', 'lease-test') RETURNING id").Scan(&sinkID).Error; err != nil {
		t.Fatal(err)
	}
	repo := repository.NewDeliveryRepository(db)
	for i := 0; i < n; i++ {
		task := &domaindelivery.Task{
			SinkID: sinkID, OriginType: "ai_digest", OriginID: int64(i + 1),
			Status: domaindelivery.StatusPending, MaxAttempts: maxAttempts,
			MessageSnapshot: &domainmessage.NormalizedMessage{Text: "lease"},
		}
		if err := repo.Create(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

// 并发领取不会重复分配同一任务。
func TestDeliveryClaimIsExclusiveUnderConcurrency(t *testing.T) {
	db := pgtest.Open(t)
	repo := createLeaseTestTasks(t, db, 20, 3)
	ctx := context.Background()

	var mu sync.Mutex
	seen := map[int64]string{}
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func(worker string) {
			defer wg.Done()
			for {
				tasks, err := repo.Claim(ctx, worker, 1)
				if err != nil {
					t.Error(err)
					return
				}
				if len(tasks) == 0 {
					return
				}
				mu.Lock()
				if prev, ok := seen[tasks[0].ID]; ok {
					t.Errorf("任务 %d 被 %s 与 %s 重复领取", tasks[0].ID, prev, worker)
				}
				seen[tasks[0].ID] = worker
				mu.Unlock()
			}
		}(string(rune('a' + w)))
	}
	wg.Wait()
	if len(seen) != 20 {
		t.Fatalf("应领取全部 20 条任务，实际 %d", len(seen))
	}
}

// 超时被回收后，原 worker 的迟到写回被拒绝，不能覆盖新的处理结果。
func TestDeliveryStaleWorkerCannotOverwriteRecoveredTask(t *testing.T) {
	db := pgtest.Open(t)
	repo := createLeaseTestTasks(t, db, 1, 3)
	ctx := context.Background()

	claimed, err := repo.Claim(ctx, "old-worker", 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("领取失败: %v", err)
	}
	stale := claimed[0]

	n, err := repo.RecoverStale(ctx, time.Now().Add(time.Minute))
	if err != nil || n != 1 {
		t.Fatalf("应回收 1 条: n=%d err=%v", n, err)
	}
	got, _ := repo.GetByID(ctx, stale.ID)
	if got.Status != domaindelivery.StatusRetrying || got.AttemptCount != 1 || got.LockedBy != "" {
		t.Fatalf("回收应计一次尝试并回到 retrying: %+v", got)
	}

	reclaimed, err := repo.Claim(ctx, "new-worker", 1)
	if err != nil || len(reclaimed) != 1 {
		t.Fatalf("回收后的任务应可立即重新领取: %v", err)
	}

	stale.Status = domaindelivery.StatusSuccess
	if err := repo.UpdateStatus(ctx, stale); !errors.Is(err, domaindelivery.ErrLeaseLost) {
		t.Fatalf("旧 worker 写回应返回 ErrLeaseLost，实际 %v", err)
	}
	if err := repo.UpdateProgress(ctx, stale.ID, "old-worker", map[string]bool{"part:0": true}); !errors.Is(err, domaindelivery.ErrLeaseLost) {
		t.Fatalf("旧 worker 写进度应返回 ErrLeaseLost，实际 %v", err)
	}

	current := reclaimed[0]
	current.Status = domaindelivery.StatusSuccess
	if err := repo.UpdateStatus(ctx, current); err != nil {
		t.Fatalf("当前持有者写回应成功: %v", err)
	}
	got, _ = repo.GetByID(ctx, stale.ID)
	if got.Status != domaindelivery.StatusSuccess {
		t.Fatalf("最终状态应为 success: %+v", got)
	}
}

// 反复回收会累计尝试次数并最终进入 dead，避免毒任务无限循环。
func TestDeliveryRecoverStaleDeadAfterMaxAttempts(t *testing.T) {
	db := pgtest.Open(t)
	repo := createLeaseTestTasks(t, db, 1, 2)
	ctx := context.Background()

	for i := 0; i < 2; i++ {
		if tasks, err := repo.Claim(ctx, "w", 1); err != nil || len(tasks) != 1 {
			t.Fatalf("第 %d 次领取失败: %v", i+1, err)
		}
		if _, err := repo.RecoverStale(ctx, time.Now().Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	var task struct {
		Status       string
		AttemptCount int
		LastError    string
	}
	if err := db.Raw("SELECT status, attempt_count, last_error FROM delivery_tasks LIMIT 1").Scan(&task).Error; err != nil {
		t.Fatal(err)
	}
	if task.Status != "dead" || task.AttemptCount != 2 || task.LastError == "" {
		t.Fatalf("达到上限后应置为 dead: %+v", task)
	}
}

// 手动重试至少给予 MinRequeueAttempts 次机会，兼容历史上 max_attempts=0 的任务。
func TestDeliveryRequeueRaisesZeroMaxAttempts(t *testing.T) {
	db := pgtest.Open(t)
	repo := createLeaseTestTasks(t, db, 1, 3)
	ctx := context.Background()
	if err := db.Exec("UPDATE delivery_tasks SET status = 'cancelled', max_attempts = 0").Error; err != nil {
		t.Fatal(err)
	}
	var id int64
	_ = db.Raw("SELECT id FROM delivery_tasks LIMIT 1").Scan(&id).Error
	if err := repo.Requeue(ctx, id); err != nil {
		t.Fatal(err)
	}
	got, _ := repo.GetByID(ctx, id)
	if got.Status != domaindelivery.StatusPending || got.MaxAttempts != domaindelivery.MinRequeueAttempts {
		t.Fatalf("重试后应 pending 且 max_attempts=%d: %+v", domaindelivery.MinRequeueAttempts, got)
	}
}

func TestDeliveryOldestDueAt(t *testing.T) {
	db := pgtest.Open(t)
	repo := repository.NewDeliveryRepository(db)
	ctx := context.Background()
	if oldest, err := repo.OldestDueAt(ctx); err != nil || oldest != nil {
		t.Fatalf("空队列应返回 nil: %v %v", oldest, err)
	}
	createLeaseTestTasks(t, db, 2, 3)
	if err := db.Exec("UPDATE delivery_tasks SET created_at = now() - interval '10 minutes' WHERE origin_id = 1").Error; err != nil {
		t.Fatal(err)
	}
	oldest, err := repo.OldestDueAt(ctx)
	if err != nil || oldest == nil || time.Since(*oldest) < 9*time.Minute {
		t.Fatalf("应返回最早任务的创建时间: %v %v", oldest, err)
	}
	// 未到期的 retrying 任务不计入积压。
	if err := db.Exec("UPDATE delivery_tasks SET status = 'retrying', next_retry_at = now() + interval '1 hour'").Error; err != nil {
		t.Fatal(err)
	}
	if oldest, err := repo.OldestDueAt(ctx); err != nil || oldest != nil {
		t.Fatalf("未到期的重试任务不应计入: %v %v", oldest, err)
	}
}

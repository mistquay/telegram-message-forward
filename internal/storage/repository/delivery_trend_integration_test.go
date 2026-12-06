package repository_test

import (
	"context"
	"testing"
	"time"

	domaindelivery "telegram-message-forward/internal/domain/delivery"
	domainmessage "telegram-message-forward/internal/domain/message"
	"telegram-message-forward/internal/storage/pgtest"
	"telegram-message-forward/internal/storage/repository"
)

// 按小时统计投递数量：成功、失败（failed/dead）分别计数，cancelled 不计入。
func TestDeliveryHourlyTrendSince(t *testing.T) {
	db := pgtest.Open(t)
	ctx := context.Background()
	var sinkID int64
	if err := db.Raw("INSERT INTO sinks (type, name) VALUES ('webhook', 'trend-test') RETURNING id").Scan(&sinkID).Error; err != nil {
		t.Fatal(err)
	}
	repo := repository.NewDeliveryRepository(db)
	statuses := []domaindelivery.Status{
		domaindelivery.StatusSuccess, domaindelivery.StatusSuccess, domaindelivery.StatusDead,
		domaindelivery.StatusCancelled, domaindelivery.StatusPending,
	}
	for i, st := range statuses {
		task := &domaindelivery.Task{
			SinkID: sinkID, OriginType: "ai_digest", OriginID: int64(i + 1),
			Status: st, MaxAttempts: 3,
			MessageSnapshot: &domainmessage.NormalizedMessage{Text: "trend"},
		}
		if err := repo.Create(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	// 再放一条两天前的任务，不应计入窗口。
	if err := db.Exec("UPDATE delivery_tasks SET created_at = now() - interval '2 days' WHERE origin_id = 5").Error; err != nil {
		t.Fatal(err)
	}

	rows, err := repo.HourlyTrendSince(ctx, time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var total, success, failed int64
	for _, r := range rows {
		total += r.Total
		success += r.Success
		failed += r.Failed
	}
	if total != 3 || success != 2 || failed != 1 {
		t.Fatalf("trend total=%d success=%d failed=%d, rows=%+v", total, success, failed, rows)
	}
}

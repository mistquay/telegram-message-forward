package repository_test

import (
	"context"
	"testing"

	domaindelivery "telegram-message-forward/internal/domain/delivery"
	domainmessage "telegram-message-forward/internal/domain/message"
	"telegram-message-forward/internal/storage/pgtest"
	"telegram-message-forward/internal/storage/repository"
)

// 批量查询投递尝试：按任务分组、组内按尝试序号排序，没有尝试的任务不出现在结果中。
func TestDeliveryListAttemptsByTaskIDs(t *testing.T) {
	db := pgtest.Open(t)
	ctx := context.Background()
	var sinkID int64
	if err := db.Raw("INSERT INTO sinks (type, name) VALUES ('webhook', 'attempts-test') RETURNING id").Scan(&sinkID).Error; err != nil {
		t.Fatal(err)
	}
	repo := repository.NewDeliveryRepository(db)
	ids := make([]int64, 0, 3)
	for i := 0; i < 3; i++ {
		task := &domaindelivery.Task{
			SinkID: sinkID, OriginType: "ai_digest", OriginID: int64(i + 1),
			Status: domaindelivery.StatusPending, MaxAttempts: 3,
			MessageSnapshot: &domainmessage.NormalizedMessage{Text: "attempts"},
		}
		if err := repo.Create(ctx, task); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, task.ID)
	}
	for _, a := range []*domaindelivery.Attempt{
		{DeliveryTaskID: ids[0], AttemptNo: 2, Status: domaindelivery.AttemptFailed},
		{DeliveryTaskID: ids[1], AttemptNo: 1, Status: domaindelivery.AttemptSuccess},
		{DeliveryTaskID: ids[0], AttemptNo: 1, Status: domaindelivery.AttemptFailed},
	} {
		if err := repo.AddAttempt(ctx, a); err != nil {
			t.Fatal(err)
		}
	}

	got, err := repo.ListAttemptsByTaskIDs(ctx, ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(got[ids[0]]) != 2 || got[ids[0]][0].AttemptNo != 1 || got[ids[0]][1].AttemptNo != 2 {
		t.Fatalf("任务 1 的尝试应按序号排序: %+v", got[ids[0]])
	}
	if len(got[ids[1]]) != 1 {
		t.Fatalf("任务 2 应有 1 次尝试: %+v", got[ids[1]])
	}
	if _, ok := got[ids[2]]; ok {
		t.Fatal("没有尝试的任务不应出现在结果中")
	}
	if empty, err := repo.ListAttemptsByTaskIDs(ctx, nil); err != nil || len(empty) != 0 {
		t.Fatalf("空 id 列表 = %v, %v", empty, err)
	}
}

package storage_test

import (
	"context"
	"testing"

	"telegram-message-forward/internal/storage"
	"telegram-message-forward/internal/storage/pgtest"
)

func TestRuntimeLockIsExclusiveAndReacquirable(t *testing.T) {
	db := pgtest.Open(t)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	first, ok, err := storage.TryAcquireRuntimeLock(ctx, sqlDB)
	if err != nil || !ok {
		t.Fatalf("首次获取应成功: ok=%v err=%v", ok, err)
	}
	if held, err := first.Held(ctx); err != nil || !held {
		t.Fatalf("持锁连接应确认持有: held=%v err=%v", held, err)
	}
	if _, ok, err := storage.TryAcquireRuntimeLock(ctx, sqlDB); err != nil || ok {
		t.Fatalf("锁被持有时再次获取应失败: ok=%v err=%v", ok, err)
	}
	if err := first.Release(); err != nil {
		t.Fatal(err)
	}
	if held, _ := first.Held(ctx); held {
		t.Fatal("释放后不应再报告持有")
	}
	second, ok, err := storage.TryAcquireRuntimeLock(ctx, sqlDB)
	if err != nil || !ok {
		t.Fatalf("释放后应可重新获取: ok=%v err=%v", ok, err)
	}
	_ = second.Release()
}

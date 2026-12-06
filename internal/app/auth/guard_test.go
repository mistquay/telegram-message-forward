package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

func newTestGuard(now *time.Time) *attemptGuard {
	g := newAttemptGuard()
	g.now = func() time.Time { return *now }
	return g
}

func TestGuardLocksSourceAfterConsecutiveFailures(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	g := newTestGuard(&now)
	keys := []string{ipKey("login", "198.51.100.7"), userKey("login", "admin")}
	thresholds := []int{ipFailureThreshold, usernameFailureThreshold}

	for i := 0; i < ipFailureThreshold; i++ {
		if err := g.allow(keys...); err != nil {
			t.Fatalf("第 %d 次尝试不应被锁定: %v", i+1, err)
		}
		g.fail(keys, thresholds)
	}
	var limited ErrTooManyAttempts
	if err := g.allow(keys...); !errors.As(err, &limited) || limited.RetryAfter != baseLockout {
		t.Fatalf("达到阈值后应锁定 %s: %v", baseLockout, err)
	}
	// 其他来源不受该来源锁定影响（用户名维度阈值更高）。
	if err := g.allow(ipKey("login", "203.0.113.9"), userKey("login", "admin")); err != nil {
		t.Fatalf("其他来源不应被锁定: %v", err)
	}
	now = now.Add(baseLockout + time.Second)
	if err := g.allow(keys...); err != nil {
		t.Fatalf("锁定期过后应允许重试: %v", err)
	}
	// 锁定后再次失败，锁定时间翻倍。
	g.fail(keys, thresholds)
	if err := g.allow(keys...); !errors.As(err, &limited) || limited.RetryAfter != 2*baseLockout {
		t.Fatalf("继续失败应指数退避: %v", err)
	}
	g.succeed(keys...)
	if err := g.allow(keys...); err != nil {
		t.Fatalf("成功登录后应清除失败记录: %v", err)
	}
}

func TestGuardLocksUsernameAcrossSources(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	g := newTestGuard(&now)
	thresholds := []int{ipFailureThreshold, usernameFailureThreshold}
	for i := 0; i < usernameFailureThreshold; i++ {
		keys := []string{ipKey("login", "10.0.0."+string(rune('a'+i))), userKey("login", "Admin")}
		g.fail(keys, thresholds)
	}
	if err := g.allow(ipKey("login", "192.0.2.1"), userKey("login", " admin ")); err == nil {
		t.Fatal("分散来源猜测同一用户名也应触发锁定")
	}
}

func TestLockoutIsCapped(t *testing.T) {
	if got := lockoutFor(100); got != maxLockout {
		t.Fatalf("锁定时长应封顶 %s，实际 %s", maxLockout, got)
	}
}

func TestHashSlotRespectsContext(t *testing.T) {
	g := newAttemptGuard()
	for i := 0; i < maxConcurrentHashChecks; i++ {
		g.hashSem <- struct{}{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := g.withHashSlot(ctx, func() { t.Fatal("槽位已满时不应执行") }); !errors.Is(err, context.Canceled) {
		t.Fatalf("应返回 ctx 错误: %v", err)
	}
}

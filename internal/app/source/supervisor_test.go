package source

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	pluginsource "telegram-message-forward/internal/plugin/source"
)

type statusPlugin struct {
	pluginsource.Plugin
	statuses []pluginsource.RunnerStatus
}

func (p *statusPlugin) RunnerStatuses() []pluginsource.RunnerStatus { return p.statuses }

func TestSuperviseRestartsFailedAccountWithBackoff(t *testing.T) {
	plugin := &statusPlugin{statuses: []pluginsource.RunnerStatus{{AccountID: 7, Status: "error"}}}
	var restarts []time.Time
	m := &Manager{plugins: map[string]pluginsource.Plugin{"telegram": plugin}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	now := time.Unix(1_700_000_000, 0)
	m.restart = func(context.Context, int64) error { restarts = append(restarts, now); return nil }
	states := map[int64]*restartState{}
	ctx := context.Background()

	m.superviseOnce(ctx, now, states)
	if len(restarts) != 0 {
		t.Fatal("首次发现异常应等待退避后再重启")
	}
	now = now.Add(restartBaseDelay)
	m.superviseOnce(ctx, now, states)
	if len(restarts) != 1 {
		t.Fatalf("退避到期后应重启一次，实际 %d", len(restarts))
	}
	now = now.Add(restartBaseDelay)
	m.superviseOnce(ctx, now, states)
	if len(restarts) != 1 {
		t.Fatal("重启失败后退避时间应翻倍")
	}
	now = now.Add(restartBaseDelay)
	m.superviseOnce(ctx, now, states)
	if len(restarts) != 2 {
		t.Fatalf("翻倍退避到期后应再次重启，实际 %d", len(restarts))
	}

	plugin.statuses = []pluginsource.RunnerStatus{{AccountID: 7, Status: "running"}}
	m.superviseOnce(ctx, now, states)
	if len(states) != 1 {
		t.Fatal("刚恢复运行时应保留退避记录")
	}
	now = now.Add(restartStableAfter)
	m.superviseOnce(ctx, now, states)
	if len(states) != 0 {
		t.Fatal("稳定运行满 10 分钟后应清除退避记录")
	}
}

// 重启后很快再次失败时，退避应继续增长而不是从最短间隔重新开始。
func TestSuperviseKeepsBackoffWhenRestartFailsQuickly(t *testing.T) {
	plugin := &statusPlugin{statuses: []pluginsource.RunnerStatus{{AccountID: 7, Status: "error"}}}
	restarts := 0
	m := &Manager{plugins: map[string]pluginsource.Plugin{"telegram": plugin}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	m.restart = func(context.Context, int64) error { restarts++; return nil }
	states := map[int64]*restartState{}
	ctx := context.Background()
	now := time.Unix(1_700_000_000, 0)

	m.superviseOnce(ctx, now, states)
	now = now.Add(restartBaseDelay)
	m.superviseOnce(ctx, now, states) // 第 1 次重启
	plugin.statuses = []pluginsource.RunnerStatus{{AccountID: 7, Status: "running"}}
	now = now.Add(30 * time.Second)
	m.superviseOnce(ctx, now, states) // 短暂运行
	plugin.statuses = []pluginsource.RunnerStatus{{AccountID: 7, Status: "error"}}
	now = now.Add(30 * time.Second)
	m.superviseOnce(ctx, now, states) // 再次失败：第 1 次重启后的退避为 2 分钟，尚未到期
	if restarts != 1 {
		t.Fatalf("快速失败后不应立即重启，实际重启 %d 次", restarts)
	}
	if st := states[7]; st == nil || st.attempts != 1 {
		t.Fatalf("应保留已有退避记录: %+v", st)
	}
}

// 授权失效不自动重启。
func TestSuperviseSkipsUnauthorizedAccounts(t *testing.T) {
	plugin := &statusPlugin{statuses: []pluginsource.RunnerStatus{{AccountID: 8, Status: "unauthorized"}}}
	m := &Manager{plugins: map[string]pluginsource.Plugin{"telegram": plugin}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	m.restart = func(context.Context, int64) error { t.Fatal("授权失效不应自动重启"); return nil }
	states := map[int64]*restartState{}
	now := time.Unix(1_700_000_000, 0)
	for i := 0; i < 5; i++ {
		m.superviseOnce(context.Background(), now.Add(time.Duration(i)*time.Hour), states)
	}
	if len(states) != 0 {
		t.Fatalf("授权失效不应记录退避: %+v", states)
	}
}

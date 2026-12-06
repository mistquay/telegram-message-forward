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
	if len(states) != 0 {
		t.Fatal("恢复运行后应清除退避记录")
	}
}

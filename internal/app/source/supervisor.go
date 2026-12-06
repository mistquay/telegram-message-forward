package source

import (
	"context"
	"time"

	pluginsource "telegram-message-forward/internal/plugin/source"
)

const (
	superviseInterval = time.Minute
	restartBaseDelay  = time.Minute
	restartMaxDelay   = 30 * time.Minute
)

// restartState 记录单个账号的自动重启退避。
type restartState struct {
	attempts int
	nextAt   time.Time
}

// Supervise 定期检查异常退出的账号监听，并按指数退避自动重启（1 分钟起，最长 30 分钟）。
// 账号恢复运行后清除退避记录。阻塞直到 ctx 取消。
func (m *Manager) Supervise(ctx context.Context) {
	ticker := time.NewTicker(superviseInterval)
	defer ticker.Stop()
	states := map[int64]*restartState{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.superviseOnce(ctx, time.Now(), states)
		}
	}
}

// superviseOnce 执行一轮检查，便于测试。
func (m *Manager) superviseOnce(ctx context.Context, now time.Time, states map[int64]*restartState) {
	failed := map[int64]bool{}
	running := map[int64]bool{}
	for _, plugin := range m.plugins {
		provider, ok := plugin.(pluginsource.RunnerStatusProvider)
		if !ok {
			continue
		}
		for _, status := range provider.RunnerStatuses() {
			if status.AccountID == 0 {
				continue
			}
			switch status.Status {
			case "error":
				failed[status.AccountID] = true
			case "running":
				running[status.AccountID] = true
			}
		}
	}
	for accountID := range states {
		if running[accountID] || !failed[accountID] {
			delete(states, accountID)
		}
	}
	for accountID := range failed {
		if running[accountID] {
			continue
		}
		st := states[accountID]
		if st == nil {
			st = &restartState{nextAt: now.Add(restartBaseDelay)}
			states[accountID] = st
			m.log.Warn("账号监听异常停止，将自动重启", "account", accountID, "after", restartBaseDelay)
			continue
		}
		if now.Before(st.nextAt) {
			continue
		}
		st.attempts++
		delay := restartBaseDelay
		for i := 0; i < st.attempts && delay < restartMaxDelay; i++ {
			delay *= 2
		}
		st.nextAt = now.Add(min(delay, restartMaxDelay))
		m.log.Info("自动重启账号监听", "account", accountID, "attempt", st.attempts)
		if err := m.startAccount(ctx, accountID); err != nil {
			m.log.Warn("自动重启账号监听失败", "account", accountID, "attempt", st.attempts, "next_after", min(delay, restartMaxDelay), "err", err)
		}
	}
}

// startAccount 便于测试替换。
func (m *Manager) startAccount(ctx context.Context, accountID int64) error {
	if m.restart != nil {
		return m.restart(ctx, accountID)
	}
	return m.StartAccount(ctx, accountID)
}

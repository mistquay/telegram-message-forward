package telegram

import (
	"errors"
	"fmt"
	"testing"

	"github.com/gotd/td/tgerr"

	pluginsource "telegram-message-forward/internal/plugin/source"
)

func TestExitedRunnerStatusStaysVisibleUntilSourcesStop(t *testing.T) {
	p := NewPlugin(Deps{})
	p.exited[7] = pluginsource.RunnerStatus{AccountID: 7, SourceIDs: []int64{1, 2}, Status: "error", SubscriptionCount: 2, LastError: "监听已异常停止"}

	statuses := p.RunnerStatuses()
	if len(statuses) != 1 || statuses[0].Status != "error" || statuses[0].LastError == "" {
		t.Fatalf("异常退出的 runner 应保留错误状态: %+v", statuses)
	}

	p.mu.Lock()
	p.forgetExitedSource(7, 1)
	p.mu.Unlock()
	if got := p.RunnerStatuses(); len(got) != 1 || len(got[0].SourceIDs) != 1 || got[0].SourceIDs[0] != 2 {
		t.Fatalf("停止的 source 应从异常记录移除: %+v", got)
	}

	p.mu.Lock()
	p.forgetExitedSource(7, 2)
	p.mu.Unlock()
	if got := p.RunnerStatuses(); len(got) != 0 {
		t.Fatalf("全部 source 停止后应清除异常记录: %+v", got)
	}
}

func TestIsAuthFailure(t *testing.T) {
	if !isAuthFailure(errNotAuthorized) || !isAuthFailure(fmt.Errorf("wrap: %w", errNotAuthorized)) {
		t.Fatal("未登录应视为授权失效")
	}
	if !isAuthFailure(tgerr.New(401, "AUTH_KEY_UNREGISTERED")) || !isAuthFailure(tgerr.New(401, "SESSION_REVOKED")) {
		t.Fatal("会话被吊销应视为授权失效")
	}
	if isAuthFailure(errors.New("connection reset")) || isAuthFailure(tgerr.New(420, "FLOOD_WAIT_10")) {
		t.Fatal("网络或限流错误不应视为授权失效")
	}
}

package ingest

import (
	"context"
	"errors"
	"testing"
	"time"

	"telegram-message-forward/internal/dispatch"
	domainflow "telegram-message-forward/internal/domain/flow"
	domainmessage "telegram-message-forward/internal/domain/message"
	"telegram-message-forward/internal/flowengine"
	"telegram-message-forward/internal/infra/clock"
)

// flakyFlowRepo 前 failures 次读取失败，之后返回空 Flow 列表。
type flakyFlowRepo struct {
	domainflow.Repository
	failures int
	calls    int
}

func (r *flakyFlowRepo) ListEnabledBySource(context.Context, int64) ([]*domainflow.Flow, error) {
	r.calls++
	if r.calls <= r.failures {
		return nil, errors.New("connection reset")
	}
	return nil, nil
}

func withFastRetry(t *testing.T) {
	t.Helper()
	old := processRetryDelays
	processRetryDelays = []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() { processRetryDelays = old })
}

func TestIngestRetriesTransientFlowLoadFailure(t *testing.T) {
	withFastRetry(t)
	flows := &flakyFlowRepo{failures: 2}
	svc := NewService(cursorMessageRepo{}, flows, flowengine.NewEngine(), dispatch.NewQueue(&editTaskRepo{}, 3), clock.System{}, testLogger())
	if err := svc.Ingest(context.Background(), &domainmessage.NormalizedMessage{SourceID: 1, ExternalMessageID: 5, Text: "hi"}); err != nil {
		t.Fatalf("瞬时失败重试后应成功: %v", err)
	}
	if flows.calls != 3 {
		t.Fatalf("应共尝试 3 次，实际 %d", flows.calls)
	}
}

func TestIngestRetryIsBounded(t *testing.T) {
	withFastRetry(t)
	flows := &flakyFlowRepo{failures: 100}
	svc := NewService(cursorMessageRepo{}, flows, flowengine.NewEngine(), dispatch.NewQueue(&editTaskRepo{}, 3), clock.System{}, testLogger())
	if err := svc.Ingest(context.Background(), &domainmessage.NormalizedMessage{SourceID: 1, ExternalMessageID: 6, Text: "hi"}); err == nil {
		t.Fatal("持续失败应返回错误")
	}
	if flows.calls != 1+len(processRetryDelays) {
		t.Fatalf("重试次数应有上限，实际调用 %d 次", flows.calls)
	}
}

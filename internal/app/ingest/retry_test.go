package ingest

import (
	"context"
	"errors"
	"testing"
	"time"

	"telegram-message-forward/internal/dispatch"
	"telegram-message-forward/internal/domain/decision"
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

type countingDecisions struct {
	decision.Repository
	records []decision.Record
}

func (r *countingDecisions) Create(_ context.Context, rec *decision.Record) error {
	r.records = append(r.records, *rec)
	return nil
}

// 重试过程中只在最终放弃时写入一条失败决策，避免统计重复计数。
func TestIngestRecordsFailureDecisionOnce(t *testing.T) {
	withFastRetry(t)
	decisions := &countingDecisions{}
	svc := NewService(cursorMessageRepo{}, &flakyFlowRepo{failures: 100}, flowengine.NewEngine(), dispatch.NewQueue(&editTaskRepo{}, 3), clock.System{}, testLogger()).
		UseDecisions(decisions)
	_ = svc.Ingest(context.Background(), &domainmessage.NormalizedMessage{SourceID: 1, ExternalMessageID: 7, Text: "hi"})
	if len(decisions.records) != 1 || decisions.records[0].Evaluation.Status != "error" {
		t.Fatalf("应只记录 1 条失败决策，实际 %+v", decisions.records)
	}
}

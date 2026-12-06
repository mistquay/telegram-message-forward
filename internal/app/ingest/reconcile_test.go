package ingest

import (
	"context"
	"testing"

	"telegram-message-forward/internal/dispatch"
	"telegram-message-forward/internal/domain/decision"
	domainmessage "telegram-message-forward/internal/domain/message"
	"telegram-message-forward/internal/flowengine"
	"telegram-message-forward/internal/infra/clock"
)

type fixedFinder struct {
	ids   []int64
	query decision.ReconcileQuery
}

func (f *fixedFinder) ReconcileCandidates(_ context.Context, q decision.ReconcileQuery) ([]int64, error) {
	f.query = q
	return f.ids, nil
}

type reconcileMessages struct{ cursorMessageRepo }

func (reconcileMessages) GetByID(_ context.Context, id int64) (*domainmessage.NormalizedMessage, error) {
	return &domainmessage.NormalizedMessage{ID: id, SourceID: 1, Text: "retry"}, nil
}

func TestReconcileReprocessesCandidatesWithReconcileTrigger(t *testing.T) {
	decisions := &countingDecisions{}
	finder := &fixedFinder{ids: []int64{11, 12}}
	svc := NewService(reconcileMessages{}, &flakyFlowRepo{}, flowengine.NewEngine(), dispatch.NewQueue(&editTaskRepo{}, 3), clock.System{}, testLogger()).
		UseDecisions(decisions).
		UseReconcile(finder)

	n, err := svc.Reconcile(context.Background())
	if err != nil || n != 2 {
		t.Fatalf("应补处理 2 条: n=%d err=%v", n, err)
	}
	if len(decisions.records) != 2 || decisions.records[0].Trigger != triggerReconcile {
		t.Fatalf("补处理决策应标记 reconcile: %+v", decisions.records)
	}
	q := finder.query
	if !q.ReceivedTo.After(q.ReceivedFrom) || q.MaxAttempts != reconcileMaxAttempts || len(q.Reasons) == 0 {
		t.Fatalf("查询条件不正确: %+v", q)
	}
}

func TestReconcileDisabledWithoutDecisions(t *testing.T) {
	svc := NewService(reconcileMessages{}, nil, nil, dispatch.NewQueue(&editTaskRepo{}, 3), clock.System{}, testLogger()).
		UseReconcile(&fixedFinder{ids: []int64{1}})
	if n, err := svc.Reconcile(context.Background()); n != 0 || err != nil {
		t.Fatalf("未启用决策记录时不应补处理: %d %v", n, err)
	}
}

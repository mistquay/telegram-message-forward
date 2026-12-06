package ingest

import (
	"context"
	"time"

	"telegram-message-forward/internal/domain/decision"
)

// ReconcileFinder 查找需要补处理的消息：落库后从未完成处理，或最近一次处理因瞬时原因失败。
type ReconcileFinder interface {
	ReconcileCandidates(ctx context.Context, q decision.ReconcileQuery) ([]int64, error)
}

// reconcilableReasons 是允许补处理的失败原因：均为数据库或事务层面的瞬时失败，与配置无关。
var reconcilableReasons = []string{"flow_load_failed", "dispatch_rolled_back", "dispatch_not_started", "dispatch_commit_unknown"}

const (
	reconcileWindow      = 12 * time.Hour
	reconcileSettleDelay = 5 * time.Minute
	reconcileMaxAttempts = 3
	reconcileBatch       = 50
	reconcileInterval    = 5 * time.Minute
)

// UseReconcile 注入补处理候选查询。
func (s *Service) UseReconcile(finder ReconcileFinder) *Service {
	s.reconcile = finder
	return s
}

// Reconcile 补处理近期处理失败或中断的消息，返回处理的条数。
// 消息与投递任务均幂等，补处理不会产生重复任务；每条消息最多补处理 reconcileMaxAttempts 次。
func (s *Service) Reconcile(ctx context.Context) (int, error) {
	if s.reconcile == nil || s.decisions == nil {
		return 0, nil
	}
	now := s.clock.Now()
	ids, err := s.reconcile.ReconcileCandidates(ctx, decision.ReconcileQuery{
		ReceivedFrom: now.Add(-reconcileWindow),
		ReceivedTo:   now.Add(-reconcileSettleDelay),
		Reasons:      reconcilableReasons,
		MaxAttempts:  reconcileMaxAttempts,
		Limit:        reconcileBatch,
	})
	if err != nil {
		return 0, err
	}
	done := 0
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		msg, err := s.messages.GetByID(ctx, id)
		if err != nil || msg == nil {
			s.log.Warn("补处理读取消息失败", "message_id", id, "err", err)
			continue
		}
		if err := s.processWithRetry(ctx, msg, false, triggerReconcile); err == nil {
			s.log.Info("消息补处理完成", "message_id", id, "source_id", msg.SourceID)
		}
		done++
	}
	return done, nil
}

// RunReconcile 定期执行补处理，阻塞直到 ctx 取消。
func (s *Service) RunReconcile(ctx context.Context) {
	if s.reconcile == nil {
		return
	}
	ticker := time.NewTicker(reconcileInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if n, err := s.Reconcile(ctx); err != nil {
				s.log.Warn("消息补处理查询失败", "err", err)
			} else if n > 0 {
				s.log.Info("本轮消息补处理结束", "count", n)
			}
		}
	}
}

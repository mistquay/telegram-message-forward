package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
	"telegram-message-forward/internal/domain/decision"
	"telegram-message-forward/internal/storage/model"
)

type DecisionRepository struct{ db *gorm.DB }

func NewDecisionRepository(db *gorm.DB) *DecisionRepository { return &DecisionRepository{db: db} }

func (r *DecisionRepository) Create(ctx context.Context, record *decision.Record) error {
	if record.Evaluation.Flows == nil {
		record.Evaluation.Flows = []decision.Flow{}
	}
	if record.Evaluation.Targets == nil {
		record.Evaluation.Targets = []decision.Target{}
	}
	ids := []int64{}
	seen := map[int64]bool{}
	counts := map[int64]*decision.FilterCount{}
	for _, flow := range record.Evaluation.Flows {
		for _, node := range flow.Nodes {
			for _, filter := range node.Filters {
				if counts[filter.ID] == nil {
					counts[filter.ID] = &decision.FilterCount{ID: filter.ID}
				}
				switch filter.Result.Status {
				case "passed":
					counts[filter.ID].Passed++
				case "blocked":
					counts[filter.ID].Blocked++
				case "error":
					counts[filter.ID].Errors++
				}
				if !seen[filter.ID] {
					ids = append(ids, filter.ID)
					seen[filter.ID] = true
				}
			}
		}
	}
	record.Evaluation.FilterTotals = nil
	for _, id := range ids {
		record.Evaluation.FilterTotals = append(record.Evaluation.FilterTotals, *counts[id])
	}
	payload, err := marshalJSON(record.Evaluation)
	if err != nil {
		return err
	}
	if len(payload) > 1024*1024 {
		record.Evaluation = compactEvaluation(record.Evaluation)
		payload, err = marshalJSON(record.Evaluation)
		if err != nil {
			return err
		}
		if len(payload) > 1024*1024 {
			return fmt.Errorf("决策摘要超过 1 MiB 上限")
		}
	}
	filterIDs, err := marshalJSON(ids)
	if err != nil {
		return err
	}
	m := model.MessageDecision{MessageID: record.MessageID, SourceID: record.SourceID, MessageRevision: record.MessageRevision, Trigger: record.Trigger, Status: record.Evaluation.Status, FilterIDs: filterIDs, Evaluation: payload}
	if err := r.db.WithContext(ctx).Create(&m).Error; err != nil {
		return err
	}
	record.ID, record.CreatedAt = m.ID, m.CreatedAt
	return nil
}

// Oversized traces keep exact aggregate counts and node outcomes rather than losing the audit row.
func compactEvaluation(in decision.Evaluation) decision.Evaluation {
	out := in
	out.Truncated = true
	out.Flows = []decision.Flow{}
	steps := 0
	for i, flow := range in.Flows {
		if i >= 200 {
			break
		}
		copyFlow := flow
		copyFlow.Nodes = []decision.Node{}
		for _, node := range flow.Nodes {
			if steps >= 512 {
				break
			}
			steps++
			step := node
			step.ConfigSnapshot = nil
			step.Filters = nil
			if node.Conditions != nil {
				c := *node.Conditions
				c.Children = nil
				step.Conditions = &c
			}
			// Prefer failing filters when limiting detail; exact totals remain available separately.
			for _, filter := range node.Filters {
				if filter.Result.Status == "blocked" || filter.Result.Status == "error" {
					filter.Result.Children = nil
					step.Filters = append(step.Filters, filter)
					if len(step.Filters) == 2 {
						break
					}
				}
			}
			if len(step.Filters) == 0 && len(node.Filters) > 0 {
				filter := node.Filters[0]
				filter.Result.Children = nil
				step.Filters = append(step.Filters, filter)
			}
			copyFlow.Nodes = append(copyFlow.Nodes, step)
		}
		out.Flows = append(out.Flows, copyFlow)
	}
	return out
}

func (r *DecisionRepository) List(ctx context.Context, q decision.Query) ([]decision.Record, int64, error) {
	db := r.db.WithContext(ctx).Model(&model.MessageDecision{})
	if q.MessageID > 0 {
		db = db.Where("message_id = ?", q.MessageID)
	}
	if q.SourceID > 0 {
		db = db.Where("source_id = ?", q.SourceID)
	}
	if q.FilterID > 0 {
		db = db.Where("filter_ids @> jsonb_build_array(?::bigint)", q.FilterID)
	}
	if q.Status != "" {
		db = db.Where("status = ?", q.Status)
	}
	var count int64
	if err := db.Count(&count).Error; err != nil {
		return nil, 0, err
	}
	limit := q.Limit
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	var rows []model.MessageDecision
	if err := db.Order("id DESC").Limit(limit).Offset(q.Offset).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]decision.Record, 0, len(rows))
	for _, row := range rows {
		var evaluation decision.Evaluation
		if err := unmarshalJSON(row.Evaluation, &evaluation); err != nil {
			return nil, 0, err
		}
		out = append(out, decision.Record{ID: row.ID, MessageID: row.MessageID, SourceID: row.SourceID, MessageRevision: row.MessageRevision, Trigger: row.Trigger, Evaluation: evaluation, CreatedAt: row.CreatedAt})
	}
	return out, count, nil
}

func (r *DecisionRepository) DeleteBefore(ctx context.Context, before time.Time, limit int) (int64, error) {
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	res := r.db.WithContext(ctx).Exec("DELETE FROM message_decisions WHERE id IN (SELECT id FROM message_decisions WHERE created_at < ? ORDER BY id LIMIT ?)", before, limit)
	return res.RowsAffected, res.Error
}

// ReconcileCandidates 返回需要补处理的消息 ID：时间窗口内落库后没有任何处理决策，
// 或最近一次决策（新消息或补处理触发）因指定原因失败，且补处理次数未达上限。
func (r *DecisionRepository) ReconcileCandidates(ctx context.Context, q decision.ReconcileQuery) ([]int64, error) {
	if q.Limit <= 0 {
		q.Limit = 50
	}
	const query = `
SELECT m.id
FROM messages m
JOIN sources s ON s.id = m.source_id AND s.enabled
LEFT JOIN LATERAL (
    SELECT d.trigger, d.status, d.evaluation->>'reason' AS reason
    FROM message_decisions d
    WHERE d.message_id = m.id
    ORDER BY d.id DESC
    LIMIT 1
) last ON true
WHERE m.received_at >= ? AND m.received_at < ?
  AND (
      last.status IS NULL
      OR (last.status = 'error' AND last.trigger IN ('new', 'reconcile') AND last.reason IN ?)
  )
  AND (SELECT count(*) FROM message_decisions r WHERE r.message_id = m.id AND r.trigger = 'reconcile') < ?
ORDER BY m.id
LIMIT ?`
	var ids []int64
	err := r.db.WithContext(ctx).Raw(query, q.ReceivedFrom, q.ReceivedTo, q.Reasons, q.MaxAttempts, q.Limit).Scan(&ids).Error
	return ids, err
}

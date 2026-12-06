// Package ingest 编排「标准消息 → 落库 → Flow 求值 → 生成投递任务」主链路。
//
// 它是 Source 插件与投递队列之间的入口，不解析 Telegram 原始消息，
// 只接收已标准化的 NormalizedMessage。
package ingest

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"telegram-message-forward/internal/dispatch"
	"telegram-message-forward/internal/domain/decision"
	domaindelivery "telegram-message-forward/internal/domain/delivery"
	domainflow "telegram-message-forward/internal/domain/flow"
	domainmessage "telegram-message-forward/internal/domain/message"
	domainsink "telegram-message-forward/internal/domain/sink"
	"telegram-message-forward/internal/flowengine"
	"telegram-message-forward/internal/infra/clock"
	"telegram-message-forward/internal/infra/mediastore"
)

// sourceCursor 在成功落库后推进监听源 last_message_id。
type sourceCursor interface {
	AdvanceLastMessageID(ctx context.Context, sourceID, messageID int64) error
}

// Service 是消息 ingest 应用服务。
type Service struct {
	messages    domainmessage.Repository
	flows       domainflow.Repository
	flowEngine  *flowengine.Engine
	queue       *dispatch.Queue
	clock       clock.Clock
	log         *slog.Logger
	media       mediastore.Store
	cursors     sourceCursor
	decisions   decision.Repository
	transaction ProcessingTransaction
	reconcile   ReconcileFinder
}

type ProcessingTransaction interface {
	Within(context.Context, func(domaindelivery.Repository, decision.Repository, domainsink.RoutingReader) error) error
}

func (s *Service) UseProcessingTransaction(tx ProcessingTransaction) *Service {
	s.transaction = tx
	return s
}

// NewService 创建 ingest 服务。
func NewService(
	messages domainmessage.Repository,
	flows domainflow.Repository,
	flowEngine *flowengine.Engine,
	queue *dispatch.Queue,
	clk clock.Clock,
	log *slog.Logger,
) *Service {
	return &Service{
		messages: messages, flows: flows, flowEngine: flowEngine,
		queue: queue, clock: clk, log: log,
	}
}

// UseMediaStore 注入媒体存储：Source 下载到临时目录的媒体在落库前收编到存储层。
func (s *Service) UseMediaStore(store mediastore.Store) *Service {
	s.media = store
	return s
}

// UseSourceCursor 注入游标推进（Telegram 历史补拉/实时共用 last_message_id）。
func (s *Service) UseSourceCursor(c sourceCursor) *Service {
	s.cursors = c
	return s
}

func (s *Service) UseDecisions(repo decision.Repository) *Service { s.decisions = repo; return s }

// Ingest 处理一条标准化消息：幂等落库 → 求值 Flow → 生成投递任务。
//
// 落库使用 (source_id, external_message_id) 幂等约束；重复消息不会重复投递。
func (s *Service) Ingest(ctx context.Context, msg *domainmessage.NormalizedMessage) error {
	if msg != nil && msg.EventKind == domainmessage.EventEdit {
		return s.ingestEdit(ctx, msg)
	}
	if msg.ReceivedAt.IsZero() {
		msg.ReceivedAt = s.clock.Now()
	}
	if msg.MessageType == "" {
		msg.MessageType = "text"
	}

	s.persistMedia(ctx, msg)

	if err := s.messages.Create(ctx, msg); err != nil {
		return err
	}
	// 游标推进独立于是否命中 Flow：只要成功收到并落库就前进，避免重复补拉。
	// SkipCursorAdvance 的手动回捞路径除外：它拉的是「最近 N 条」而非连续区间，
	// 推进游标会让中间未覆盖的部分被自动追平永久跳过。
	if s.cursors != nil && msg.ExternalMessageID > 0 && !msg.SkipCursorAdvance {
		if err := s.cursors.AdvanceLastMessageID(ctx, msg.SourceID, msg.ExternalMessageID); err != nil {
			s.log.Warn("推进 last_message_id 失败", "source_id", msg.SourceID, "external_id", msg.ExternalMessageID, "err", err)
		}
	}

	return s.processWithRetry(ctx, msg, false, triggerNew)
}

func (s *Service) ingestEdit(ctx context.Context, msg *domainmessage.NormalizedMessage) error {
	if msg == nil {
		return nil
	}
	if msg.ReceivedAt.IsZero() {
		msg.ReceivedAt = s.clock.Now()
	}
	if msg.MessageType == "" {
		msg.MessageType = "text"
	}
	s.persistMedia(ctx, msg)
	result, err := s.messages.ApplyEdit(ctx, msg)
	if err != nil {
		return err
	}
	if !result.Found {
		s.log.Debug("忽略未采集原消息的 Telegram 编辑事件",
			"source_id", msg.SourceID, "external_id", msg.ExternalMessageID)
		return nil
	}
	if !result.Changed {
		return nil
	}
	return s.processWithRetry(ctx, msg, true, triggerEdit)
}

// 决策记录的触发方式。
const (
	triggerNew       = "new"
	triggerEdit      = "edit"
	triggerReconcile = "reconcile"
)

// transientError 标记可重试的处理失败（数据库读取、入队事务），区别于配置错误等确定性失败。
type transientError struct{ err error }

func (e transientError) Error() string { return e.err.Error() }
func (e transientError) Unwrap() error { return e.err }

// processRetryDelays 是瞬时失败的重试间隔。总时长保持在秒级：处理在 Source 回调中同步执行，
// 过长的等待会阻塞后续消息。
var processRetryDelays = []time.Duration{200 * time.Millisecond, time.Second}

// processWithRetry 对瞬时失败做有限重试。消息落库与投递任务创建均幂等，重跑是安全的。
// 失败决策只在放弃时记录一次，避免重试在决策记录与统计中重复计数。
func (s *Service) processWithRetry(ctx context.Context, msg *domainmessage.NormalizedMessage, edit bool, trigger string) error {
	giveUp := func(attempts int, failure *decision.Evaluation, err error) error {
		if failure != nil {
			err = errors.Join(err, saveDecision(context.WithoutCancel(ctx), s.decisions, msg, trigger, *failure))
		}
		s.log.Error("消息处理失败", "message_id", msg.ID, "source_id", msg.SourceID, "attempts", attempts, "err", err)
		return err
	}
	for i := 0; ; i++ {
		failure, err := s.process(ctx, msg, edit, trigger)
		if err == nil {
			return nil
		}
		var transient transientError
		if !errors.As(err, &transient) || i >= len(processRetryDelays) {
			return giveUp(i+1, failure, err)
		}
		s.log.Warn("消息处理暂时失败，稍后重试", "message_id", msg.ID, "source_id", msg.SourceID, "attempt", i+1, "err", err)
		timer := time.NewTimer(processRetryDelays[i])
		select {
		case <-ctx.Done():
			timer.Stop()
			return giveUp(i+1, failure, err)
		case <-timer.C:
		}
	}
}

func (s *Service) evaluate(ctx context.Context, msg *domainmessage.NormalizedMessage) ([]domainflow.Match, decision.Evaluation, error) {
	result := decision.Evaluation{Version: 1, Status: "no_flow", Flows: []decision.Flow{}, Targets: []decision.Target{}}
	if s.flows == nil || s.flowEngine == nil {
		return nil, result, nil
	}
	flows, err := s.flows.ListEnabledBySource(ctx, msg.SourceID)
	if err != nil {
		result.Status, result.Reason = "error", "flow_load_failed"
		return nil, result, transientError{err}
	}
	if len(flows) == 0 {
		return nil, result, nil
	}
	return s.flowEngine.EvaluateDetailed(ctx, msg, flows)
}

// process 求值并入队。失败时返回需要记录的失败决策（由调用方在放弃重试时写入）；
// 成功路径的决策与投递任务在同一事务内提交。
func (s *Service) process(ctx context.Context, msg *domainmessage.NormalizedMessage, edit bool, trigger string) (*decision.Evaluation, error) {
	matches, result, err := s.evaluate(ctx, msg)
	var failure *decision.Evaluation
	if err == nil {
		work := func(queue *dispatch.Queue, records decision.Repository) error {
			enqueueErr := enqueue(ctx, queue, msg, matches, edit, &result)
			return errors.Join(enqueueErr, saveDecision(ctx, records, msg, trigger, result))
		}
		if s.transaction != nil {
			workFailed := false
			workStarted := false
			err = s.transaction.Within(ctx, func(tasks domaindelivery.Repository, records decision.Repository, reader domainsink.RoutingReader) error {
				workStarted = true
				workErr := work(s.queue.WithTasks(tasks, reader), records)
				workFailed = workErr != nil
				return workErr
			})
			if err == nil {
				s.queue.NotifyCommitted(result.Targets)
			} else {
				result.Status, result.Reason = "error", "dispatch_commit_unknown"
				if workFailed {
					result.Reason = "dispatch_rolled_back"
				}
				if !workStarted {
					result.Reason = "dispatch_not_started"
				}
				for i := range result.Targets {
					if result.Targets[i].Status == "enqueued" {
						result.Targets[i].Status = "commit_unknown"
						if workFailed {
							result.Targets[i].Status = "rolled_back"
							result.Targets[i].TaskID = 0
						}
					}
				}
				failure = &result
				err = transientError{err}
			}
		} else if workErr := work(s.queue, s.decisions); workErr != nil {
			err = transientError{workErr}
		}
	} else {
		failure = &result
	}
	s.log.Info("消息处理完成", "message_id", msg.ID, "source_id", msg.SourceID, "revision", msg.ContentRevision, "trigger", trigger, "result", result.Status)
	return failure, err
}

func enqueue(ctx context.Context, queue *dispatch.Queue, msg *domainmessage.NormalizedMessage, matches []domainflow.Match, edit bool, result *decision.Evaluation) error {
	var err error
	if edit {
		result.Targets, err = queue.EnqueueEditDetailed(ctx, msg, matches, msg.EditTextSuffix)
	} else if len(matches) > 0 {
		result.Targets, err = queue.EnqueueDetailed(ctx, msg, matches)
	}
	if err != nil {
		result.Status, result.Reason = "error", "enqueue_failed"
	} else if len(result.Targets) > 0 {
		result.Status = "not_enqueued"
		for _, target := range result.Targets {
			if target.Status == "enqueued" {
				result.Status = "enqueued"
				break
			}
		}
	}
	return err
}

func saveDecision(ctx context.Context, repo decision.Repository, msg *domainmessage.NormalizedMessage, trigger string, result decision.Evaluation) error {
	if repo == nil {
		return nil
	}
	revision := msg.ContentRevision
	if revision <= 0 {
		revision = 1
	}
	return repo.Create(ctx, &decision.Record{MessageID: msg.ID, SourceID: msg.SourceID, MessageRevision: revision, Trigger: trigger, Evaluation: result})
}

// persistMedia 把 Source 下载到临时目录的媒体文件移入媒体存储，
// 并把 LocalPath 更新为存储层路径。失败不阻断消息主链路。
func (s *Service) persistMedia(ctx context.Context, msg *domainmessage.NormalizedMessage) {
	s.dropUntrustedMediaRefs(msg)
	if s.media == nil {
		return
	}
	for i := range msg.Media {
		m := &msg.Media[i]
		if m.LocalPath == "" || m.StorageKey == "" {
			continue
		}
		newPath, err := s.media.PutFile(ctx, m.StorageKey, m.LocalPath)
		if newPath != "" {
			// 对象存储上传失败时文件仍已移入本地缓存，保留本地路径降级使用。
			m.LocalPath = newPath
		}
		if err != nil {
			s.log.Warn("媒体收编存储失败",
				"source_id", msg.SourceID,
				"storage_key", m.StorageKey,
				"err", err,
			)
		}
	}
}

// dropUntrustedMediaRefs 清除不可信的本地文件引用。
//
// 本地路径与存储键只能由 Source 下载流程成对产生，且文件必须位于 Source 临时目录；
// 不满足条件的引用（例如外部输入携带的路径）一律丢弃，只保留 URL 等描述字段。
func (s *Service) dropUntrustedMediaRefs(msg *domainmessage.NormalizedMessage) {
	if msg == nil {
		return
	}
	for i := range msg.Media {
		m := &msg.Media[i]
		if m.LocalPath == "" && m.StorageKey == "" {
			continue
		}
		if m.LocalPath != "" && m.StorageKey != "" &&
			mediastore.ValidKey(m.StorageKey) &&
			mediastore.IsWithinDir(mediastore.SourceTempDir(), m.LocalPath) {
			continue
		}
		if s.log != nil {
			s.log.Warn("丢弃不可信的媒体本地引用", "source_id", msg.SourceID, "media_index", i)
		}
		m.LocalPath = ""
		m.StorageKey = ""
		if m.DownloadStatus == "downloaded" {
			m.DownloadStatus = ""
		}
	}
}

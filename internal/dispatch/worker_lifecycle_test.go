package dispatch

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"telegram-message-forward/internal/config"
	domaindelivery "telegram-message-forward/internal/domain/delivery"
	domainmessage "telegram-message-forward/internal/domain/message"
	domainsink "telegram-message-forward/internal/domain/sink"
	"telegram-message-forward/internal/infra/clock"
	pluginsink "telegram-message-forward/internal/plugin/sink"
	tmpl "telegram-message-forward/internal/template"
)

type panicTestSink struct{}

func (panicTestSink) Name() string                        { return "dispatch_panic_test" }
func (panicTestSink) ValidateConfig(map[string]any) error { return nil }
func (panicTestSink) Capabilities() domainsink.Capabilities {
	return domainsink.Capabilities{SupportsText: true}
}
func (panicTestSink) Send(context.Context, *domainsink.Sink, pluginsink.Payload, pluginsink.Options) (*pluginsink.Result, error) {
	panic("boom")
}

// blockingTestSink 一直阻塞到 ctx 取消，模拟服务关闭时仍在进行的外部调用。
type blockingTestSink struct{}

func (blockingTestSink) Name() string                        { return "dispatch_block_test" }
func (blockingTestSink) ValidateConfig(map[string]any) error { return nil }
func (blockingTestSink) Capabilities() domainsink.Capabilities {
	return domainsink.Capabilities{SupportsText: true}
}
func (blockingTestSink) Send(ctx context.Context, _ *domainsink.Sink, _ pluginsink.Payload, _ pluginsink.Options) (*pluginsink.Result, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func init() {
	pluginsink.Register("dispatch_panic_test", func() (pluginsink.Plugin, error) { return panicTestSink{}, nil })
	pluginsink.Register("dispatch_block_test", func() (pluginsink.Plugin, error) { return blockingTestSink{}, nil })
}

func lifecycleWorker(repo domaindelivery.Repository, sinkType string) *Worker {
	return NewWorker("lifecycle", config.DispatchConfig{VisibilityTimeout: 5 * time.Minute}, repo,
		fakeSinkRepo{sink: &domainsink.Sink{ID: 1, Type: sinkType, Enabled: true}},
		fakeTemplateRepo{}, fakeMessageRepo{}, tmpl.NewRenderer(), clock.System{},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func lifecycleTask() *domaindelivery.Task {
	return &domaindelivery.Task{
		ID: 7, SinkID: 1, MaxAttempts: 3, Status: domaindelivery.StatusProcessing, LockedBy: "lifecycle",
		MessageSnapshot: &domainmessage.NormalizedMessage{ID: 1, Text: "hello"},
	}
}

func TestWorkerRecoversFromSinkPanic(t *testing.T) {
	repo := &recordingTaskRepo{}
	lifecycleWorker(repo, "dispatch_panic_test").process(context.Background(), lifecycleTask())

	if repo.attempt == nil || repo.attempt.Status != domaindelivery.AttemptFailed {
		t.Fatalf("panic 应记为一次失败尝试: %+v", repo.attempt)
	}
	if repo.task == nil || repo.task.Status != domaindelivery.StatusRetrying || repo.task.AttemptCount != 1 {
		t.Fatalf("panic 后任务应进入 retrying 并计数: %+v", repo.task)
	}
}

func TestWorkerReleasesTaskInterruptedByShutdown(t *testing.T) {
	repo := &recordingTaskRepo{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	task := lifecycleTask()
	task.Progress = map[string]bool{"part:0:media:0": true}
	lifecycleWorker(repo, "dispatch_block_test").process(ctx, task)

	if repo.attempt != nil {
		t.Fatalf("关闭中断不应记录尝试: %+v", repo.attempt)
	}
	if repo.task == nil || repo.task.Status != domaindelivery.StatusRetrying || repo.task.AttemptCount != 0 || repo.task.NextRetryAt == nil {
		t.Fatalf("关闭中断应放回队列且不计数: %+v", repo.task)
	}
}

func TestWorkerTaskTimeoutStaysWithinLease(t *testing.T) {
	w := &Worker{cfg: config.DispatchConfig{VisibilityTimeout: 5 * time.Minute}}
	if got := w.taskTimeout(); got <= 0 || got >= 5*time.Minute {
		t.Fatalf("任务执行期限应小于可见性超时: %s", got)
	}
	w.cfg.VisibilityTimeout = 20 * time.Second
	if got := w.taskTimeout(); got != 10*time.Second {
		t.Fatalf("可见性超时较短时取一半: %s", got)
	}
}

// queueTaskRepo 按顺序发放任务，并记录每次 Claim 的批量大小。
type queueTaskRepo struct {
	recordingTaskRepo
	pending []*domaindelivery.Task
	limits  []int
	done    []int64
}

func (r *queueTaskRepo) Claim(_ context.Context, workerID string, limit int) ([]*domaindelivery.Task, error) {
	r.limits = append(r.limits, limit)
	if len(r.pending) == 0 {
		return nil, nil
	}
	t := r.pending[0]
	r.pending = r.pending[1:]
	t.LockedBy = workerID
	return []*domaindelivery.Task{t}, nil
}

func (r *queueTaskRepo) UpdateStatus(ctx context.Context, t *domaindelivery.Task) error {
	r.done = append(r.done, t.ID)
	return r.recordingTaskRepo.UpdateStatus(ctx, t)
}

func TestWorkerClaimsOneTaskAtATime(t *testing.T) {
	repo := &queueTaskRepo{}
	for i := int64(1); i <= 3; i++ {
		task := lifecycleTask()
		task.ID = i
		repo.pending = append(repo.pending, task)
	}
	if err := lifecycleWorker(repo, "dispatch_chunk_test").Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(repo.done) != 3 {
		t.Fatalf("应处理完全部任务，实际 %v", repo.done)
	}
	for _, limit := range repo.limits {
		if limit != 1 {
			t.Fatalf("每次只应领取一条，实际 %v", repo.limits)
		}
	}
}

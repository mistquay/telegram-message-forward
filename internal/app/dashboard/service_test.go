package dashboard

import (
	"context"
	"testing"
	"time"

	domainaccount "telegram-message-forward/internal/domain/account"
	domainflow "telegram-message-forward/internal/domain/flow"
	domainsink "telegram-message-forward/internal/domain/sink"
	domainsource "telegram-message-forward/internal/domain/source"
)

type fakeDeliveryStats struct {
	status                        map[string]int64
	pending, processing, retrying int64
	sinks, flows, sources         []FailureBucket
}

func (f *fakeDeliveryStats) CountByStatusSince(context.Context, *time.Time) (map[string]int64, error) {
	return f.status, nil
}
func (f *fakeDeliveryStats) CountQueue(context.Context) (int64, int64, int64, error) {
	return f.pending, f.processing, f.retrying, nil
}
func (f *fakeDeliveryStats) FailureTopSince(context.Context, time.Time, int) ([]FailureBucket, []FailureBucket, []FailureBucket, error) {
	return f.sinks, f.flows, f.sources, nil
}

type fakeAccounts struct {
	items []*domainaccount.Account
}

func (f *fakeAccounts) List(context.Context) ([]*domainaccount.Account, error) { return f.items, nil }

type fakeSources struct {
	items []*domainsource.Source
}

func (f *fakeSources) List(context.Context) ([]*domainsource.Source, error) { return f.items, nil }

type fakeSinks struct {
	items []*domainsink.Sink
}

func (f *fakeSinks) List(context.Context) ([]*domainsink.Sink, error) { return f.items, nil }

type fakeFlows struct {
	items []*domainflow.Flow
}

func (f *fakeFlows) List(context.Context) ([]*domainflow.Flow, error) { return f.items, nil }

type fakeApps struct{ n int64 }

func (f *fakeApps) Count(context.Context) (int64, error) { return f.n, nil }

func TestSummaryAggregatesWindowAndSetup(t *testing.T) {
	fixed := time.Date(2026, 7, 13, 12, 0, 0, 0, time.UTC)
	svc := NewService(Deps{
		Deliveries: &fakeDeliveryStats{
			status:     map[string]int64{"success": 8, "dead": 2, "pending": 1},
			pending:    3,
			processing: 1,
			retrying:   2,
			sinks:      []FailureBucket{{Key: "1", Label: "企微", Count: 2}},
			flows:      []FailureBucket{{Key: "9", Label: "Flow A", Count: 1}},
			sources:    []FailureBucket{{Key: "3", Label: "频道", Count: 1}},
		},
		Accounts: &fakeAccounts{items: []*domainaccount.Account{
			{ID: 1, Status: domainaccount.StatusActive},
		}},
		Sources: &fakeSources{items: []*domainsource.Source{
			{ID: 1, Enabled: true},
		}},
		Sinks: &fakeSinks{items: []*domainsink.Sink{
			{ID: 1, Enabled: true},
		}},
		Flows: &fakeFlows{items: []*domainflow.Flow{
			{ID: 1, Enabled: true},
		}},
		TelegramApps: &fakeApps{n: 1},
		MediaURL:     func(context.Context) (bool, error) { return true, nil },
		Now:          func() time.Time { return fixed },
	})

	sum, err := svc.Summary(context.Background(), 24)
	if err != nil {
		t.Fatal(err)
	}
	if sum.SinceHours != 24 || sum.WindowTotal != 11 {
		t.Fatalf("window: hours=%d total=%d", sum.SinceHours, sum.WindowTotal)
	}
	if sum.Status["success"] != 8 || sum.Status["dead"] != 2 {
		t.Fatalf("status: %+v", sum.Status)
	}
	if sum.Queue.Pending != 3 || sum.Queue.Retrying != 2 {
		t.Fatalf("queue: %+v", sum.Queue)
	}
	if sum.Resources.Accounts != 1 || sum.Resources.Flows != 1 {
		t.Fatalf("resources: %+v", sum.Resources)
	}
	if len(sum.TopFailures.Sink) != 1 || sum.TopFailures.Sink[0].Label != "企微" {
		t.Fatalf("top sink: %+v", sum.TopFailures.Sink)
	}
	if !sum.Setup.HasTelegramApp || !sum.Setup.HasActiveAccount || !sum.Setup.HasEnabledFlow || !sum.Setup.HasMediaPublicURL {
		t.Fatalf("setup incomplete: %+v", sum.Setup)
	}
}

func TestSummaryDefaultSinceHours(t *testing.T) {
	svc := NewService(Deps{
		Deliveries:   &fakeDeliveryStats{status: map[string]int64{}},
		Accounts:     &fakeAccounts{},
		Sources:      &fakeSources{},
		Sinks:        &fakeSinks{},
		Flows:        &fakeFlows{},
		TelegramApps: &fakeApps{},
		MediaURL:     func(context.Context) (bool, error) { return false, nil },
	})
	sum, err := svc.Summary(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if sum.SinceHours != 24 {
		t.Fatalf("default since_hours = %d", sum.SinceHours)
	}
	if sum.Setup.HasActiveAccount || sum.Setup.HasMediaPublicURL {
		t.Fatalf("empty setup should be false: %+v", sum.Setup)
	}
}

type fakeTrendStats struct {
	fakeDeliveryStats
	points []TrendPoint
}

func (f *fakeTrendStats) HourlyTrendSince(context.Context, time.Time) ([]TrendPoint, error) {
	return f.points, nil
}

func TestSummaryReportsAccountIssuesAndTrend(t *testing.T) {
	fixed := time.Date(2026, 7, 13, 12, 30, 0, 0, time.UTC)
	svc := NewService(Deps{
		Deliveries: &fakeTrendStats{
			fakeDeliveryStats: fakeDeliveryStats{status: map[string]int64{}},
			points:            []TrendPoint{{Hour: time.Date(2026, 7, 13, 10, 0, 0, 0, time.UTC), Total: 5, Success: 4, Failed: 1}},
		},
		Accounts: &fakeAccounts{items: []*domainaccount.Account{
			{ID: 1, Name: "主号", Status: domainaccount.StatusActive},
			{ID: 2, PhoneNumber: "+8613800001234", Status: domainaccount.StatusActive},
			{ID: 3, Status: domainaccount.StatusBanned},
		}},
		Sources:      &fakeSources{},
		Sinks:        &fakeSinks{},
		Flows:        &fakeFlows{},
		TelegramApps: &fakeApps{},
		Runners: func() []RunnerHealth {
			return []RunnerHealth{
				{AccountID: 1, Status: IssueUnauthorized, LastError: "账号登录已失效", SourceCount: 3},
				{AccountID: 2, Status: IssueUnauthorized, SourceCount: 2},
				{AccountID: 99, Status: IssueError}, // 已删除的账号不报告
			}
		},
		Now: func() time.Time { return fixed },
	})
	sum, err := svc.Summary(context.Background(), 24)
	if err != nil {
		t.Fatal(err)
	}
	if len(sum.AccountIssues) != 3 {
		t.Fatalf("issues = %+v", sum.AccountIssues)
	}
	if sum.AccountIssues[0].Name != "主号" || sum.AccountIssues[0].Kind != IssueUnauthorized || sum.AccountIssues[0].SourceCount != 3 {
		t.Fatalf("issue[0] = %+v", sum.AccountIssues[0])
	}
	if sum.AccountIssues[1].Name != "尾号 1234" {
		t.Fatalf("phone should be masked: %+v", sum.AccountIssues[1])
	}
	if sum.AccountIssues[2].AccountID != 3 || sum.AccountIssues[2].Kind != IssueError {
		t.Fatalf("banned account should be reported: %+v", sum.AccountIssues[2])
	}
	// 所有 active 账号运行时都已登录失效，不能再算作「有可用账号」。
	if sum.Setup.HasActiveAccount {
		t.Fatal("unauthorized accounts should not count as active")
	}
	// 12:30 往前 24 小时：从前一天 12:00 到今天 12:00，共 25 个整点，缺失的小时补 0。
	if len(sum.Trend) != 25 {
		t.Fatalf("trend length = %d", len(sum.Trend))
	}
	if p := sum.Trend[22]; !p.Hour.Equal(time.Date(2026, 7, 13, 10, 0, 0, 0, time.UTC)) || p.Total != 5 || p.Failed != 1 {
		t.Fatalf("trend[22] = %+v", p)
	}
	if sum.Trend[0].Total != 0 {
		t.Fatalf("missing hours should be zero: %+v", sum.Trend[0])
	}
}

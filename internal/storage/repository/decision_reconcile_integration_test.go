package repository_test

import (
	"context"
	"sort"
	"testing"
	"time"

	"telegram-message-forward/internal/domain/decision"
	domainmessage "telegram-message-forward/internal/domain/message"
	domainsource "telegram-message-forward/internal/domain/source"
	"telegram-message-forward/internal/storage/pgtest"
	"telegram-message-forward/internal/storage/repository"
)

func TestDecisionReconcileCandidates(t *testing.T) {
	db := pgtest.Open(t)
	ctx := context.Background()
	source := &domainsource.Source{Type: "webhook", PeerType: "webhook", PeerID: 1, Name: "reconcile", Enabled: true}
	if err := repository.NewSourceRepository(db).Create(ctx, source); err != nil {
		t.Fatal(err)
	}
	messages := repository.NewMessageRepository(db)
	decisions := repository.NewDecisionRepository(db)
	received := time.Now().Add(-time.Hour)

	newMessage := func(ext int64) int64 {
		t.Helper()
		m := &domainmessage.NormalizedMessage{SourceID: source.ID, ExternalMessageID: ext, Text: "x", MessageType: "text", ReceivedAt: received}
		if err := messages.Create(ctx, m); err != nil {
			t.Fatal(err)
		}
		return m.ID
	}
	record := func(id int64, trigger, status, reason string) {
		t.Helper()
		rec := &decision.Record{MessageID: id, SourceID: source.ID, MessageRevision: 1, Trigger: trigger,
			Evaluation: decision.Evaluation{Version: 1, Status: status, Reason: reason}}
		if err := decisions.Create(ctx, rec); err != nil {
			t.Fatal(err)
		}
	}

	noDecision := newMessage(1)
	transient := newMessage(2)
	record(transient, "new", "error", "dispatch_rolled_back")
	configError := newMessage(3)
	record(configError, "new", "error", "filter_config_invalid")
	succeeded := newMessage(4)
	record(succeeded, "new", "enqueued", "")
	exhausted := newMessage(5)
	record(exhausted, "new", "error", "flow_load_failed")
	for i := 0; i < 3; i++ {
		record(exhausted, "reconcile", "error", "flow_load_failed")
	}
	editFailed := newMessage(6)
	record(editFailed, "edit", "error", "dispatch_rolled_back")

	// 已停用来源的消息不补处理。
	disabled := &domainsource.Source{Type: "webhook", PeerType: "webhook", PeerID: 2, Name: "disabled", Enabled: false}
	if err := repository.NewSourceRepository(db).Create(ctx, disabled); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE sources SET enabled = false WHERE id = ?", disabled.ID).Error; err != nil {
		t.Fatal(err)
	}
	disabledMsg := &domainmessage.NormalizedMessage{SourceID: disabled.ID, ExternalMessageID: 7, Text: "x", MessageType: "text", ReceivedAt: received}
	if err := messages.Create(ctx, disabledMsg); err != nil {
		t.Fatal(err)
	}

	ids, err := decisions.ReconcileCandidates(ctx, decision.ReconcileQuery{
		ReceivedFrom: time.Now().Add(-12 * time.Hour),
		ReceivedTo:   time.Now().Add(-5 * time.Minute),
		Reasons:      []string{"flow_load_failed", "dispatch_rolled_back"},
		MaxAttempts:  3,
		Limit:        10,
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	if len(ids) != 2 || ids[0] != noDecision || ids[1] != transient {
		t.Fatalf("候选应只包含无决策与瞬时失败的消息，实际 %v", ids)
	}
}

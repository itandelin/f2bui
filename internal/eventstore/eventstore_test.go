package eventstore

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestEventStoreInitializesRecordsAndQueriesEvents(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	ctx := context.Background()
	if err := store.RecordEvent(ctx, Event{Kind: KindBan, Jail: "sshd", IP: "192.0.2.10", Message: "manual ban", Time: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordEvent(ctx, Event{Kind: KindServiceState, Result: "running", Message: "fail2ban running", Time: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordEvent(ctx, Event{Kind: KindNotificationDelivery, Result: "success", Message: "webhook sent", Time: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}

	events, err := store.QueryEvents(ctx, EventFilter{Kind: KindBan, Jail: "sshd"})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].IP != "192.0.2.10" {
		t.Fatalf("unexpected events: %#v", events)
	}
}

func TestAuditEntriesPersistAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.db")
	ctx := context.Background()
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RecordAudit(ctx, AuditEntry{Actor: "admin", Action: "configuration.apply", Result: "success", Context: map[string]string{"version": "1"}}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	audit, err := reopened.RecentAudit(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(audit) != 1 || audit[0].Action != "configuration.apply" || audit[0].Context["version"] != "1" {
		t.Fatalf("unexpected audit entries: %#v", audit)
	}
}

func TestEventStoreFailedWriteReturnsDiagnostic(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordEvent(context.Background(), Event{Kind: KindOperational, Message: "after close"}); err == nil {
		t.Fatal("expected closed database write to fail")
	}
}

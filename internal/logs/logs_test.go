package logs

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"f2bui/internal/eventstore"
)

func TestHistoricalImportIsBoundedAndFilterable(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "fail2ban.log")
	content := "2026-07-05 12:00:00,000 fail2ban.actions [1]: NOTICE [sshd] Ban 192.0.2.10\n" +
		"2026-07-05 12:01:00,000 fail2ban.actions [1]: NOTICE [nginx] Ban 198.51.100.20\n"
	if err := os.WriteFile(source, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := eventstore.Open(filepath.Join(root, "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ingestor := NewIngestor(Options{SourcePath: source, StatePath: filepath.Join(root, "offset.json"), Store: store})

	result, err := ingestor.Import(context.Background(), ImportOptions{MaxLines: 1})
	if err != nil {
		t.Fatal(err)
	}
	if result.Imported != 1 {
		t.Fatalf("expected one bounded import, got %#v", result)
	}
	events, err := ingestor.Query(context.Background(), Filter{Jail: "nginx", IP: "198.51.100.20", Severity: "notice"})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Jail != "nginx" {
		t.Fatalf("unexpected filtered log events: %#v", events)
	}
}

func TestIncrementalImportAvoidsDuplicatesAndHandlesRotation(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "fail2ban.log")
	store, err := eventstore.Open(filepath.Join(root, "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ingestor := NewIngestor(Options{SourcePath: source, StatePath: filepath.Join(root, "offset.json"), Store: store})

	if err := os.WriteFile(source, []byte("2026-07-05 12:00:00,000 fail2ban.actions [1]: NOTICE [sshd] Ban 192.0.2.10\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	first, err := ingestor.Import(context.Background(), ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	second, err := ingestor.Import(context.Background(), ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if first.Imported != 1 || second.Imported != 0 {
		t.Fatalf("expected duplicate avoidance, first=%#v second=%#v", first, second)
	}

	if err := os.WriteFile(source, []byte("2026-07-05 12:02:00,000 fail2ban.actions [1]: NOTICE [nginx] Unban 198.51.100.20\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rotated, err := ingestor.Import(context.Background(), ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !rotated.RotationDetected || rotated.Imported != 1 {
		t.Fatalf("expected rotation import, got %#v", rotated)
	}
}

func TestParseFailuresRecordOperationalEvent(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "fail2ban.log")
	if err := os.WriteFile(source, []byte("not a fail2ban log line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := eventstore.Open(filepath.Join(root, "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ingestor := NewIngestor(Options{SourcePath: source, StatePath: filepath.Join(root, "offset.json"), Store: store})

	result, err := ingestor.Import(context.Background(), ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.ParseFailures != 1 {
		t.Fatalf("expected parse failure, got %#v", result)
	}
	events, err := store.QueryEvents(context.Background(), eventstore.EventFilter{Kind: eventstore.KindOperational, Since: time.Now().Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Severity != "warning" {
		t.Fatalf("missing operational parse event: %#v", events)
	}
}

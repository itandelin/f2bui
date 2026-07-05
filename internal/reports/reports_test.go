package reports

import (
	"context"
	"strings"
	"testing"
	"time"

	"f2bui/internal/eventstore"
)

func TestReportAggregatesRangesGroupsTopListsTrendsAndExports(t *testing.T) {
	store, err := eventstore.Open(t.TempDir() + "/events.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)
	ctx := context.Background()
	seed := []eventstore.Event{
		{Kind: eventstore.KindBan, Time: now.Add(-30 * time.Minute), Jail: "sshd", IP: "192.0.2.10", Action: "ban"},
		{Kind: eventstore.KindBan, Time: now.Add(-20 * time.Minute), Jail: "sshd", IP: "192.0.2.10", Action: "ban"},
		{Kind: eventstore.KindUnban, Time: now.Add(-10 * time.Minute), Jail: "nginx", IP: "198.51.100.20", Action: "unban"},
		{Kind: eventstore.KindLog, Time: now.Add(-5 * time.Minute), Jail: "nginx", IP: "198.51.100.20", Action: "found"},
	}
	for _, event := range seed {
		if err := store.RecordEvent(ctx, event); err != nil {
			t.Fatal(err)
		}
	}

	report, err := Generate(ctx, store, Request{Now: now, Range: LastHour, GroupBy: "jail"})
	if err != nil {
		t.Fatal(err)
	}
	if report.Metrics.Bans != 2 || report.Metrics.Unbans != 1 || report.Metrics.Triggers != 1 || report.Groups["sshd"] != 2 {
		t.Fatalf("unexpected report: %#v", report)
	}
	if len(report.TopIPs) == 0 || report.TopIPs[0].Key != "192.0.2.10" || len(report.Trend) == 0 {
		t.Fatalf("missing top lists or trend: %#v", report)
	}
	drilldown, err := DrillDown(ctx, store, DrillDownRequest{Jail: "sshd", IP: "192.0.2.10", Since: report.Since, Until: report.Until})
	if err != nil {
		t.Fatal(err)
	}
	if len(drilldown) != 2 {
		t.Fatalf("unexpected drilldown: %#v", drilldown)
	}
	csv := ExportCSV(report)
	json := ExportJSON(report)
	if !strings.Contains(csv, "metric,value") || !strings.Contains(json, "\"bans\":2") {
		t.Fatalf("unexpected exports csv=%s json=%s", csv, json)
	}
}

func TestReportEmptyDataDegradesClearly(t *testing.T) {
	store, err := eventstore.Open(t.TempDir() + "/events.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	report, err := Generate(context.Background(), store, Request{Now: time.Now().UTC(), Range: Last24Hours})
	if err != nil {
		t.Fatal(err)
	}
	if report.DataAvailable || report.Message == "" {
		t.Fatalf("empty report should explain insufficient data: %#v", report)
	}
}

package geoip

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"f2bui/internal/eventstore"
)

func TestMissingDatabaseIsUnavailableAndUpdatesOptIn(t *testing.T) {
	manager := NewManager(Options{DataDir: t.TempDir()})
	status, err := manager.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if status.Available || status.AutoUpdateEnabled {
		t.Fatalf("missing database should be unavailable with auto update disabled: %#v", status)
	}
}

func TestImportRecordsMetadataAndLocalLookup(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "GeoLite2-City.mmdb")
	if err := os.WriteFile(source, []byte("local mmdb bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	provider := fakeProvider{results: map[string]Location{"192.0.2.10": {Country: "US", Region: "California"}}}
	manager := NewManager(Options{DataDir: filepath.Join(root, "geoip"), Provider: provider})

	status, err := manager.Import(context.Background(), source, "test-version")
	if err != nil {
		t.Fatal(err)
	}
	if !status.Available || status.Version != "test-version" || status.UpdatedAt.IsZero() {
		t.Fatalf("unexpected import status: %#v", status)
	}
	location, err := manager.Lookup(context.Background(), "192.0.2.10")
	if err != nil {
		t.Fatal(err)
	}
	if location.Country != "US" || location.Region != "California" {
		t.Fatalf("unexpected local lookup: %#v", location)
	}
}

func TestCountryRegionAggregationUsesLocalGeoIPWhenConfigured(t *testing.T) {
	root := t.TempDir()
	store, err := eventstore.Open(filepath.Join(root, "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	for _, ip := range []string{"192.0.2.10", "192.0.2.11", "198.51.100.20"} {
		if err := store.RecordEvent(ctx, eventstore.Event{Kind: eventstore.KindBan, Time: time.Now().UTC(), IP: ip}); err != nil {
			t.Fatal(err)
		}
	}
	manager := NewManager(Options{DataDir: filepath.Join(root, "geoip"), Provider: fakeProvider{results: map[string]Location{
		"192.0.2.10":    {Country: "US", Region: "California"},
		"192.0.2.11":    {Country: "US", Region: "Oregon"},
		"198.51.100.20": {Country: "NL", Region: "North Holland"},
	}}})
	if _, err := manager.Import(ctx, writeMMDB(t, root), "test"); err != nil {
		t.Fatal(err)
	}

	agg, err := manager.AggregateCountries(ctx, store, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if agg["US"] != 2 || agg["NL"] != 1 {
		t.Fatalf("unexpected country aggregation: %#v", agg)
	}
}

func TestAutoUpdateRequiresExplicitOptIn(t *testing.T) {
	manager := NewManager(Options{DataDir: t.TempDir()})
	if err := manager.SetAutoUpdate(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	status, err := manager.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !status.AutoUpdateEnabled {
		t.Fatalf("expected opt-in auto update: %#v", status)
	}
}

type fakeProvider struct{ results map[string]Location }

func (f fakeProvider) Lookup(_ context.Context, _ string, ip string) (Location, error) {
	return f.results[ip], nil
}

func writeMMDB(t *testing.T, root string) string {
	t.Helper()
	path := filepath.Join(root, "test.mmdb")
	if err := os.WriteFile(path, []byte("mmdb"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

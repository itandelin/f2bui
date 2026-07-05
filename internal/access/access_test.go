package access

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"f2bui/internal/eventstore"
)

func TestForwardedHeadersIgnoredUnlessRequesterTrusted(t *testing.T) {
	manager := NewManager(Options{Path: filepath.Join(t.TempDir(), "access.json"), ListenAddress: "127.0.0.1:7845"})
	headers := http.Header{"X-Forwarded-For": []string{"203.0.113.8"}, "X-Forwarded-Proto": []string{"https"}}

	untrusted := manager.RequestInfo("198.51.100.2:1234", headers)
	if untrusted.ClientIP != "198.51.100.2" || untrusted.Scheme != "http" {
		t.Fatalf("untrusted proxy headers should be ignored: %#v", untrusted)
	}
	trusted := manager.RequestInfo("127.0.0.1:1234", headers)
	if trusted.ClientIP != "203.0.113.8" || trusted.Scheme != "https" {
		t.Fatalf("trusted proxy headers should be used: %#v", trusted)
	}
}

func TestTrustedProxySettingsAndAudit(t *testing.T) {
	root := t.TempDir()
	store, err := eventstore.Open(filepath.Join(root, "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	manager := NewManager(Options{Path: filepath.Join(root, "access.json"), ListenAddress: "127.0.0.1:7845", Events: store})

	if err := manager.Save(context.Background(), "admin", Settings{ListenAddress: "127.0.0.1:7845", TrustedProxies: []string{"10.0.0.0/8"}}); err != nil {
		t.Fatal(err)
	}
	settings, err := manager.Settings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(settings.TrustedProxies) != 1 || settings.TrustedProxies[0] != "10.0.0.0/8" {
		t.Fatalf("unexpected settings: %#v", settings)
	}
	audit, err := store.RecentAudit(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(audit) != 1 || audit[0].Action != "access_settings.update" {
		t.Fatalf("missing access audit: %#v", audit)
	}
}

func TestNoReverseProxyConfigurationHelpers(t *testing.T) {
	manager := NewManager(Options{Path: filepath.Join(t.TempDir(), "access.json")})
	if helpers := manager.ReverseProxyHelpers(); len(helpers) != 0 {
		t.Fatalf("reverse proxy config helpers are out of scope: %#v", helpers)
	}
}
